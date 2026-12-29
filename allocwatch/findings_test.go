package main

import (
	"strings"
	"testing"
)

func TestDiffFindingsIgnoresLineNumbers(t *testing.T) {
	base := []Finding{{
		File: "handler.go", Line: 10, Analyzer: "vet", Rule: "printf",
		Message: "fmt.Printf format %d has arg name of wrong type string",
	}}
	head := []Finding{{
		File: "handler.go", Line: 40, Analyzer: "vet", Rule: "printf",
		Message: "fmt.Printf format %d has arg name of wrong type string",
	}}
	got := DiffFindings(base, head)
	if len(got) != 1 || got[0].Status != "existing" {
		t.Fatalf("moved finding should stay existing: %+v", got)
	}

	head = append(head, Finding{
		File: "handler.go", Line: 12, Analyzer: "vet", Rule: "printf",
		Message: "fmt.Printf format %s has arg n of wrong type int",
	})
	got = DiffFindings(base, head)
	if len(newFindings(got)) != 1 {
		t.Fatalf("want one new finding, got %+v", got)
	}
}

func TestParseVetAndStaticcheck(t *testing.T) {
	root := "/tmp/repo"
	vet := parseVetOutput(root, ".", []byte("# example.com/demo\n/tmp/repo/handler.go:12:2: fmt.Printf format %d has arg name of wrong type string\n"))
	if len(vet) != 1 || vet[0].File != "handler.go" || vet[0].Line != 12 || vet[0].Rule != "printf" {
		t.Fatalf("vet %+v", vet)
	}
	raw := []byte(`{"code":"SA4006","severity":"error","location":{"file":"/tmp/repo/handler.go","line":8,"column":2},"message":"this value of x is never used"}` + "\n")
	rows, err := parseStaticcheckJSON(root, ".", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Rule != "SA4006" || rows[0].File != "handler.go" {
		t.Fatalf("staticcheck %+v", rows)
	}
}

func TestParseGovulncheckKeepsReachableOnly(t *testing.T) {
	raw := []byte(`
{"osv":{"id":"GO-2021-0113","summary":"out of bounds read"}}
{"finding":{"osv":"GO-2021-0113","trace":[{"module":"golang.org/x/text","version":"v0.3.0"}]}}
{"finding":{"osv":"GO-2021-0113","trace":[{"module":"golang.org/x/text","function":"Parse","package":"golang.org/x/text/language","position":{"filename":"/tmp/repo/handler.go","line":9}}]}}
`)
	rows, err := parseGovulncheckJSON("/tmp/repo", ".", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Rule != "GO-2021-0113" || rows[0].File != "handler.go" {
		t.Fatalf("govulncheck %+v", rows)
	}
}

func TestParseTidyAndRace(t *testing.T) {
	tidy := parseTidyDiff("demo", "go.mod changed\nmodule demo\n")
	if len(tidy) != 1 || tidy[0].Analyzer != "tidy" || tidy[0].File != "demo/go.mod" {
		t.Fatalf("tidy %+v", tidy)
	}
	race := parseRaceOutput("/tmp/repo", ".", "example.com/demo", []byte(`
WARNING: DATA RACE
Read at 0x00c0000140a0 by goroutine 8:
  example.com/demo.bump()
      /tmp/repo/race.go:12 +0x44
`))
	if len(race) != 1 || race[0].File != "race.go" || race[0].Line != 12 {
		t.Fatalf("race %+v", race)
	}
}

func TestFindingSanitizesUntrustedOutput(t *testing.T) {
	f := sanitizeFinding(Finding{
		File:     "../etc/passwd",
		Line:     -3,
		Analyzer: "vet\x1b[31m",
		Rule:     "printf",
		Message:  "bad\x00message",
		URL:      "javascript:alert(1)",
		Status:   "new",
	})
	if f.File != "" {
		t.Fatalf("path escaped: %q", f.File)
	}
	if strings.Contains(f.Analyzer, "\x1b") || strings.Contains(f.Message, "\x00") {
		t.Fatalf("control characters survived: %+v", f)
	}
	if f.URL != "" {
		t.Fatalf("unsafe url survived: %q", f.URL)
	}
}

func TestModuleRelPrefixesPackageFiles(t *testing.T) {
	if got := moduleRel("/tmp/repo", "demo", "handler.go"); got != "demo/handler.go" {
		t.Fatalf("got %q", got)
	}
	if got := moduleRel("/tmp/repo", "demo", "/tmp/repo/demo/handler.go"); got != "demo/handler.go" {
		t.Fatalf("got %q", got)
	}
}

func TestRelToRootRejectsEscape(t *testing.T) {
	if got := relToRoot("/tmp/repo", "/tmp/repo/../secret.go"); got != "" {
		t.Fatalf("escaped path %q", got)
	}
	if got := relToRoot("/tmp/repo", "/tmp/repo/pkg/a.go"); got != "pkg/a.go" {
		t.Fatalf("got %q", got)
	}
}
