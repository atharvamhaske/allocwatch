package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// checkRun is one finished run of run.sh on a temporary repository.
type checkRun struct {
	took time.Duration
	code int
	log  string
	doc  *Document // nil when the run wrote no report
}

func (r checkRun) regressed() []string {
	var out []string
	if r.doc != nil {
		for _, b := range r.doc.Benchmarks {
			if b.Verdict == "regressed" {
				out = append(out, b.Package+" "+b.Name)
			}
		}
	}
	return out
}

// runCheck commits base, then head, and runs the check on the two. Files in
// base that head does not mention stay as they are.
func runCheck(t *testing.T, base, head map[string]string, env ...string) checkRun {
	t.Helper()
	if testing.Short() {
		t.Skip("runs the whole check")
	}
	for _, tool := range []string{"go", "git", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	t.Parallel()
	root, out := t.TempDir(), t.TempDir()
	copyCheck(t, root)
	gitInit(t, root)
	writeFiles(t, root, base)
	gitCommit(t, root, "base")
	baseSHA := gitHEAD(t, root)
	writeFiles(t, root, head)
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "--allow-empty", "-m", "head")

	cmd := exec.Command("bash", "allocwatch/run.sh")
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"CHAINGUARD_BASE_REVISION="+baseSHA, "TMPDIR="+t.TempDir(), "ALLOCWATCH_OUT="+out,
		"ALLOCWATCH_COUNT=3", "ALLOCWATCH_BENCHTIME=100x", "GOTOOLCHAIN=local",
		"ALLOCWATCH_VET=0", "ALLOCWATCH_STATICCHECK=0", "ALLOCWATCH_GOVULNCHECK=0",
		"ALLOCWATCH_TIDY=0", "ALLOCWATCH_RACE=0")
	cmd.Env = append(cmd.Env, env...)
	start := time.Now()
	log, err := cmd.CombinedOutput()
	got := checkRun{log: string(log), took: time.Since(start)}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		got.code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(out, "report.json")); err == nil {
		got.doc = &Document{}
		if err := json.Unmarshal(raw, got.doc); err != nil {
			t.Fatal(err)
		}
	}
	return got
}

func (r checkRun) want(t *testing.T, code int, regressed []string, logLines ...string) {
	t.Helper()
	if r.code != code || !slices.Equal(r.regressed(), regressed) {
		t.Errorf("exit %d with %q, want exit %d with %q", r.code, r.regressed(), code, regressed)
	}
	if code < 2 && r.doc == nil {
		t.Error("the run wrote no report")
	}
	if code == 2 && r.doc != nil {
		t.Error("a run that could not finish left a report behind")
	}
	for _, line := range logLines {
		if !strings.Contains(r.log, line) {
			t.Errorf("the log does not say %q", line)
		}
	}
	if t.Failed() {
		t.Log(r.log)
	}
}

const (
	goMod = "module example.com/app\n\ngo 1.21\n"
	lean  = "package work\n\nvar Sink *[64]byte\n\nfunc Do() {}\n"
	heavy = "package work\n\nvar Sink *[64]byte\n\nfunc Do() { Sink = new([64]byte) }\n"

	benchDo = "package work\n\nimport \"testing\"\n\nfunc BenchmarkDo(b *testing.B) {\n\tfor i := 0; i < b.N; i++ {\n\t\tDo()\n\t}\n}\n"
	broken  = "package work\n\nfunc Do() { missing() }\n"
)

// testOf is a test file with one benchmark or test and the imports it needs.
func testOf(fn string, imports ...string) string {
	return "package work\n\nimport (\n\t\"" + strings.Join(append(imports, "testing"), "\"\n\t\"") + "\"\n)\n\n" + fn + "\n"
}

func TestRunWithWorkspace(t *testing.T) {
	// The comparer has its own go.mod, which go.work does not list. Neither is
	// tools/, and it still has to build.
	base := map[string]string{
		"go.work":             "go 1.21\n\nuse ./app\n",
		"app/go.mod":          goMod,
		"app/work.go":         lean,
		"app/work_test.go":    benchDo,
		"tools/go.mod":        "module example.com/tools\n\ngo 1.21\n",
		"tools/c++/work.go":   lean,
		"tools/c++/w_test.go": benchDo,
	}
	got := runCheck(t, base, map[string]string{"app/work.go": heavy, "tools/c++/work.go": heavy})
	got.want(t, 1, []string{"example.com/app BenchmarkDo", "example.com/tools/c++ BenchmarkDo"})
}

