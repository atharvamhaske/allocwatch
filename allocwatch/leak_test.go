package main

import (
	"os"
	"path/filepath"
	"slices"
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

func TestLeakSites(t *testing.T) {
	dump := `goroutine 8 [select (no cases)]:
example.com/app/work.wait(...)
	/repo/work/work.go:30
created by example.com/app/work.(*Pool).Start in goroutine 7
	/repo/work/pool.go:12 +0x1d
[originating from goroutine 7]:
example.com/app/work.(*Pool).Start(0x0)
	/repo/work/pool.go:12 +0x1d

goroutine 9 [select (no cases)]:
example.com/app/work.wait(...)
	/repo/work/work.go:30
created by example.com/app/work.(*Pool).Start in goroutine 7
	/repo/work/pool.go:12 +0x1d

goroutine 21 [IO wait]:
net/http.(*Server).Serve(0xc000)
	/usr/local/go/src/net/http/server.go:3000 +0x1
example.com/app/work.TestServer.func1()
	/repo/work/later_test.go:50 +0x1
created by net/http/httptest.(*Server).goServe in goroutine 20
	/usr/local/go/src/net/http/httptest/server.go:310 +0x74
[originating from goroutine 20]:
net/http/httptest.NewServer({0x1, 0x2})
	/usr/local/go/src/net/http/httptest/server.go:103 +0x1
example.com/lib.Serve(...)
	/repo/vendor/example.com/lib/lib.go:9
example.com/app/work.TestServer(0xc00)
	/repo/work/server_test.go:22 +0x5a

goroutine 30 [sleep]:
time.Sleep(0x1)
	/usr/local/go/src/runtime/time.go:363 +0x1
created by example.com/other.init.0 in goroutine 1
	/root/go/pkg/mod/example.com/other@v1.0.0/x.go:3 +0x1
`
	count, sites := leakSites("/repo", []byte(dump))
	want := []LeakSite{
		{"work/pool.go", 12, "(*Pool).Start", 2},
		{"work/server_test.go", 22, "TestServer", 1},
		{"", 0, "", 1},
	}
	if count != 4 || !slices.Equal(sites, want) {
		t.Errorf("got %d %+v, want 4 %+v", count, sites, want)
	}
	if count, sites := leakSites("/repo", nil); count != 0 || len(sites) != 0 {
		t.Errorf("no stacks: %d %+v", count, sites)
	}
	base := []LeakResult{{Package: "p", Dir: "work", Status: "measured", Delta: 2, Sites: []LeakSite{{"work/pool.go", 90, "(*Pool).Start", 2}}}}
	head := []LeakResult{{Package: "p", Dir: "work", Status: "measured", Delta: 4, Sites: want}}
	if got := CompareLeaks(base, head, 0); len(got) != 1 || got[0].File != "work/server_test.go" || got[0].Line != 22 {
		t.Errorf("base has the goroutines of pool.go too: %+v", got)
	}
}

func TestLeakOutsideTheRepositoryPointsAtTheTests(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a/a.go": "package a\n", "a/b_test.go": "package a\n", "b/b.go": "package b\n"})
	got := placeLeaks(root, []LeakFinding{{Dir: "a"}, {Dir: "b"}, {Dir: "a", File: "x.go", Line: 7}})
	if got[0].File != "a/b_test.go" || got[0].Line != 1 || got[1].File != "b/b.go" || got[2].Line != 7 {
		t.Errorf("got %+v", got)
	}
}

func TestProbeInAPackageWithANonASCIIName(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.go"), "package café\n")
	probe := filepath.Join(t.TempDir(), "probe.go")
	if err := WriteProbe(root, probe, "/tmp/result"); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(probe); !strings.HasPrefix(string(raw), "package café\n") {
		t.Fatalf("got %.40q", raw)
	}
}
