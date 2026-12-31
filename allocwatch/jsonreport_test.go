package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuildDocumentRegression(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "handler_test.go"), []byte("package demo\n\nfunc BenchmarkEncode() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	in := ReportInput{
		Root: root,
		BaseBench: []BenchRun{{
			Package: "demo",
			Name:    "BenchmarkEncode",
			Samples: []Sample{{Allocs: 3, Bytes: 240, Ns: 1100}, {Allocs: 3, Bytes: 240, Ns: 1100}, {Allocs: 3, Bytes: 240, Ns: 1100}},
		}},
		HeadBench: []BenchRun{{
			Package: "demo",
			Name:    "BenchmarkEncode",
			Samples: []Sample{{Allocs: 11, Bytes: 400, Ns: 1400}, {Allocs: 11, Bytes: 400, Ns: 1400}, {Allocs: 11, Bytes: 400, Ns: 1400}},
		}},
		Thresholds: DefaultThresholds(),
	}
	doc, failed, err := BuildDocument(in, ReportMeta{Count: 5, Benchtime: "200ms"})
	if err != nil {
		t.Fatal(err)
	}
	if !failed || doc.Verdict != "fail" {
		t.Fatalf("verdict %s failed %v", doc.Verdict, failed)
	}
	if doc.Schema != 2 || doc.Tool != "allocwatch" {
		t.Fatalf("schema %d tool %s", doc.Schema, doc.Tool)
	}
	if len(doc.Benchmarks) != 1 {
		t.Fatalf("rows %d", len(doc.Benchmarks))
	}
	row := doc.Benchmarks[0]
	if row.Verdict != "regressed" || row.Allocs.Head == nil || *row.Allocs.Head != 11 {
		t.Fatalf("row %+v", row)
	}
	if row.Ns.Failed {
		t.Fatal("ns/op must not fail the check")
	}
	if row.Ns.Head == nil || *row.Ns.Head != 1400 {
		t.Fatalf("ns %+v", row.Ns)
	}
	if !strings.Contains(row.Reproduce, "-memprofilerate=1") {
		t.Fatalf("reproduce %q", row.Reproduce)
	}
	if len(doc.Gofunc.Steps) != 0 {
		t.Fatalf("no profile was saved, so there is nothing to inspect: %+v", doc.Gofunc.Steps)
	}
}

func TestSkippedDocument(t *testing.T) {
	doc, failed, err := BuildDocument(ReportInput{Thresholds: DefaultThresholds()}, ReportMeta{Skipped: true})
	if err != nil {
		t.Fatal(err)
	}
	if failed || doc.Verdict != "skipped" {
		t.Fatalf("verdict %s", doc.Verdict)
	}
}

func TestStepsFitTheServer(t *testing.T) {
	var leaks []LeakResult
	for i := 0; i < maxSteps+50; i++ {
		leaks = append(leaks, LeakResult{Package: fmt.Sprintf("example.com/demo/p%d", i), Dir: ".", Delta: 1, Status: "measured"})
	}
	_, doc := reportText(t, ReportInput{HeadLeaks: leaks})
	if len(doc.Gofunc.Steps) != maxSteps || len(doc.Leaks) != len(leaks) {
		t.Fatalf("%d steps, %d leaks", len(doc.Gofunc.Steps), len(doc.Leaks))
	}
}

func TestStepNoteHasNoControlCharacters(t *testing.T) {
	module := func(body string) string {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/demo\n\ngo 1.22\n")
		writeFile(t, filepath.Join(dir, "a_test.go"), "package demo\n\nimport \"testing\"\n\nfunc BenchmarkA(b *testing.B) { "+body+" }\n")
		return dir
	}
	in := ReportInput{
		Root:       module(""),
		BaseBench:  []BenchRun{run("example.com/demo", "BenchmarkA", 3, 240)},
		HeadBench:  []BenchRun{run("example.com/demo", "BenchmarkA", 11, 240)},
		Thresholds: DefaultThresholds(),
	}
	doc, _, err := BuildDocument(in, ReportMeta{
		BaseRoot: module(`b.Fatal("\x1b[31mboom\x1b[0m")`), ProfileDir: t.TempDir(), ProfileTime: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Gofunc.Steps) != 1 {
		t.Fatalf("steps %+v", doc.Gofunc.Steps)
	}
	if note := doc.Gofunc.Steps[0].Note; !strings.Contains(note, "boom") || strings.Contains(note, "\x1b") {
		t.Fatalf("note %q", note)
	}
}
