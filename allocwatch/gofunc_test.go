package main

import (
	"bytes"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestModuleOf(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod":               "module example.com/root\n",
		"api/internal/x/x.go":  "package x\n",
		"svc/go.mod":           "module example.com/svc\n",
		"svc/internal/y/y.go":  "package y\n",
		"svc/internal/y/z.txt": "z\n",
	})
	for _, tc := range []struct{ dir, mod, pkg string }{
		{".", ".", "."},
		{"api/internal/x", ".", "./api/internal/x"},
		{"svc", "svc", "."},
		{"svc/internal/y", "svc", "./internal/y"},
	} {
		mod, pkg := moduleOf(root, tc.dir)
		if mod != tc.mod || pkg != tc.pkg {
			t.Errorf("%s: got %s %s, want %s %s", tc.dir, mod, pkg, tc.mod, tc.pkg)
		}
	}
}

func TestFollowUpTracesLeakedPackages(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"svc/go.mod": "module example.com/svc\n"})
	doc := Document{
		Verdict: "fail",
		Leaks: []LeakJS{
			{Package: "example.com/svc/pool", Dir: "svc/pool", Verdict: "leaked"},
			{Package: "example.com/svc/ok", Dir: "svc/ok", Verdict: "ok"},
		},
	}
	addFollowUp(root, &doc, ReportMeta{})
	if len(doc.Gofunc.Steps) != 1 {
		t.Fatalf("steps %+v", doc.Gofunc.Steps)
	}
	args := doc.Gofunc.Steps[0].MCP["arguments"].(map[string]any)
	if args["dir"] != filepath.Join(root, "svc") {
		t.Fatalf("dir %v is not the module root", args["dir"])
	}
	if !reflect.DeepEqual(args["command"], []string{"go", "test", "./pool"}) {
		t.Fatalf("command %v", args["command"])
	}

	var log bytes.Buffer
	WriteFollowUp(&log, root, doc)
	if !strings.Contains(log.String(), "gofunc trace -dir svc -- go test ./pool") {
		t.Fatalf("log %s", log.String())
	}
}

func TestPassHasNoFollowUp(t *testing.T) {
	doc := Document{
		Verdict:    "pass",
		Benchmarks: []BenchJS{{Name: "BenchmarkX", Verdict: "ok"}},
		Leaks:      []LeakJS{{Package: "x", Dir: ".", Verdict: "ok"}},
	}
	addFollowUp(t.TempDir(), &doc, ReportMeta{ProfileDir: t.TempDir()})
	var log bytes.Buffer
	WriteFollowUp(&log, ".", doc)
	if len(doc.Gofunc.Steps) != 0 || log.Len() != 0 || doc.Benchmarks[0].Reproduce != "" {
		t.Fatalf("steps %+v log %q", doc.Gofunc.Steps, log.String())
	}
}

func TestProfileSlugKeepsPackagesApart(t *testing.T) {
	used := map[string]bool{}
	a := profileSlug(BenchJS{Dir: "a/b", Name: "BenchmarkX/n=1;rm -rf"}, used)
	b := profileSlug(BenchJS{Dir: "a-b", Name: "BenchmarkX/n=1;rm -rf"}, used)
	if a == b || strings.ContainsAny(a+b, "/; =") {
		t.Fatalf("slugs %q %q", a, b)
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{
		"./pkg/a_b": "./pkg/a_b",
		"a b":       "'a b'",
		"$(id)":     "'$(id)'",
		"it's":      `'it'\''s'`,
		"":          "''",
	} {
		if got := shellQuote(in); got != want {
			t.Errorf("%q: got %s want %s", in, got, want)
		}
	}
}
