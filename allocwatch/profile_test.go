package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func ptr(v float64) *float64 { return &v }

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const benchSource = `package codec

import "testing"

var sink []byte

func BenchmarkJoin(b *testing.B) {
	b.Run("small", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			sink = Join("a", "b")
		}
	})
}
`

func TestProfileBenchNamesTheNewAllocations(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test in a temporary module")
	}
	base, head := t.TempDir(), t.TempDir()
	mod := "module example.com/app\n\ngo 1.21\n"
	writeFiles(t, base, map[string]string{
		"svc/go.mod":                    mod,
		"svc/internal/codec/a_test.go":  benchSource,
		"svc/internal/codec/a.go":       "package codec\n\n//go:noinline\nfunc Join(a, b string) []byte {\n\treturn append([]byte(a), b...)\n}\n",
		"svc/internal/codec/ignored.md": "x\n",
	})
	writeFiles(t, head, map[string]string{
		"svc/go.mod":                   mod,
		"svc/internal/codec/a_test.go": benchSource,
		"svc/internal/codec/a.go": "package codec\n\n//go:noinline\nfunc Join(a, b string) []byte {\n\treturn grow(grow([]byte(a), b), b)\n}\n\n" +
			"//go:noinline\nfunc grow(p []byte, s string) []byte {\n\tq := make([]byte, 0, 64+len(s))\n\treturn append(append(q, p...), s...)\n}\n",
	})
	out := t.TempDir()
	row := BenchJS{Name: "BenchmarkJoin/small", Dir: "svc/internal/codec", Ns: MetricJS{Base: ptr(50), Head: ptr(200)}}
	p := profileBench(head, base, out, "join", row, time.Now().Add(time.Minute))
	if p.note != "" || p.base == "" || p.head == "" {
		t.Fatalf("profile %+v", p)
	}
	found := false
	for _, s := range p.sites {
		if s.Function == "example.com/app/internal/codec.grow" && s.Allocs == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected grow with 2 allocs/op, got %+v", p.sites)
	}

	raw, err := exec.Command("go", "tool", "pprof", "-raw", p.head).Output()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("alloc_objects/count alloc_space/bytes\n")) {
		t.Fatalf("profile should hold only the alloc types:\n%.400s", raw)
	}
	if entries, _ := filepath.Glob(filepath.Join(head, "svc/internal/codec/*.test")); len(entries) != 0 {
		t.Fatalf("test binary left in the repository: %v", entries)
	}
}

func TestProfileBenchReportsBuildFailure(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test in a temporary module")
	}
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod":    "module example.com/app\n\ngo 1.21\n",
		"a_test.go": "package app\n\nfunc broken( {\n",
	})
	p := profileBench(root, "", t.TempDir(), "x", BenchJS{Name: "BenchmarkX", Dir: "."}, time.Now().Add(time.Minute))
	if p.head != "" || !strings.HasPrefix(p.note, "Could not profile head") {
		t.Fatalf("profile %+v", p)
	}
}

func TestProfileIterations(t *testing.T) {
	for _, tc := range []struct {
		base, head *float64
		want       int
	}{
		{ptr(100), ptr(900), 1000},
		{ptr(1e6), ptr(1e7), 200},
		{ptr(5e9), ptr(6e9), 1},
		{nil, nil, 100},
	} {
		if got := profileIterations(BenchJS{Ns: MetricJS{Base: tc.base, Head: tc.head}}); got != tc.want {
			t.Errorf("base %v head %v: got %d want %d", tc.base, tc.head, got, tc.want)
		}
	}
}

func TestBenchPatternQuotesEachPart(t *testing.T) {
	if got := benchPattern("BenchmarkX/a+b/n=1"); got != `^BenchmarkX$/^a\+b$/^n=1$` {
		t.Fatal(got)
	}
}

func TestParseTop(t *testing.T) {
	text := `File: demo.test
Type: alloc_objects
Showing nodes accounting for 6010, 64.82% of 9272 total
      flat  flat%   sum%        cum   cum%
      3002 32.38% 32.38%       5020 54.14%  allocwatch/demo.Encode
      1001 10.80% 54.03%       1049 11.31%  encoding/json.Marshal (inline)
        12  0.10% 54.13%         12  0.10%  runtime.allocm
        -1 0.011% 64.82%       5012 54.06%  testing.(*B).runN
`
	got := parseTop(text, 1000)
	want := []AllocSite{{"allocwatch/demo.Encode", 3}, {"encoding/json.Marshal", 1}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %+v", got)
	}
}

func TestKeepAllocTypesRejectsGarbage(t *testing.T) {
	for _, raw := range [][]byte{nil, []byte("not gzip")} {
		if _, err := keepAllocTypes(raw); err == nil {
			t.Fatalf("%q should fail", raw)
		}
	}
	for _, msg := range [][]byte{{0x0a}, {0x0a, 0x05, 0x01}, {0x09, 0x00}, {0x0b}, {0x80}} {
		if err := eachField(msg, func(int, []byte, []byte) error { return nil }); err == nil {
			t.Fatalf("% x should fail", msg)
		}
	}
}

func TestGoWorkFor(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"app/go.mod": "module example.com/app\n\ngo 1.21\n", "app/in/a.go": "package in\n",
		"tools/go.mod": "module example.com/tools\n\ngo 1.21\n",
	})
	if got := goWorkFor(root, filepath.Join(root, "app")); got != "off" {
		t.Errorf("without go.work: %q", got)
	}
	work := filepath.Join(root, "go.work")
	writeFile(t, work, "go 1.21\n\nuse ./app\n")
	if got := goWorkFor(root, filepath.Join(root, "app", "in")); got != work {
		t.Errorf("listed module: %q", got)
	}
	if got := goWorkFor(root, filepath.Join(root, "tools")); got != "off" {
		t.Errorf("module that go.work does not list: %q", got)
	}
}
