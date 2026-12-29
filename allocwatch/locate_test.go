package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindBenchmarksReportsFileAndLine(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n\ngo 1.22\n")
	src := "package demo\n\nimport \"testing\"\n\nfunc BenchmarkEncode(b *testing.B) {\n\tb.ReportAllocs()\n}\n"
	writeFile(t, filepath.Join(root, "handler_test.go"), src)

	locs, err := FindBenchmarks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 {
		t.Fatalf("got %d locations", len(locs))
	}
	if locs[0].File != "handler_test.go" || locs[0].Line != 5 || locs[0].Name != "BenchmarkEncode" {
		t.Fatalf("got %+v", locs[0])
	}
	if locs[0].Package != "example.com/demo" {
		t.Fatalf("package = %s", locs[0].Package)
	}
}

func TestFindBenchmarksSkipsChainguardAndVendor(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n")
	writeFile(t, filepath.Join(root, "ok_test.go"), "package demo\nimport \"testing\"\nfunc BenchmarkOK(b *testing.B) {}\n")
	writeFile(t, filepath.Join(root, ".chainguard", "hidden_test.go"), "package hidden\nimport \"testing\"\nfunc BenchmarkHidden(b *testing.B) {}\n")
	writeFile(t, filepath.Join(root, "vendor", "v_test.go"), "package v\nimport \"testing\"\nfunc BenchmarkVendor(b *testing.B) {}\n")

	locs, err := FindBenchmarks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].Name != "BenchmarkOK" {
		t.Fatalf("got %+v", locs)
	}
}

func TestScanRepoMultiModuleAndNoBenchmarks(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "svc", "go.mod"), "module example.com/svc\n")
	writeFile(t, filepath.Join(root, "svc", "svc_test.go"), "package svc\nimport \"testing\"\nfunc BenchmarkSvc(b *testing.B) {}\nfunc TestSvc(t *testing.T) {}\n")
	writeFile(t, filepath.Join(root, "lib", "go.mod"), "module example.com/lib\n")
	writeFile(t, filepath.Join(root, "lib", "lib.go"), "package lib\nfunc F() {}\n")

	mods, err := ScanRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 2 {
		t.Fatalf("got %d modules", len(mods))
	}
	if !repoHasBenchmarks(mods) {
		t.Fatal("expected a benchmark")
	}
	text := FormatScan(root, mods)
	if !containsLine(text, "bench\tsvc\tsvc\texample.com/svc") {
		t.Fatalf("scan output missing bench line:\n%s", text)
	}

	empty := t.TempDir()
	writeFile(t, filepath.Join(empty, "go.mod"), "module example.com/empty\n")
	writeFile(t, filepath.Join(empty, "empty.go"), "package empty\n")
	mods, err = ScanRepo(empty)
	if err != nil {
		t.Fatal(err)
	}
	if repoHasBenchmarks(mods) {
		t.Fatal("empty repo should have no benchmarks")
	}
}

func TestScanDetectsTestMain(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n")
	writeFile(t, filepath.Join(root, "main_test.go"), "package demo\nimport \"testing\"\nfunc TestMain(m *testing.M) { m.Run() }\nfunc BenchmarkX(b *testing.B) {}\n")
	mods, err := ScanRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 1 || len(mods[0].Packages) != 1 || !mods[0].Packages[0].HasTestMain {
		t.Fatalf("expected TestMain, got %+v", mods)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func containsLine(text, line string) bool {
	for _, got := range splitLines(text) {
		if got == line {
			return true
		}
	}
	return false
}

func splitLines(text string) []string {
	var out []string
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			out = append(out, text[start:i])
			start = i + 1
		}
	}
	if start < len(text) {
		out = append(out, text[start:])
	}
	return out
}
