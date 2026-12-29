package main

import (
	"crypto/sha256"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChecksRefusesATokenInTheEnvironment(t *testing.T) {
	base := map[string]string{"go.mod": goMod}
	got := runCheck(t, base, nil, "CG_CPUS=4", "ALLOCWATCH_TOKEN=awt_secret", "ALLOCWATCH_SERVER_URL=http://127.0.0.1:1")
	got.want(t, 2, nil, "ALLOCWATCH_TOKEN is not allowed inside Chainguard Checks", "approval: required")
	if strings.Contains(got.log, "awt_secret") {
		t.Error("the log has the token in it")
	}
}

// A test can write wherever the check can. It must not be able to swap the
// comparer or the numbers and turn a failure into a pass.
func TestRunStopsWhenATestTampers(t *testing.T) {
	base := map[string]string{"go.mod": goMod, "work.go": lean, "work_test.go": benchDo}
	for name, c := range map[string]struct{ body, log string }{
		"the comparer": {`
	for _, bin := range find("allocwatch") {
		_ = os.WriteFile(bin+".new", []byte("#!/bin/sh\nexit 0\n"), 0o755)
		_ = os.Rename(bin+".new", bin)
	}`, "allocwatch changed while code from the pull request ran"},
		"the results": {`
	for _, bench := range find("base.bench") {
		_ = os.WriteFile(bench, []byte("pkg: example.com/app\nBenchmarkDo 100 1 ns/op 64 B/op 1 allocs/op\n"), 0o644)
	}`, "base.bench changed while code from the pull request ran"},
		"the base binary": {`
	for _, bin := range find("bin/0.base") {
		_ = os.Remove(bin)
		_ = os.Link(os.Args[0], bin)
	}`, "0.base changed while code from the pull request ran"},
	} {
		t.Run(name, func(t *testing.T) {
			evil := `package work

import (
	"os"
	"path/filepath"
)

func find(name string) []string {
	paths, _ := filepath.Glob(filepath.Join(os.Getenv("TMPDIR"), "allocwatch-*", name))
	return paths
}

func init() {` + c.body + "\n}\n"
			runCheck(t, base, map[string]string{"work.go": heavy, "evil_test.go": evil}).want(t, 2, nil, c.log)
		})
	}
}

func TestReplacedAnalyzerIsNotRun(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "staticcheck")
	writeFile(t, bin, "real")
	tools := toolset{staticDone: true, staticBin: bin, sums: map[string][sha256.Size]byte{bin: sha256.Sum256([]byte("real"))}}
	if _, err := tools.staticcheck(time.Time{}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, bin, "fake")
	if _, err := tools.staticcheck(time.Time{}); err == nil {
		t.Error("a replaced binary would run")
	}
}