func TestRunWithRenamedModule(t *testing.T) {
	base := map[string]string{"go.mod": goMod, "work.go": lean, "work_test.go": benchDo}
	head := map[string]string{"go.mod": "module example.com/app/v2\n\ngo 1.21\n", "work.go": heavy}
	runCheck(t, base, head).want(t, 1, []string{"example.com/app/v2 BenchmarkDo"})
}

// One sample is too few to fail on, so the second measurement has to settle it.
func TestRunWithOneRound(t *testing.T) {
	base := map[string]string{"go.mod": goMod, "work.go": lean, "work_test.go": benchDo}
	runCheck(t, base, map[string]string{"work.go": heavy}, "ALLOCWATCH_COUNT=1").
		want(t, 1, []string{"example.com/app BenchmarkDo"}, "measuring example.com/app BenchmarkDo again")
}

func TestRunWithFailingTest(t *testing.T) {
	base := map[string]string{
		"go.mod": goMod, "a/work.go": lean, "a/work_test.go": benchDo,
		"b/work_test.go": testOf(`func TestB(t *testing.T) { t.Fatal("no") }`),
	}
	t.Run("alone", func(t *testing.T) {
		runCheck(t, base, nil).want(t, 0, nil, "example.com/app/b: leak check skipped: tests fail on head")
	})
	t.Run("with a regression", func(t *testing.T) {
		runCheck(t, base, map[string]string{"a/work.go": heavy}).want(t, 1, []string{"example.com/app/a BenchmarkDo"})
	})
}

func TestRunWithBrokenPackage(t *testing.T) {
	both := map[string]string{
		"go.mod": goMod, "a/work.go": lean, "a/work_test.go": benchDo, "b/work.go": lean, "b/work_test.go": benchDo,
	}
	t.Run("fixed on head", func(t *testing.T) {
		base := map[string]string{}
		for name, text := range both {
			base[name] = text
		}
		base["b/work.go"] = broken
		runCheck(t, base, map[string]string{"a/work.go": heavy, "b/work.go": lean}).
			want(t, 1, []string{"example.com/app/a BenchmarkDo"}, "example.com/app/b: does not build on base")
	})
	t.Run("broken on head", func(t *testing.T) {
		runCheck(t, both, map[string]string{"b/work.go": broken}).
			want(t, 2, nil, "example.com/app/b: does not build on head, but builds on base", "### AllocWatch: could not finish")
	})
	t.Run("syntax error on head", func(t *testing.T) {
		runCheck(t, both, map[string]string{"b/work_test.go": benchDo + "}\n"}).
			want(t, 2, nil, "example.com/app/b: does not build on head")
	})
	t.Run("broken on head next to a regression", func(t *testing.T) {
		runCheck(t, both, map[string]string{"a/work.go": heavy, "b/work.go": broken}).
			want(t, 1, []string{"example.com/app/a BenchmarkDo"}, "does not build on head")
	})
	t.Run("broken on both sides", func(t *testing.T) {
		base := map[string]string{"go.mod": goMod, "work.go": broken, "work_test.go": benchDo, "ok/go.mod": "module example.com/ok\n\ngo 1.21\n", "ok/work.go": lean}
		runCheck(t, base, map[string]string{"ok/vet.go": "package work\n\nimport \"fmt\"\n\nfunc V() { fmt.Printf(\"%d\", \"x\") }\n"}, "ALLOCWATCH_VET=1").
			want(t, 1, nil, "example.com/app: does not build", "ok/vet.go:5 vet")
	})
	t.Run("needs a newer Go on both sides", func(t *testing.T) {
		base := map[string]string{"go.mod": "module example.com/app\n\ngo 1.999\n", "work.go": lean, "work_test.go": benchDo}
		runCheck(t, base, map[string]string{"work.go": heavy}).want(t, 0, nil, "example.com/app: needs a newer Go than go1.")
	})
	t.Run("needs a newer Go", func(t *testing.T) {
		runCheck(t, both, map[string]string{"go.mod": "module example.com/app\n\ngo 1.999\n"}).
			want(t, 2, nil, "example.com/app/a: needs a newer Go than go1.")
	})
}

