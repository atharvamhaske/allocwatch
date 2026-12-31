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
	tidy := parseTidyDiff("demo", []byte("diff current/go.mod tidy/go.mod\n--- current/go.mod\n+++ tidy/go.mod\n"))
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

const raceReadPut = `
WARNING: DATA RACE
Read at 0x00c0000a6348 by goroutine 9:
  example.com/demo.(*Store).Len()
      /tmp/repo/store.go:21 +0xa5
  example.com/demo.TestStore.func2()
      /tmp/repo/store_test.go:16 +0xa0

Previous write at 0x00c0000a6348 by goroutine 10:
  example.com/demo.(*Store).Put()
      /tmp/repo/store.go:12 +0xbd
  example.com/demo.TestStore.func1()
      /tmp/repo/store_test.go:16 +0xa0

Goroutine 9 (running) created at:
  example.com/demo.TestStore()
      /tmp/repo/store_test.go:13 +0x7a
==================
`

func TestRaceIsMatchedByEitherSite(t *testing.T) {
	base := parseRaceOutput("/tmp/repo", ".", "example.com/demo", []byte(raceReadPut))
	if len(base) != 1 || strings.Join(base[0].Match, "|") != "store.go\x00(*Store).Len|store.go\x00(*Store).Put" {
		t.Fatalf("sites %+v", base)
	}

	// The same race on another run: Put races with Drop this time, it is
	// reported twice, and the lines have moved.
	again := strings.NewReplacer("Len()", "Drop()", "Read at", "Write at", ":21", ":31", ":12", ":19", "func1", "func4").Replace(raceReadPut)
	got := DiffFindings(base, parseRaceOutput("/tmp/repo", ".", "example.com/demo", []byte(again+again)))
	if len(got) != 2 || len(newFindings(got)) != 0 {
		t.Fatalf("the same race must stay existing: %+v", got)
	}

	other := strings.NewReplacer("Len()", "Keys()", "Put()", "Reset()").Replace(raceReadPut)
	got = DiffFindings(base, parseRaceOutput("/tmp/repo", ".", "example.com/demo", []byte(other)))
	if len(newFindings(got)) != 1 {
		t.Fatalf("a race between two other methods is new: %+v", got)
	}
}

func TestRaceSiteIsTheFirstFrameInTheRepository(t *testing.T) {
	rows := parseRaceOutput("/tmp/repo", "demo", "example.com/demo", []byte(`
WARNING: DATA RACE
Write at 0x00c000109020 by goroutine 8:
  runtime.mapassign_fast64()
      /usr/local/go/src/internal/runtime/maps/runtime_fast64.go:196 +0x0
  example.com/demo.(*Store).Set()
      /tmp/repo/demo/store.go:8 +0x9e

Previous write at 0x00c000109020 by main goroutine:
  [failed to restore the stack]
`))
	if len(rows) != 1 || rows[0].File != "demo/store.go" || rows[0].Line != 8 || len(rows[0].Match) != 1 {
		t.Fatalf("race %+v", rows)
	}
}

func TestVulnerabilityIsMatchedByID(t *testing.T) {
	calls := func(module, id string, callers ...string) []Finding {
		var raw strings.Builder
		for _, fn := range callers {
			raw.WriteString(`{"finding":{"osv":"` + id + `","trace":[{"function":"Parse"},{"package":"example.com/demo","function":"` + fn + `","position":{"filename":"/tmp/repo/` + module + `/` + fn + `.go","line":9}}]}}`)
		}
		rows, err := parseGovulncheckJSON("/tmp/repo", module, []byte(raw.String()))
		if err != nil || len(rows) != 1 {
			t.Fatalf("rows %+v err %v", rows, err)
		}
		return rows
	}
	base := calls("demo", "GO-2021-0113", "Name")
	if got := DiffFindings(base, calls("demo", "GO-2021-0113", "Name", "Other", "Third")); len(newFindings(got)) != 0 {
		t.Fatalf("base already reaches it, so more callers must not fail: %+v", got)
	}
	if got := DiffFindings(base, calls("demo", "GO-2026-7052", "Name")); len(newFindings(got)) != 1 {
		t.Fatalf("a different vulnerability is new: %+v", got)
	}
	// Another module that reaches it is new, because each one is compared alone.
	a := analyzer{name: "govulncheck", run: func(root string, m Module) ([]Finding, error) {
		if root == "base" && m.Dir == "api" {
			return nil, nil
		}
		return calls(m.Dir, "GO-2021-0113", "Name"), nil
	}}
	mods := []Module{{Dir: "api"}, {Dir: "demo"}}
	got := newFindings(compareSides([]analyzer{a}, "head", mods, "base", mods, nil).Findings)
	if len(got) != 1 || got[0].File != "api/Name.go" {
		t.Fatalf("want one new finding in api: %+v", got)
	}
}

