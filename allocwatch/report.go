package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// ReportInput is everything the comparer needs to print the check result.
type ReportInput struct {
	Root           string
	BaseBench      []BenchRun
	HeadBench      []BenchRun
	BaseLeaks      []LeakResult
	HeadLeaks      []LeakResult
	Thresholds     Thresholds
	LeakSlack      int
	SkippedLeak    []string
	Notes          []Note
	Findings       []Finding
	AnalyzeSkipped []string
	AnalyzersRan   []string
	// Rechecks replace the samples of the benchmarks they hold. Both sides of
	// those ran the same number of iterations, so setup work weighs the same.
	BaseRecheck []BenchRun
	HeadRecheck []BenchRun
}

// Note is a package that could not be fully measured, and why.
type Note struct {
	Package string
	Kind    string
	Reason  string
}

const (
	noteBench = "bench"
	noteLeak  = "leak"
	// noteBroken is a package that works on base and not on head.
	noteBroken = "broken"
)

// withRecheck swaps in the second measurement of each benchmark that has one on
// both sides.
func withRecheck(runs, recheck, other []BenchRun) []BenchRun {
	out := slices.Clone(runs)
	for i, r := range out {
		sameKey := func(b BenchRun) bool { return b.Key() == r.Key() }
		at := slices.IndexFunc(recheck, sameKey)
		if at >= 0 && slices.ContainsFunc(other, sameKey) {
			out[i] = recheck[at]
		}
	}
	return out
}

func (in ReportInput) noteFor(pkg, kind string) string {
	for _, n := range in.Notes {
		if n.Package == pkg && n.Kind == kind {
			return n.Reason
		}
	}
	return ""
}

// compare matches the two sides. A package that stopped early is missing rows on
// one side by accident, so those rows are not reported as added or removed.
func (in ReportInput) compare() []BenchCompare {
	cmps := CompareRuns(
		withRecheck(in.BaseBench, in.BaseRecheck, in.HeadRecheck),
		withRecheck(in.HeadBench, in.HeadRecheck, in.BaseRecheck), in.Thresholds)
	return slices.DeleteFunc(cmps, func(c BenchCompare) bool {
		return c.Status != "compared" &&
			(in.noteFor(c.Package, noteBench) != "" || in.noteFor(c.Package, noteBroken) != "")
	})
}

// passLines says what a passing run looked at, and nothing about the rest.
func (in ReportInput) passLines(cmps []BenchCompare) []string {
	lines := []string{"No benchmark was compared.", "No goroutine counts were compared.", "No static analysis ran."}
	if slices.ContainsFunc(cmps, func(c BenchCompare) bool { return c.Status == "compared" }) {
		lines[0] = "No benchmark rose past the allocation threshold."
	}
	if slices.ContainsFunc(in.HeadLeaks, func(r LeakResult) bool { return r.Status == "measured" }) {
		lines[1] = "No new goroutine leak was found."
	}
	if len(in.AnalyzersRan) > 0 {
		lines[2] = "New findings from " + sentenceList(in.AnalyzersRan) + ": none."
	}
	return lines
}

func sentenceList(words []string) string {
	text := strings.Join(words, ", ")
	if last := strings.LastIndex(text, ", "); last >= 0 {
		text = text[:last] + " and" + text[last+1:]
	}
	return text
}

// fixHints has advice only for the kinds of things that failed.
func fixHints(cmps []BenchCompare, leaks []LeakFinding, findings []Finding) []string {
	var out []string
	if slices.ContainsFunc(cmps, BenchCompare.Failed) {
		out = append(out,
			"Open the listed benchmark and look for new allocations on that path.",
			"Common causes are fmt.Sprintf, extra slice or string copies, a dropped sync.Pool, or a bytes and string conversion inside a loop.",
			"ns/op is shown for context. AllocWatch does not fail a pull request because a benchmark got slower.")
	}
	if len(leaks) > 0 {
		out = append(out, "For a goroutine leak, close servers and channels, and wait for every goroutine the test starts.")
	}
	if len(newFindings(findings)) > 0 {
		out = append(out, "A new static analysis finding is one that was not present on the base commit. Existing findings stay in the report and do not fail the check.")
	}
	return out
}

// maxListed keeps the summary readable. The log and the report have every row.
const maxListed = 20

func writeList(w io.Writer, title string, rows []string) {
	if len(rows) == 0 {
		return
	}
	fmt.Fprintf(w, "\n%s\n\n", title)
	writeRows(w, rows)
}