func TestRunWithFailingBenchmark(t *testing.T) {
	base := map[string]string{
		"go.mod": goMod, "a/work.go": lean, "a/work_test.go": benchDo,
		"b/work_test.go": testOf("func BenchmarkB(b *testing.B) {}"),
	}
	fatal := testOf(`func BenchmarkB(b *testing.B) { b.Fatal("want 2 got 1") }`)
	t.Run("on head", func(t *testing.T) {
		runCheck(t, base, map[string]string{"b/work_test.go": fatal}).
			want(t, 2, nil, "example.com/app/b: BenchmarkB failed twice on head and finished on base", "want 2 got 1")
	})
	t.Run("on both", func(t *testing.T) {
		both := map[string]string{"go.mod": goMod, "a/work.go": lean, "a/work_test.go": benchDo, "b/work_test.go": fatal}
		runCheck(t, both, map[string]string{"a/work.go": heavy}).
			want(t, 1, []string{"example.com/app/a BenchmarkDo"}, "BenchmarkB failed on base and on head")
	})
	t.Run("new", func(t *testing.T) {
		runCheck(t, base, map[string]string{"a/work.go": heavy, "a/new_test.go": strings.ReplaceAll(fatal, "BenchmarkB", "BenchmarkNew")}).
			want(t, 1, []string{"example.com/app/a BenchmarkDo"}, "BenchmarkNew failed twice on head and is not on base")
	})
	t.Run("new in a new package", func(t *testing.T) {
		runCheck(t, base, map[string]string{"c/work_test.go": fatal}).
			want(t, 0, nil, "example.com/app/c: BenchmarkB failed twice on head and is not on base")
	})
	t.Run("new next to an old one", func(t *testing.T) {
		sub := func(more string) map[string]string {
			return map[string]string{"go.mod": goMod, "work_test.go": testOf("func BenchmarkB(b *testing.B) {\n\tb.Run(\"old\", func(b *testing.B) {})\n" + more + "}")}
		}
		runCheck(t, sub(""), sub("\tb.Run(\"new\", func(b *testing.B) { b.Fatal(\"no\") })\n")).
			want(t, 0, nil, "BenchmarkB/new failed twice on head and is not on base")
	})
	t.Run("once", func(t *testing.T) {
		mark := filepath.Join(t.TempDir(), "mark")
		flaky := testOf("func BenchmarkB(b *testing.B) {\n\tif _, err := os.Stat(\""+mark+"\"); err != nil {\n\t\tos.WriteFile(\""+mark+"\", nil, 0o600)\n\t\tpanic(\"flaky\")\n\t}\n}", "os")
		runCheck(t, base, map[string]string{"b/work_test.go": flaky, "b/work.go": heavy, "b/z_test.go": benchDo}).
			want(t, 0, nil, "example.com/app/b: BenchmarkB failed on head, so it runs once more", "No allocation or goroutine regression.", "BenchmarkDo")
	})
	t.Run("crash before a regression", func(t *testing.T) {
		both := map[string]string{"go.mod": goMod, "work.go": lean, "a_test.go": strings.ReplaceAll(testOf(`func BenchmarkB(b *testing.B) { panic("no") }`), "BenchmarkB", "BenchmarkA"), "work_test.go": benchDo}
		runCheck(t, both, map[string]string{"work.go": heavy}).
			want(t, 1, []string{"example.com/app BenchmarkDo"}, "BenchmarkA failed on base and on head")
	})
	t.Run("exits", func(t *testing.T) {
		runCheck(t, base, map[string]string{"b/work_test.go": testOf("func BenchmarkB(b *testing.B) { os.Exit(3) }", "os")}).
			want(t, 2, nil, "a benchmark failed twice on head and finished on base")
	})
}

func TestRunWithHangingBenchmark(t *testing.T) {
	base := map[string]string{
		"go.mod": goMod, "a/work.go": lean, "a/work_test.go": benchDo,
		"b/work_test.go": testOf("func BenchmarkB(b *testing.B) { time.Sleep(time.Hour) }", "time"),
	}
	runCheck(t, base, map[string]string{"a/work.go": heavy}, "ALLOCWATCH_BUDGET=60s").
		want(t, 1, []string{"example.com/app/a BenchmarkDo"}, "example.com/app/b: ran out of time", "raise ALLOCWATCH_BUDGET")
}

