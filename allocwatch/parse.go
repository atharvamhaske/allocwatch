package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Sample is one -benchmem measurement from go test output.
// Ns is shown in reports and is never used as a gate.
type Sample struct {
	Iterations int
	Allocs     float64
	Bytes      float64
	Ns         float64
}

// BenchRun holds every sample seen for one benchmark in one package.
type BenchRun struct {
	Package string
	Name    string
	Samples []Sample
}

func (b BenchRun) Key() string {
	return b.Package + "\t" + b.Name
}

// resultPart finds the numbers of a result line. A benchmark that prints or
// logs puts its own text between the name and these numbers, and a count of ten
// digits has no space in front.
var resultPart = regexp.MustCompile(`(?:^|\D)(\d+\s+[\d.]+ ns/op\s.*)$`)

// namePart finds the name go test prints before it runs a benchmark. The tab
// tells it apart from text of the benchmark that starts with the same word.
var namePart = regexp.MustCompile(`^(Benchmark\S*) *\t`)

var failPart = regexp.MustCompile(`--- FAIL: (Benchmark\S*)`)

// Failure is a benchmark that failed on head, and what base says about it.
type Failure struct {
	Name string
	Base string // finished, failed, or absent
}

// failures lists the benchmarks that failed in the head output. headCrash and
// baseCrash are the top level benchmarks that ended the program, or empty. go prints
// no FAIL line for those.
// go also marks the parents of a failed benchmark as failed. Those are left out.
func failures(head, base []byte, headCrash, baseCrash string, procs int) ([]Failure, error) {
	onHead, onBase := failedNames(head, procs), failedNames(base, procs)
	if headCrash != "" {
		onHead = append(onHead, headCrash)
	}
	if baseCrash != "" {
		onBase = append(onBase, baseCrash)
	}
	runs, err := ParseBenchOutput(io.MultiReader(strings.NewReader("pkg: base\n"), bytes.NewReader(base)), procs)
	if err != nil {
		return nil, err
	}
	covers := func(name string) func(string) bool {
		return func(other string) bool { return other == name || strings.HasPrefix(other, name+"/") }
	}
	var out []Failure
	for _, name := range onHead {
		row := Failure{Name: name, Base: "absent"}
		if slices.ContainsFunc(onBase, covers(name)) {
			row.Base = "failed"
		} else if slices.ContainsFunc(runs, func(r BenchRun) bool { return covers(name)(r.Name) }) {
			row.Base = "finished"
		}
		out = append(out, row)
	}
	return out, nil
}

func failedNames(out []byte, procs int) []string {
	var all []string
	for _, m := range failPart.FindAllSubmatch(out, -1) {
		if name := stripProcs(string(m[1]), procs); !slices.Contains(all, name) {
			all = append(all, name)
		}
	}
	return slices.DeleteFunc(slices.Clone(all), func(name string) bool {
		return slices.ContainsFunc(all, func(other string) bool { return strings.HasPrefix(other, name+"/") })
	})
}

// ParseBenchOutput reads `go test -bench -benchmem` text. procs is the
// GOMAXPROCS the benchmarks ran with, which go test adds to every name.
// It ignores timing lines that do not carry allocs/op and B/op.
func ParseBenchOutput(r io.Reader, procs int) ([]BenchRun, error) {
	sc := bufio.NewScanner(r)
	// Result lines are short, but a benchmark can print megabytes without a
	// newline in front of one.
	sc.Buffer(make([]byte, 0, 64*1024), 64<<20)

	pkg := ""
	pending := ""
	order := []string{}
	byKey := map[string]*BenchRun{}

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		// Only the runner writes this at the start of a line. A benchmark can print
		// one with spaces in front.
		if strings.HasPrefix(sc.Text(), "pkg: ") {
			pkg = strings.TrimSpace(strings.TrimPrefix(line, "pkg: "))
			pending = ""
			continue
		}
		name, sample, ok := parseBenchLine(line)
		if !ok {
			if m := namePart.FindStringSubmatch(sc.Text()); m != nil {
				pending = m[1]
			}
			m := resultPart.FindStringSubmatch(line)
			if pending == "" || m == nil {
				continue
			}
			if name, sample, ok = parseBenchLine(pending + " " + m[1]); !ok {
				continue
			}
		}
		pending = ""
		name = stripProcs(name, procs)
		if pkg == "" {
			return nil, fmt.Errorf("benchmark %s appeared before a package name", name)
		}
		key := pkg + "\t" + name
		run, exists := byKey[key]
		if !exists {
			run = &BenchRun{Package: pkg, Name: name}
			byKey[key] = run
			order = append(order, key)
		}
		run.Samples = append(run.Samples, sample)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	out := make([]BenchRun, 0, len(order))
	for _, key := range order {
		out = append(out, *byKey[key])
	}
	return out, nil
}

func parseBenchLine(line string) (string, Sample, bool) {
	fields := strings.Fields(line)
	if len(fields) < 4 {
		return "", Sample{}, false
	}
	rawName := fields[0]
	if !strings.HasPrefix(rawName, "Benchmark") {
		return "", Sample{}, false
	}
	// The iteration count is the second field and must be an integer.
	iterations, err := strconv.Atoi(fields[1])
	if err != nil {
		return "", Sample{}, false
	}

	sample := Sample{Iterations: iterations}
	var sawAllocs, sawBytes bool
	for i := 2; i < len(fields); i++ {
		switch fields[i] {
		case "allocs/op":
			v, err := strconv.ParseFloat(fields[i-1], 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return "", Sample{}, false
			}
			sample.Allocs = v
			sawAllocs = true
		case "B/op":
			v, err := strconv.ParseFloat(fields[i-1], 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return "", Sample{}, false
			}
			sample.Bytes = v
			sawBytes = true
		case "ns/op":
			v, err := strconv.ParseFloat(fields[i-1], 64)
			if err != nil {
				return "", Sample{}, false
			}
			// b.ReportMetric can set NaN. JSON has no such number, and this one is
			// only for show.
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				sample.Ns = v
			}
		}
	}
	if !sawAllocs || !sawBytes {
		return "", Sample{}, false
	}
	return rawName, sample, true
}

// stripProcs removes the -N GOMAXPROCS suffix that go test adds when N is not 1.
// Any other number is part of the name: size-128 and size-1024 are two benchmarks.
func stripProcs(name string, procs int) string {
	if procs <= 1 {
		return name
	}
	return strings.TrimSuffix(name, "-"+strconv.Itoa(procs))
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	cp := append([]float64(nil), values...)
	// Insertion sort is enough: -count is small.
	for i := 1; i < len(cp); i++ {
		j := i
		for j > 0 && cp[j] < cp[j-1] {
			cp[j], cp[j-1] = cp[j-1], cp[j]
			j--
		}
	}
	n := len(cp)
	if n%2 == 1 {
		return cp[n/2]
	}
	return (cp[n/2-1] + cp[n/2]) / 2
}

func samplesAllocs(samples []Sample) []float64 {
	out := make([]float64, len(samples))
	for i, s := range samples {
		out[i] = s.Allocs
	}
	return out
}

func samplesBytes(samples []Sample) []float64 {
	out := make([]float64, len(samples))
	for i, s := range samples {
		out[i] = s.Bytes
	}
	return out
}

func samplesNs(samples []Sample) []float64 {
	out := make([]float64, len(samples))
	for i, s := range samples {
		out[i] = s.Ns
	}
	return out
}