func writeRows(w io.Writer, rows []string) {
	for _, row := range rows[:min(len(rows), maxListed)] {
		fmt.Fprintf(w, "- %s\n", row)
	}
	if more := len(rows) - maxListed; more > 0 {
		fmt.Fprintf(w, "- and %d more in the log\n", more)
	}
}

// WriteReport prints regression lines, a table, hints, annotations and a
// Checks summary. It returns true when the check should fail.
func WriteReport(w io.Writer, in ReportInput) (bool, error) {
	locs, err := FindBenchmarks(in.Root)
	if err != nil {
		return false, err
	}
	cmps := in.compare()
	broken := slices.ContainsFunc(in.Notes, func(n Note) bool { return n.Kind == noteBroken })
	for i := range cmps {
		if loc, ok := lookupLoc(locs, cmps[i].Package, cmps[i].Name); ok {
			cmps[i].File = loc.File
			cmps[i].Line = loc.Line
		}
	}
	leaks := placeLeaks(in.Root, CompareLeaks(in.BaseLeaks, in.HeadLeaks, in.LeakSlack))

	failed := false
	var findings []string

	fmt.Fprintln(w, "AllocWatch")
	fmt.Fprintln(w)

	for _, c := range cmps {
		if c.Status != "compared" || !c.Failed() {
			continue
		}
		failed = true
		if c.Allocs.Failed {
			line := RegressionLine(c, c.Allocs)
			fmt.Fprintln(w, plainLine(line))
			findings = append(findings, line)
		}
		if c.Bytes.Failed {
			line := RegressionLine(c, c.Bytes)
			fmt.Fprintln(w, plainLine(line))
			findings = append(findings, line)
		}
	}
	for _, leak := range leaks {
		failed = true
		line := fmt.Sprintf("%s:%d %s leftover goroutines %d -> %d",
			leak.File, leak.Line, leak.Package, leak.BaseDelta, leak.HeadDelta)
		fmt.Fprintln(w, plainLine(line))
		findings = append(findings, line)
	}

	if len(findings) == 0 && len(in.Notes)+len(in.SkippedLeak) == 0 {
		fmt.Fprintln(w, "No allocation or goroutine regression.")
	} else if len(findings) == 0 {
		fmt.Fprintln(w, "No allocation or goroutine regression in the packages that could be measured.")
	}
	fmt.Fprintln(w)

	newStatic := newFindings(in.Findings)
	if len(newStatic) > 0 {
		failed = true
		fmt.Fprintln(w, "New static analysis findings")
		for _, f := range newStatic {
			line := formatFinding(f)
			fmt.Fprintln(w, plainLine(line))
			findings = append(findings, line)
		}
		fmt.Fprintln(w)
	} else if len(in.Findings) > 0 {
		fmt.Fprintf(w, "Static analysis: %d existing finding(s), none new.\n\n", len(in.Findings))
	}
	for _, note := range in.AnalyzeSkipped {
		fmt.Fprintln(w, plainLine(note))
	}
	if len(in.AnalyzeSkipped) > 0 {
		fmt.Fprintln(w)
	}

	fmt.Fprintln(w, "Base vs head")
	pkgWidth, nameWidth := len("package"), len("benchmark")
	for _, c := range cmps {
		pkgWidth, nameWidth = max(pkgWidth, len(c.Package)), max(nameWidth, len(c.Name))
	}
	row := func(cells ...any) {
		format := fmt.Sprintf("%%-%ds %%-%ds %%12s %%12s %%12s %%12s %%s", pkgWidth, nameWidth)
		fmt.Fprintln(w, plainLine(fmt.Sprintf(format, cells...)))
	}
	row("package", "benchmark", "allocs base", "allocs head", "B/op base", "B/op head", "status")
	for _, c := range cmps {
		status := c.Status
		if c.Failed() {
			status = "regressed"
		} else if c.Noisy() {
			status = "noisy"
		}
		row(c.Package, c.Name,
			metricCell(c.Status, c.Allocs.Base, c.Status != "added"),
			metricCell(c.Status, c.Allocs.Head, c.Status != "removed"),
			metricCell(c.Status, c.Bytes.Base, c.Status != "added"),
			metricCell(c.Status, c.Bytes.Head, c.Status != "removed"),
			status)
	}
	if len(cmps) == 0 {
		fmt.Fprintln(w, "(no benchmarks on base or head)")
	}
	fmt.Fprintln(w)

	if len(in.HeadLeaks) > 0 || len(in.BaseLeaks) > 0 {
		fmt.Fprintln(w, "Goroutine leftovers (after tests minus before)")
		width := len("package")
		for _, r := range slices.Concat(in.BaseLeaks, in.HeadLeaks) {
			width = max(width, len(r.Package))
		}
		fmt.Fprintf(w, "%-*s %10s %10s %s\n", width, "package", "base", "head", "status")
		seen := map[string]bool{}
		printLeakRow := func(pkg string) {
			if seen[pkg] {
				return
			}
			seen[pkg] = true
			b := leakByPkg(in.BaseLeaks, pkg)
			h := leakByPkg(in.HeadLeaks, pkg)
			status := "ok"
			if leakFailed(leaks, pkg) {
				status = "leaked"
			} else if h.Status == "skipped-testmain" || b.Status == "skipped-testmain" {
				status = "skipped TestMain"
			} else if h.Status == "" && b.Status == "" {
				status = "missing"
			} else if h.Status == "missing" {
				status = "not measured"
			}
			fmt.Fprintf(w, "%-*s %10s %10s %s\n", width, pkg, leakCell(b), leakCell(h), status)
		}
		for _, r := range in.BaseLeaks {
			printLeakRow(r.Package)
		}
		for _, r := range in.HeadLeaks {
			printLeakRow(r.Package)
		}
		fmt.Fprintln(w)
	}

	for _, note := range addedRemovedNotes(cmps) {
		fmt.Fprintln(w, plainLine(note))
	}
	for _, line := range noisyNotes(cmps) {
		fmt.Fprintln(w, plainLine(line))
	}
	for _, pkg := range in.SkippedLeak {
		fmt.Fprintf(w, "Leak check skipped for %s: package already has TestMain.\n", pkg)
	}
	for _, n := range in.Notes {
		fmt.Fprintf(w, "Not fully measured: %s: %s.\n", n.Package, n.Reason)
	}
	if len(cmps) > 0 || len(in.SkippedLeak) > 0 || len(in.Notes) > 0 {
		fmt.Fprintln(w)
	}

	if failed {
		for _, hint := range fixHints(cmps, leaks, in.Findings) {
			fmt.Fprintln(w, "Fix hint: "+hint)
		}
		fmt.Fprintln(w)
	}

	// Annotations must sit near the end of the log. Checks reads only the last 1 MiB
	// and shows at most 50 annotations.
	nAnn := 0
	emit := func(file string, line int, title, msg string) {
		if nAnn >= 50 || file == "" {
			return
		}
		if line <= 0 {
			line = 1
		}
		fmt.Fprintf(w, "::error file=%s,line=%d,title=%s::%s\n",
			annotationProperty.Replace(file), line, annotationProperty.Replace(title), annotationData.Replace(msg))
		nAnn++
	}
	for _, c := range cmps {
		if c.Status != "compared" || !c.Failed() {
			continue
		}
		if c.Allocs.Failed {
			emit(c.File, c.Line, "AllocWatch", RegressionLine(c, c.Allocs))
		}
		if c.Bytes.Failed {
			emit(c.File, c.Line, "AllocWatch", RegressionLine(c, c.Bytes))
		}
	}
	for _, leak := range leaks {
		msg := fmt.Sprintf("%s leftover goroutines %d -> %d", leak.Package, leak.BaseDelta, leak.HeadDelta)
		emit(leak.File, leak.Line, "AllocWatch leak", msg)
	}
	for _, f := range newStatic {
		emit(f.File, f.Line, "AllocWatch "+f.Analyzer, formatFinding(f))
	}

	fmt.Fprintln(w, "::sandbox-summary::")
	if failed {
		fmt.Fprintf(w, "### AllocWatch: %d regression(s)\n\n", len(findings))
		rows := make([]string, len(findings))
		for i, line := range findings {
			rows[i] = codeSpan(line)
		}
		writeRows(w, rows)
		fmt.Fprintln(w)
		var fix []string
		if slices.ContainsFunc(cmps, BenchCompare.Failed) {
			fix = append(fix, "the extra allocations")
		}
		if len(leaks) > 0 {
			fix = append(fix, "the leaked goroutines")
		}
		if len(newStatic) > 0 {
			fix = append(fix, "the new static analysis findings")
		}
		fmt.Fprintf(w, "Fix %s, then push again.\n", sentenceList(fix))
	} else if broken {
		fmt.Fprintln(w, "### AllocWatch: could not finish")
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Some benchmarks work on base and not on this change, so AllocWatch cannot compare them.")
	} else {
		fmt.Fprintln(w, "### AllocWatch: passed")
		fmt.Fprintln(w)
		fmt.Fprintln(w, strings.Join(in.passLines(cmps), " "))
	}
	var unmeasured, unanalyzed []string
	for _, n := range in.Notes {
		unmeasured = append(unmeasured, codeSpan(n.Package)+": "+markdownText(n.Reason))
	}
	for _, pkg := range in.SkippedLeak {
		unmeasured = append(unmeasured, codeSpan(pkg)+": leak check skipped: the package has its own TestMain")
	}
	for _, note := range in.AnalyzeSkipped {
		unanalyzed = append(unanalyzed, markdownText(strings.TrimPrefix(note, "Skipped: ")))
	}
	writeList(w, "Not fully measured:", unmeasured)
	writeList(w, "Not fully analyzed:", unanalyzed)
	fmt.Fprintln(w, "::end-sandbox-summary::")
	return failed, nil
}

