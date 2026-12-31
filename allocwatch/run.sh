#!/usr/bin/env bash
# AllocWatch runner. Compares Go benchmarks, leftover goroutines, and
# static analysis findings between CHAINGUARD_BASE_REVISION and HEAD.
set -euo pipefail

if [ "${BASH_VERSINFO[0]}" -lt 4 ]; then
  echo "AllocWatch: bash $BASH_VERSION is too old. It needs bash 4 or newer. On macOS, run 'brew install bash' and start the check with that one." >&2
  exit 2
fi

# bash reads a script while it runs it. The braces make it read all of it first,
# so a test cannot change the lines that come after it.
{

die() {
  echo "AllocWatch: $*" >&2
  exit 2
}

# Everything below runs code from the pull request. unset keeps the token out of
# the environment those commands inherit, but they can still read the one this
# script started with. That is fine for your own code and not for a pull request.
upload_token=${ALLOCWATCH_TOKEN:-}
unset ALLOCWATCH_TOKEN
if [ -n "$upload_token" ] && [ -n "${CG_CPUS:-}${CG_DEADLINE:-}" ]; then
  die "ALLOCWATCH_TOKEN is not allowed inside Chainguard Checks, because the code under test can read it. Remove it, use a stored secret with approval: required, and set ALLOCWATCH_STORED_SECRET to 1. The README has the steps."
fi
server_url=${ALLOCWATCH_SERVER_URL:-}
stored_secret=${ALLOCWATCH_STORED_SECRET:-0}

# The check runs a copy of this directory from the base commit, so the tool is not
# always inside the repository it looks at.
tool_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
root=$(pwd -P)
if [ -n "$(git rev-parse --show-prefix 2>/dev/null)" ]; then
  die "run it from the top folder of the repository. Paths on base would not match from here."
fi
tmpdir=${TMPDIR:-/var/tmp}
case "$tmpdir" in
  /|/var|/usr|/home|/root|"") die "TMPDIR is not a safe temporary directory" ;;
esac
work=$(cd "$(mktemp -d "$tmpdir/allocwatch-XXXXXXXX")" && pwd -P)
base_tree="$work/base"
bin="$work/allocwatch"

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
  intact "$bin"
  if [ "$stored_secret" = "1" ]; then
    "$bin" upload -stored-secret -server "$server_url" -file "$out_dir/report.json" \
      || echo "AllocWatch: the upload failed. The verdict does not change."
  elif [ -n "$upload_token" ]; then
    ALLOCWATCH_TOKEN="$upload_token" "$bin" upload -server "$server_url" -file "$out_dir/report.json" \
      || echo "AllocWatch: the upload failed. The verdict does not change."
  fi
}

digest() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum < "$1"
  else
    shasum -a 256 < "$1"
  fi
}

# Tests from the pull request run as the same user, so they can write to $work.
# seal records what a file looks like after AllocWatch wrote it, and intact stops
# the run when something else changed it since. Call both outside a subshell.
declare -A sealed=()
seal() {
  local file
  for file in "$@"; do
    sealed[$file]=$(digest "$file")
  done
}

intact() {
  local file
  for file in "$@"; do
    [ -f "$file" ] && [ "$(digest "$file")" = "${sealed[$file]:-}" ] \
      || die "${file##*/} changed while code from the pull request ran, so the result cannot be trusted"
  done
}

# quote_log prints output of the code under test. The bar keeps a line that starts
# with :: from being read as an annotation or a summary.
quote_log() {
  tr '\r' '\n' | sed 's/^/  | /' >&2
}

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "missing command: $1"
}

need_cmd git
need_cmd go
need_cmd bash

# Thresholds and bench settings come from the environment so a repo can
# change them in the check file without editing this script.
count=${ALLOCWATCH_COUNT:-5}
benchtime=${ALLOCWATCH_BENCHTIME:-200ms}
allocs_pct=${ALLOCWATCH_ALLOCS_PCT:-10}
allocs_min=${ALLOCWATCH_ALLOCS_MIN:-1}
bytes_pct=${ALLOCWATCH_BYTES_PCT:-10}
bytes_min=${ALLOCWATCH_BYTES_MIN:-64}
leak_slack=${ALLOCWATCH_GOROUTINE_SLACK:-0}
out_dir=${ALLOCWATCH_OUT:-$tmpdir/allocwatch-report}
repo_url=${ALLOCWATCH_REPO_URL:-}
budget=${ALLOCWATCH_BUDGET:-18m}
procs=${GOMAXPROCS:-$(nproc 2>/dev/null || echo 1)}

case "$out_dir" in
  /|/var|/usr|/home|/root|"") die "ALLOCWATCH_OUT is not a safe output directory" ;;
