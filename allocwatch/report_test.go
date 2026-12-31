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

func summaryOf(text string) string {
	_, summary, _ := strings.Cut(text, "::sandbox-summary::")
	return summary
}

func TestPassSummaryClaimsOnlyWhatRan(t *testing.T) {
	same := []BenchRun{run("example.com/demo", "BenchmarkEncode", 3, 240)}
	leak := []LeakResult{{Package: "example.com/demo", Dir: ".", Status: "measured"}}
	text, doc := reportText(t, ReportInput{BaseBench: same, HeadBench: same, BaseLeaks: leak, HeadLeaks: leak, AnalyzersRan: []string{"vet", "staticcheck", "tidy"}})
	want := "No benchmark rose past the allocation threshold. No new goroutine leak was found. New findings from vet, staticcheck and tidy: none."
	if !strings.Contains(summaryOf(text), want) || strings.Join(doc.Hints, " ") != want || strings.Contains(text, "Not fully") {
		t.Errorf("want %q in\n%s\n%q", want, text, doc.Hints)
	}

	in := ReportInput{
		HeadLeaks:      []LeakResult{{Package: "example.com/demo", Dir: ".", Status: "skipped-testmain"}},
		SkippedLeak:    []string{"example.com/demo"},
		AnalyzeSkipped: []string{"Skipped: vet: all 2 modules: `go vet` is missing"},
	}
	for i := 0; i < maxListed+3; i++ {
		in.Notes = append(in.Notes, Note{Package: "example.com/demo/x", Kind: noteBench, Reason: "does not build"})
	}
	text, doc = reportText(t, in)
	for _, want := range []string{
		"No benchmark was compared. No goroutine counts were compared. No static analysis ran.",
		"\nNot fully measured:\n\n- `example.com/demo/x`: does not build\n", "- and 4 more in the log\n",
		"\nNot fully analyzed:\n\n- vet: all 2 modules: ",
	} {
		if !strings.Contains(summaryOf(text), want) {
			t.Errorf("the summary does not say %q:\n%s", want, summaryOf(text))
		}
	}
	if doc.Hints[2] != "No static analysis ran." {
		t.Errorf("hints %q", doc.Hints)
	}
}

func TestHintsMatchWhatFailed(t *testing.T) {
	low, high := []BenchRun{run("p", "BenchmarkA", 3, 240)}, []BenchRun{run("p", "BenchmarkA", 9, 240)}
	leaks := []LeakResult{{Package: "p", Dir: ".", Delta: 1, Status: "measured"}}
	for name, c := range map[string]struct {
		in   ReportInput
		want []string
		not  []string
	}{
		"allocations": {ReportInput{BaseBench: low, HeadBench: high}, []string{"new allocations on that path", "Fix the extra allocations, then"}, []string{"goroutine leak, close", "one that was not present"}},
		"leak":        {ReportInput{HeadLeaks: leaks}, []string{"goroutine leak, close", "Fix the leaked goroutines, then"}, []string{"new allocations", "one that was not present"}},
		"all": {ReportInput{BaseBench: low, HeadBench: high, HeadLeaks: leaks, Findings: []Finding{{File: "a.go", Analyzer: "vet", Rule: "printf", Message: "m", Status: "new"}}},
			[]string{"new allocations on that path", "Fix the extra allocations, the leaked goroutines and the new static analysis findings, then"}, nil},
		"finding": {ReportInput{Findings: []Finding{{File: "a.go", Analyzer: "vet", Rule: "printf", Message: "m", Status: "new"}}},
			[]string{"one that was not present", "Fix the new static analysis findings, then"}, []string{"new allocations", "goroutine leak, close"}},
	} {
		text, doc := reportText(t, c.in)
		hints := strings.Join(doc.Hints, "\n")
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s: the log does not say %q", name, want)
			}
		}
		if !strings.Contains(hints, c.want[0]) {
			t.Errorf("%s: the report does not say %q", name, c.want[0])
		}
		for _, not := range c.not {
			if strings.Contains(text, not) || strings.Contains(hints, not) {
				t.Errorf("%s: unrelated advice %q", name, not)
			}
		}
	}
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

func TestFailSummaryStaysShort(t *testing.T) {
	var in ReportInput
	for i := 0; i < maxListed+5; i++ {
		in.Findings = append(in.Findings, Finding{File: "a.go", Line: i + 1, Analyzer: "vet", Rule: "printf", Message: "m", Status: "new"})
	}
	text, _ := reportText(t, in)
	summary := summaryOf(text)
	if got := strings.Count(summary, "- `a.go:"); got != maxListed || !strings.Contains(summary, "- and 5 more in the log\n") {
		t.Errorf("%d findings in the summary:\n%s", got, summary)
	}
	if !strings.Contains(summary, "### AllocWatch: 25 regression(s)") || strings.Count(text, "\na.go:") != maxListed+5 {
		t.Errorf("the log has to hold every finding:\n%s", text)
	}
}
