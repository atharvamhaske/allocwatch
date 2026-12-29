package main

import (
	"encoding/json"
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
			Samples: []Sample{{Allocs: 3, Bytes: 240, Ns: 1100}},
		}},
		HeadBench: []BenchRun{{
			Package: "demo",
			Name:    "BenchmarkEncode",
			Samples: []Sample{{Allocs: 11, Bytes: 400, Ns: 1400}},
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
	if doc.Schema != 1 || doc.Tool != "allocwatch" {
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
	if len(doc.Gofunc.Steps) == 0 || doc.Gofunc.Steps[0].MCP["tool"] == nil {
		t.Fatalf("gofunc steps %+v", doc.Gofunc.Steps)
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

func TestHTMLEscapesScriptBreak(t *testing.T) {
	doc := Document{
		Schema:  1,
		Tool:    "allocwatch",
		Verdict: "fail",
		Benchmarks: []BenchJS{{
			Name: "Benchmark</script><script>alert(1)</script>",
		}},
		Hints:   []string{},
		Leaks:   []LeakJS{},
		Skipped: []SkipJS{},
		Gofunc:  GofuncJS{Steps: []GofuncStep{}},
	}
	path := filepath.Join(t.TempDir(), "report.html")
	if err := writeHTML(path, doc); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "</script><script>") {
		t.Fatal("report HTML must not contain a raw script break")
	}
	if !strings.Contains(text, `\u003c/script\u003e`) {
		t.Fatal("expected escaped angle brackets in the embedded JSON")
	}
	start := strings.Index(text, `id="report">`)
	if start < 0 {
		t.Fatal("missing report script")
	}
	payload := text[start+len(`id="report">`):]
	end := strings.Index(payload, "</script>")
	var parsed Document
	if err := json.Unmarshal([]byte(payload[:end]), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Benchmarks[0].Name != doc.Benchmarks[0].Name {
		t.Fatalf("name %q", parsed.Benchmarks[0].Name)
	}
}

func TestSafeBenchName(t *testing.T) {
	if !safeBenchName("BenchmarkEncode") || !safeBenchName("BenchmarkEncode/json") {
		t.Fatal("expected safe names")
	}
	if safeBenchName("BenchmarkEncode;rm") || safeBenchName("Encode") {
		t.Fatal("expected unsafe names to be rejected")
	}
}
