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
	text := FormatScan(mods)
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
	if text := FormatScan(mods); text != "module\t.\t0\n" {
		t.Fatalf("an empty repo has nothing to run: %q", text)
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

func TestScanFollowsBuildRules(t *testing.T) {
	const bench = "import \"testing\"\nfunc BenchmarkX(b *testing.B) {}\n"
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod":                "module example.com/demo\n",
		"ok/a_test.go":          "package ok\n" + bench,
		"ok/main_test.go":       "//go:build integration\n\npackage ok\nimport \"testing\"\nfunc TestMain(m *testing.M) { m.Run() }\n",
		"tagged/a_test.go":      "//go:build integration\n\npackage tagged\n" + bench,
		"plan9/a_plan9_test.go": "package plan9\n" + bench,
		// A file that does not parse stays, so the build can say what is wrong.
		"syntax/a_test.go": "package syntax\n" + bench + "}\n",
		// Only modules.txt makes a vendor directory one that go can build from.
		"vendor/notes.md": "x\n",
	})
	mods, err := ScanRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 1 || mods[0].Vendor || len(mods[0].Packages) != 2 {
		t.Fatalf("got %+v", mods)
	}
	if ok, syntax := mods[0].Packages[0], mods[0].Packages[1]; ok.Dir != "ok" || ok.HasTestMain || syntax.Dir != "syntax" || !syntax.HasBench {
		t.Fatalf("got %+v", mods[0].Packages)
	}
	if err := WriteProbe(filepath.Join(root, "ok"), filepath.Join(root, "p.go"), filepath.Join(root, "out")); err != nil {
		t.Fatalf("a TestMain behind a build tag is not in the way: %v", err)
	}
	writeFile(t, filepath.Join(root, "vendor", "modules.txt"), "# example.com/x v1.0.0\n")
	if mods, err = ScanRepo(root); err != nil || !mods[0].Vendor {
		t.Fatalf("got %+v, %v", mods, err)
	}
}

func TestModulePathFromGoMod(t *testing.T) {
	for _, text := range []string{
		"module example.com/a\n",
		"// Deprecated: use v2.\nmodule example.com/a // the module\n\ngo 1.22\n",
		"module \"example.com/a\"\n",
		"module\texample.com/a\n",
		"module `example.com/a`\n",
		"module (\n\t// old name\n\texample.com/a\n)\n",
	} {
		if got := modulePathFromGoMod(text); got != "example.com/a" {
			t.Errorf("%q: got %q", text, got)
		}
	}
	if got := modulePathFromGoMod("go 1.22\n"); got != "" {
		t.Errorf("got %q for a go.mod without a module line", got)
	}
}

func TestLookupLocDoesNotGuess(t *testing.T) {
	locs := []BenchLoc{{Package: "a", Name: "BenchmarkX", File: "a_test.go"}, {Package: "b", Name: "BenchmarkX", File: "b_test.go"}, {Package: "b", Name: "BenchmarkY", File: "b_test.go"}}
	if loc, ok := lookupLoc(locs, "b", "BenchmarkX/small"); !ok || loc.File != "b_test.go" {
		t.Errorf("got %+v", loc)
	}
	if loc, ok := lookupLoc(locs, "renamed", "BenchmarkY"); !ok || loc.File != "b_test.go" {
		t.Errorf("the only BenchmarkY is the right one, got %+v", loc)
	}
	if loc, ok := lookupLoc(locs, "renamed", "BenchmarkX"); ok {
		t.Errorf("two packages have BenchmarkX, got %+v", loc)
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

func TestBenchmarkInAFileForAnotherSystemIsNotTheLocation(t *testing.T) {
	root := t.TempDir()
	const bench = "import \"testing\"\n\nfunc BenchmarkA(b *testing.B) {}\n"
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n\ngo 1.22\n")
	writeFile(t, filepath.Join(root, "a_test.go"), "//go:build never\n\npackage demo\n\n"+bench)
	writeFile(t, filepath.Join(root, "b_test.go"), "package demo\n\n"+bench)
	locs, err := FindBenchmarks(root)
	if err != nil || len(locs) != 1 || locs[0].File != "b_test.go" {
		t.Fatalf("got %+v err %v", locs, err)
	}
}

func TestTestingImportedUnderAnotherName(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n\ngo 1.22\n")
	writeFile(t, filepath.Join(root, "a_test.go"), "package demo\n\nimport tt \"testing\"\n\nfunc TestMain(m *tt.M) { m.Run() }\nfunc TestA(t *tt.T) {}\nfunc BenchmarkA(b *tt.B) {}\n")
	mods, err := ScanRepo(root)
	if err != nil || len(mods) != 1 || len(mods[0].Packages) != 1 {
		t.Fatalf("got %+v err %v", mods, err)
	}
	if p := mods[0].Packages[0]; !p.HasBench || !p.HasTest || !p.HasTestMain {
		t.Fatalf("got %+v", p)
	}
	if err := WriteProbe(root, filepath.Join(t.TempDir(), "probe.go"), "/tmp/result"); err != errHasTestMain {
		t.Fatalf("a second TestMain would not build: %v", err)
	}
}

func TestScanFollowsALinkToTheRoot(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n\ngo 1.22\n")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if mods, err := ScanRepo(link); err != nil || len(mods) != 1 {
		t.Fatalf("got %+v err %v", mods, err)
	}
}
