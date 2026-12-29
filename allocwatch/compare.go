package main

import (
	"fmt"
	"math"
	"strings"
)

// Thresholds control when a rise counts as a regression.
// A metric fails only when the rise is larger than MinAbs and, when the
// base value is above zero, also larger than Pct percent.
type Thresholds struct {
	AllocsPct    float64
	AllocsMinAbs float64
	BytesPct     float64
	BytesMinAbs  float64
}

func DefaultThresholds() Thresholds {
	return Thresholds{
		AllocsPct:    10,
		AllocsMinAbs: 1,
		BytesPct:     10,
		BytesMinAbs:  64,
	}
}

// MetricChange is one compared metric for one benchmark.
type MetricChange struct {
	Metric   string
	Base     float64
	Head     float64
	Delta    float64
	Pct      float64
	PctKnown bool
	Failed   bool
}

// BenchCompare is the base vs head result for one benchmark.
type BenchCompare struct {
	Package string
	Name    string
	File    string
	Line    int
	Allocs  MetricChange
	Bytes   MetricChange
	Ns      MetricChange
	Status  string // compared, added, removed, missing-head
}

func (c BenchCompare) Failed() bool {
	return c.Allocs.Failed || c.Bytes.Failed
}

func compareMetric(metric string, base, head, pct, minAbs float64) MetricChange {
	ch := MetricChange{
		Metric: metric,
		Base:   base,
		Head:   head,
		Delta:  head - base,
	}
	if base > 0 {
		ch.Pct = (ch.Delta / base) * 100
		ch.PctKnown = true
	}
	if head <= base {
		return ch
	}
	if ch.Delta < minAbs {
		return ch
	}
	if base == 0 {
		ch.Failed = true
		return ch
	}
	if ch.Pct > pct {
		ch.Failed = true
	}
	return ch
}

// CompareRuns matches benchmarks by package and name.
// Added and removed benchmarks are reported and do not fail the check.
func CompareRuns(base, head []BenchRun, th Thresholds) []BenchCompare {
	baseMap := map[string]BenchRun{}
	headMap := map[string]BenchRun{}
	order := []string{}
	seen := map[string]bool{}

	for _, r := range base {
		baseMap[r.Key()] = r
		if !seen[r.Key()] {
			order = append(order, r.Key())
			seen[r.Key()] = true
		}
	}
	for _, r := range head {
		headMap[r.Key()] = r
		if !seen[r.Key()] {
			order = append(order, r.Key())
			seen[r.Key()] = true
		}
	}

	out := make([]BenchCompare, 0, len(order))
	for _, key := range order {
		b, bok := baseMap[key]
		h, hok := headMap[key]
		switch {
		case bok && hok:
			cmp := BenchCompare{
				Package: h.Package,
				Name:    h.Name,
				Status:  "compared",
				Allocs: compareMetric("allocs/op",
					median(samplesAllocs(b.Samples)),
					median(samplesAllocs(h.Samples)),
					th.AllocsPct, th.AllocsMinAbs),
				Bytes: compareMetric("B/op",
					median(samplesBytes(b.Samples)),
					median(samplesBytes(h.Samples)),
					th.BytesPct, th.BytesMinAbs),
				Ns: displayMetric("ns/op",
					median(samplesNs(b.Samples)),
					median(samplesNs(h.Samples))),
			}
			out = append(out, cmp)
		case hok:
			out = append(out, BenchCompare{
				Package: h.Package,
				Name:    h.Name,
				Status:  "added",
				Allocs:  MetricChange{Metric: "allocs/op", Head: median(samplesAllocs(h.Samples))},
				Bytes:   MetricChange{Metric: "B/op", Head: median(samplesBytes(h.Samples))},
				Ns:      MetricChange{Metric: "ns/op", Head: median(samplesNs(h.Samples))},
			})
		default:
			out = append(out, BenchCompare{
				Package: b.Package,
				Name:    b.Name,
				Status:  "removed",
				Allocs:  MetricChange{Metric: "allocs/op", Base: median(samplesAllocs(b.Samples))},
				Bytes:   MetricChange{Metric: "B/op", Base: median(samplesBytes(b.Samples))},
				Ns:      MetricChange{Metric: "ns/op", Base: median(samplesNs(b.Samples))},
			})
		}
	}
	return out
}

// displayMetric records a change without ever marking it failed.
// AllocWatch shows ns/op and does not gate on timing.
func displayMetric(metric string, base, head float64) MetricChange {
	ch := MetricChange{
		Metric: metric,
		Base:   base,
		Head:   head,
		Delta:  head - base,
	}
	if base > 0 {
		ch.Pct = (ch.Delta / base) * 100
		ch.PctKnown = true
	}
	return ch
}

func formatNumber(v float64) string {
	if math.Abs(v-math.Round(v)) < 1e-9 {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}

func formatPct(ch MetricChange) string {
	if !ch.PctKnown {
		if ch.Base == 0 && ch.Head > 0 {
			return "new"
		}
		return "n/a"
	}
	sign := "+"
	if ch.Pct < 0 {
		sign = ""
	}
	return fmt.Sprintf("%s%.0f%%", sign, math.Round(ch.Pct))
}

// RegressionLine is the one-line finding the check prints for a failed metric.
// Example: handler.go:42 BenchmarkEncode allocs/op 3 -> 11 (+267%)
func RegressionLine(c BenchCompare, ch MetricChange) string {
	loc := c.File
	if loc == "" {
		loc = c.Package
	}
	if c.Line > 0 {
		loc = fmt.Sprintf("%s:%d", loc, c.Line)
	}
	return fmt.Sprintf("%s %s %s %s -> %s (%s)",
		loc, c.Name, ch.Metric, formatNumber(ch.Base), formatNumber(ch.Head), formatPct(ch))
}

func parentBenchName(name string) string {
	if i := strings.Index(name, "/"); i >= 0 {
		return name[:i]
	}
	return name
}
