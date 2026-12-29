package main

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Sample is one -benchmem measurement from go test output.
// Ns is shown in reports and is never used as a gate.
type Sample struct {
	Allocs float64
	Bytes  float64
	Ns     float64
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

// ParseBenchOutput reads `go test -bench -benchmem -count=N` text.
// It ignores timing lines that do not carry allocs/op and B/op.
func ParseBenchOutput(r io.Reader) ([]BenchRun, error) {
	sc := bufio.NewScanner(r)
	// Benchmark lines are short. A large buffer still protects against
	// unexpected compiler or test output mixed into the file.
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	pkg := ""
	order := []string{}
	byKey := map[string]*BenchRun{}

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "pkg: ") {
			pkg = strings.TrimSpace(strings.TrimPrefix(line, "pkg: "))
			continue
		}
		if p, ok := packageFromResultLine(line); ok {
			pkg = p
			continue
		}
		name, sample, ok := parseBenchLine(line)
		if !ok {
			continue
		}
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

func packageFromResultLine(line string) (string, bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return "", false
	}
	switch fields[0] {
	case "ok", "FAIL", "?":
		return fields[1], true
	default:
		return "", false
	}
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
	if _, err := strconv.Atoi(fields[1]); err != nil {
		return "", Sample{}, false
	}

	var sample Sample
	var sawAllocs, sawBytes bool
	for i := 2; i < len(fields); i++ {
		switch fields[i] {
		case "allocs/op":
			v, err := strconv.ParseFloat(fields[i-1], 64)
			if err != nil {
				return "", Sample{}, false
			}
			sample.Allocs = v
			sawAllocs = true
		case "B/op":
			v, err := strconv.ParseFloat(fields[i-1], 64)
			if err != nil {
				return "", Sample{}, false
			}
			sample.Bytes = v
			sawBytes = true
		case "ns/op":
			v, err := strconv.ParseFloat(fields[i-1], 64)
			if err != nil {
				return "", Sample{}, false
			}
			sample.Ns = v
		}
	}
	if !sawAllocs || !sawBytes {
		return "", Sample{}, false
	}
	return stripCPUSuffix(rawName), sample, true
}

// stripCPUSuffix removes the -N GOMAXPROCS suffix that go test adds.
// Sub-benchmark names keep their slash path: BenchmarkFoo/bar-8 -> BenchmarkFoo/bar.
func stripCPUSuffix(name string) string {
	i := strings.LastIndex(name, "-")
	if i <= 0 || i == len(name)-1 {
		return name
	}
	for _, c := range name[i+1:] {
		if c < '0' || c > '9' {
			return name
		}
	}
	return name[:i]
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
