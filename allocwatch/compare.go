package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Thresholds control when a rise counts as a regression.
// A metric fails only when the rise is at least MinAbs and, when the base value
// is above zero, also larger than Pct percent. See compareMetric for noise.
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
	// Unsettled marks a rise past the threshold that could be noise. The runner
	// measures those benchmarks again.
	Unsettled bool
	// Spread describes the samples of an unsettled metric.
	Spread string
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
	Status  string // compared, added, removed
	Samples int    // on the side with fewer
}

func (c BenchCompare) Failed() bool {
	return c.Allocs.Failed || c.Bytes.Failed
}

// Noisy is true for a rise past the threshold that the samples do not back up.
func (c BenchCompare) Noisy() bool {
	return !c.Failed() && (c.Allocs.Unsettled || c.Bytes.Unsettled)
}

const (
	// A rise never fails on fewer samples than this. One sample is always steady.
	minSamples = 3
	// A rise that is not steady needs this many, which only the second
	// measurement provides at the default count.
	minNoisySamples = 6
	// A rise is steady when the samples of each side stay within this share of it.
	maxSteadySpread = 0.05
	// Any other rise fails only when head is above base in this share of all
	// base and head sample pairs. With ten samples on each side, two runs of
	// the same code get there about once in a thousand tries.
	minRiseShare = 0.9
)

// compareMetric fails a metric when its median rises past the threshold and the
// samples agree. A benchmark that uses sync.Pool or spreads setup work over b.N
// can move its median a long way on unchanged code, so a rise that is not steady
// needs head to be above base in nearly every pair of samples.
func compareMetric(metric string, baseSamples, headSamples []float64, pct, minAbs float64) MetricChange {
	ch := displayMetric(metric, median(baseSamples), median(headSamples))
	// ch.Pct is rounded: 7 of 100 comes out above 7.
	if ch.Delta <= 0 || ch.Delta < minAbs || (ch.PctKnown && ch.Delta*100 <= pct*ch.Base) {
		return ch
	}
	spread := math.Max(
		slices.Max(baseSamples)-slices.Min(baseSamples),
		slices.Max(headSamples)-slices.Min(headSamples))
	samples := min(len(baseSamples), len(headSamples))
	steady := samples >= minSamples && spread <= maxSteadySpread*ch.Delta
	ch.Failed = steady || samples >= minNoisySamples && riseShare(baseSamples, headSamples) >= minRiseShare
	ch.Unsettled = !steady
	if ch.Unsettled {
		ch.Spread = fmt.Sprintf("base %s to %s, head %s to %s",
			formatNumber(slices.Min(baseSamples)), formatNumber(slices.Max(baseSamples)),
			formatNumber(slices.Min(headSamples)), formatNumber(slices.Max(headSamples)))
	}
	return ch
}

// fullRechecks drops a second measurement that was cut short and has too few samples
// to fail on. It would turn a rise that the first one did confirm into a pass.
func fullRechecks(first, recheck []BenchRun) []BenchRun {
	return slices.DeleteFunc(slices.Clone(recheck), func(r BenchRun) bool {
		if len(r.Samples) < minSamples {
			return true
		}
		at := slices.IndexFunc(first, func(b BenchRun) bool { return b.Key() == r.Key() })
		return at >= 0 && len(first[at].Samples) >= minNoisySamples && len(r.Samples) < minNoisySamples
	})
}

// riseShare is the share of base and head sample pairs where head is higher.
// A tie counts as half.
func riseShare(base, head []float64) float64 {
	wins := 0.0
	for _, b := range base {
		for _, h := range head {
			switch {
			case h > b:
				wins++
			case h == b:
				wins += 0.5
			}
		}
	}
	return wins / float64(len(base)*len(head))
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
				Samples: min(len(b.Samples), len(h.Samples)),
				Allocs: compareMetric("allocs/op",
					samplesAllocs(b.Samples),
					samplesAllocs(h.Samples),
					th.AllocsPct, th.AllocsMinAbs),
				Bytes: compareMetric("B/op",
					samplesBytes(b.Samples),
					samplesBytes(h.Samples),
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