esac
if [ -n "$repo_url" ]; then
  case "$repo_url" in
    https://*) ;;
    *) die "ALLOCWATCH_REPO_URL must be an https URL" ;;
  esac
  repo_host=${repo_url#https://}
  case "${repo_host%%[/?#]*}" in
    *@*) die "ALLOCWATCH_REPO_URL must not have a user name or password, because the report shows it" ;;
  esac
  case "$repo_url" in
    *[[:space:]]*|*\'*|*\"*|*\$*|*\`*|*..*) die "ALLOCWATCH_REPO_URL contains unsafe characters" ;;
  esac
fi
mkdir -p "$out_dir"
# Benchmarks run in the folder of their package, so the path has to be absolute.
out_dir=$(cd "$out_dir" && pwd)
# A run that stops early must not leave the report of the run before it.
rm -f "$out_dir/report.json" "$out_dir/report.html"

case "$count" in
  ''|*[!0-9]*) die "ALLOCWATCH_COUNT must be a positive integer" ;;
esac
if ! [[ "$count" =~ ^0*([1-9]|1[0-9]|20)$ ]]; then
  die "ALLOCWATCH_COUNT must be between 1 and 20"
fi
# bash reads a number that starts with 0 as octal.
count=${BASH_REMATCH[1]}
if ! [[ "$benchtime" =~ ^0*[1-9][0-9]*(ns|us|ms|s|m|h|x)$ ]]; then
  die "ALLOCWATCH_BENCHTIME must be above zero and look like 200ms, 1s or 100x"
fi

if ! [[ "$budget" =~ ^([1-9][0-9]{0,4})(s|m)$ ]]; then
  die "ALLOCWATCH_BUDGET must look like 18m or 600s"
fi
budget_s=${BASH_REMATCH[1]}
[ "${BASH_REMATCH[2]}" = s ] || budget_s=$((budget_s * 60))
if ! [[ "$leak_slack" =~ ^0*([0-9]{1,9})$ ]]; then
  die "ALLOCWATCH_GOROUTINE_SLACK must be a whole number"
