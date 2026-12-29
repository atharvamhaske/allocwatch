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
