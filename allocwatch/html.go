package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed report.html.tmpl
var reportHTML string

// The page has no script. html/template escapes every report string for the
// place it lands in, and the page's own policy blocks anything that is not its
// inline style.
var reportTemplate = template.Must(template.New("report").Funcs(template.FuncMap{
	"headline":  headline,
	"short":     shortSHA,
	"num":       pageNumber,
	"change":    formatChange,
	"width":     barWidth,
	"place":     formatPlace,
	"when":      formatWhen,
	"words":     func(command string) []string { return strings.Split(command, " ") },
	"goVersion": func(v string) string { return strings.TrimPrefix(v, "go") },
	"https":     trustedURL,
	"plainURL":  httpsURL,
	"regressed": func(rows []BenchJS) []BenchJS {
		return keep(rows, func(r BenchJS) bool { return r.Verdict == "regressed" })
	},
	"leaked": func(rows []LeakJS) []LeakJS {
		return keep(rows, func(r LeakJS) bool { return r.Verdict == "leaked" })
	},
	"newFinding": func(rows []Finding) []Finding {
		return keep(rows, func(r Finding) bool { return r.Status == "new" })
	},
	"oldFinding": func(rows []Finding) []Finding {
		return keep(rows, func(r Finding) bool { return r.Status == "existing" })
	},
	"analyzerNotes": analyzerNotes,
	"unmeasured":    unmeasured,
	"named": func(name string, m MetricJS) any {
		return struct {
			Name string
			M    MetricJS
		}{name, m}
	},
	"label": func(verdict string) string {
		if verdict == "ok" {
			return "no change"
		}
		return verdict
	},
}).Parse(reportHTML))

// writeHTML writes the report as one file that opens without a network.
func writeHTML(path string, doc Document) error {
	if path == "" {
		return nil
	}
	var page bytes.Buffer
	if err := reportTemplate.Execute(&page, doc); err != nil {
		return err
	}
	return os.WriteFile(path, page.Bytes(), 0o644)
}

// analyzerNotes lists the analyzers that did not finish. Their notes name no
// package. A skipped run has one too, and the page already shows it on top.
func analyzerNotes(doc Document) []string {
	var out []string
	for _, row := range doc.Skipped {
		if doc.Verdict != "skipped" && row.Package == "" {
			out = append(out, row.Reason)
		}
	}
	return out
}

// unmeasured lists the packages with benchmarks that could not be compared. What the
// leak check skipped is in the goroutine list already.
func unmeasured(doc Document) []SkipJS {
	return keep(doc.Skipped, func(row SkipJS) bool {
		return row.Package != "" && !slices.ContainsFunc(doc.Leaks, func(l LeakJS) bool {
			return l.Package == row.Package && l.Reason == row.Reason
		})
	})
}

func keep[T any](rows []T, want func(T) bool) []T {
	var out []T
	for _, row := range rows {
		if want(row) {
			out = append(out, row)
		}
	}
	return out
}

// headline has one sentence for each kind of thing that went wrong.
func headline(doc Document) []string {
	switch doc.Verdict {
	case "skipped":
		return []string{"Nothing to compare."}
	case "pass":
		if !slices.ContainsFunc(doc.Benchmarks, func(r BenchJS) bool { return r.Verdict == "ok" }) {
			return []string{"Passed, with no benchmark to compare."}
		}
		return []string{"No allocation regression."}
	}
	var out []string
	if n := len(keep(doc.Benchmarks, func(r BenchJS) bool { return r.Verdict == "regressed" })); n == 1 {
		out = append(out, "1 benchmark regressed.")
	} else if n > 1 {
		out = append(out, fmt.Sprintf("%d benchmarks regressed.", n))
	}
	if n := len(keep(doc.Leaks, func(r LeakJS) bool { return r.Verdict == "leaked" })); n == 1 {
		out = append(out, "1 package leaks.")
	} else if n > 1 {
		out = append(out, fmt.Sprintf("%d packages leak.", n))
	}
	if n := len(keep(doc.Findings, func(r Finding) bool { return r.Status == "new" })); n == 1 {
		out = append(out, "1 new static analysis finding.")
	} else if n > 1 {
		out = append(out, fmt.Sprintf("%d new static analysis findings.", n))
	}
	return out
}

func shortSHA(sha string) string {
	if sha == "" {
		return "none"
	}
	return sha[:min(7, len(sha))]
}

// pageNumber groups thousands and keeps one decimal below 1,000.
func pageNumber(v any) string {
	var n float64
	switch v := v.(type) {
	case *float64:
		if v == nil {
			return "none"
		}
		n = *v
	case *int:
		if v == nil {
			return "none"
		}
		n = float64(*v)
	case float64:
		n = v
	case int:
		n = float64(v)
	}
	if math.Abs(n) < 1000 {
		return strconv.FormatFloat(math.Round(n*10)/10, 'f', -1, 64)
	}
	digits := strconv.FormatFloat(math.Abs(n), 'f', 0, 64)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	if n < 0 {
		return "-" + digits
	}
	return digits
}

// formatChange is the change from base to head, or empty when there is none.
func formatChange(m MetricJS) string {
	if m.Base == nil || m.Head == nil || *m.Base == *m.Head {
		return ""
	}
	if *m.Base == 0 {
		return "from zero"
	}
	pct := (*m.Head - *m.Base) / *m.Base * 100
	switch {
	case math.Abs(pct) >= 1:
		return fmt.Sprintf("%+.0f%%", pct)
	case pct > 0:
		return "up <1%"
	}
	return "down <1%"
}

// barWidth is the share of the larger side, in percent.
func barWidth(m MetricJS, side *float64) int {
	largest := 0.0
	for _, v := range []*float64{m.Base, m.Head} {
		if v != nil {
			largest = max(largest, *v)
		}
	}
	if side == nil || largest == 0 {
		return 0
	}
	return int(math.Round(*side / largest * 100))
}

func formatPlace(file string, line int) string {
	if line > 0 {
		return fmt.Sprintf("%s:%d", file, line)
	}
	return file
}

func formatWhen(stamp string) string {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return "unknown"
	}
	return t.UTC().Format("2 Jan 2006, 15:04 UTC")
}