fi
leak_slack=$((10#${BASH_REMATCH[1]}))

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

# The comparer is its own module. A go.work in the repository must not claim it.
echo "AllocWatch: building comparer"
(
  cd "$tool_dir"
  CGO_ENABLED=0 GOWORK=off GOFLAGS='' GOPROXY=off GOSUMDB=off go build -o "$bin" .
) || die "could not build the comparer"
seal "$bin"

# Build tags and other flags of yours apply to every build, and to the files that
# scan picks. go env also reads the ones set with go env -w.
GOFLAGS=$(cd "$work" && GOWORK=off go env GOFLAGS)
export GOFLAGS

scan_file="$work/head.scan"
"$bin" scan -root "$root" > "$scan_file"
# Checks tests the merge of a pull request into base. The report names the commit
# that was pushed, because the merge exists nowhere else.
head_sha=$(git rev-parse HEAD)
if [ "$(git rev-parse -q --verify 'HEAD^1' || true)" = "$base_rev" ]; then
  head_sha=$(git rev-parse -q --verify 'HEAD^2' || echo "$head_sha")
fi
go_version=$(cd "$work" && GOWORK=off go env GOVERSION)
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

# The check may only reach proxy.golang.org, storage.googleapis.com (downloads of the
# proxy), sum.golang.org, and vuln.go.dev, so
# without a setting of your own there is no fallback to a direct download.
export GOPROXY=${GOPROXY:-https://proxy.golang.org}
export GOSUMDB=${GOSUMDB:-sum.golang.org}

in_tree() {
  if [ "$2" = "." ]; then
    echo "$1"
  else
    echo "$1/$2"
  fi
}

# gowork_for prints the go.work a module belongs to. A module that go.work does
# not list has to be built with the workspace off.
gowork_for() {
  local tree=$1 mod=$2 dirs
  if [ -f "$tree/go.work" ]; then
    dirs=$(cd "$tree" && GOWORK="$tree/go.work" go list -m -f '{{.Dir}}' 2>/dev/null) || dirs=""
    if [ -z "$dirs" ] || grep -qxF -- "$(in_tree "$tree" "$mod")" <<<"$dirs"; then
      echo "$tree/go.work"
      return
    fi
  fi
  echo off
}

use_module() {
  local tree=$1 mod=$2 vendor=$3
  GOWORK=$(gowork_for "$tree" "$mod")
  export GOWORK
  if [ "$vendor" = "1" ] && [ "$GOWORK" = "off" ] && [[ "$GOFLAGS" != *-mod=* ]]; then
    export GOFLAGS="$GOFLAGS -mod=vendor"
  fi
}

# note records a package that could not be measured. kind is bench, again, leak, or
# broken. A broken package worked on base, so the check cannot pass.
note() {
  local import=$1 kind=$2 reason=$3
  echo "AllocWatch: $import: $reason"
  intact "$notes"
  printf '%s\t%s\t%s\n' "$import" "$kind" "$reason" >> "$notes"
  seal "$notes"
}

why_no_build() {
  local dir=$1 log=$2
  if grep -Eq 'requires go >= ?[0-9]|requires go1|requires go version' "$log"; then
    echo "needs a newer Go than $go_version"
  elif grep -Eq 'dial tcp|proxyconnect|no such host|i/o timeout' "$log"; then
    echo "could not download a module (the check may only reach the hosts in network.egress)"
  elif ! command -v gcc >/dev/null 2>&1 && { grep -Eiq 'cgo|gcc|C compiler' "$log" || grep -qs '^import "C"' "$dir"/*.go; }; then
    echo "needs cgo and gcc is not installed (add build-base to the check packages)"
  else
    echo "does not build"
  fi
}

# build_test compiles the tests of one package. Every round then runs the same
# binary, and a compile error is not mistaken for a failing benchmark. Vet runs in
# the static analysis stage, so a printf mistake is a finding and not a failed build.
# One build gets at most half of the time that is left for all of them. It sets
# build_late when that was not enough, which says nothing about the code.
# limit ends with the shell that started it, so exec makes that shell this script.
build_test() {
  local tree=$1 mod=$2 pkg=$3 vendor=$4 out=$5 log="$work/build.log" rc=0 seconds=$(((build_stop - SECONDS) / 2))
  build_error=""
  build_late=0
  if [ "$SECONDS" -ge "$build_stop" ]; then
    build_error="no time left to build it"
    build_late=1
    return 0
  fi
  [ "$seconds" -ge 5 ] || seconds=5
  intact "$bin"
  (
    cd "$(in_tree "$tree" "$pkg")" || exit 1
    use_module "$tree" "$mod" "$vendor"
    exec "$bin" limit "$seconds" go test -c -vet=off -o "$out" .
  ) > "$log" 2>&1 < /dev/null || rc=$?
  if [ "$rc" -eq 0 ]; then
    if [ -x "$out" ]; then
      seal "$out"
    else
      build_error="has no test files for this platform"
    fi
    return 0
  fi
  if [ "$rc" -eq 124 ]; then
    build_error="did not build in ${seconds}s"
    build_late=1
    return 0
  fi
  build_error=$(why_no_build "$(in_tree "$tree" "$pkg")" "$log")
  tail -n 20 "$log" | quote_log
}

# run_round runs the benchmarks of one package and adds the result lines to out.
# The rest of the arguments go to the test binary. It returns 1 when a benchmark
# fails and 124 when it runs out of time. Lines printed before that still count.
run_round() {
  local tree=$1 pkg=$2 import=$3 test_bin=$4 seconds=$5 out=$6 rc=0
  shift 6
  round_bin=$test_bin round_dir=$(in_tree "$tree" "$pkg") round_pattern=${1#-test.bench=}
  [ "$seconds" -ge 1 ] || seconds=1
  intact "$bin" "$test_bin"
  (
    cd "$(in_tree "$tree" "$pkg")" || exit 1
    # Without crash, the stack of a busy goroutine is missing from the dump.
    ulimit -c 0
    export GOTRACEBACK=crash
    exec "$bin" limit "$seconds" "$test_bin" -test.paniconexit0 -test.run='^$' -test.benchmem -test.cpu="$procs" "$@"
  ) > "$work/round.out" 2> "$work/round.err" < /dev/null || rc=$?
  # Name the package after its directory on head, so a renamed module still
  # lines up with base.
  intact "$out"
  echo "pkg: $import" >> "$out"
  grep -av '^pkg: ' "$work/round.out" >> "$out" || true
  seal "$out"
  if [ "$rc" -eq 0 ] || [ "$rc" -eq 124 ]; then
    return "$rc"
  fi
  grep -a -A 5 -e '--- FAIL' "$work/round.out" | head -n 20 | quote_log || true
  head -n 20 "$work/round.err" | quote_log
  return 1
}

# stopped_in names the top level benchmark that the last round was in when it ran
# out of time. go prints a name only after the first iteration, so this reads the
# stacks: the goroutine that runs a benchmark has runN and the benchmark in it.
stopped_in() {
  awk -v RS= '/testing\.\(\*B\)\.runN/ {
    n = split($0, line, "\n")
    for (i = 1; i <= n; i++)
      if (line[i] !~ /^created by/ && match(line[i], /\.Benchmark[^.(]*[.(]/)) {
        print substr(line[i], RSTART + 1, RLENGTH - 2)
        exit
      }
  }' "$work/round.err"
}

# late_in names the top level benchmark that ran out of time. Now and then go leaves
# the stack of a busy goroutine out. Then it is the one go printed a name for and no
# result, or the one after the last result. It is empty when neither is certain.
late_in() {
  local name last result list
  name=$(stopped_in)
  if [ -z "$name" ]; then
    last=$(grep -aE '^Benchmark[^[:space:]]* *'$'\t' "$work/round.out" | tail -n 1) || last=""
    result=$last
    last=${last%%[[:space:]]*}
    [ "$procs" -le 1 ] || last=${last%-"$procs"}
    if [ -n "$last" ] && [[ "$result" != *allocs/op* ]]; then
      name=${last%%/*}
    elif [[ "$last" != */* ]]; then
      intact "$bin" "$round_bin"
      list=$(cd "$round_dir" && "$bin" limit 10 "$round_bin" -test.list "$round_pattern" 2>/dev/null < /dev/null) || list=""
      name=$(awk -v last="$last" '/^Benchmark/ { if (last == "" || seen) { print; exit } seen = $0 == last }' <<<"$list")
    fi
  fi
  echo "$name"
}

# benchmarks_after matches the top level benchmarks that come after the first of
# the names given. It is empty when there are none.
benchmarks_after() {
  local test_bin=$1 dir=$2 list name cut="" out=""
  shift 2
  intact "$bin" "$test_bin"
  list=$(cd "$dir" && "$bin" limit 10 "$test_bin" -test.list '^Benchmark' 2>/dev/null < /dev/null) || return 0
  while IFS= read -r name; do
    [[ "$name" == Benchmark* ]] || continue
    if [ -n "$cut" ]; then
      out+="|$name"
    elif [[ " $* " == *" $name "* ]]; then
      cut=$name
    fi
  done <<<"$list"
  [ -z "$out" ] || echo "^(${out#|})\$"
}

# crashed_in names the benchmark that ended the program in the last round. go prints
# FAIL at the end when it got through all of them, so then there is none.
crashed_in() {
  grep -aqx 'FAIL' "$work/round.out" || stopped_in
}

# try_again runs the benchmarks that failed on head once more, because a flaky one
# is not worth an error. It returns what run_round does, and round.out and round.err
# are then from this second try.
try_again() {
  local i=$1 seconds=$2 pattern=$3 names retried
  intact "$bin"
  names=$("$bin" failures "$procs" "$work/round.out" /dev/null "$(crashed_in)" "" | cut -f2 | cut -d/ -f1 | sort -u | tr '\n' ' ')
  # shellcheck disable=SC2206 # benchmark names have no spaces or globs
  retried=($names)
  [ "${#retried[@]}" -eq 0 ] || pattern="^($(IFS='|' && echo "${retried[*]}"))\$"
  echo "AllocWatch: ${imports[$i]}: ${names:-a benchmark }failed on head, so it runs once more"
  run_round "$root" "${pkgs[$i]}" "${imports[$i]}" "$work/bin/$i.head" "$seconds" "$head_bench" \
    -test.bench="$pattern" -test.count=1 -test.benchtime="$benchtime"
}

# note_failures writes down why the benchmarks that failed twice on head are not
# compared. One that finished on base is broken, and the check cannot pass.
note_failures() {
  local import=$1 crash=$2 brc=$3 base_crash=$4 state name many finished="" failed="" absent=""
  intact "$bin"
  while IFS=$'\t' read -r state name; do
    case "$state" in
      finished) finished+=", $name" ;;
      failed) failed+=", $name" ;;
      absent) absent+=", $name" ;;
    esac
  done < <("$bin" failures "$procs" "$work/head.round" "$work/base.round" "$crash" "$base_crash")
  if [ -z "$finished$failed$absent" ]; then
    # A benchmark that calls os.Exit leaves no trace of its name.
    if [ "$brc" -eq 0 ]; then finished=", a benchmark"; else absent=", a benchmark"; fi
  fi
  if [ -n "$finished" ]; then
    broken=$((broken + 1))
    note "$import" broken "$(first_names "$finished") failed twice on head and finished on base"
  fi
  if [ -n "$failed" ]; then
    note "$import" bench "$(first_names "$failed") failed on base and on head, so only the others are compared"
  fi
  if [ -n "$absent" ] && [ "$brc" -eq 0 ]; then
    note "$import" bench "$(first_names "$absent") failed twice on head and is not on base, so there is nothing to compare"
  elif [ -n "$absent" ]; then
    note "$import" bench "$(first_names "$absent") failed twice on head and did not finish on base, so there is nothing to compare"
  fi
}

