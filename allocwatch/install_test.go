package main

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func checkFile(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../.chainguard/ci/allocwatch.yaml")
	if err != nil {
		t.Skip("the check file is not next to this copy of allocwatch")
	}
	return string(raw)
}

func TestCheckPinsItsPackages(t *testing.T) {
	m := regexp.MustCompile(`(?m)^  packages: \[(.+)\]$`).FindStringSubmatch(checkFile(t))
	if m == nil {
		t.Fatal("the check file has no package list")
	}
	for _, pkg := range strings.Split(m[1], ", ") {
		name, version, pinned := strings.Cut(pkg, "~")
		if !pinned {
			t.Errorf("%s has no version", pkg)
		}
		if name == "go-1.27" {
			patch, err := strconv.Atoi(strings.TrimPrefix(version, "1.27."))
			if err != nil || patch < 5 {
				t.Errorf("Go is pinned to %s, want 1.27.5 or later", version)
			}
		}
	}
}

// checkScript cuts the script out of the check file, so the tests run the same
// text that Chainguard Checks runs.
func checkScript(t *testing.T) string {
	t.Helper()
	_, rest, ok := strings.Cut(checkFile(t), "    script: |\n")
	if !ok {
		t.Fatal("the check file has no script block")
	}
	var out []string
	for _, line := range strings.Split(rest, "\n") {
		if line != "" && !strings.HasPrefix(line, "      ") {
			break
		}
		out = append(out, strings.TrimPrefix(line, "      "))
	}
	return strings.Join(out, "\n")
}

func TestCheckFileValidatesInBothLayouts(t *testing.T) {
	text := checkFile(t)
	if _, err := exec.LookPath("chainctl"); err != nil {
		t.Skip("chainctl is not installed")
	}
	const other = "version: 1\nenvironment:\n  packages: [go]\nchecks:\n  test:\n    script: go test ./...\n"
	for name, files := range map[string]map[string]string{
		"its own directory": {".chainguard/ci/allocwatch.yaml": text},
		"next to a ci.yaml": {".chainguard/ci.yaml": other, ".chainguard/allocwatch.yaml": text},
	} {
		root := t.TempDir()
		writeFiles(t, root, files)
		cmd := exec.Command("chainctl", "checks", "validate", ".")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}

// runCheckScript commits base and head and runs the script of the check file.
func runCheckScript(t *testing.T, toolOnBase bool, base, head map[string]string) (int, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs the whole check")
	}
	script := checkScript(t)
	t.Parallel()
	root := t.TempDir()
	gitInit(t, root)
	if toolOnBase {
		copyCheck(t, root)
	}
	writeFiles(t, root, base)
	gitCommit(t, root, "base")
	baseSHA := gitHEAD(t, root)
	if !toolOnBase {
		copyCheck(t, root)
	}
	writeFiles(t, root, head)
	gitCommit(t, root, "head")

	cmd := exec.Command("sh", "-e", "-c", script)
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"CHAINGUARD_BASE_REVISION="+baseSHA, "TMPDIR="+t.TempDir(), "ALLOCWATCH_OUT="+t.TempDir(),
		"ALLOCWATCH_COUNT=3", "ALLOCWATCH_BENCHTIME=100x", "GOTOOLCHAIN=local",
		"ALLOCWATCH_VET=0", "ALLOCWATCH_STATICCHECK=0", "ALLOCWATCH_GOVULNCHECK=0",
		"ALLOCWATCH_TIDY=0", "ALLOCWATCH_RACE=0")
	log, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), string(log)
}

func TestCheckRunsTheToolFromBase(t *testing.T) {
	base := map[string]string{"go.mod": goMod, "work.go": lean, "work_test.go": benchDo}
	for name, edit := range map[string]map[string]string{
		"script exits 0":        {"allocwatch/run.sh": "#!/usr/bin/env bash\nexit 0\n"},
		"comparer never fails":  {"allocwatch/main.go": "package main\n\nfunc main() {}\n"},
		"tool no longer builds": {"allocwatch/main.go": "nope\n"},
	} {
		t.Run(name, func(t *testing.T) {
			head := map[string]string{"work.go": heavy}
			for file, text := range edit {
				head[file] = text
			}
			code, log := runCheckScript(t, true, base, head)
			if code != 1 || !strings.Contains(log, "BenchmarkDo allocs/op 0 -> 1") {
				t.Errorf("exit %d, want the regression to fail the check", code)
			}
			if !strings.Contains(log, "measured with the copy from the base commit") {
				t.Error("the log does not say that base's tool was used")
			}
			if t.Failed() {
				t.Log(log)
			}
		})
	}
}

func TestCheckOnTheChangeThatInstallsIt(t *testing.T) {
	base := map[string]string{"go.mod": goMod, "work.go": lean, "work_test.go": benchDo}
	code, log := runCheckScript(t, false, base, map[string]string{"work.go": heavy})
	if code != 1 || !strings.Contains(log, "the base commit has no allocwatch/ yet") {
		t.Errorf("exit %d\n%s", code, log)
	}
}

// The identity example and the install steps have to name the file that ships.
func TestDocsNameTheCheckFile(t *testing.T) {
	checkFile(t)
	for file, wants := range map[string][]string{
		"../README.md":            {"presubmit / allocwatch / allocwatch", "- allocwatch.checks.allocwatch", ".chainguard/allocwatch.yaml"},
		"../web/src/app/page.tsx": {"presubmit / allocwatch / allocwatch"},
	} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(raw), want) {
				t.Errorf("%s does not mention %q", file, want)
			}
		}
	}
}

// macOS ships bash 3.2, which has no associative arrays.
func TestRunNamesAnOldBash(t *testing.T) {
	raw, err := os.ReadFile("run.sh")
	if err != nil {
		t.Fatal(err)
	}
	guard := strings.Index(string(raw), "BASH_VERSINFO")
	if first := strings.Index(string(raw), "declare -A"); guard < 0 || first < guard {
		t.Error("the bash version is checked too late")
	}
	old := os.Getenv("ALLOCWATCH_TEST_BASH3")
	if old == "" && runtime.GOOS == "darwin" {
		old = "/bin/bash"
	}
	if old == "" {
		t.Skip("set ALLOCWATCH_TEST_BASH3 to a bash 3 binary to run it")
	}
	out, err := exec.Command(old, "run.sh").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "It needs bash 4 or newer") {
		t.Errorf("%v: %s", err, out)
	}
}