func formatFinding(f Finding) string {
	place := f.File
	if f.Line > 0 && place != "" {
		place = fmt.Sprintf("%s:%d", f.File, f.Line)
	}
	if place == "" {
		place = f.Analyzer
	}
	rule := f.Rule
	if rule == "" {
		rule = f.Analyzer
	}
	return fmt.Sprintf("%s %s %s: %s", place, f.Analyzer, rule, f.Message)
}

func metricCell(status string, v float64, show bool) string {
	if !show {
		return "-"
	}
	return formatNumber(v)
}

func leakCell(r LeakResult) string {
	if r.Status == "measured" {
		return fmt.Sprintf("%d", r.Delta)
	}
	if r.Status == "skipped-testmain" {
		return "skip"
	}
	return "-"
}

func leakByPkg(rows []LeakResult, pkg string) LeakResult {
	for _, r := range rows {
		if r.Package == pkg {
			return r
		}
	}
	return LeakResult{}
}

func leakFailed(findings []LeakFinding, pkg string) bool {
	for _, f := range findings {
		if f.Package == pkg {
			return true
		}
	}
	return false
}

func addedRemovedNotes(cmps []BenchCompare) []string {
	var notes []string
	for _, c := range cmps {
		switch c.Status {
		case "added":
			notes = append(notes, fmt.Sprintf("Added benchmark %s %s (no base result to compare).", c.Package, c.Name))
		case "removed":
			notes = append(notes, fmt.Sprintf("No head result for %s %s: it was removed or skipped (not treated as a regression).", c.Package, c.Name))
		}
	}
	return notes
}