# first_names keeps a list that starts with ", " short.
first_names() {
  local all=() rest=""
  IFS=',' read -r -a all <<<"${1#, }"
  [ "${#all[@]}" -le 5 ] || rest=" and $((${#all[@]} - 5)) more"
  all=("${all[@]:0:5}")
  echo "$(IFS=',' && echo "${all[*]}")$rest"
}

# run_pair runs one round on head and one on base. It returns 1 when the
# package should not get another round. When round 1 runs out of time or a benchmark
# ends the program, the benchmarks it did not reach get one more try of the same
# length, so one bad benchmark does not hide the ones after it.
run_pair() {
  local i=$1 round=$2 seconds=$3 pattern=${4:-.}
  local import=${imports[$i]} pkg=${pkgs[$i]} hrc=0 brc=0 start=$SECONDS late="" base_late="" crash="" base_crash="" cuts=() again=0 rest
  local args=(-test.bench="$pattern" -test.count=1 -test.benchtime="$benchtime")
  run_round "$root" "$pkg" "$import" "$work/bin/$i.head" $((seconds / 2)) "$head_bench" "${args[@]}" || hrc=$?
  if [ "$hrc" -eq 0 ] && [ "$round" -eq 1 ] && [ "$pattern" = . ] && ! grep -aq 'allocs/op' "$work/round.out"; then
    note "$import" bench "ran and gave no results (are its benchmarks all skipped?)"
    return 1
  fi
  if [ "$hrc" -eq 1 ] && [ "$round" -eq 1 ]; then
    crash=$(crashed_in)
    [ -z "$crash" ] || cuts+=("$crash")
    hrc=0
    try_again "$i" $((seconds / 2)) "$pattern" || hrc=$?
    crash=""
    [ "$hrc" -ne 1 ] || crash=$(crashed_in)
    [ -z "$crash" ] || cuts+=("$crash")
  fi
  if [ "$hrc" -eq 124 ]; then
    late=$(late_in)
    late=${late:-a benchmark}
    cuts+=("$late")
  fi
  cp "$work/round.out" "$work/head.round"
  if [ "${has_base[$i]}" = 1 ]; then
    run_round "$base_tree" "$pkg" "$import" "$work/bin/$i.base" $((seconds - (SECONDS - start))) "$base_bench" "${args[@]}" || brc=$?
    cp "$work/round.out" "$work/base.round"
  else
    : > "$work/base.round"
  fi
  if [ "$brc" -eq 124 ]; then
    base_late=$(late_in)
    late=${late:-$base_late}
    cuts+=("$base_late")
  elif [ "$brc" -eq 1 ]; then
    base_crash=$(crashed_in)
    cuts+=("$base_crash")
  fi
  cost[$i]=$((SECONDS - start + 1))
  if [ "$round" -gt 1 ]; then
    [ "$hrc" -ne 0 ] || [ "$brc" -ne 0 ] || return 0
    echo "AllocWatch: $import: round $round did not finish, using the rounds before it"
    return 1
  fi
  if [ "$hrc" -eq 1 ]; then
    note_failures "$import" "$crash" "$brc" "$base_crash"
  elif [ "$brc" -eq 1 ]; then
    note "$import" bench "a benchmark fails on base, so only the others are compared"
  fi
  if [ "$hrc" -eq 124 ] || [ "$brc" -eq 124 ]; then
    note "$import" bench "ran out of time after ${seconds}s in ${late:-a benchmark}, so only benchmarks that finished on both sides are compared (raise ALLOCWATCH_BUDGET or lower ALLOCWATCH_BENCHTIME)"
  fi
  if [ "$pattern" = . ] && [ "${#cuts[@]}" -gt 0 ]; then
    rest=$(benchmarks_after "$work/bin/$i.head" "$(in_tree "$root" "$pkg")" "${cuts[@]}")
    [ -z "$rest" ] || run_pair "$i" "$round" "$seconds" "$rest" || again=1
  fi
  [ "$hrc" -eq 0 ] && [ "$brc" -eq 0 ] && [ "$again" -eq 0 ] && [ "${has_base[$i]}" = 1 ]
}

