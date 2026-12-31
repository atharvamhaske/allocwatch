package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

const reportSchema = 2

// The server refuses a whole report when one part of it is past these limits.
const (
	maxSteps       = 200
	maxReportName  = 1024
	maxReportText  = 8192
	maxReportValue = 1e18
)

// Document is AllocWatch report schema 2.
// ns/op is recorded for display and is never a gate.
// Schema 2 adds findings. Schema 1 reports stay valid for the server.
type Document struct {
	Schema      int         `json:"schema"`
	Tool        string      `json:"tool"`
	Verdict     string      `json:"verdict"`
	GeneratedAt string      `json:"generatedAt"`
	Meta        Meta        `json:"meta"`
	Thresholds  ThresholdJS `json:"thresholds"`
	Benchmarks  []BenchJS   `json:"benchmarks"`
	Leaks       []LeakJS    `json:"leaks"`
	Findings    []Finding   `json:"findings"`
	Skipped     []SkipJS    `json:"skipped"`
	Hints       []string    `json:"hints"`
	Gofunc      GofuncJS    `json:"gofunc"`
}

type Meta struct {
	BaseSHA   string `json:"baseSha"`
	HeadSHA   string `json:"headSha"`
	GoVersion string `json:"goVersion"`
	Count     int    `json:"count"`
	Benchtime string `json:"benchtime"`
	RepoURL   string `json:"repoUrl"`
	Workspace string `json:"workspace"`
}

type ThresholdJS struct {
	AllocsPct      float64 `json:"allocsPct"`
	AllocsMin      float64 `json:"allocsMin"`
	BytesPct       float64 `json:"bytesPct"`
	BytesMin       float64 `json:"bytesMin"`
	GoroutineSlack int     `json:"goroutineSlack"`
}

type MetricJS struct {
	Base   *float64 `json:"base"`
	Head   *float64 `json:"head"`
	Delta  *float64 `json:"delta"`
	Pct    *float64 `json:"pct"`
	Failed bool     `json:"failed"`
}

type BenchJS struct {
	Package string   `json:"package"`
	Name    string   `json:"name"`
	Dir     string   `json:"dir"`
	File    string   `json:"file"`
	Line    int      `json:"line"`
	Status  string   `json:"status"`
	Verdict string   `json:"verdict"`
	Allocs  MetricJS `json:"allocs"`
	Bytes   MetricJS `json:"bytes"`
	Ns      MetricJS `json:"ns"`
	// Sites and Reproduce are set only on a regressed benchmark.
	Sites     []AllocSite `json:"sites,omitempty"`
	Reproduce string      `json:"reproduce,omitempty"`
}

