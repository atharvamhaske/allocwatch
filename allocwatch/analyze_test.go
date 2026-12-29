package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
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

func writeMiniModule(t *testing.T, root, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/demo\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "demo.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