# run_leak counts leftover goroutines in one tree. It sets leak_delta and
# leak_sites, or leak_error when there is no trustworthy number.
run_leak() {
  local tree=$1 mod=$2 pkg=$3 vendor=$4 seconds=$5
  local dir result="$work/leak.stacks" log="$work/leak.log" status rc=0
  dir=$(in_tree "$tree" "$pkg")
  leak_error=""
  leak_delta=0
  leak_sites="[]"
  rm -f "$result"
  intact "$bin"
  status=$("$bin" probe -pkgdir "$dir" -out "$work/probe_test.go" -result "$result" -overlay "$work/overlay.json") \
    || die "probe failed for $pkg"
  if [ "$status" != "ok" ]; then
    leak_error=$status
    return 0
  fi
  (
    cd "$dir" || exit 1
    use_module "$tree" "$mod" "$vendor"
    # go vet does not see overlay files and fails with "no such file".
    # The leak run only needs the test binary, so vet stays off here.
    # The stacks need full paths and the goroutines that led to each one.
    export GODEBUG="${GODEBUG:+$GODEBUG,}tracebackancestors=5"
    exec "$bin" limit $((seconds + 30)) go test -count=1 -vet=off -trimpath=false -timeout "${seconds}s" -overlay "$work/overlay.json" .
  ) > "$log" 2>&1 < /dev/null || rc=$?
  if [ "$rc" -ne 0 ]; then
    if [ "$rc" -eq 124 ] || grep -aq '^panic: test timed out after' "$log"; then
      leak_error="tests did not finish in ${seconds}s"
      return 0
    elif grep -aq -e '\[build failed\]' -e '\[setup failed\]' "$log"; then
      leak_error="tests do not build"
    else
      leak_error="tests fail"
    fi
    # grep stops by itself. A head after it would end it, and the check, with SIGPIPE.
    { grep -a -m 10 -e '--- FAIL' -e '^FAIL' -e '^panic:' -e '\.go:[0-9]*:' "$log" || tail -n 10 "$log"; } | quote_log
    return 0
  fi
  [ -f "$result" ] || { leak_error="tests exit before the count"; return 0; }
  intact "$bin"
  "$bin" sites "$tree" "$result" > "$work/leak.sites" || die "could not read the leak probe result for $pkg"
  IFS=$'\t' read -r leak_delta leak_sites < "$work/leak.sites"
}

