#!/usr/bin/env bash
# AllocWatch runner. Compares Go benchmarks, leftover goroutines, and
# static analysis findings between CHAINGUARD_BASE_REVISION and HEAD.
set -euo pipefail

die() {
  echo "AllocWatch: $*" >&2
  exit 2
}

# Everything below runs code from the pull request. Keep the upload token out of
# the environment those commands inherit.
upload_token=${ALLOCWATCH_TOKEN:-}
unset ALLOCWATCH_TOKEN
server_url=${ALLOCWATCH_SERVER_URL:-}
stored_secret=${ALLOCWATCH_STORED_SECRET:-0}

root=$(pwd)
tmpdir=${TMPDIR:-/var/tmp}
case "$tmpdir" in
  /|/var|/usr|/home|/root|"") die "TMPDIR is not a safe temporary directory" ;;
esac
work="$tmpdir/allocwatch-$$"
base_tree="$work/base"
bin="$work/allocwatch"
mkdir -p "$work"

cleanup() {
  if [ -d "$base_tree" ]; then
    git -C "$root" worktree remove --force "$base_tree" >/dev/null 2>&1 || true
  fi
  rm -rf "$work"
}
trap cleanup EXIT

# upload_report sends the report when a server is configured. History is extra,
# so an upload problem is a warning and the verdict stays the same.
upload_report() {
  [ -n "$server_url" ] || return 0
  if [ "$stored_secret" = "1" ]; then
    "$bin" upload -stored-secret -server "$server_url" -file "$out_dir/report.json" \
      || echo "AllocWatch: the upload failed. The verdict does not change."
  elif [ -n "$upload_token" ]; then
    ALLOCWATCH_TOKEN="$upload_token" "$bin" upload -server "$server_url" -file "$out_dir/report.json" \
      || echo "AllocWatch: the upload failed. The verdict does not change."
  fi
}

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "missing command: $1"
}

need_cmd git
need_cmd go
need_cmd bash

# Thresholds and bench settings come from the environment so a repo can
# change them in .chainguard/ci.yaml without editing this script.
count=${ALLOCWATCH_COUNT:-5}
benchtime=${ALLOCWATCH_BENCHTIME:-200ms}
allocs_pct=${ALLOCWATCH_ALLOCS_PCT:-10}
allocs_min=${ALLOCWATCH_ALLOCS_MIN:-1}
bytes_pct=${ALLOCWATCH_BYTES_PCT:-10}
bytes_min=${ALLOCWATCH_BYTES_MIN:-64}
leak_slack=${ALLOCWATCH_GOROUTINE_SLACK:-0}
out_dir=${ALLOCWATCH_OUT:-$tmpdir/allocwatch-report}
repo_url=${ALLOCWATCH_REPO_URL:-}

case "$out_dir" in
  /|/var|/usr|/home|/root|"") die "ALLOCWATCH_OUT is not a safe output directory" ;;
esac
if [ -n "$repo_url" ]; then
  case "$repo_url" in
    https://*) ;;
    *) die "ALLOCWATCH_REPO_URL must be an https URL" ;;
  esac
  case "$repo_url" in
    *[[:space:]]*|*\'*|*\"*|*\$*|*\`*|*..*) die "ALLOCWATCH_REPO_URL contains unsafe characters" ;;
  esac
fi
mkdir -p "$out_dir"

case "$count" in
  ''|*[!0-9]*) die "ALLOCWATCH_COUNT must be a positive integer" ;;
esac
if [ "$count" -lt 1 ] || [ "$count" -gt 20 ]; then
  die "ALLOCWATCH_COUNT must be between 1 and 20"
fi
if ! [[ "$benchtime" =~ ^[0-9]+(ns|us|ms|s|m|h|x)$ ]]; then
  die "ALLOCWATCH_BENCHTIME must look like 200ms, 1s or 100x"
fi

base_rev=${CHAINGUARD_BASE_REVISION:-}
if [ -z "$base_rev" ]; then
  if git rev-parse --verify HEAD^1 >/dev/null 2>&1; then
    base_rev=$(git rev-parse HEAD^1)
    echo "CHAINGUARD_BASE_REVISION is unset, using HEAD^1 ($base_rev)"
  else
    die "CHAINGUARD_BASE_REVISION is not set and HEAD has no parent"
  fi
fi
if ! [[ "$base_rev" =~ ^[0-9a-fA-F]{7,64}$ ]]; then
  die "base revision is not a git object id"
fi
if ! git cat-file -e "${base_rev}^{commit}" 2>/dev/null; then
  die "base revision $base_rev is not a commit in this checkout"
fi
base_rev=$(git rev-parse --verify "${base_rev}^{commit}")

# The check pins local. A local run can set auto when a module needs a newer Go.
export GOTOOLCHAIN=${GOTOOLCHAIN:-local}

echo "AllocWatch: building comparer"
(
  cd "$root/allocwatch"
  GOPROXY=off GOSUMDB=off go build -o "$bin" .
)

