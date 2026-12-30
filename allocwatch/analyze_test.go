package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEnvOnDefaults(t *testing.T) {
	t.Setenv("ALLOCWATCH_VET", "")
	if !envOn("ALLOCWATCH_VET", true) {
		t.Fatal("empty toggle should keep the default on")
	}
	t.Setenv("ALLOCWATCH_VET", "0")
	if envOn("ALLOCWATCH_VET", true) {
		t.Fatal("0 should turn the analyzer off")
	}
}

func TestAnalyzeVetDiff(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	base := t.TempDir()
	head := t.TempDir()
	writeMiniModule(t, base, "package demo\n\nfunc Name() string { return \"ok\" }\n")
	writeMiniModule(t, head, "package demo\n\nimport \"fmt\"\n\nfunc Name() string {\n\tfmt.Printf(\"%d\", \"no\")\n\treturn \"ok\"\n}\n")

	res, err := RunAnalysis(AnalyzeConfig{
		Root:        head,
		BaseRoot:    base,
		Work:        t.TempDir(),
		Vet:         true,
		Staticcheck: false,
		Govuln:      false,
		Tidy:        false,
		Race:        false,
	})
	if err != nil {
		t.Fatal(err)
	}
	news := newFindings(res.Findings)
	if len(news) == 0 {
		t.Fatalf("expected a new vet finding, got %+v skipped %v", res.Findings, res.Skipped)
	}
	found := false
	for _, f := range news {
		if f.Analyzer == "vet" {
			found = true
		}
	}
	if !found {
		t.Fatalf("new findings were not from vet: %+v", news)
	}
}

