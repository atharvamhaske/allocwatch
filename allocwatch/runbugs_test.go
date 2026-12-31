package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The log of a failing test can be longer than a pipe holds, and the runner only
// prints the start of it.
func TestRunWithLongTestLog(t *testing.T) {
	base := map[string]string{
		"go.mod": goMod, "a/work.go": lean, "a/work_test.go": benchDo,
		"b/work_test.go": testOf("func TestB(t *testing.T) {\n\tfor i := 0; i < 20000; i++ {\n\t\tt.Error(\"no\")\n\t}\n}"),
	}
	runCheck(t, base, map[string]string{"a/work.go": heavy}).
		want(t, 1, []string{"example.com/app/a BenchmarkDo"}, "example.com/app/b: leak check skipped: tests fail on head")
}

// Two modules may have the same path, as example folders often do. Each package
// has to be compared with itself, and blamed for its own regression.
func TestRunWithTheSameModulePathTwice(t *testing.T) {
	const hundred = "package work\n\nvar Sink *[64]byte\n\nfunc Do() {\n\tfor i := 0; i < 100; i++ {\n\t\tSink = new([64]byte)\n\t}\n}\n"
	base := map[string]string{
		"a/go.mod": "module example\n\ngo 1.21\n", "a/work.go": heavy, "a/work_test.go": benchDo,
		"z/go.mod": "module example\n\ngo 1.21\n", "z/work.go": heavy, "z/work_test.go": benchDo,
	}
	for _, dir := range []string{"a", "z"} {
		t.Run(dir, func(t *testing.T) {
			got := runCheck(t, base, map[string]string{dir + "/work.go": hundred})
			got.want(t, 1, []string{"example (" + dir + ") BenchmarkDo"}, dir+"/work_test.go:5 BenchmarkDo allocs/op 1 -> 100")
			if got.doc != nil && len(got.doc.Benchmarks) != 2 {
				t.Errorf("want a row for each package: %+v", got.doc.Benchmarks)
			}
		})
	}
	t.Run("leak", func(t *testing.T) {
		got := runCheck(t, base, map[string]string{"z/leak_test.go": testOf("func TestDo(t *testing.T) {\n\tgo time.Sleep(time.Hour)\n}", "time")})
		got.want(t, 1, nil, "z/leak_test.go:9 example (z) leftover goroutines 0 -> 1")
	})
}

func TestRunSettings(t *testing.T) {
	base := map[string]string{"go.mod": goMod, "work.go": lean, "work_test.go": benchDo}
	head := map[string]string{"work.go": heavy}
	for _, c := range []struct {
		env  string
		code int
		log  string
	}{
		{"ALLOCWATCH_COUNT=08", 1, "benchmark round 8 of 8"},
		{"ALLOCWATCH_COUNT=99999999999999999999", 2, "ALLOCWATCH_COUNT must be between 1 and 20"},
		{"ALLOCWATCH_GOROUTINE_SLACK=08", 1, ""},
		{"ALLOCWATCH_BENCHTIME=0x", 2, "ALLOCWATCH_BENCHTIME must"},
		{"ALLOCWATCH_BENCHTIME=0s", 2, "ALLOCWATCH_BENCHTIME must"},
		{"ALLOCWATCH_ALLOCS_PCT=NaN", 2, "allocs-pct must be"},
		{"ALLOCWATCH_REPO_URL=https://user:hunter2@example.com/x", 2, "must not have a user name or password"},
		{"ALLOCWATCH_ALLOCS_PCT=inf", 2, "allocs-pct must be"},
	} {
		t.Run(c.env, func(t *testing.T) {
			var regressed []string
			if c.code == 1 {
				regressed = []string{"example.com/app BenchmarkDo"}
			}
			runCheck(t, base, head, c.env, "ALLOCWATCH_BUDGET=60s").want(t, c.code, regressed, c.log)
		})
	}
}

// go test stops a benchmark that calls os.Exit(0). The runner starts the test
// binary itself, and has to do the same.
func TestRunWithBenchmarkThatExitsWithZero(t *testing.T) {
	base := map[string]string{"go.mod": goMod, "work.go": lean, "a_test.go": testOf("func BenchmarkA(b *testing.B) {}"), "work_test.go": benchDo}
	exits := testOf("func BenchmarkB(b *testing.B) { os.Exit(0) }", "os")
	runCheck(t, base, map[string]string{"b_test.go": exits, "work.go": heavy}).
		want(t, 1, []string{"example.com/app BenchmarkDo"}, "BenchmarkB failed twice on head and is not on base")
}

// go does not always print the stack of a busy benchmark. The ones after it still
// have to run.
func TestRunWithSlowBenchmarkWithoutAStack(t *testing.T) {
	for name, first := range map[string]string{
		"first":         "",
		"after another": "func BenchmarkA(b *testing.B) {}\n\n",
		"with a name":   "", // it hangs after go has printed its name
	} {
		t.Run(name, func(t *testing.T) {
			when := "true"
			if name == "with a name" {
				when = "b.N > 1"
			}
			base := map[string]string{
				"go.mod": goMod, "work.go": lean, "work_test.go": benchDo,
				"a_test.go": testOf(first+"func BenchmarkB(b *testing.B) {\n\tif "+when+" {\n\t\tsignal.Ignore(syscall.SIGQUIT)\n\t\ttime.Sleep(time.Hour)\n\t}\n}", "os/signal", "syscall", "time"),
			}
			runCheck(t, base, map[string]string{"work.go": heavy}, "ALLOCWATCH_BUDGET=60s").
				want(t, 1, []string{"example.com/app BenchmarkDo"}, "s in BenchmarkB, so only benchmarks that finished")
		})
	}
}