func noisyNotes(cmps []BenchCompare) []string {
	var notes []string
	for _, c := range cmps {
		if !c.Noisy() {
			continue
		}
		if c.Samples < minSamples {
			notes = append(notes, fmt.Sprintf("Unconfirmed rise in %s %s: too few samples to call it a regression (allocs/op %s -> %s, B/op %s -> %s).",
				c.Package, c.Name, formatNumber(c.Allocs.Base), formatNumber(c.Allocs.Head), formatNumber(c.Bytes.Base), formatNumber(c.Bytes.Head)))
			continue
		}
		for _, ch := range []MetricChange{c.Allocs, c.Bytes} {
			if ch.Unsettled {
				notes = append(notes, fmt.Sprintf("Noisy benchmark %s %s: %s varies too much between runs to call it a regression (%s).",
					c.Package, c.Name, ch.Metric, ch.Spread))
			}
		}
	}
	return notes
}

// loadNotes reads the packages the runner could not measure, one per line:
// import path, kind, reason.
func loadNotes(path string) ([]Note, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []Note
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			return nil, fmt.Errorf("bad note line %q", line)
		}
		out = append(out, Note{Package: parts[0], Kind: parts[1], Reason: parts[2]})
	}
	return out, nil
}

func loadBenchFile(path string, procs int) ([]BenchRun, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseBenchOutput(f, procs)
}

func loadLeakFile(path string) ([]LeakResult, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []LeakResult
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 4 {
			return nil, fmt.Errorf("bad leak line %q", line)
		}
		delta := 0
		if parts[3] == "measured" {
			if _, err := fmt.Sscanf(parts[2], "%d", &delta); err != nil {
				return nil, fmt.Errorf("bad leak delta in %q", line)
			}
		}
		row := LeakResult{Package: parts[0], Dir: parts[1], Delta: delta, Status: parts[3]}
		if len(parts) > 4 {
			if err := json.Unmarshal([]byte(parts[4]), &row.Sites); err != nil {
				return nil, fmt.Errorf("bad leak sites in %q", line)
			}
		}
		out = append(out, row)
	}
	return out, nil
}