// The regression is in the file after the one with the slow benchmarks, and a
// round of those does not fit in the budget.
func TestRunWithSlowBenchmarkFirst(t *testing.T) {
	for name, hang := range map[string]string{
		"sleeping": "time.Sleep(time.Hour)",
		"busy":     "for start := time.Now(); time.Since(start) < time.Hour; {\n\t}",
		"nested":   "b.Run(\"x\", func(b *testing.B) { time.Sleep(time.Hour) })",
	} {
		t.Run(name, func(t *testing.T) {
			base := map[string]string{
				"go.mod": goMod, "work.go": lean, "work_test.go": benchDo,
				"a_test.go": testOf("func BenchmarkA(b *testing.B) {\n\t"+hang+"\n}", "time"),
			}
			runCheck(t, base, map[string]string{"work.go": heavy}, "ALLOCWATCH_BUDGET=60s").
				want(t, 1, []string{"example.com/app BenchmarkDo"}, "s in BenchmarkA, so only benchmarks that finished")
		})
	}
}

func TestRunWithBenchmarkThatPrints(t *testing.T) {
	base := map[string]string{
		"go.mod": goMod, "work.go": lean,
		"work_test.go": testOf("func BenchmarkDo(b *testing.B) {\n\tfmt.Println(\"starting\")\n\tfor i := 0; i < b.N; i++ {\n\t\tDo()\n\t}\n}", "fmt"),
	}
	runCheck(t, base, map[string]string{"work.go": heavy}).want(t, 1, []string{"example.com/app BenchmarkDo"})
}

// A build that never ends says nothing about the code, and many slow packages must
// not take more than the budget.
func TestRunStaysInTheBudget(t *testing.T) {
	realGo, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not installed")
	}
	bin := t.TempDir()
	writeFile(t, filepath.Join(bin, "go"), "#!/bin/sh\ncase \"$1 $2 $PWD\" in 'test -c '*/a0slow) sleep 600;; esac\nexec '"+realGo+"' \"$@\"\n")
	if err := os.Chmod(filepath.Join(bin, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	base := map[string]string{"go.mod": goMod, "a/work.go": lean, "a/work_test.go": benchDo, "a0slow/work.go": lean, "a0slow/work_test.go": benchDo}
	for i := 0; i < 20; i++ {
		base[fmt.Sprintf("p%02d/work_test.go", i)] = testOf("func BenchmarkB(b *testing.B) { time.Sleep(time.Hour) }", "time")
	}
	got := runCheck(t, base, map[string]string{"a/work.go": heavy}, "ALLOCWATCH_BUDGET=60s", "PATH="+bin+":"+os.Getenv("PATH"))
	got.want(t, 1, []string{"example.com/app/a BenchmarkDo"},
		"example.com/app/a0slow: did not build in ", "example.com/app/p19: no time left to ")
	if got.took > 3*time.Minute {
		t.Errorf("a budget of 60s took %s", got.took)
	}
}

func TestRunWithSlowGoroutineExit(t *testing.T) {
	base := map[string]string{"go.mod": goMod, "work.go": lean, "work_test.go": testOf("func TestDo(t *testing.T) { Do() }")}
	exits := map[string]string{"work_test.go": testOf("func TestDo(t *testing.T) { go time.Sleep(300 * time.Millisecond) }", "time")}
	stays := map[string]string{"work_test.go": testOf("func TestDo(t *testing.T) {\n\tgo time.Sleep(time.Hour)\n}", "time")}
	t.Run("exits", func(t *testing.T) { runCheck(t, base, exits).want(t, 0, nil) })
	t.Run("stays", func(t *testing.T) {
		runCheck(t, base, stays).want(t, 1, nil, "work_test.go:9 example.com/app leftover goroutines 0 -> 1")
	})
}

func TestRunNamesTheLineThatLeaks(t *testing.T) {
	work := "package work\n\nimport \"time\"\n\nvar Second = time.Second\n\nfunc finishes() {\n\tgo func() {}()\n}\n"
	head := map[string]string{
		"work.go": work + "\nfunc Start() {\n\tfinishes()\n\tgo time.Sleep(time.Hour)\n}\n",
	}
	head["work_test.go"] = testOf("func TestStart(t *testing.T) { Start() }")
	base := map[string]string{"go.mod": goMod, "work.go": work, "work_test.go": testOf("func TestStart(t *testing.T) { finishes() }")}
	t.Run("in the package", func(t *testing.T) {
		runCheck(t, base, head).want(t, 1, nil, "work.go:13 example.com/app leftover goroutines 0 -> 1")
	})
	t.Run("in a library", func(t *testing.T) {
		runCheck(t, base, map[string]string{
			"work_test.go": testOf("func TestStart(t *testing.T) {\n\tfinishes()\n\thttptest.NewServer(nil)\n}", "net/http/httptest"),
		}, "GOFLAGS=-trimpath").want(t, 1, nil, "work_test.go:11 example.com/app leftover goroutines 0 -> 1")
	})
}

func TestRunAllowsSignalHandlers(t *testing.T) {
	base := map[string]string{"go.mod": goMod, "work.go": lean, "work_test.go": testOf("func TestDo(t *testing.T) { Do() }")}
	notify := func(rest string) map[string]string {
		return map[string]string{"work_test.go": testOf("func TestDo(t *testing.T) {\n\t_, stop := signal.NotifyContext(context.Background(), os.Interrupt)\n\t"+rest+"\n}", "context", "os", "os/signal")}
	}
	t.Run("stopped", func(t *testing.T) { runCheck(t, base, notify("stop()")).want(t, 0, nil) })
	t.Run("forgotten", func(t *testing.T) {
		runCheck(t, base, notify("_ = stop")).want(t, 1, nil, "work_test.go:13 example.com/app leftover goroutines 0 -> 1")
	})
}

func TestRunWithoutCCompiler(t *testing.T) {
	// A PATH with everything on it except the C compilers.
	tools := t.TempDir()
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if n := e.Name(); n != "cc" && !strings.Contains(n, "gcc") && !strings.Contains(n, "clang") {
				_ = os.Symlink(filepath.Join(dir, n), filepath.Join(tools, n))
			}
		}
	}
	base := map[string]string{
		"go.mod": goMod, "a/work.go": lean, "a/work_test.go": benchDo,
		"b/work.go": "package work\n\n// static int one(void) { return 1; }\nimport \"C\"\n\nfunc Do() { _ = C.one() }\n", "b/work_test.go": benchDo,
	}
	runCheck(t, base, map[string]string{"a/work.go": heavy}, "PATH="+tools).
		want(t, 1, []string{"example.com/app/a BenchmarkDo"}, "example.com/app/b: needs cgo and gcc is not installed")
}

