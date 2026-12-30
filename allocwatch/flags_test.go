package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTagsFromGOFLAGS(t *testing.T) {
	for flags, want := range map[string]string{
		"":                              "",
		"-mod=mod":                      "",
		"-tags=a,b":                     "a b",
		"-count=1 --tags=a -mod=vendor": "a",
		"'-tags=a b' -race":             "a b",
		"-tags=a -tags=b":               "b",
	} {
		if got := strings.Join(tagsFrom(flags), " "); got != want {
			t.Errorf("%q: tags %q, want %q", flags, got, want)
		}
	}
}

func TestRunUsesYourGoSettings(t *testing.T) {
	realGo, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not installed")
	}
	// This go writes down its settings and runs the real one.
	bin, seen := t.TempDir(), filepath.Join(t.TempDir(), "seen")
	writeFile(t, filepath.Join(bin, "go"), "#!/bin/sh\necho \"$1 GOPROXY=$GOPROXY GOFLAGS=$GOFLAGS\" >> '"+seen+"'\nexec '"+realGo+"' \"$@\"\n")
	if err := os.Chmod(filepath.Join(bin, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	base := map[string]string{"go.mod": goMod, "work.go": "//go:build custom\n\n" + lean, "work_test.go": "//go:build custom\n\n" + benchDo}
	got := runCheck(t, base, map[string]string{"work.go": "//go:build custom\n\n" + heavy},
		"PATH="+bin+":"+os.Getenv("PATH"), "GOFLAGS=-tags=custom", "GOPROXY=off")
	got.want(t, 1, []string{"example.com/app BenchmarkDo"})
	calls, err := os.ReadFile(seen)
	if err != nil || !strings.Contains(string(calls), "test GOPROXY=off GOFLAGS=-tags=custom\n") {
		t.Errorf("go test did not get the settings:\n%s", calls)
	}
}