type LeakJS struct {
	Package    string `json:"package"`
	Dir        string `json:"dir"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	BaseDelta  *int   `json:"baseDelta"`
	HeadDelta  *int   `json:"headDelta"`
	BaseStatus string `json:"baseStatus"`
	HeadStatus string `json:"headStatus"`
	Verdict    string `json:"verdict"`
	Reason     string `json:"reason"`
}

type SkipJS struct {
	Package string `json:"package"`
	Reason  string `json:"reason"`
}

type GofuncStep struct {
	Title   string         `json:"title"`
	CLI     string         `json:"cli"`
	MCP     map[string]any `json:"mcp"`
	File    string         `json:"file,omitempty"`
	OpenURL string         `json:"openUrl"`
	Note    string         `json:"note,omitempty"`
}

type GofuncJS struct {
	Available bool         `json:"available"`
	LabURL    string       `json:"labUrl"`
	Steps     []GofuncStep `json:"steps"`
}

// ReportMeta is run metadata supplied by the check script.
type ReportMeta struct {
	BaseSHA    string
	HeadSHA    string
	GoVersion  string
	Count      int
	Benchtime  string
	RepoURL    string
	Workspace  string
	ProfileDir string
	// ProfileTime is how long all profiles together may take.
	ProfileTime time.Duration
	BaseRoot    string
	Skipped     bool
	SkipReason  string
}

func BuildDocument(in ReportInput, meta ReportMeta) (Document, bool, error) {
	doc := Document{
		Schema:      reportSchema,
		Tool:        "allocwatch",
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Meta: Meta{
			BaseSHA:   meta.BaseSHA,
			HeadSHA:   meta.HeadSHA,
			GoVersion: meta.GoVersion,
			Count:     meta.Count,
			Benchtime: meta.Benchtime,
			RepoURL:   meta.RepoURL,
			Workspace: meta.Workspace,
		},
		Thresholds: ThresholdJS{
			AllocsPct:      in.Thresholds.AllocsPct,
			AllocsMin:      in.Thresholds.AllocsMinAbs,
			BytesPct:       in.Thresholds.BytesPct,
			BytesMin:       in.Thresholds.BytesMinAbs,
			GoroutineSlack: in.LeakSlack,
		},
		Benchmarks: []BenchJS{},
		Leaks:      []LeakJS{},
		Findings:   []Finding{},
		Skipped:    []SkipJS{},
		Hints:      []string{},
		Gofunc: GofuncJS{
			LabURL: labURL,
			Steps:  []GofuncStep{},
		},
	}
	if meta.Skipped {
		doc.Verdict = "skipped"
		reason := meta.SkipReason
		if reason == "" {
			reason = "No Go modules found."
		}
		doc.Skipped = append(doc.Skipped, SkipJS{Package: "", Reason: reason})
		doc.Hints = []string{"Add a Go module if you want AllocWatch to compare allocations and run static analysis on the next pull request."}
		return doc, false, nil
	}

	locs, err := FindBenchmarks(in.Root)
	if err != nil {
		return Document{}, false, err
	}
	cmps := in.compare()
	for i := range cmps {
		if loc, ok := lookupLoc(locs, cmps[i].Package, cmps[i].Name); ok {
			cmps[i].File = loc.File
			cmps[i].Line = loc.Line
		}
	}
	leaks := placeLeaks(in.Root, CompareLeaks(in.BaseLeaks, in.HeadLeaks, in.LeakSlack))
	failedSet := map[string]bool{}
	for _, leak := range leaks {
		failedSet[leak.Package] = true
	}

	failed := false
	for i := range cmps {
		doc.Skipped = append(doc.Skipped, fitValues(&cmps[i])...)
		c := cmps[i]
		row := benchToJS(c)
		if c.Failed() {
			failed = true
		}
		doc.Benchmarks = append(doc.Benchmarks, row)
	}
	seen := map[string]bool{}
	addLeak := func(pkg string) {
		if seen[pkg] {
			return
		}
		seen[pkg] = true
		b := leakByPkg(in.BaseLeaks, pkg)
		h := leakByPkg(in.HeadLeaks, pkg)
		row := LeakJS{
			Package:    pkg,
			Dir:        firstNonEmpty(h.Dir, b.Dir),
			BaseStatus: statusOrMissing(b),
			HeadStatus: statusOrMissing(h),
			Verdict:    "ok",
		}
		if b.Status == "measured" {
			v := b.Delta
			row.BaseDelta = &v
		}
		if h.Status == "measured" {
			v := h.Delta
			row.HeadDelta = &v
		}
		if failedSet[pkg] {
			row.Verdict = "leaked"
			failed = true
			for _, finding := range leaks {
				if finding.Package == pkg {
					row.File = finding.File
					row.Line = finding.Line
					row.Dir = firstNonEmpty(finding.Dir, row.Dir)
				}
			}
		} else if h.Status == "skipped-testmain" || b.Status == "skipped-testmain" {
			row.Verdict = "skipped"
			row.Reason = "package already has TestMain"
			doc.Skipped = append(doc.Skipped, SkipJS{Package: pkg, Reason: row.Reason})
		} else if h.Status == "missing" {
			row.Verdict = "skipped"
			row.Reason = in.noteFor(pkg, noteLeak)
		}
		doc.Leaks = append(doc.Leaks, row)
	}
	for _, r := range in.BaseLeaks {
		addLeak(r.Package)
	}
	for _, r := range in.HeadLeaks {
		addLeak(r.Package)
	}

	for _, f := range in.Findings {
		doc.Findings = append(doc.Findings, sanitizeFinding(f))
		if f.Status == "new" {
			failed = true
		}
	}
	for _, note := range in.AnalyzeSkipped {
		doc.Skipped = append(doc.Skipped, SkipJS{Package: "", Reason: note})
	}
	for _, n := range in.Notes {
		doc.Skipped = append(doc.Skipped, SkipJS{Package: n.Package, Reason: n.Reason})
	}

	if failed {
		doc.Verdict = "fail"
		doc.Hints = fixHints(cmps, leaks, in.Findings)
	} else {
		doc.Verdict = "pass"
		doc.Hints = in.passLines(cmps)
	}

	addFollowUp(in.Root, &doc, meta)
	doc.Gofunc.Steps = doc.Gofunc.Steps[:min(len(doc.Gofunc.Steps), maxSteps)]
	for i := range doc.Gofunc.Steps {
		// A note can quote the output of a benchmark, which may have colors.
		doc.Gofunc.Steps[i].Note = stripControls(doc.Gofunc.Steps[i].Note)
		doc.Gofunc.Steps[i].Title = clipText(doc.Gofunc.Steps[i].Title, maxReportName)
	}
	// Profiling needs the full names, so they are shortened after it.
	for i := range doc.Benchmarks {
		b := &doc.Benchmarks[i]
		b.Name = fitName(b.Name)
		if len(b.Reproduce) > maxReportText {
			b.Reproduce = ""
		}
	}
	return doc, failed, nil
}

// fitValues moves numbers the server refuses into its range, and returns a note
// for each. b.ReportMetric can set B/op and allocs/op to anything, even NaN.
func fitValues(c *BenchCompare) []SkipJS {
	var notes []SkipJS
	for _, ch := range []*MetricChange{&c.Allocs, &c.Bytes, &c.Ns} {
		fit := func(v float64) float64 {
			if v >= 0 && v <= maxReportValue {
				return v
			}
			fitted := 0.0
			if v > 0 {
				fitted = maxReportValue
			}
			note := SkipJS{Package: c.Package, Reason: fmt.Sprintf("%s reported %g %s, which a report cannot hold, so it is shown as %g",
				fitName(c.Name), v, ch.Metric, fitted)}
			if !slices.Contains(notes, note) {
				notes = append(notes, note)
			}
			return fitted
		}
		base, head := fit(ch.Base), fit(ch.Head)
		if base != ch.Base || head != ch.Head {
			failed := ch.Failed
			*ch = displayMetric(ch.Metric, base, head)
			ch.Failed = failed
		}
	}
	return notes
}

// fitName shortens a name the server refuses. The hash keeps two long names apart
// and is the same on every run, so the benchmark keeps one history.
func fitName(name string) string {
	if len(name) <= maxReportName {
		return name
	}
	end := fmt.Sprintf("...%x", sha256.Sum256([]byte(name)))[:11]
	return clipText(name, maxReportName-len(end)) + end
}

func benchToJS(c BenchCompare) BenchJS {
	verdict := c.Status
	if c.Status == "compared" {
		if c.Failed() {
			verdict = "regressed"
		} else {
			verdict = "ok"
		}
	}
	return BenchJS{
		Package: c.Package,
		Name:    c.Name,
		Dir:     dirOfFile(c.File),
		File:    c.File,
		Line:    c.Line,
		Status:  c.Status,
		Verdict: verdict,
		Allocs:  metricToJS(c.Allocs, c.Status),
		Bytes:   metricToJS(c.Bytes, c.Status),
		Ns:      metricToJS(c.Ns, c.Status),
	}
}

func metricToJS(ch MetricChange, status string) MetricJS {
	js := MetricJS{Failed: ch.Failed}
	if status != "added" {
		v := ch.Base
		js.Base = &v
	}
	if status != "removed" {
		v := ch.Head
		js.Head = &v
	}
	if status == "compared" {
		d := ch.Delta
		js.Delta = &d
		if ch.PctKnown {
			p := ch.Pct
			js.Pct = &p
		}
	}
	return js
}

func statusOrMissing(r LeakResult) string {
	if r.Status == "" {
		return "missing"
	}
	return r.Status
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func dirOfFile(file string) string {
	if file == "" || !strings.Contains(file, "/") {
		return "."
	}
	i := strings.LastIndex(file, "/")
	return file[:i]
}

func (d Document) Marshal() ([]byte, error) {
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func writeJSON(path string, doc Document) error {
	if path == "" {
		return nil
	}
	raw, err := doc.Marshal()
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}