func TestLimitStopsTheWholeProcessGroup(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "mark")
	code, err := cmdLimit([]string{"1", "bash", "-c", "(sleep 4; touch " + mark + ") & sleep 60"})
	if code != limitExit || err != nil {
		t.Fatalf("exit %d, %v", code, err)
	}
	for _, c := range []struct {
		script string
		want   int
	}{{"exit 0", 0}, {"exit 3", 1}} {
		if code, err := cmdLimit([]string{"30", "bash", "-c", c.script}); code != c.want || err != nil {
			t.Errorf("%q: exit %d, %v", c.script, code, err)
		}
	}
	if out, _ := exec.Command("bash", "-c", "sleep 3; test -e "+mark+" && echo alive").Output(); len(out) > 0 {
		t.Error("a child process outlived the limit")
	}
}

func TestRunOnAMergeCommit(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the whole check")
	}
	t.Parallel()
	root, tool := t.TempDir(), t.TempDir()
	copyCheck(t, tool)
	gitInit(t, root)
	writeFiles(t, root, map[string]string{"README": "x"})
	gitCommit(t, root, "old")
	runGit(t, root, "checkout", "-b", "change")
	writeFiles(t, root, map[string]string{"change": "x"})
	gitCommit(t, root, "change")
	pushed := gitHEAD(t, root)
	runGit(t, root, "checkout", "-b", "target", "HEAD^")
	writeFiles(t, root, map[string]string{"other": "x"})
	gitCommit(t, root, "base")
	base := gitHEAD(t, root)
	runGit(t, root, "merge", "--no-ff", "-m", "merge", "change")
	merge := gitHEAD(t, root)
	for _, c := range []struct{ name, base, want string }{
		{"into base", base, pushed},
		{"with another base", gitRev(t, root, "HEAD^1^"), merge},
	} {
		out := t.TempDir()
		cmd := exec.Command("bash", filepath.Join(tool, "allocwatch", "run.sh"))
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "CHAINGUARD_BASE_REVISION="+c.base, "TMPDIR="+t.TempDir(), "ALLOCWATCH_OUT="+out)
		log, err := cmd.CombinedOutput()
		raw, readErr := os.ReadFile(filepath.Join(out, "report.json"))
		if err != nil || readErr != nil || !strings.Contains(string(raw), `"headSha": "`+c.want+`"`) {
			t.Errorf("%s: want head %s: %v\n%s\n%s", c.name, c.want, err, log, raw)
		}
	}
}