leak_row() {
  intact "$5"
  printf '%s\t%s\t%s\t%s\t%s\n' "$1" "$2" "$3" "$4" "${6:-[]}" >> "$5"
  seal "$5"
}

# check_leak compares one package. Goroutines that are still shutting down can
# look like a leak, so a rise has to show up three times before it counts.
check_leak() {
  local mod=$1 pkg=$2 import=$3 has_main=$4 seconds=$5
  local bmod=${base_mod_of[$pkg]:-} has_base_tests=0 try h b=0 h_sites b_sites="[]"
  [ -z "${base_leak_main[$pkg]+x}" ] || has_base_tests=1
  if [ "$has_main" = "1" ] || [ "${base_leak_main[$pkg]:-0}" = "1" ]; then
    leak_row "$import" "$pkg" 0 skipped-testmain "$head_leak"
    [ "$has_base_tests" = 0 ] || leak_row "$import" "$pkg" 0 skipped-testmain "$base_leak"
    return 0
  fi
  for try in 1 2 3; do
    run_leak "$root" "$mod" "$pkg" "${vendor_of[$mod]:-0}" "$seconds"
    if [ -n "$leak_error" ]; then
      leak_row "$import" "$pkg" 0 missing "$head_leak"
      note "$import" leak "leak check skipped: $leak_error on head"
      return 0
    fi
    if [ "$try" -eq 1 ] || [ "$leak_delta" -lt "$h" ]; then
      h=$leak_delta h_sites=$leak_sites
    fi
    if [ "$has_base_tests" = 1 ]; then
      run_leak "$base_tree" "$bmod" "$pkg" "${base_vendor_of[$bmod]:-0}" "$seconds"
      if [ -n "$leak_error" ]; then
        leak_row "$import" "$pkg" 0 missing "$head_leak"
        note "$import" leak "leak check skipped: $leak_error on base"
        return 0
      fi
      if [ "$leak_delta" -gt "$b" ]; then
        b=$leak_delta b_sites=$leak_sites
      fi
    fi
    if [ "$h" -le $((b + leak_slack)) ] || [ "$SECONDS" -ge "$leak_stop" ]; then
      break
    fi
  done
  leak_row "$import" "$pkg" "$h" measured "$head_leak" "$h_sites"
  [ "$has_base_tests" = 0 ] || leak_row "$import" "$pkg" "$b" measured "$base_leak" "$b_sites"
}

head_bench="$work/head.bench"
base_bench="$work/base.bench"
head_again="$work/head.again"
base_again="$work/base.again"
head_leak="$work/head.leak"
base_leak="$work/base.leak"
notes="$work/notes"
: > "$head_bench"
: > "$base_bench"
: > "$head_again"
: > "$base_again"
: > "$head_leak"
: > "$base_leak"
: > "$notes"
state=("$head_bench" "$base_bench" "$head_again" "$base_again" "$head_leak" "$base_leak" "$notes")
seal "${state[@]}"
mkdir -p "$work/bin"