scan_file="$work/head.scan"
"$bin" scan -root "$root" > "$scan_file"
head_sha=$(git rev-parse HEAD)
go_version=$(go env GOVERSION)
workspace=""
if [ -f "$root/go.work" ]; then
  workspace="go.work"
fi

if grep -qx 'none' "$scan_file"; then
  "$bin" report -skipped -skip-reason "No Go modules found." \
    -json "$out_dir/report.json" -html "$out_dir/report.html" \
    -base-sha "$base_rev" -head-sha "$head_sha" -go-version "$go_version" \
    -count "$count" -benchtime "$benchtime" -repo-url "$repo_url" -workspace "$workspace"
  echo "::sandbox-summary::"
  echo "### AllocWatch: Skipped"
  echo
  echo "No Go modules found."
  echo "::end-sandbox-summary::"
  upload_report
  exit 0
fi

echo "AllocWatch: checking out base $base_rev"
git worktree add --detach "$base_tree" "$base_rev" >/dev/null

base_scan="$work/base.scan"
"$bin" scan -root "$base_tree" > "$base_scan" || true

# Keep module downloads on the public Go proxy. The check allowlist
# permits proxy.golang.org, sum.golang.org, and vuln.go.dev.
export GOPROXY=https://proxy.golang.org
export GOSUMDB=sum.golang.org
export GOFLAGS=

valid_relpath() {
  local p=$1
  case "$p" in
    ''|*..*|*' '*|*$'\n'*|*$'\t'*) return 1 ;;
  esac
  [[ "$p" =~ ^[A-Za-z0-9._/-]+$ ]] || [ "$p" = "." ]
}

pkg_arg() {
  local mod=$1
  local pkg=$2
  if [ "$mod" = "$pkg" ] || [ "$pkg" = "." ]; then
    echo "."
    return
  fi
  if [ "$mod" = "." ]; then
    echo "./$pkg"
    return
  fi
  local prefix="$mod/"
  echo "./${pkg#"$prefix"}"
}

mod_abs() {
  local tree=$1
  local mod=$2
  if [ "$mod" = "." ]; then
    echo "$tree"
  else
    echo "$tree/$mod"
  fi
}

gowork_for() {
  local tree=$1
  if [ -f "$tree/go.work" ]; then
    echo "$tree/go.work"
  else
    echo off
  fi
}

run_bench() {
  local tree=$1
  local mod=$2
  local pkg=$3
  local vendor=$4
  local out=$5
  local absmod absdir arg err
  absmod=$(mod_abs "$tree" "$mod")
  absdir="$tree/$pkg"
  if [ "$pkg" = "." ]; then
    absdir="$tree"
  fi
  if [ ! -d "$absdir" ]; then
    return 0
  fi
  arg=$(pkg_arg "$mod" "$pkg")
  err="$work/bench.err"
  echo "benchmark $pkg in $tree"
  if ! (
    cd "$absmod"
    export GOWORK
    GOWORK=$(gowork_for "$tree")
    if [ "$vendor" = "1" ]; then
      GOFLAGS=-mod=vendor
      export GOFLAGS
    fi
    # -run=^$ skips tests so the bench output stays about allocations.
    # Vet runs in the static analysis stage, so a printf mistake is a finding
    # and not a failed benchmark compile.
    go test -bench=. -benchmem -count="$count" -benchtime="$benchtime" -run='^$' -vet=off -timeout 15m "$arg"
  ) >> "$out" 2> "$err"; then
    cat "$err" >&2
    if grep -Eiq 'cgo|gcc' "$err" && ! command -v gcc >/dev/null 2>&1; then
      die "package $pkg needs cgo, and gcc is not installed. Add build-base to the check packages."
    fi
    die "benchmark failed for $pkg"
  fi
}

run_leak() {
  local tree=$1
  local mod=$2
  local pkg=$3
  local import=$4
  local vendor=$5
  local has_main=$6
  local leak_out=$7
  local absmod absdir arg probe overlay result status delta
  absmod=$(mod_abs "$tree" "$mod")
  if [ "$pkg" = "." ]; then
    absdir="$tree"
  else
    absdir="$tree/$pkg"
  fi
  if [ ! -d "$absdir" ]; then
    printf '%s\t%s\t0\tmissing\n' "$import" "$pkg" >> "$leak_out"
    return 0
  fi
  if [ "$has_main" = "1" ]; then
    printf '%s\t%s\t0\tskipped-testmain\n' "$import" "$pkg" >> "$leak_out"
    return 0
  fi
  probe="$work/probe_test.go"
  overlay="$work/overlay.json"
  result="$work/leak_delta.txt"
  rm -f "$result"
  status=$("$bin" probe -pkgdir "$absdir" -out "$probe" -result "$result" -overlay "$overlay")
  if [ "$status" = "skipped-testmain" ]; then
    printf '%s\t%s\t0\tskipped-testmain\n' "$import" "$pkg" >> "$leak_out"
    return 0
  fi
  if [ "$status" != "ok" ]; then
    die "probe failed for $pkg"
  fi
  arg=$(pkg_arg "$mod" "$pkg")
  echo "leak check $pkg in $tree"
  (
    cd "$absmod"
    export GOWORK
    GOWORK=$(gowork_for "$tree")
    if [ "$vendor" = "1" ]; then
      GOFLAGS=-mod=vendor
      export GOFLAGS
    fi
    # go vet does not see overlay files and fails with "no such file".
    # The leak run only needs the test binary, so vet stays off here.
    go test -count=1 -vet=off -timeout 5m -overlay "$overlay" "$arg"
  )
  if [ ! -f "$result" ]; then
    die "leak probe wrote no result for $pkg"
  fi
  delta=$(tr -d '[:space:]' < "$result")
  case "$delta" in
    ''|*[!0-9]*) die "leak probe wrote a bad result for $pkg" ;;
  esac
  printf '%s\t%s\t%s\tmeasured\n' "$import" "$pkg" "$delta" >> "$leak_out"
}

