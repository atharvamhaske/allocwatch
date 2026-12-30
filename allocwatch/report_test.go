package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteReportFailAndPass(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n")
	writeFile(t, filepath.Join(root, "handler.go"), "package demo\n\nfunc Encode() {}\n")
	writeFile(t, filepath.Join(root, "handler_test.go"), "package demo\n\nimport \"testing\"\n\nfunc BenchmarkEncode(b *testing.B) {}\n")

	in := ReportInput{
		Root:       root,
		BaseBench:  []BenchRun{run("example.com/demo", "BenchmarkEncode", 3, 240)},
		HeadBench:  []BenchRun{run("example.com/demo", "BenchmarkEncode", 11, 240)},
		Thresholds: DefaultThresholds(),
	}
	var buf bytes.Buffer
	failed, err := WriteReport(&buf, in)
	if err != nil {
		t.Fatal(err)
	}
	if !failed {
		t.Fatal("expected failure")
	}
	out := buf.String()
	if !strings.Contains(out, "handler_test.go:5 BenchmarkEncode allocs/op 3 -> 11 (+267%)") {
		t.Fatalf("missing regression line:\n%s", out)
	}
	if !strings.Contains(out, "::error file=handler_test.go,line=5,title=AllocWatch::") {
		t.Fatalf("missing annotation:\n%s", out)
	}
	if !strings.Contains(out, "::sandbox-summary::") || !strings.Contains(out, "Fix hint:") {
		t.Fatalf("missing summary or hint:\n%s", out)
	}

	in.HeadBench = []BenchRun{run("example.com/demo", "BenchmarkEncode", 3, 240)}
	buf.Reset()
	failed, err = WriteReport(&buf, in)
	if err != nil {
		t.Fatal(err)
	}
	if failed {
		t.Fatalf("expected pass:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "No allocation or goroutine regression.") {
		t.Fatalf("missing pass line:\n%s", buf.String())
	}
}

func TestLoadLeakFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "leak.txt")
	writeFile(t, path, "example.com/demo\t.\t1\tmeasured\nexample.com/other\tother\t0\tskipped-testmain\n")
	got, err := loadLeakFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Delta != 1 || got[1].Status != "skipped-testmain" {
		t.Fatalf("got %+v", got)
	}
}

func TestReportSaysWhatWasNotMeasured(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n")
	notes := filepath.Join(root, "notes")
	writeFile(t, notes, "example.com/demo/a\tbench\tran out of time after 30s\nexample.com/demo/b\tbroken\tdoes not build on head, but builds on base\n")
	loaded, err := loadNotes(notes)
	if err != nil {
		t.Fatal(err)
	}
	in := ReportInput{
		Root: root, Thresholds: DefaultThresholds(), Notes: loaded,
		// a stopped on head before this one ran, so it was not removed.
		BaseBench: []BenchRun{run("example.com/demo/a", "BenchmarkLate", 3, 240), run("example.com/demo/c", "BenchmarkGone", 3, 240)},
		HeadBench: []BenchRun{{Package: "example.com/demo/c", Name: "BenchmarkPool", Samples: allocRuns(0, 9, 3, 1, 7)[0].Samples}},
	}
	in.BaseBench = append(in.BaseBench, BenchRun{Package: "example.com/demo/c", Name: "BenchmarkPool", Samples: allocRuns(0, 8, 1, 2, 0)[0].Samples})
	in.BaseBench = append(in.BaseBench, BenchRun{Package: "example.com/demo/d", Name: "BenchmarkOnce", Samples: []Sample{{Allocs: 1, Bytes: 16}}})
	in.HeadBench = append(in.HeadBench, BenchRun{Package: "example.com/demo/d", Name: "BenchmarkOnce", Samples: []Sample{{Allocs: 2, Bytes: 96}}})
	var buf bytes.Buffer
	failed, err := WriteReport(&buf, in)
	if err != nil || failed {
		t.Fatalf("failed %v, %v", failed, err)
	}
	out := buf.String()
	for _, want := range []string{
		"### AllocWatch: could not finish",
		"- `example.com/demo/a`: ran out of time after 30s",
		"- `example.com/demo/b`: does not build on head, but builds on base",
		"No head result for example.com/demo/c BenchmarkGone",
		"Unconfirmed rise in example.com/demo/d BenchmarkOnce: too few samples to call it a regression (allocs/op 1 -> 2, B/op 16 -> 96).",
		"Noisy benchmark example.com/demo/c BenchmarkPool: allocs/op varies too much between runs to call it a regression (base 0 to 8, head 0 to 9).",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "BenchmarkLate") || strings.Contains(out, "AllocWatch: passed") {
		t.Errorf("unexpected text in:\n%s", out)
	}
	doc, _, err := BuildDocument(in, ReportMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Skipped) != 2 || doc.Skipped[0].Package != "example.com/demo/a" {
		t.Errorf("skipped = %+v", doc.Skipped)
	}
	writeFile(t, notes, "one field\n")
	if _, err := loadNotes(notes); err == nil {
		t.Error("a broken notes file must not be read as no notes")
	}
}

func reportText(t *testing.T, in ReportInput) (string, Document) {
	t.Helper()
	in.Root, in.Thresholds = t.TempDir(), DefaultThresholds()
	var buf bytes.Buffer
	if _, err := WriteReport(&buf, in); err != nil {
		t.Fatal(err)
	}
	doc, _, err := BuildDocument(in, ReportMeta{})
	if err != nil {
		t.Fatal(err)
	}
	return buf.String(), doc
}

func TestTableKeepsLongNames(t *testing.T) {
	const name = "BenchmarkEncodeWithAVeryLongNameThatWasCutBefore/size-1048576"
	pkg := "example.com/" + strings.Repeat("deep/", 12) + "demo"
	same := []BenchRun{run(pkg, name, 3, 240), run("p", "BenchmarkA", 3, 240)}
	leak := []LeakResult{{Package: pkg, Dir: ".", Status: "measured"}}
	text, _ := reportText(t, ReportInput{BaseBench: same, HeadBench: same, HeadLeaks: leak})
	if !strings.Contains(text, pkg+" "+name+" ") || !strings.Contains(text, "\n"+pkg+"  ") {
		t.Errorf("a name was cut:\n%s", text)
	}
	var ends []int
	for _, line := range strings.Split(text, "\n") {
		if at := strings.Index(line, " compared"); at > 0 {
			ends = append(ends, at)
		}
	}
	if len(ends) != 2 || ends[0] != ends[1] {
		t.Errorf("the columns do not line up %v:\n%s", ends, text)
	}
}
