package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareLeaksFailsWhenHeadIsWorse(t *testing.T) {
	base := []LeakResult{{Package: "example.com/demo", Dir: ".", Delta: 0, Status: "measured"}}
	head := []LeakResult{{Package: "example.com/demo", Dir: ".", Delta: 1, Status: "measured"}}
	got := CompareLeaks(base, head, 0)
	if len(got) != 1 || got[0].HeadDelta != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestCompareLeaksIgnoresSameLeakOnBase(t *testing.T) {
	base := []LeakResult{{Package: "p", Dir: ".", Delta: 2, Status: "measured"}}
	head := []LeakResult{{Package: "p", Dir: ".", Delta: 2, Status: "measured"}}
	if got := CompareLeaks(base, head, 0); len(got) != 0 {
		t.Fatalf("same leak on base and head should pass: %+v", got)
	}
}

func TestCompareLeaksHonorsSlack(t *testing.T) {
	base := []LeakResult{{Package: "p", Delta: 0, Status: "measured"}}
	head := []LeakResult{{Package: "p", Delta: 1, Status: "measured"}}
	if got := CompareLeaks(base, head, 1); len(got) != 0 {
		t.Fatalf("slack should allow one extra goroutine: %+v", got)
	}
}

func TestCompareLeaksSkipsUnmeasured(t *testing.T) {
	head := []LeakResult{{Package: "p", Delta: 4, Status: "skipped-testmain"}}
	if got := CompareLeaks(nil, head, 0); len(got) != 0 {
		t.Fatalf("skipped package should not fail: %+v", got)
	}
}

func TestWriteProbeUsesPackageNameAndQuotedPath(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "demo.go"), "package demo\n")
	probe := filepath.Join(t.TempDir(), "probe_test.go")
	result := filepath.Join(t.TempDir(), "leak.txt")
	if err := WriteProbe(dir, probe, result); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(probe)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.Contains(text, "package demo\n") {
		t.Fatalf("probe missing package:\n%s", text)
	}
	if !strings.Contains(text, result) {
		t.Fatalf("probe missing result path:\n%s", text)
	}
}

func TestWriteProbeRefusesExistingTestMain(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "demo.go"), "package demo\n")
	writeFile(t, filepath.Join(dir, "main_test.go"), "package demo\nimport \"testing\"\nfunc TestMain(m *testing.M) { m.Run() }\n")
	err := WriteProbe(dir, filepath.Join(dir, "probe.go"), filepath.Join(dir, "out.txt"))
	if err != errHasTestMain {
		t.Fatalf("err = %v", err)
	}
}

func TestWriteProbeRejectsRelativeResultPath(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "demo.go"), "package demo\n")
	err := WriteProbe(dir, filepath.Join(dir, "probe.go"), "relative.txt")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestSafeIdent(t *testing.T) {
	if !safeIdent("demo") || !safeIdent("http2") {
		t.Fatal("expected valid idents")
	}
	if safeIdent("demo;rm") || safeIdent("") || safeIdent("1abc") {
		t.Fatal("expected invalid idents to be rejected")
	}
}

func TestFindGoStmt(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"code/a.go":           "package a\n\nfunc F() {\n\tgo F()\n}\n",
		"code/a_test.go":      "package a\n\nfunc G() {\n\n\tgo F()\n}\n",
		"tests/a.go":          "package a\n",
		"tests/a_test.go":     "package a\n\nfunc G() {\n\n\tgo G()\n}\n",
		"elsewhere/a.go":      "package a\n",
		"elsewhere/a_test.go": "package a\n",
	})
	for dir, want := range map[string]string{"code": "code/a.go:4", "tests": "tests/a_test.go:5", "elsewhere": "elsewhere/a_test.go:1"} {
		file, line := findGoStmt(root, dir)
		if got := fmt.Sprintf("%s:%d", file, line); got != want {
			t.Errorf("%s: got %s, want %s", dir, got, want)
		}
	}
}