head_bench="$work/head.bench"
base_bench="$work/base.bench"
head_leak="$work/head.leak"
base_leak="$work/base.leak"
: > "$head_bench"
: > "$base_bench"
: > "$head_leak"
: > "$base_leak"

declare -A vendor_of=()
declare -A base_vendor_of=()
declare -A base_bench_pkg=()
declare -A base_leak_main=()

while IFS=$'\t' read -r kind a b c _ e; do
  [ -n "${kind:-}" ] || continue
  case "$kind" in
    module)
      valid_relpath "$a" || die "bad module path from scan"
      vendor_of["$a"]=$b
      ;;
  esac
done < "$scan_file"

if [ -f "$base_scan" ] && ! grep -qx 'none' "$base_scan"; then
  while IFS=$'\t' read -r kind a b c _ e; do
    [ -n "${kind:-}" ] || continue
    case "$kind" in
      module)
        base_vendor_of["$a"]=$b
        ;;
      bench)
        base_bench_pkg["$b"]=1
        ;;
      leak)
        base_leak_main["$b"]=$e
        ;;
    esac
  done < "$base_scan"
fi

while IFS=$'\t' read -r kind a b c _ e; do
  [ -n "${kind:-}" ] || continue
  case "$kind" in
    bench)
      valid_relpath "$a" || die "bad module path from scan"
      valid_relpath "$b" || die "bad package path from scan"
      vendor=${vendor_of[$a]:-0}
      run_bench "$root" "$a" "$b" "$vendor" "$head_bench"
      if [ "${base_bench_pkg[$b]:-}" = "1" ]; then
        bvendor=${base_vendor_of[$a]:-0}
        run_bench "$base_tree" "$a" "$b" "$bvendor" "$base_bench"
      fi
      ;;
    leak)
      valid_relpath "$a" || die "bad module path from scan"
      valid_relpath "$b" || die "bad package path from scan"
      vendor=${vendor_of[$a]:-0}
      run_leak "$root" "$a" "$b" "$c" "$vendor" "$e" "$head_leak"
      if [ -n "${base_leak_main[$b]+x}" ]; then
        bvendor=${base_vendor_of[$a]:-0}
        run_leak "$base_tree" "$a" "$b" "$c" "$bvendor" "${base_leak_main[$b]}" "$base_leak"
      fi
      ;;
  esac
done < "$scan_file"

findings_file="$work/findings.json"
echo "AllocWatch: static analysis"
if ! "$bin" analyze -root "$root" -base-root "$base_tree" -work "$work/analyze" -out "$findings_file"; then
  echo "Skipped: static analysis: the analyzer did not finish"
  printf '%s\n' '{"findings":[],"skipped":["Skipped: static analysis: the analyzer did not finish"]}' > "$findings_file"
fi

set +e
"$bin" report \
  -root "$root" \
  -base-bench "$base_bench" \
  -head-bench "$head_bench" \
  -procs "${GOMAXPROCS:-$(nproc)}" \
  -base-leak "$base_leak" \
  -head-leak "$head_leak" \
  -findings "$findings_file" \
  -allocs-pct "$allocs_pct" \
  -allocs-min "$allocs_min" \
  -bytes-pct "$bytes_pct" \
  -bytes-min "$bytes_min" \
  -leak-slack "$leak_slack" \
  -json "$out_dir/report.json" \
  -html "$out_dir/report.html" \
  -base-sha "$base_rev" \
  -head-sha "$head_sha" \
  -go-version "$go_version" \
  -count "$count" \
  -benchtime "$benchtime" \
  -repo-url "$repo_url" \
  -workspace "$workspace" \
  -profiles "$out_dir/profiles" \
  -base-root "$base_tree"
rc=$?
set -e
if [ "$rc" -gt 1 ]; then
  die "comparer failed with exit $rc"
fi
echo "AllocWatch: wrote $out_dir/report.json and $out_dir/report.html"
upload_report
exit "$rc"
