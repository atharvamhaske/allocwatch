package main

import (
	"fmt"
	"io"
	"os"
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
	Findings       []Finding
	AnalyzeSkipped []string
}

// WriteReport prints regression lines, a table, hints, annotations and a
// Checks summary. It returns true when the check should fail.
func WriteReport(w io.Writer, in ReportInput) (bool, error) {
	locs, err := FindBenchmarks(in.Root)
	if err != nil {
		return false, err
	}
	cmps := CompareRuns(in.BaseBench, in.HeadBench, in.Thresholds)
	for i := range cmps {
		if loc, ok := lookupLoc(locs, cmps[i].Package, cmps[i].Name); ok {
			cmps[i].File = loc.File
			cmps[i].Line = loc.Line
		}
	}
	leaks := CompareLeaks(in.BaseLeaks, in.HeadLeaks, in.LeakSlack)
	for i := range leaks {
		file, line := findGoStmt(in.Root, leaks[i].Dir)
		leaks[i].File = file
		leaks[i].Line = line
	}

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
			fmt.Fprintln(w, line)
			findings = append(findings, line)
		}
		if c.Bytes.Failed {
			line := RegressionLine(c, c.Bytes)
			fmt.Fprintln(w, line)
			findings = append(findings, line)
		}
	}
	for _, leak := range leaks {
		failed = true
		line := fmt.Sprintf("%s:%d %s leftover goroutines %d -> %d",
			leak.File, leak.Line, leak.Package, leak.BaseDelta, leak.HeadDelta)
		fmt.Fprintln(w, line)
		findings = append(findings, line)
	}

	if len(findings) == 0 {
		fmt.Fprintln(w, "No allocation or goroutine regression.")
	}
	fmt.Fprintln(w)

	newStatic := newFindings(in.Findings)
	if len(newStatic) > 0 {
		failed = true
		fmt.Fprintln(w, "New static analysis findings")
		for _, f := range newStatic {
			line := formatFinding(f)
			fmt.Fprintln(w, line)
			findings = append(findings, line)
		}
		fmt.Fprintln(w)
	} else if len(in.Findings) > 0 {
		fmt.Fprintf(w, "Static analysis: %d existing finding(s), none new.\n\n", len(in.Findings))
	}
	for _, note := range in.AnalyzeSkipped {
		fmt.Fprintln(w, note)
	}
	if len(in.AnalyzeSkipped) > 0 {
		fmt.Fprintln(w)
	}

	fmt.Fprintln(w, "Base vs head")
	fmt.Fprintf(w, "%-40s %-28s %12s %12s %12s %12s %s\n",
		"package", "benchmark", "allocs base", "allocs head", "B/op base", "B/op head", "status")
	for _, c := range cmps {
		status := c.Status
		if c.Failed() {
			status = "regressed"
		} else if c.Noisy() {
			status = "noisy"
		}
		fmt.Fprintf(w, "%-40s %-28s %12s %12s %12s %12s %s\n",
			trimField(c.Package, 40),
			trimField(c.Name, 28),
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
		fmt.Fprintf(w, "%-40s %10s %10s %s\n", "package", "base", "head", "status")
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
			}
			fmt.Fprintf(w, "%-40s %10s %10s %s\n",
				trimField(pkg, 40), leakCell(b), leakCell(h), status)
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
		fmt.Fprintln(w, note)
	}
	for _, line := range noisyNotes(cmps) {
		fmt.Fprintln(w, line)
	}
	for _, pkg := range in.SkippedLeak {
		fmt.Fprintf(w, "Leak check skipped for %s: package already has TestMain.\n", pkg)
	}
	if len(cmps) > 0 || len(in.SkippedLeak) > 0 {
		fmt.Fprintln(w)
	}

	if failed {
		fmt.Fprintln(w, "Fix hint: open the listed benchmark and look for new allocations on that path.")
		fmt.Fprintln(w, "Common causes are fmt.Sprintf, extra slice or string copies, a dropped sync.Pool,")
		fmt.Fprintln(w, "or a bytes/string conversion inside a loop. Reuse buffers and rerun with -benchmem.")
		fmt.Fprintln(w, "For a goroutine leak, close servers and channels, and wait for every goroutine the test starts.")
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
		fmt.Fprintf(w, "::error file=%s,line=%d,title=%s::%s\n", sanitizeAnnotation(file), line, title, sanitizeAnnotation(msg))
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
		for _, line := range findings {
			fmt.Fprintf(w, "- `%s`\n", line)
		}
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Fix the extra allocations, the leaked goroutine, or the new static analysis finding, then push again.")
	} else {
		fmt.Fprintln(w, "### AllocWatch: passed")
		fmt.Fprintln(w)
		fmt.Fprintln(w, "No benchmark rose past the allocation threshold, no new goroutine leak was found, and static analysis found nothing new.")
	}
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
			notes = append(notes, fmt.Sprintf("Removed benchmark %s %s (not treated as a regression).", c.Package, c.Name))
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
		for _, ch := range []MetricChange{c.Allocs, c.Bytes} {
			if ch.Unsettled {
				notes = append(notes, fmt.Sprintf("Noisy benchmark %s %s: %s varies too much between runs to call it a regression (%s).",
					c.Package, c.Name, ch.Metric, ch.Spread))
			}
		}
	}
	return notes
}

func trimField(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 3 {
		return s[:n]
	}
	return s[:n-3] + "..."
}

func sanitizeAnnotation(msg string) string {
	msg = strings.ReplaceAll(msg, "\n", " ")
	msg = strings.ReplaceAll(msg, "\r", " ")
	return msg
}

func loadBenchFile(path string, procs int) ([]BenchRun, error) {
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
		out = append(out, LeakResult{
			Package: parts[0],
			Dir:     parts[1],
			Delta:   delta,
			Status:  parts[3],
		})
	}
	return out, nil
}