func TestAnalyzeMissingToolSkips(t *testing.T) {
	root := t.TempDir()
	writeMiniModule(t, root, "package demo\n\nfunc Name() string { return \"ok\" }\n")
	t.Setenv("PATH", "/usr/bin")
	res, err := RunAnalysis(AnalyzeConfig{
		Root:        root,
		Work:        t.TempDir(),
		Vet:         false,
		Staticcheck: true,
		Govuln:      false,
		Tidy:        false,
		Race:        false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(newFindings(res.Findings)) != 0 {
		t.Fatalf("a missing tool must not invent findings: %+v", res.Findings)
	}
	if len(res.Skipped) == 0 {
		t.Fatal("expected a Skipped message for staticcheck")
	}
}

type fakeResult struct {
	rows []Finding
	err  error
}

// fakeCompare gives each call on base the next result and counts the calls.
func fakeCompare(reruns int, head fakeResult, base ...fakeResult) (AnalyzeResult, int) {
	calls := 0
	a := analyzer{name: "fake", baseReruns: reruns, run: func(root string, m Module) ([]Finding, error) {
		if root == "head" {
			return head.rows, head.err
		}
		r := base[calls]
		calls++
		return r.rows, r.err
	}}
	mods := []Module{{Dir: ".", Path: "example.com/m"}}
	return compareSides([]analyzer{a}, "head", mods, "base", mods, nil), calls
}

func TestUnfinishedBaseNeverFails(t *testing.T) {
	old := Finding{File: "a.go", Analyzer: "fake", Rule: "R1", Message: "old"}
	other := Finding{File: "b.go", Analyzer: "fake", Rule: "R2", Message: "other"}

	res, _ := fakeCompare(0, fakeResult{rows: []Finding{old, other}}, fakeResult{err: errBudget})
	if len(res.Findings) != 0 {
		t.Fatalf("nothing can be called new without base: %+v", res.Findings)
	}
	want := "Skipped: fake: example.com/m: 2 findings not compared, because base did not finish: the static analysis time budget ran out"
	if len(res.Skipped) != 1 || res.Skipped[0] != want {
		t.Fatalf("skipped %q", res.Skipped)
	}

	res, _ = fakeCompare(0, fakeResult{rows: []Finding{old, other}}, fakeResult{rows: []Finding{old}, err: errBudget})
	if len(res.Findings) != 1 || res.Findings[0].Status != "existing" || !strings.Contains(res.Skipped[0], "1 finding not compared") {
		t.Fatalf("what base did find should stay existing: %+v %q", res.Findings, res.Skipped)
	}

	res, _ = fakeCompare(0, fakeResult{rows: []Finding{old}}, fakeResult{rows: []Finding{old}, err: errBudget})
	if len(res.Findings) != 1 || len(res.Skipped) != 0 {
		t.Fatalf("no note is needed when every finding matched: %+v %q", res.Findings, res.Skipped)
	}

	res, _ = fakeCompare(0, fakeResult{rows: []Finding{old, other}}, fakeResult{rows: []Finding{old}})
	if len(newFindings(res.Findings)) != 1 || len(res.Skipped) != 0 {
		t.Fatalf("a finished base must still fail a new finding: %+v %q", res.Findings, res.Skipped)
	}

	res, _ = fakeCompare(0, fakeResult{rows: []Finding{other}, err: errBudget}, fakeResult{})
	if len(newFindings(res.Findings)) != 1 || len(res.Skipped) != 1 {
		t.Fatalf("an unfinished head keeps what it found: %+v %q", res.Findings, res.Skipped)
	}
}

func TestBaseRunsOnlyWhenNeeded(t *testing.T) {
	row := Finding{File: "a.go", Analyzer: "fake", Rule: "R1", Message: "m"}
	if _, calls := fakeCompare(2, fakeResult{}); calls != 0 {
		t.Fatalf("a clean head needs no base run, got %d", calls)
	}
	res, calls := fakeCompare(2, fakeResult{rows: []Finding{row}}, fakeResult{}, fakeResult{rows: []Finding{row}})
	if calls != 2 || len(newFindings(res.Findings)) != 0 {
		t.Fatalf("a rerun of base found it: calls %d %+v", calls, res.Findings)
	}
	res, calls = fakeCompare(2, fakeResult{rows: []Finding{row}}, fakeResult{}, fakeResult{}, fakeResult{})
	if calls != 3 || len(newFindings(res.Findings)) != 1 {
		t.Fatalf("still missing after the reruns means new: calls %d %+v", calls, res.Findings)
	}
}

func TestModuleMissingOnBaseIsNew(t *testing.T) {
	a := analyzer{name: "fake", run: func(root string, m Module) ([]Finding, error) {
		if root == "base" {
			t.Fatal("base has no such module")
		}
		return []Finding{{File: "a.go", Analyzer: "fake", Message: "m"}}, nil
	}}
	res := compareSides([]analyzer{a}, "head", []Module{{Dir: "added"}}, "base", nil, nil)
	if len(newFindings(res.Findings)) != 1 {
		t.Fatalf("got %+v", res.Findings)
	}
}

// A tool that is killed at the deadline can leave output that parses as clean.
func TestTimedOutToolIsNotClean(t *testing.T) {
	root := t.TempDir()
	writeMiniModule(t, root, "package demo\n")
	slow := filepath.Join(t.TempDir(), "slow")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nexec sleep 20\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := Module{Dir: "."}
	for name, run := range map[string]func(time.Time) ([]Finding, error){
		"staticcheck": func(d time.Time) ([]Finding, error) { return runStaticcheck(slow, root, m, d) },
		"govulncheck": func(d time.Time) ([]Finding, error) { return runGovulncheck(slow, root, m, d) },
	} {
		if rows, err := run(time.Now().Add(200 * time.Millisecond)); len(rows) != 0 || !errors.Is(err, errBudget) {
			t.Errorf("%s: rows %+v err %v", name, rows, err)
		}
	}
}

func TestVetComparesWhenBaseHasOldFindings(t *testing.T) {
	base, head := t.TempDir(), t.TempDir()
	const old = "package demo\n\nimport \"fmt\"\n\nfunc Name() { fmt.Printf(\"%d\", \"no\") }\n"
	writeMiniModule(t, base, old)
	writeMiniModule(t, head, old+"\nfunc More() { fmt.Printf(\"%s\") }\n")
	res, err := RunAnalysis(AnalyzeConfig{Root: head, BaseRoot: base, Work: t.TempDir(), Vet: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Findings) != 2 || len(newFindings(res.Findings)) != 1 || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0], "turned off") {
		t.Fatalf("want one old and one new finding: %+v %q", res.Findings, res.Skipped)
	}
}

func TestVetOnBaseThatDoesNotCompile(t *testing.T) {
	base, head := t.TempDir(), t.TempDir()
	const bad = "package demo\n\nimport \"fmt\"\n\nfunc Name() { fmt.Printf(\"%d\", \"no\") }\n"
	writeMiniModule(t, base, bad)
	writeMiniModule(t, head, bad)
	for name, broken := range map[string]string{
		"type error":     "package other\n\nfunc F() { missing() }\n",
		"missing import": "package other\n\nimport _ \"example.com/nope/z\"\n",
	} {
		writeFile(t, filepath.Join(base, "other", "o.go"), broken)
		res, err := RunAnalysis(AnalyzeConfig{Root: head, BaseRoot: base, Work: t.TempDir(), Vet: true})
		if err != nil {
			t.Fatal(err)
		}
		if n := newFindings(res.Findings); len(n) != 0 {
			t.Errorf("%s: an old finding failed the check: %+v", name, n)
		}
	}
}

func TestTidyBaseDoesNotSeeHeadFiles(t *testing.T) {
	base, head, dep := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(dep, "go.mod"), "module example.com/dep\n\ngo 1.22\n")
	writeFile(t, filepath.Join(dep, "dep.go"), "package dep\n")
	mod := "module example.com/demo\n\ngo 1.22\n\nreplace example.com/dep => " + dep + "\n"
	for _, root := range []string{base, head} {
		writeFile(t, filepath.Join(root, "go.mod"), mod)
		writeFile(t, filepath.Join(root, "demo.go"), "package demo\n")
	}
	writeFile(t, filepath.Join(head, "uses.go"), "package demo\n\nimport _ \"example.com/dep\"\n")
	res, err := RunAnalysis(AnalyzeConfig{Root: head, BaseRoot: base, Work: t.TempDir(), Tidy: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(newFindings(res.Findings)) != 1 {
		t.Fatalf("head forgot to run go mod tidy: %+v %q", res.Findings, res.Skipped)
	}
}

func writeMiniModule(t *testing.T, root, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/demo\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "demo.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func notesOf(res AnalyzeResult) string { return strings.Join(res.Skipped, "\n") }

func TestSkipNotesNameTheModule(t *testing.T) {
	mods := []Module{{Dir: ".", Path: "example.com/a"}, {Dir: "b", Path: "example.com/b"}, {Dir: "c"}}
	fail := map[string]string{}
	a := analyzer{name: "vet", run: func(root string, m Module) ([]Finding, error) {
		if reason := fail[m.Dir]; reason != "" {
			return nil, errors.New(reason)
		}
		return nil, nil
	}}
	run := func() string { return notesOf(compareSides([]analyzer{a}, "head", mods, "base", mods, nil)) }

	fail["b"] = "broken"
	if got := run(); got != "Skipped: vet: example.com/b: broken" {
		t.Errorf("one module: %q", got)
	}
	fail["c"] = "slow"
	if got := run(); got != "Skipped: vet: example.com/b: broken\nSkipped: vet: c: slow" {
		t.Errorf("two reasons: %q", got)
	}
	fail["."], fail["b"], fail["c"] = "slow", "slow", "slow"
	if got := run(); got != "Skipped: vet: all 3 modules: slow" {
		t.Errorf("every module: %q", got)
	}
	var many skips
	for i := 0; i < 8; i++ {
		many.add(Module{Path: "m" + string(rune('0'+i))}, "x")
	}
	if got := many.notes("vet", 9)[0]; got != "Skipped: vet: m0, m1, m2, m3, m4 and 3 more: x" {
		t.Errorf("many modules: %q", got)
	}
}