func TestLimitPassesOnSignals(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "allocwatch")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	mark := filepath.Join(t.TempDir(), "mark")
	cmd := exec.Command(bin, "limit", "60", "bash", "-c", "touch "+mark+".up; sleep 2; touch "+mark)
	interrupt(t, cmd, mark)
}

func TestRunEndsItsBenchmarks(t *testing.T) {
	root := regressedRepo(t)
	mark := filepath.Join(t.TempDir(), "mark")
	writeFiles(t, root, map[string]string{"app/work_test.go": testOf("func BenchmarkDo(b *testing.B) {\n\tos.WriteFile(\""+mark+".up\", nil, 0o600)\n\ttime.Sleep(2 * time.Second)\n\tos.WriteFile(\""+mark+"\", nil, 0o600)\n}", "os", "time")})
	cmd := exec.Command("bash", "allocwatch/run.sh")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "CHAINGUARD_BASE_REVISION="+gitRev(t, root, "HEAD^"), "TMPDIR="+t.TempDir(), "ALLOCWATCH_OUT="+t.TempDir())
	interrupt(t, cmd, mark)
}

// The profile run is in a process group of its own too.
func TestProfilePassesOnSignals(t *testing.T) {
	if dir := os.Getenv("ALLOCWATCH_TEST_PROFILE"); dir != "" {
		_ = runMemProfile(dir, BenchJS{Name: "BenchmarkX", Dir: "."}, 1, filepath.Join(dir, "out"), time.Now().Add(time.Minute))
		return
	}
	dir := t.TempDir()
	mark := filepath.Join(dir, "mark")
	writeFile(t, filepath.Join(dir, "go"), "#!/bin/sh\ntouch '"+mark+".up'; sleep 2; touch '"+mark+"'\n")
	if err := os.Chmod(filepath.Join(dir, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestProfilePassesOnSignals$")
	cmd.Env = append(os.Environ(), "ALLOCWATCH_TEST_PROFILE="+dir, "PATH="+dir+":"+os.Getenv("PATH"))
	interrupt(t, cmd, mark)
}

// interrupt starts a command, ends it with a signal once it has made mark.up, and
// checks that what it started does not go on to make mark.
func interrupt(t *testing.T, cmd *exec.Cmd, mark string) {
	t.Helper()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(time.Minute); !fileExists(mark + ".up"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the command did not start")
		}
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); err == nil {
		t.Error("an interrupted command must not look like a pass")
	}
	time.Sleep(3 * time.Second)
	if fileExists(mark) {
		t.Error("the command outlived the limit")
	}
}

// oneCheck runs the check on a repository that has base and head commits.
func oneCheck(t *testing.T, root, dir string, env ...string) (int, string) {
	t.Helper()
	cmd := exec.Command("bash", filepath.Join(root, "allocwatch", "run.sh"))
	cmd.Dir = filepath.Join(root, dir)
	cmd.Env = append(os.Environ(), "CHAINGUARD_BASE_REVISION="+gitRev(t, root, "HEAD^"), "TMPDIR="+t.TempDir(),
		"ALLOCWATCH_COUNT=3", "ALLOCWATCH_BENCHTIME=100x", "GOTOOLCHAIN=local", "ALLOCWATCH_VET=0",
		"ALLOCWATCH_STATICCHECK=0", "ALLOCWATCH_GOVULNCHECK=0", "ALLOCWATCH_TIDY=0", "ALLOCWATCH_RACE=0")
	cmd.Env = append(cmd.Env, env...)
	log, _ := cmd.CombinedOutput()
	return cmd.ProcessState.ExitCode(), string(log)
}

func regressedRepo(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("runs the whole check")
	}
	t.Parallel()
	root := t.TempDir()
	copyCheck(t, root)
	gitInit(t, root)
	writeFiles(t, root, map[string]string{"app/go.mod": goMod, "app/work.go": lean, "app/work_test.go": benchDo})
	gitCommit(t, root, "base")
	writeFiles(t, root, map[string]string{"app/work.go": heavy})
	gitCommit(t, root, "head")
	return root
}

func TestRunOutsideTheTopFolder(t *testing.T) {
	root := regressedRepo(t)
	if code, log := oneCheck(t, root, "app", "ALLOCWATCH_OUT="+t.TempDir()); code != 2 || !strings.Contains(log, "top folder") {
		t.Errorf("exit %d\n%s", code, log)
	}
}

func TestRunWithRelativeOut(t *testing.T) {
	root := regressedRepo(t)
	code, log := oneCheck(t, root, ".", "ALLOCWATCH_OUT=out")
	if code != 1 || strings.Contains(log, "Could not profile") {
		t.Errorf("exit %d\n%s", code, log)
	}
	if !fileExists(filepath.Join(root, "out", "profiles", "app-BenchmarkDo.head.alloc.pprof")) {
		t.Errorf("no profile was saved\n%s", log)
	}
}

// A run that stops early must not leave the report of the run before it.
func TestRunRemovesTheOldReport(t *testing.T) {
	root, out := regressedRepo(t), t.TempDir()
	writeFiles(t, out, map[string]string{"report.json": "{}", "report.html": "old"})
	code, log := oneCheck(t, root, ".", "ALLOCWATCH_OUT="+out, "ALLOCWATCH_ALLOCS_PCT=abc")
	if code != 2 || fileExists(filepath.Join(out, "report.json")) || fileExists(filepath.Join(out, "report.html")) {
		t.Errorf("exit %d with an old report left\n%s", code, log)
	}
}
