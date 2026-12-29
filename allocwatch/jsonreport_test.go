package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