declare -A vendor_of=()
declare -A head_bench_pkg=()
declare -A index_of=()
declare -A base_vendor_of=()
declare -A base_bench_pkg=()
declare -A base_leak_main=()
declare -A base_mod_of=()

if [ -f "$base_scan" ] && ! grep -qx 'none' "$base_scan"; then
  while IFS=$'\t' read -r kind a b _ _ e; do
    case "$kind" in
      module) base_vendor_of["$a"]=$b ;;
      bench) base_bench_pkg["$b"]=1; base_mod_of["$b"]=$a ;;
      leak) base_leak_main["$b"]=$e; base_mod_of["$b"]=$a ;;
    esac
  done < "$base_scan"
fi

pkgs=()
mods=()
imports=()
leaks=()
while IFS=$'\t' read -r kind a b c _ e; do
  case "$kind" in
    module) vendor_of["$a"]=$b ;;
    odd) note "$a" "$b" "skipped, because Go cannot use a folder with this name" ;;
    bench|leak)
      if [ "$kind" = bench ]; then
        head_bench_pkg["$b"]=1
        index_of["$c"]=${#pkgs[@]}
        mods+=("$a"); pkgs+=("$b"); imports+=("$c")
      else
        leaks+=("$a"$'\t'"$b"$'\t'"$c"$'\t'"$e")
      fi
      ;;
  esac
done < "$scan_file"

for pkg in "${!base_bench_pkg[@]}"; do
  [ -n "${head_bench_pkg[$pkg]:-}" ] || echo "AllocWatch: $pkg has benchmarks only on base, so they are not compared"
done

# The budget covers four stages: up to 35% for the builds, 60% for the benchmark
# rounds, up to 75% for running noisy benchmarks again, and the rest for the leak
# check.
budget_start=$SECONDS
build_stop=$((budget_start + budget_s * 35 / 100))
bench_stop=$((budget_start + budget_s * 60 / 100))
recheck_stop=$((budget_start + budget_s * 75 / 100))
leak_stop=$((budget_start + budget_s))

broken=0
has_base=()
cost=()
queue=()
for i in "${!pkgs[@]}"; do
  pkg=${pkgs[$i]} mod=${mods[$i]} import=${imports[$i]}
  has_base[$i]=${base_bench_pkg[$pkg]:-0}
  cost[$i]=0
  echo "AllocWatch: building $import"
  build_test "$root" "$mod" "$pkg" "${vendor_of[$mod]:-0}" "$work/bin/$i.head"
  head_error=$build_error head_late=$build_late
  base_error="" more_time=""
  if [ "${has_base[$i]}" = 1 ]; then
    bmod=${base_mod_of[$pkg]}
    build_test "$base_tree" "$bmod" "$pkg" "${base_vendor_of[$bmod]:-0}" "$work/bin/$i.base"
    base_error=$build_error
  fi
  [ "$head_late" = 0 ] && [ "$build_late" = 0 ] || more_time=" (raise ALLOCWATCH_BUDGET)"
  if [ -n "$head_error" ] && [ "$head_late" = 0 ] && [ "${has_base[$i]}" = 1 ] && [ -z "$base_error" ]; then
    broken=$((broken + 1))
    note "$import" broken "$head_error on head, but builds on base"
  elif [ -n "$head_error" ]; then
    note "$import" bench "$head_error$more_time"
  elif [ -n "$base_error" ]; then
    note "$import" bench "$base_error on base, so there is nothing to compare$more_time"
  else
    queue+=("$i")
  fi
done

# Every package gets a first round before any gets a second. When time runs out,
# all of them have some samples instead of a few having all of them.
rounds_done=$count
for ((round = 1; round <= count && ${#queue[@]} > 0; round++)); do
  echo "AllocWatch: benchmark round $round of $count"
  next=()
  left_in_round=${#queue[@]}
  for i in "${queue[@]}"; do
    left=$((bench_stop - SECONDS))
    if [ "$left" -le 0 ] && [ "$round" -eq 1 ]; then
      note "${imports[$i]}" bench "no time left to run its benchmarks (raise ALLOCWATCH_BUDGET or lower ALLOCWATCH_BENCHTIME)"
      continue
    elif [ "$round" -eq 1 ]; then
      # One share more than there are packages, for a second try.
      seconds=$((left / (left_in_round + 1)))
      [ "$seconds" -ge 2 ] || seconds=2
    else
      if [ "$left" -lt "${cost[$i]}" ]; then
        rounds_done=$((round - 1 < rounds_done ? round - 1 : rounds_done))
        continue
      fi
      seconds=$((left > 2 * cost[i] ? left : 2 * cost[i]))
    fi
    left_in_round=$((left_in_round - 1))
    if run_pair "$i" "$round" "$seconds"; then
      next+=("$i")
    fi
  done
  queue=(${next[@]+"${next[@]}"})
done
if [ "$rounds_done" -lt "$count" ]; then
  echo "AllocWatch: the time budget of $budget allowed only $rounds_done of $count rounds for some packages"
fi

compare_flags=(
  -base-bench "$base_bench"
  -head-bench "$head_bench"
  -base-recheck "$base_again"
  -head-recheck "$head_again"
  -procs "$procs"
  -notes "$notes"
  -allocs-pct "$allocs_pct"
  -allocs-min "$allocs_min"
  -bytes-pct "$bytes_pct"
  -bytes-min "$bytes_min"
)

# A rise that could be noise is measured again, alone and with the same number of
# iterations on both sides. Setup work is spread over the iterations, so a side
# that ran fewer of them looks like it allocates more.
intact "$bin" "${state[@]}"
"$bin" noisy "${compare_flags[@]}" > "$work/noisy" || die "comparer failed to list noisy benchmarks"
mapfile -t noisy < "$work/noisy"
# At least three rounds of two samples, however low the count is.
again=$((count > 3 ? count : 3))
declare -A unconfirmed=()
for row in ${noisy[@]+"${noisy[@]}"}; do
  IFS=$'\t' read -r import iterations name pattern <<<"$row"
  if [ "$SECONDS" -ge "$recheck_stop" ]; then
    unconfirmed[$import]=$((${unconfirmed[$import]:-0} + 1))
    continue
  fi
  echo "AllocWatch: measuring $import $name again, $iterations iterations each time"
  i=${index_of[$import]}
  args=(-test.bench="$pattern" -test.count=2 -test.benchtime="${iterations}x")
  for ((round = 1; round <= again; round++)); do
    left=$((recheck_stop - SECONDS + 5))
    run_round "$root" "${pkgs[$i]}" "$import" "$work/bin/$i.head" "$left" "$head_again" "${args[@]}" || break
    run_round "$base_tree" "${pkgs[$i]}" "$import" "$work/bin/$i.base" "$left" "$base_again" "${args[@]}" || break
  done
done
for import in "${!unconfirmed[@]}"; do
  note "$import" again "no time left to measure ${unconfirmed[$import]} benchmark(s) a second time, so a rise there is not confirmed (raise ALLOCWATCH_BUDGET or lower ALLOCWATCH_BENCHTIME)"
done

left_in_stage=${#leaks[@]}
for row in ${leaks[@]+"${leaks[@]}"}; do
  IFS=$'\t' read -r mod pkg import has_main <<<"$row"
  seconds=$(((leak_stop - SECONDS) / (2 * left_in_stage)))
  left_in_stage=$((left_in_stage - 1))
  [ "$seconds" -ge 10 ] || seconds=10
  [ "$seconds" -le 300 ] || seconds=300
  if [ "$SECONDS" -ge "$leak_stop" ]; then
    leak_row "$import" "$pkg" 0 missing "$head_leak"
    note "$import" leak "leak check skipped: no time left in the budget of $budget"
    continue
  fi
  echo "AllocWatch: leak check $import"
  check_leak "$mod" "$pkg" "$import" "$has_main" "$seconds"
done

profile_seconds=$((leak_stop - SECONDS))
[ "$profile_seconds" -ge 60 ] || profile_seconds=60

# This stage has its own budget, ALLOCWATCH_STATIC_BUDGET.
findings_file="$work/findings.json"
echo "AllocWatch: static analysis"
intact "$bin"
if ! "$bin" analyze -root "$root" -base-root "$base_tree" -base-rev "$base_rev" -work "$work/analyze" -out "$findings_file"; then
  printf '%s\n' '{"findings":[],"skipped":["Skipped: static analysis: the analyzer did not finish"]}' > "$findings_file"
fi

seal "$findings_file"
intact "$bin" "${state[@]}"

set +e
"$bin" report "${compare_flags[@]}" \
  -root "$root" \
  -base-leak "$base_leak" \
  -head-leak "$head_leak" \
  -findings "$findings_file" \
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
  -profile-seconds "$profile_seconds" \
  -base-root "$base_tree"
rc=$?
set -e
if [ "$rc" -gt 1 ]; then
  die "comparer failed with exit $rc"
fi
if [ "$rc" -eq 0 ] && [ "$broken" -gt 0 ]; then
  # The report format has no verdict for "could not tell", and "pass" is wrong.
  rm -f "$out_dir/report.json" "$out_dir/report.html"
  die "benchmarks in $broken package(s) work on base and not on head. The lines above say why."
fi
echo "AllocWatch: wrote $out_dir/report.json and $out_dir/report.html"
upload_report
exit "$rc"
}