func TestTidyFindingIsOnePerModule(t *testing.T) {
	base := parseTidyDiff("demo", []byte("diff current/go.mod tidy/go.mod\n--- current/go.mod\n+++ tidy/go.mod\n"))
	head := parseTidyDiff("demo", []byte("diff current/go.mod tidy/go.mod\n--- current/go.mod\n+++ tidy/go.mod\n+require example.com/more v1.0.0\n"))
	if got := DiffFindings(base, head); len(newFindings(got)) != 0 {
		t.Fatalf("a module that was untidy on base must not fail: %+v", got)
	}
	if got := DiffFindings(nil, head); len(newFindings(got)) != 1 {
		t.Fatalf("a module that was tidy on base must fail: %+v", got)
	}
}

func TestParsersReportOutputThatWasCutShort(t *testing.T) {
	row := `{"code":"SA4006","location":{"file":"/tmp/repo/a.go","line":8},"message":"never used"}`
	rows, err := parseStaticcheckJSON("/tmp/repo", ".", []byte(row+"\n"+row[:40]))
	if len(rows) != 1 || err == nil {
		t.Fatalf("staticcheck: rows %+v err %v", rows, err)
	}
	vuln := `{"finding":{"osv":"GO-2021-0113","trace":[{"function":"Parse","position":{"filename":"/tmp/repo/a.go","line":9}}]}}`
	rows, err = parseGovulncheckJSON("/tmp/repo", ".", []byte(vuln+"\n"+vuln[:40]))
	if len(rows) != 1 || err == nil {
		t.Fatalf("govulncheck: rows %+v err %v", rows, err)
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
	if got := moduleRel("/tmp/repo", "demo", "/usr/local/go/src/sync/mutex.go"); got != "" {
		t.Fatalf("a file outside the repository got %q", got)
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

func TestGovulncheckHasOneRowForEachVulnerability(t *testing.T) {
	finding := func(id, receiver, fn string) string {
		return `{"finding":{"osv":"` + id + `","trace":[{"package":"golang.org/x/net/html","receiver":"` + receiver + `","function":"` + fn + `"},{"package":"example.com/demo","function":"Name","position":{"filename":"/tmp/repo/name.go","line":9}}]}}`
	}
	rows, err := parseGovulncheckJSON("/tmp/repo", ".", []byte(
		`{"osv":{"id":"GO-1","summary":"loops forever"}}`+finding("GO-1", "*Tokenizer", "Next")+finding("GO-1", "", "Parse")+finding("GO-1", "", "Parse")+finding("GO-2", "", "Render")))
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	if want := "GO-1: loops forever (reaches golang.org/x/net/html.Tokenizer.Next and 1 more)"; rows[0].Message != want || rows[0].File != "name.go" {
		t.Errorf("got %+v, want %q", rows[0], want)
	}
	if want := "GO-2: known vulnerability (reaches golang.org/x/net/html.Render)"; rows[1].Message != want {
		t.Errorf("got %q, want %q", rows[1].Message, want)
	}
}

func TestTidyDiffNamesTheFile(t *testing.T) {
	// go.sum lines have /go.mod in them.
	rows := parseTidyDiff("demo", []byte("diff current/go.sum tidy/go.sum\n--- current/go.sum\n+++ tidy/go.sum\n-golang.org/x/text v0.3.5/go.mod h1:x\n"))
	if len(rows) != 1 || rows[0].File != "demo/go.sum" {
		t.Errorf("got %+v", rows)
	}
	if rows := parseTidyDiff(".", nil); len(rows) != 0 {
		t.Errorf("no diff is tidy: %+v", rows)
	}
}

func TestCapDropsOnlyOldFindings(t *testing.T) {
	head := []Finding{}
	for i := 0; i < maxFindings+10; i++ {
		head = append(head, Finding{File: "old.go", Analyzer: "fake", Rule: "R", Message: "old"})
	}
	base := head
	for i := 0; i < 5; i++ {
		head = append(head, Finding{File: "new.go", Analyzer: "fake", Rule: "R", Message: "new"})
	}
	res, _ := fakeCompare(0, fakeResult{rows: head}, fakeResult{rows: base})
	if len(res.Findings) != maxFindings || len(newFindings(res.Findings)) != 5 {
		t.Errorf("%d findings with %d new, want %d with 5 new", len(res.Findings), len(newFindings(res.Findings)), maxFindings)
	}
	if want := "Skipped: old findings: the report holds 2000 findings, so 15 more that base also has are left out"; notesOf(res) != want {
		t.Errorf("notes %q, want %q", res.Skipped, want)
	}
	res, _ = fakeCompare(0, fakeResult{rows: head}, fakeResult{})
	if len(newFindings(res.Findings)) != len(head) {
		t.Errorf("%d of %d new findings are left", len(newFindings(res.Findings)), len(head))
	}
}

func TestPackageNamedLikeItsModule(t *testing.T) {
	for file, want := range map[string]string{
		"demo/handler.go":          "demo/demo/handler.go",
		"./demo/handler.go":        "demo/demo/handler.go",
		"/tmp/repo/demo/demo/a.go": "demo/demo/a.go",
		"/tmp/repo/other/a.go":     "other/a.go",
		"../lib/a.go":              "lib/a.go",
		"../../secret.go":          "",
	} {
		if got := moduleRel("/tmp/repo", "demo", file); got != want {
			t.Errorf("%s: got %q, want %q", file, got, want)
		}
	}
}

func TestLongOldFindingStaysExisting(t *testing.T) {
	for _, msg := range []string{strings.Repeat("long ", 300), "a \x1b[31mred\x1b[0m word"} {
		old := []Finding{{File: "a.go", Line: 3, Analyzer: "vet", Rule: "printf", Message: msg}}
		if got := DiffFindings(old, old); got[0].Status != "existing" {
			t.Errorf("a finding of %d bytes that base has is %q", len(msg), got[0].Status)
		}
	}
}

func TestVetFindingAfterAVeryLongLine(t *testing.T) {
	raw := "a.go:1:1: " + strings.Repeat("x", 2<<20) + "\nb.go:2:1: unreachable code\n"
	got := parseVetOutput("/repo", ".", []byte(raw))
	if len(got) != 2 || got[1].File != "b.go" {
		t.Fatalf("got %d findings", len(got))
	}
}

func TestRaceSiteDropsClosureNumbersOnly(t *testing.T) {
	for fn, want := range map[string]string{
		"example.com/m.Run.func1":                "example.com/m.Run",
		"example.com/m.Run.gowrap2":              "example.com/m.Run",
		"example.com/m.Run-range1":               "example.com/m.Run",
		"example.com/m.Run-range2.1":             "example.com/m.Run",
		"example.com/m.(*T).Run.func2.1":         "example.com/m.(*T).Run",
		"main.main.func1":                        "main.main",
		"example.com/m.func1":                    "example.com/m.func1",
		"example.com/x-range1/my-range2.Run":     "example.com/x-range1/my-range2.Run",
		"example.com/x-range1/m.(*T).Run-range3": "example.com/x-range1/m.(*T).Run",
	} {
		chunk := "\nWrite at 0x00c000012345 by goroutine 7:\n  " + fn + "()\n      /repo/a.go:9 +0x44\n\n"
		_, _, sites := raceSites("/repo", ".", chunk)
		if len(sites) != 1 || sites[0] != "a.go"+siteSep+bareFunc(want) {
			t.Errorf("%s: got %q", fn, sites)
		}
	}
}

func TestOldFindingInARenamedFileWithALongPath(t *testing.T) {
	dir := strings.Repeat("a-long-folder-name/", 30)
	c := &Change{to: map[string]string{dir + "old.go": "new.go", "short.go": dir + "new.go"}}
	for from, to := range c.to {
		f := Finding{File: from, Line: 3, Analyzer: "vet", Rule: "printf", Message: "bad format"}
		moved := f
		moved.File = to
		if got := c.diff([]Finding{f}, []Finding{moved}); got[0].Status != "existing" {
			t.Errorf("a finding that moved from a path of %d bytes to one of %d is %q", len(from), len(to), got[0].Status)
		}
	}
}
