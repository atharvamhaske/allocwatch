package report

import (
	"bytes"
	"encoding/json"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func load(t testing.TB, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The files in testdata were written by allocwatch/run.sh, so this fails when
// the comparer and the server stop agreeing on the schema.
func TestDecodeRealReports(t *testing.T) {
	for name, want := range map[string]struct {
		verdict           string
		regressed, leaked int
	}{
		"fail.json":    {"fail", 1, 1},
		"pass.json":    {"pass", 0, 0},
		"skipped.json": {"skipped", 0, 0},
	} {
		doc, err := Decode(bytes.NewReader(load(t, name)))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		regressed, leaked, _ := doc.Totals()
		if doc.Schema != 1 {
			t.Errorf("%s: schema %d, schema 1 reports must still decode", name, doc.Schema)
		}
		if doc.Verdict != want.verdict || regressed != want.regressed || leaked != want.leaked {
			t.Errorf("%s: %s %d %d", name, doc.Verdict, regressed, leaked)
		}
	}
}

func TestDecodeKeepsEveryField(t *testing.T) {
	raw := load(t, "fail.json")
	doc, err := Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(again, &got); err != nil {
		t.Fatal(err)
	}
	if m, ok := want.(map[string]any); ok {
		if _, has := m["findings"]; !has {
			if g, ok := got.(map[string]any); ok {
				delete(g, "findings")
			}
		}
	}
	a, _ := json.Marshal(want)
	b, _ := json.Marshal(got)
	if !bytes.Equal(a, b) {
		t.Fatalf("the server drops a field the comparer writes\nwant %s\ngot  %s", a, b)
	}
}

func TestDecodeSchema2Findings(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal(load(t, "pass.json"), &doc); err != nil {
		t.Fatal(err)
	}
	doc["schema"] = 2
	doc["verdict"] = "fail"
	doc["findings"] = []any{map[string]any{
		"file": "demo/handler.go", "line": 12, "analyzer": "vet", "rule": "printf",
		"message": "fmt.Printf format %d has arg name of wrong type string",
		"url":     "https://pkg.go.dev/cmd/vet", "status": "new",
	}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, _, findings := got.Totals()
	if findings != 1 || got.Findings[0].Analyzer != "vet" {
		t.Fatalf("findings %+v", got.Findings)
	}

	doc["findings"] = []any{map[string]any{
		"file": "../etc/passwd", "line": 1, "analyzer": "vet", "rule": "printf",
		"message": "bad", "url": "https://pkg.go.dev/cmd/vet", "status": "new",
	}}
	raw, _ = json.Marshal(doc)
	if _, err := Decode(bytes.NewReader(raw)); err == nil {
		t.Fatal("a finding path outside the repository must be rejected")
	}
}

func TestDecodeRejects(t *testing.T) {
	set := func(path string, value any) func(map[string]any) {
		return func(doc map[string]any) {
			var at any = doc
			parts := strings.Split(path, ".")
			for i, part := range parts {
				if list, ok := at.([]any); ok {
					at = list[0]
				}
				m := at.(map[string]any)
				if i == len(parts)-1 {
					m[part] = value
					return
				}
				at = m[part]
			}
		}
	}
	for name, tc := range map[string]struct {
		edit func(map[string]any)
		want string
	}{
		"schema":           {set("schema", 3), "schema"},
		"tool":             {set("tool", "other"), "tool"},
		"verdict":          {set("verdict", "maybe"), "verdict"},
		"verdict mismatch": {set("verdict", "pass"), "verdict is pass"},
		"skipped mismatch": {set("verdict", "skipped"), "verdict is skipped"},
		"time":             {set("generatedAt", "yesterday"), "generatedAt"},
		"short sha":        {set("meta.headSha", "abc123"), "meta.headSha"},
		"sha markup":       {set("meta.baseSha", "<img src=x>"), "meta.baseSha"},
		"script repo url":  {set("meta.repoUrl", "javascript:alert(1)"), "meta.repoUrl"},
		"http repo url":    {set("meta.repoUrl", "http://github.com/a/b"), "meta.repoUrl"},
		"login repo url":   {set("meta.repoUrl", "https://a:b@github.com/a/b"), "meta.repoUrl"},
		"missing rows":     {set("benchmarks", nil), "benchmarks must be an array"},
		"negative allocs":  {set("benchmarks.allocs.head", -1), "allocs.head"},
		"huge allocs":      {set("benchmarks.allocs.head", 1e300), "allocs.head"},
		"missing base":     {set("benchmarks.allocs.base", nil), "allocs.base"},
		"timing gate":      {set("benchmarks.ns.failed", true), "ns.failed"},
		"row verdict":      {set("benchmarks.verdict", "ok"), "verdict does not match"},
		"row status":       {set("benchmarks.status", "weird"), "status"},
		"control chars":    {set("benchmarks.name", "Benchmark\x1b[31m"), "control characters"},
		"empty name":       {set("benchmarks.name", ""), "name is empty"},
		"long name":        {set("benchmarks.name", strings.Repeat("x", 2000)), "longer than"},
		"absolute file":    {set("benchmarks.file", "/etc/passwd"), "benchmarks[0].file"},
		"parent file":      {set("leaks.file", "../../etc/passwd"), "leaks[0].file"},
		"leak verdict":     {set("leaks.verdict", "x"), "leaks[0].verdict"},
		"negative leak":    {set("leaks.headDelta", -4), "headDelta"},
		"lab url":          {set("gofunc.labUrl", "https://gofunc.xyz.example.com/"), "labUrl"},
		"step url":         {set("gofunc.steps.openUrl", "javascript:alert(1)"), "openUrl"},
		"step tool":        {set("gofunc.steps.mcp", map[string]any{"tool": "shell"}), "mcp.tool"},
		"wrong type":       {set("benchmarks.line", "12"), "not valid JSON"},
	} {
		t.Run(name, func(t *testing.T) {
			var doc map[string]any
			if err := json.Unmarshal(load(t, "fail.json"), &doc); err != nil {
				t.Fatal(err)
			}
			tc.edit(doc)
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Decode(bytes.NewReader(raw)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error about %q", err, tc.want)
			}
		})
	}
}

func TestDecodeRejectsRepeatedAndTooManyRows(t *testing.T) {
	doc, err := Decode(bytes.NewReader(load(t, "fail.json")))
	if err != nil {
		t.Fatal(err)
	}
	row := doc.Benchmarks[0]
	doc.Benchmarks = []Benchmark{row, row}
	if err := doc.Validate(); err == nil || !strings.Contains(err.Error(), "repeats") {
		t.Fatalf("repeated row: %v", err)
	}
	doc.Benchmarks = make([]Benchmark, maxRows+1)
	if err := doc.Validate(); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("too many rows: %v", err)
	}
}

// The check sends up to 2,000 old findings next to every new one.
func TestValidateTakesNewFindingsOnTopOfTheOldOnes(t *testing.T) {
	doc, err := Decode(bytes.NewReader(load(t, "fail.json")))
	if err != nil {
		t.Fatal(err)
	}
	doc.Schema = 2
	doc.Findings = make([]Finding, 2100)
	for i := range doc.Findings {
		doc.Findings[i] = Finding{File: "a.go", Line: i + 1, Analyzer: "vet", Rule: "printf", Message: "m", Status: "existing"}
	}
	doc.Findings[0].Status = "new"
	if err := doc.Validate(); err != nil {
		t.Errorf("2,100 findings: %v", err)
	}
	doc.Findings = make([]Finding, maxFindings+1)
	if err := doc.Validate(); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("too many findings: %v", err)
	}
}

func TestManyEmptyRowsStayCheap(t *testing.T) {
	for _, field := range []string{`"benchmarks":[`, `"leaks":[`, `"gofunc":{"steps":[`} {
		text := "{" + field + strings.Repeat("{},", 700_000) + "{}]"
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := Decode(strings.NewReader(text + strings.Repeat("}", strings.Count(text[:20], "{"))))
		runtime.ReadMemStats(&after)
		if err == nil || !strings.Contains(err.Error(), "more than") {
			t.Fatalf("%s %v", field, err)
		}
		if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 24 {
			t.Fatalf("%s a 2 MiB upload allocated %d MiB", field, used)
		}
	}
}

func TestDecodeRejectsTrailingData(t *testing.T) {
	raw := string(load(t, "pass.json"))
	for _, text := range []string{"", "{", "null", "[]", raw + raw, raw + "x"} {
		if _, err := Decode(strings.NewReader(text)); err == nil {
			t.Errorf("%.20q should be rejected", text)
		}
	}
}

func FuzzDecode(f *testing.F) {
	for _, name := range []string{"fail.json", "pass.json", "skipped.json"} {
		f.Add(load(f, name))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		doc, err := Decode(bytes.NewReader(raw))
		if err != nil {
			return
		}
		out, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Decode(bytes.NewReader(out)); err != nil {
			t.Fatalf("a stored report no longer validates: %v", err)
		}
	})
}

func BenchmarkDecode(b *testing.B) {
	raw := load(b, "fail.json")
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Decode(bytes.NewReader(raw)); err != nil {
			b.Fatal(err)
		}
	}
}

// The comparer writes one gofunc step for each leaked package.
func TestValidateAcceptsAStepForEveryLeak(t *testing.T) {
	doc, err := Decode(bytes.NewReader(load(t, "fail.json")))
	if err != nil {
		t.Fatal(err)
	}
	leak, step := doc.Leaks[0], doc.Gofunc.Steps[len(doc.Gofunc.Steps)-1]
	for i := range 300 {
		leak.Package = "example.com/p" + strconv.Itoa(i)
		doc.Leaks = append(doc.Leaks, leak)
		doc.Gofunc.Steps = append(doc.Gofunc.Steps, step)
	}
	if err := doc.Validate(); err != nil {
		t.Fatal(err)
	}
}
