package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func renderHTML(t *testing.T, doc Document) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.html")
	if err := writeHTML(path, doc); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestHTMLEscapesReportStrings(t *testing.T) {
	const evil = `</style></title><script>alert(1)</script><img src=x onerror="alert(2)">"'`
	metric := MetricJS{Base: ptr(9), Head: ptr(15), Failed: true}
	page := renderHTML(t, Document{
		Verdict:     "fail",
		GeneratedAt: evil,
		Meta:        Meta{BaseSHA: evil, HeadSHA: evil, GoVersion: evil, Benchtime: evil, RepoURL: evil},
		Benchmarks: []BenchJS{{
			Name: evil, Package: evil, File: evil, Verdict: "regressed", Allocs: metric, Bytes: metric,
			Sites: []AllocSite{{Function: evil, Allocs: 3}}, Reproduce: evil,
		}},
		Leaks:    []LeakJS{{Package: evil, File: evil, Line: 3, Verdict: "leaked", Reason: evil}, {Package: evil, Verdict: evil, Reason: evil}},
		Findings: []Finding{{File: evil, Line: 4, Analyzer: evil, Rule: evil, Message: evil, URL: "javascript:alert(3)", Status: "new"}},
		Skipped:  []SkipJS{{Reason: evil}},
		Hints:    []string{evil},
		Gofunc: GofuncJS{Steps: []GofuncStep{{
			Title: evil, CLI: evil, Note: evil, OpenURL: "javascript:alert(3)",
		}}},
	})
	for _, bad := range []string{"<script", "<img", "javascript:", `onerror="`} {
		if strings.Contains(page, bad) {
			t.Errorf("page contains %q", bad)
		}
	}
	if n := strings.Count(page, "</style>"); n != 1 {
		t.Errorf("%d style closings, want 1", n)
	}
	if !strings.Contains(page, "&lt;script&gt;alert(1)") {
		t.Error("the hostile name should still be readable as text")
	}
}

func TestHTMLLoadsNothing(t *testing.T) {
	page := renderHTML(t, Document{Verdict: "pass"})
	if !strings.Contains(page, `content="default-src 'none'; style-src 'unsafe-inline'`) {
		t.Error("missing content security policy")
	}
	if found := regexp.MustCompile(`(?i)<(script|link|img|iframe)|url\(|@import`).FindString(page); found != "" {
		t.Errorf("page loads something: %q", found)
	}
}

func TestHTMLShowsEachVerdict(t *testing.T) {
	metric := MetricJS{Base: ptr(1008), Head: ptr(1691), Failed: true}
	none, two := 0, 2
	fail := Document{
		Verdict:    "fail",
		Benchmarks: []BenchJS{{Name: "BenchmarkEncode", File: "demo/handler_test.go", Line: 21, Verdict: "regressed", Allocs: metric, Bytes: metric}},
		Leaks:      []LeakJS{{Package: "demo", BaseDelta: &none, HeadDelta: &two, Verdict: "leaked"}},
	}
	cases := map[string]struct {
		doc  Document
		want []string
	}{
		"fail":    {fail, []string{"1 benchmark regressed.", "1 package leaks.", "demo/handler_test.go:21", "1,008 → 1,691", "&#43;68%", "width: 60%", "0 → 2"}},
		"pass":    {Document{Verdict: "pass", Benchmarks: []BenchJS{{Name: "BenchmarkEncode", Verdict: "ok"}}}, []string{"No allocation regression."}},
		"nothing": {Document{Verdict: "pass"}, []string{"Passed, with no benchmark to compare."}},
		"skipped": {Document{Verdict: "skipped", Skipped: []SkipJS{{Reason: "No Go modules found."}}}, []string{"Nothing to compare.", "No Go modules found."}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			page := renderHTML(t, tc.doc)
			for _, want := range tc.want {
				if !strings.Contains(page, want) {
					t.Errorf("page is missing %q", want)
				}
			}
			if strings.Contains(page, "ZgotmplZ") {
				t.Error("a value was rejected by the template escaper")
			}
		})
	}
}

func TestHTMLShowsUnfinishedAnalyzers(t *testing.T) {
	const note = "Skipped: vet: 2 findings not compared, because base did not finish: some packages did not compile"
	for verdict, want := range map[string]int{"pass": 1, "skipped": 0} {
		doc := Document{Verdict: verdict, Skipped: []SkipJS{{Reason: note}}}
		if got := analyzerNotes(doc); len(got) != want {
			t.Errorf("%s: notes %q", verdict, got)
		}
	}
	page := renderHTML(t, Document{Verdict: "pass", Skipped: []SkipJS{{Reason: note}, {Package: "demo", Reason: "has TestMain"}},
		Leaks: []LeakJS{{Package: "demo", Verdict: "skipped", Reason: "has TestMain"}}})
	if strings.Count(page, note) != 1 || strings.Count(page, "has TestMain") != 1 {
		t.Fatalf("want one analyzer note and one leak row:\n%s", page)
	}
}

func TestHTMLShowsUnmeasuredBenchmarks(t *testing.T) {
	doc := Document{
		Verdict: "pass",
		Leaks:   []LeakJS{{Package: "example.com/app/a", Verdict: "ok"}},
		Skipped: []SkipJS{{Package: "example.com/app/a", Reason: "ran out of time after 30s"}, {Reason: "Skipped: vet: x"}},
	}
	page := renderHTML(t, doc)
	if !strings.Contains(page, "<h2>Not fully measured</h2>") || strings.Count(page, "ran out of time after 30s") != 1 {
		t.Errorf("the page hides a package that was not measured:\n%s", page)
	}
	doc.Skipped = doc.Skipped[1:]
	if page := renderHTML(t, doc); strings.Contains(page, "Not fully measured") {
		t.Error("everything was measured")
	}
}

func TestHTMLDoesNotCallAnImprovementNoChange(t *testing.T) {
	better := MetricJS{Base: ptr(16), Head: ptr(10)}
	page := renderHTML(t, Document{Verdict: "pass", Benchmarks: []BenchJS{{Name: "BenchmarkEncode", Verdict: "ok", Allocs: better, Bytes: better}}})
	if strings.Contains(page, "no change") || !strings.Contains(page, `<span class="verdict ok">ok</span>`) {
		t.Error("16 to 10 allocs/op is shown as no change")
	}
}
