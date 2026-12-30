package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestE2EVetFindingIsDiffAware(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	base := t.TempDir()
	head := t.TempDir()
	writeMiniModule(t, base, "package demo\n\nfunc Name() string { return \"ok\" }\n")
	writeMiniModule(t, head, "package demo\n\nimport \"fmt\"\n\nfunc Name() string {\n\tfmt.Printf(\"%d\", \"no\")\n\treturn \"ok\"\n}\n")

	clean, err := RunAnalysis(AnalyzeConfig{
		Root: base, BaseRoot: base, Work: t.TempDir(),
		Vet: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(newFindings(clean.Findings)); n != 0 {
		t.Fatalf("a clean tree should not introduce findings: %+v", clean.Findings)
	}

	got, err := RunAnalysis(AnalyzeConfig{
		Root: head, BaseRoot: base, Work: t.TempDir(),
		Vet: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(newFindings(got.Findings)) == 0 {
		t.Fatalf("the printf bug should be new: %+v skipped %v", got.Findings, got.Skipped)
	}

	again, err := RunAnalysis(AnalyzeConfig{
		Root: head, BaseRoot: head, Work: t.TempDir(),
		Vet: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(newFindings(again.Findings)); n != 0 {
		t.Fatalf("the same vet issue on base and head must not fail: %+v", again.Findings)
	}
}

func TestE2ERaceOnBothSidesNeverFails(t *testing.T) {
	if testing.Short() || !hasCCompiler() {
		t.Skip("needs a C compiler")
	}
	base, head := t.TempDir(), t.TempDir()
	for _, root := range []string{base, head} {
		writeFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n\ngo 1.22\n")
		writeFile(t, filepath.Join(root, "demo.go"), "package demo\n\ntype Store struct{ n int }\n\nfunc (s *Store) Put()     { s.n++ }\nfunc (s *Store) Drop()    { s.n-- }\nfunc (s *Store) Len() int { return s.n }\n")
		writeFile(t, filepath.Join(root, "demo_test.go"), `package demo

import (
	"sync"
	"testing"
)

func TestStore(t *testing.T) {
	var s Store
	var wg sync.WaitGroup
	for _, f := range []func(){s.Put, s.Drop, func() { s.Len() }} {
		wg.Add(1)
		go func(f func()) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				f()
			}
		}(f)
	}
	wg.Wait()
}
`)
	}
	res, err := RunAnalysis(AnalyzeConfig{Root: head, BaseRoot: base, Work: t.TempDir(), Race: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Findings) == 0 {
		t.Skipf("the race detector reported nothing: %q", res.Skipped)
	}
	if n := newFindings(res.Findings); len(n) != 0 {
		t.Fatalf("the same race on base and head must not fail: %+v", n)
	}
}

func TestE2EVulnerableDependency(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	base := t.TempDir()
	head := t.TempDir()
	writeMiniModule(t, base, "package demo\n\nfunc Name() string { return \"ok\" }\n")
	writeVulnModule(t, head)

	got, err := RunAnalysis(AnalyzeConfig{
		Root: head, BaseRoot: base, Work: t.TempDir(),
		Govuln: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if skippedAnalyzer(got.Skipped, "govulncheck") {
		t.Skipf("govulncheck skipped: %v", got.Skipped)
	}
	found := false
	for _, f := range newFindings(got.Findings) {
		if f.Analyzer == "govulncheck" && strings.Contains(f.Rule, "GO-2021-0113") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected reachable GO-2021-0113, got %+v skipped %v", got.Findings, got.Skipped)
	}
}

func TestE2ERunScriptFailsOnNewVet(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	copyCheck(t, root)
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/app\n\ngo 1.22\n")
	writeFile(t, filepath.Join(root, "app.go"), "package app\n\nfunc Name() string { return \"ok\" }\n")
	writeFile(t, filepath.Join(root, "app_test.go"), "package app\n\nimport \"testing\"\n\nfunc BenchmarkName(b *testing.B) {\n\tfor i := 0; i < b.N; i++ {\n\t\t_ = Name()\n\t}\n}\n")
	gitInit(t, root)
	gitCommit(t, root, "base")
	base := gitHEAD(t, root)

	writeFile(t, filepath.Join(root, "app.go"), "package app\n\nimport \"fmt\"\n\nfunc Name() string {\n\tfmt.Printf(\"%d\", \"no\")\n\treturn \"ok\"\n}\n")
	gitCommit(t, root, "add a vet issue")

	out := t.TempDir()
	cmd := exec.Command("bash", "allocwatch/run.sh")
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"CHAINGUARD_BASE_REVISION="+base,
		"ALLOCWATCH_OUT="+out,
		"ALLOCWATCH_COUNT=1",
		"ALLOCWATCH_BENCHTIME=1x",
		"ALLOCWATCH_STATICCHECK=0",
		"ALLOCWATCH_GOVULNCHECK=0",
		"ALLOCWATCH_TIDY=0",
		"ALLOCWATCH_RACE=0",
		"GOTOOLCHAIN=local",
	)
	log, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected the check to fail:\n%s", log)
	}
	text := string(log)
	if !strings.Contains(text, "New static analysis findings") || !strings.Contains(text, "vet") {
		t.Fatalf("missing vet failure:\n%s", text)
	}
	raw, readErr := os.ReadFile(filepath.Join(out, "report.json"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !strings.Contains(string(raw), `"schema": 2`) || !strings.Contains(string(raw), `"status": "new"`) {
		t.Fatalf("report.json missing schema 2 findings:\n%s", raw)
	}
}

func writeVulnModule(t *testing.T, root string) {
	t.Helper()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n\ngo 1.22\n")
	writeFile(t, filepath.Join(root, "demo.go"), "package demo\n\nimport \"golang.org/x/text/language\"\n\nfunc Name() string {\n\ttag, err := language.Parse(\"en-US\")\n\tif err != nil {\n\t\treturn \"\"\n\t}\n\treturn tag.String()\n}\n")
	cmd := exec.Command("go", "get", "golang.org/x/text@v0.3.5")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("could not fetch the demo dependency: %s", out)
	}
	tidy := exec.Command("go", "mod", "tidy")
	tidy.Dir = root
	tidy.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	if out, err := tidy.CombinedOutput(); err != nil {
		t.Fatalf("tidy: %s", out)
	}
}

func skippedAnalyzer(notes []string, name string) bool {
	for _, note := range notes {
		if strings.Contains(note, name) {
			return true
		}
	}
	return false
}

func copyCheck(t *testing.T, dst string) {
	t.Helper()
	src, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dst, "allocwatch"), 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, "allocwatch", e.Name()), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func gitInit(t *testing.T, root string) {
	t.Helper()
	runGit(t, root, "init")
	runGit(t, root, "config", "user.name", "AllocWatch Test")
	runGit(t, root, "config", "user.email", "allocwatch@example.com")
}

func gitCommit(t *testing.T, root, msg string) {
	t.Helper()
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-m", msg)
}

func gitHEAD(t *testing.T, root string) string {
	t.Helper()
	return gitRev(t, root, "HEAD")
}

func gitRev(t *testing.T, root, rev string) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", rev)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func runGit(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=AllocWatch Test", "GIT_AUTHOR_EMAIL=allocwatch@example.com", "GIT_COMMITTER_NAME=AllocWatch Test", "GIT_COMMITTER_EMAIL=allocwatch@example.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %s", strings.Join(args, " "), out)
	}
}
