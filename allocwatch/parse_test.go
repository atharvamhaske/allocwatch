package main

import (
	"slices"
	"strings"
	"testing"
)

func TestParseBenchOutputCountAndMedianInputs(t *testing.T) {
	in := `
goos: linux
goarch: amd64
pkg: example.com/demo
cpu: fake
BenchmarkEncode-8   	 1000000	      1100 ns/op	     240 B/op	       3 allocs/op
BenchmarkEncode-8   	 1000000	      1200 ns/op	     256 B/op	       3 allocs/op
BenchmarkEncode-8   	  900000	      1300 ns/op	     250 B/op	       4 allocs/op
BenchmarkCopy-8     	  500000	      2000 ns/op	     8.50 MB/s	    1024 B/op	      12 allocs/op
PASS
ok  	example.com/demo	1.234s
`
	runs, err := ParseBenchOutput(strings.NewReader(in), 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 {
		t.Fatalf("got %d runs, want 2", len(runs))
	}
	if runs[0].Name != "BenchmarkEncode" || runs[0].Package != "example.com/demo" {
		t.Fatalf("unexpected first run: %+v", runs[0])
	}
	if len(runs[0].Samples) != 3 {
		t.Fatalf("got %d samples, want 3", len(runs[0].Samples))
	}
	if got := median(samplesAllocs(runs[0].Samples)); got != 3 {
		t.Fatalf("median allocs = %v, want 3", got)
	}
	if got := median(samplesBytes(runs[0].Samples)); got != 250 {
		t.Fatalf("median bytes = %v, want 250", got)
	}
	if runs[1].Name != "BenchmarkCopy" || runs[1].Samples[0].Allocs != 12 || runs[1].Samples[0].Bytes != 1024 {
		t.Fatalf("unexpected second run: %+v", runs[1])
	}
}

func TestParseSubBenchmarkAndEvenMedian(t *testing.T) {
	in := `
pkg: example.com/demo
BenchmarkEncode/json-8   	 100	 10 ns/op	 80 B/op	 2 allocs/op
BenchmarkEncode/json-8   	 100	 11 ns/op	 90 B/op	 4 allocs/op
`
	runs, err := ParseBenchOutput(strings.NewReader(in), 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Name != "BenchmarkEncode/json" {
		t.Fatalf("got %+v", runs)
	}
	if got := median(samplesAllocs(runs[0].Samples)); got != 3 {
		t.Fatalf("even median = %v, want 3", got)
	}
}

func TestParseIgnoresLinesWithoutBenchmem(t *testing.T) {
	in := `
pkg: example.com/demo
BenchmarkEncode-8   	 1000000	      1100 ns/op
PASS
`
	runs, err := ParseBenchOutput(strings.NewReader(in), 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Fatalf("expected no parsed runs, got %+v", runs)
	}
}

func TestParseRejectsBenchmarkBeforePackage(t *testing.T) {
	in := "BenchmarkEncode-8   	 100	 10 ns/op	 80 B/op	 2 allocs/op\n"
	_, err := ParseBenchOutput(strings.NewReader(in), 8)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestStripProcs(t *testing.T) {
	cases := []struct {
		in    string
		procs int
		want  string
	}{
		{"BenchmarkEncode-8", 8, "BenchmarkEncode"},
		{"BenchmarkEncode/json-16", 16, "BenchmarkEncode/json"},
		{"BenchmarkEncode", 8, "BenchmarkEncode"},
		{"Benchmark-Foo-8", 8, "Benchmark-Foo"},
		{"BenchmarkCopy/size-1024-4", 4, "BenchmarkCopy/size-1024"},
		// go test adds no suffix on one CPU, so these numbers are real names.
		{"BenchmarkCopy/size-1024", 1, "BenchmarkCopy/size-1024"},
		{"BenchmarkCopy/size-1", 1, "BenchmarkCopy/size-1"},
	}
	for _, c := range cases {
		if got := stripProcs(c.in, c.procs); got != c.want {
			t.Errorf("stripProcs(%q, %d) = %q, want %q", c.in, c.procs, got, c.want)
		}
	}
}

func TestMedianEmptyAndSingle(t *testing.T) {
	if median(nil) != 0 {
		t.Fatal("empty median should be 0")
	}
	if median([]float64{7}) != 7 {
		t.Fatal("single value median")
	}
}

func TestParseBenchmarksThatPrint(t *testing.T) {
	const numbers = "     500\t      2314 ns/op\t     512 B/op\t       3 allocs/op\n"
	big := strings.TrimSpace(strings.Replace(numbers, "500", "1000000000", 1))
	for name, in := range map[string]string{
		"plain":                "BenchmarkEncode-8 \t" + numbers,
		"on lines of its own":  "BenchmarkEncode-8 \tstarting\nBenchmarks are fun\nstill going\n" + numbers,
		"without a newline":    "BenchmarkEncode-8 \tstarting starting" + numbers,
		"megabytes at a time":  "BenchmarkEncode-8 \t" + strings.Repeat("x", 3<<20) + "\n" + numbers,
		"up against the count": "BenchmarkEncode-8 \t....." + big + "\n",
		"numbers of its own":   "BenchmarkEncode-8 \ttook 12 ns/op\n" + numbers,
		"an unfinished result": "BenchmarkLost-8 \t\nBenchmarkEncode-8 \t" + numbers,
	} {
		runs, err := ParseBenchOutput(strings.NewReader("pkg: example.com/demo\n"+in), 8)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(runs) != 1 || runs[0].Name != "BenchmarkEncode" || len(runs[0].Samples) != 1 ||
			runs[0].Samples[0].Allocs != 3 || runs[0].Samples[0].Bytes != 512 || runs[0].Samples[0].Iterations < 500 {
			t.Errorf("%s: got %+v", name, runs)
		}
	}
}

func TestParseIgnoresNumbersThatAreNotFinite(t *testing.T) {
	in := "pkg: example.com/demo\nBenchmarkEncode-8 \t 500\t NaN ns/op\t 512 B/op\t 3 allocs/op\n" +
		"BenchmarkEncode-8 \t 500\t 7 ns/op\t NaN B/op\t 3 allocs/op\n"
	runs, err := ParseBenchOutput(strings.NewReader(in), 8)
	if err != nil || len(runs) != 1 || !slices.Equal(runs[0].Samples, []Sample{{Iterations: 500, Allocs: 3, Bytes: 512}}) {
		t.Errorf("got %+v, %v", runs, err)
	}
}

func TestFailures(t *testing.T) {
	head := "BenchmarkOk-4   \t 10\t 5 ns/op\t 0 B/op\t 0 allocs/op\n" +
		"BenchmarkA/x-4 \t--- FAIL: BenchmarkA/x-4\n    a_test.go:9: no\n--- FAIL: BenchmarkA\n--- FAIL: BenchmarkNew\n--- FAIL: BenchmarkSize-1024-4\n--- FAIL: BenchmarkBoth\n"
	base := "pkg: example.com/app\nBenchmarkA/x-4   \t 10\t 5 ns/op\t 0 B/op\t 0 allocs/op\n" +
		"BenchmarkSize-1024-4   \t 10\t 5 ns/op\t 0 B/op\t 0 allocs/op\nBenchmarkCrash/y-4 \t 10\t 5 ns/op\t 0 B/op\t 0 allocs/op\n--- FAIL: BenchmarkBoth-4\n"
	got, err := failures([]byte(head), []byte(base), "BenchmarkCrash", "BenchmarkNever", 4)
	want := []Failure{{"BenchmarkA/x", "finished"}, {"BenchmarkNew", "absent"}, {"BenchmarkSize-1024", "finished"}, {"BenchmarkBoth", "failed"}, {"BenchmarkCrash", "finished"}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v, %v, want %v", got, err, want)
	}
	if got, _ := failures(nil, []byte(base), "BenchmarkCrash", "BenchmarkCrash", 4); len(got) != 1 || got[0].Base != "failed" {
		t.Errorf("it crashed on both sides: %v", got)
	}
}

func TestParseKeepsThePackageWhenABenchmarkPrintsOne(t *testing.T) {
	in := "pkg: example.com/demo\nBenchmarkEncode-8 \t\n  pkg: other\n     500\t      2314 ns/op\t     512 B/op\t       3 allocs/op\n"
	runs, err := ParseBenchOutput(strings.NewReader(in), 8)
	if err != nil || len(runs) != 1 || runs[0].Package != "example.com/demo" {
		t.Errorf("got %+v, %v", runs, err)
	}
}
