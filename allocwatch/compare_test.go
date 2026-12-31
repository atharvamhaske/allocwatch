package main

import (
	"flag"
	"path/filepath"
	"strings"
	"testing"
)

func run(pkg, name string, allocs, bytes float64) BenchRun {
	s := Sample{Allocs: allocs, Bytes: bytes}
	return BenchRun{Package: pkg, Name: name, Samples: []Sample{s, s, s}}
}

func TestCompareFailsWhenAllocsRisePastThreshold(t *testing.T) {
	base := []BenchRun{run("example.com/demo", "BenchmarkEncode", 3, 240)}
	head := []BenchRun{run("example.com/demo", "BenchmarkEncode", 11, 240)}
	got := CompareRuns(base, head, DefaultThresholds())
	if len(got) != 1 || !got[0].Allocs.Failed {
		t.Fatalf("expected allocs regression, got %+v", got)
	}
	if got[0].Bytes.Failed {
		t.Fatal("bytes should not fail")
	}
	line := RegressionLine(BenchCompare{
		Name:   "BenchmarkEncode",
		File:   "handler.go",
		Line:   42,
		Allocs: got[0].Allocs,
	}, got[0].Allocs)
	want := "handler.go:42 BenchmarkEncode allocs/op 3 -> 11 (+267%)"
	if line != want {
		t.Fatalf("line = %q, want %q", line, want)
	}
}

func TestCompareIgnoresTinyAbsoluteRise(t *testing.T) {
	// 3 -> 3.5 is more than 10 percent, but the default minimum rise is 1 alloc.
	base := []BenchRun{run("p", "BenchmarkTiny", 3, 100)}
	head := []BenchRun{run("p", "BenchmarkTiny", 3.5, 100)}
	got := CompareRuns(base, head, DefaultThresholds())
	if got[0].Failed() {
		t.Fatalf("tiny rise should be ignored: %+v", got[0])
	}
}

func TestCompareIgnoresSmallPercentRise(t *testing.T) {
	// +2 allocs on a base of 100 is only 2 percent.
	base := []BenchRun{run("p", "BenchmarkBig", 100, 8000)}
	head := []BenchRun{run("p", "BenchmarkBig", 102, 8000)}
	got := CompareRuns(base, head, DefaultThresholds())
	if got[0].Allocs.Failed {
		t.Fatalf("2 percent rise should pass: %+v", got[0].Allocs)
	}
}

func TestCompareBytesThreshold(t *testing.T) {
	base := []BenchRun{run("p", "BenchmarkBuf", 2, 128)}
	head := []BenchRun{run("p", "BenchmarkBuf", 2, 512)}
	got := CompareRuns(base, head, DefaultThresholds())
	if !got[0].Bytes.Failed {
		t.Fatalf("expected B/op regression, got %+v", got[0].Bytes)
	}
}

func TestCompareTinyBytesIgnored(t *testing.T) {
	base := []BenchRun{run("p", "BenchmarkBuf", 2, 100)}
	head := []BenchRun{run("p", "BenchmarkBuf", 2, 140)}
	got := CompareRuns(base, head, DefaultThresholds())
	if got[0].Bytes.Failed {
		t.Fatalf("40 byte rise should be ignored, got %+v", got[0].Bytes)
	}
}

func TestCompareZeroBaseFailsOnAbsoluteRise(t *testing.T) {
	base := []BenchRun{run("p", "BenchmarkZero", 0, 0)}
	head := []BenchRun{run("p", "BenchmarkZero", 2, 0)}
	got := CompareRuns(base, head, DefaultThresholds())
	if !got[0].Allocs.Failed {
		t.Fatal("rise from zero should fail once it clears the absolute floor")
	}
	if formatPct(got[0].Allocs) != "new" {
		t.Fatalf("percent = %s, want new", formatPct(got[0].Allocs))
	}
}

func TestCompareAddedAndRemovedDoNotFail(t *testing.T) {
	base := []BenchRun{run("p", "BenchmarkOld", 4, 64)}
	head := []BenchRun{run("p", "BenchmarkNew", 9, 128)}
	got := CompareRuns(base, head, DefaultThresholds())
	if len(got) != 2 {
		t.Fatalf("got %d rows", len(got))
	}
	for _, c := range got {
		if c.Failed() {
			t.Fatalf("added or removed benchmark failed: %+v", c)
		}
		if c.Status != "added" && c.Status != "removed" {
			t.Fatalf("unexpected status %s", c.Status)
		}
	}
}

func TestCompareImprovementPasses(t *testing.T) {
	base := []BenchRun{run("p", "BenchmarkEncode", 11, 900)}
	head := []BenchRun{run("p", "BenchmarkEncode", 3, 240)}
	got := CompareRuns(base, head, DefaultThresholds())
	if got[0].Failed() {
		t.Fatal("improvement should pass")
	}
}

func TestCompareUsesMedianAcrossCount(t *testing.T) {
	base := []BenchRun{{
		Package: "p",
		Name:    "BenchmarkEncode",
		Samples: []Sample{{Allocs: 3}, {Allocs: 3}, {Allocs: 30}},
	}}
	head := []BenchRun{{
		Package: "p",
		Name:    "BenchmarkEncode",
		Samples: []Sample{{Allocs: 3}, {Allocs: 4}, {Allocs: 3}},
	}}
	got := CompareRuns(base, head, DefaultThresholds())
	if got[0].Allocs.Base != 3 || got[0].Allocs.Head != 3 {
		t.Fatalf("median compare used outliers: %+v", got[0].Allocs)
	}
	if got[0].Failed() {
		t.Fatal("median should hide a single noisy sample")
	}
}

func allocRuns(allocs ...float64) []BenchRun {
	r := BenchRun{Package: "p", Name: "BenchmarkEncode"}
	for _, a := range allocs {
		r.Samples = append(r.Samples, Sample{Iterations: 100, Allocs: a})
	}
	return []BenchRun{r}
}

func TestCompareSeparatesNoiseFromRegressions(t *testing.T) {
	cases := []struct {
		name          string
		base, head    []BenchRun
		failed, noisy bool
	}{
		// The first two are samples of unchanged code: a sync.Pool that the
		// garbage collector empties, and setup work spread over b.N.
		{"pool", allocRuns(0, 0, 0, 1, 5), allocRuns(0, 0, 2, 2, 4), false, true},
		{"setup", allocRuns(12, 9, 14, 11, 21), allocRuns(16, 10, 19, 13, 25), false, true},
		{"steady rise", allocRuns(3, 3, 3, 3, 3), allocRuns(4, 4, 4, 4, 4), true, false},
		{"one stray sample", allocRuns(3, 3, 3, 3, 9), allocRuns(5, 5, 5, 5, 5), false, true},
		{"clear rise in spite of noise", allocRuns(10, 12, 11, 14, 12, 10), allocRuns(30, 24, 41, 28, 33, 30), true, false},
		{"clear rise, not confirmed", allocRuns(10, 12, 11, 14, 12), allocRuns(30, 24, 41, 28, 33), false, true},
		{"measured once", allocRuns(1), allocRuns(2), false, true},
		{"one extra alloc on ten", allocRuns(10, 10, 10, 10, 10), allocRuns(11, 11, 11, 11, 11), false, false},
		{"one extra alloc on nine", allocRuns(9, 9, 9, 9, 9), allocRuns(10, 10, 10, 10, 10), true, false},
	}
	for _, c := range cases {
		got := CompareRuns(c.base, c.head, DefaultThresholds())[0]
		if got.Failed() != c.failed || got.Noisy() != c.noisy {
			t.Errorf("%s: failed %v noisy %v, want %v %v", c.name, got.Failed(), got.Noisy(), c.failed, c.noisy)
		}
	}
}

func TestRiseShare(t *testing.T) {
	for _, c := range []struct {
		base, head []float64
		want       float64
	}{
		{[]float64{1, 2}, []float64{3, 4}, 1},
		{[]float64{3, 4}, []float64{1, 2}, 0},
		{[]float64{1, 1}, []float64{1, 1}, 0.5},
		{[]float64{1, 3}, []float64{2, 4}, 0.75},
	} {
		if got := riseShare(c.base, c.head); got != c.want {
			t.Errorf("riseShare(%v, %v) = %v, want %v", c.base, c.head, got, c.want)
		}
	}
}

func TestSecondMeasurementReplacesTheFirst(t *testing.T) {
	in := ReportInput{
		BaseBench: allocRuns(0, 0, 0, 1, 5), HeadBench: allocRuns(0, 0, 2, 2, 4),
		Thresholds: DefaultThresholds(),
	}
	in.HeadBench[0].Samples[1].Iterations = 40
	if got := in.compare()[0]; !got.Allocs.Unsettled || sharedIterations(in, got) != 40 {
		t.Fatalf("want a second measurement with 40 iterations, got %d for %+v", sharedIterations(in, got), got)
	}
	in.HeadRecheck = allocRuns(2, 2, 2, 2, 2)
	if got := in.compare()[0]; got.Failed() || got.Allocs.Base != 0 || got.Allocs.Head != 2 || !got.Noisy() {
		t.Fatalf("one side alone must not be swapped in: %+v", got)
	}
	in.BaseRecheck = allocRuns(0, 0, 0, 0, 0)
	if got := in.compare()[0]; !got.Failed() {
		t.Fatalf("the second measurement settles it: %+v", got)
	}
	in.HeadRecheck = allocRuns(0, 0, 0, 0, 0)
	if got := in.compare()[0]; got.Failed() || got.Noisy() {
		t.Fatalf("the second measurement clears it: %+v", got)
	}
}

func TestUnsettledPutsAllocsFirst(t *testing.T) {
	up := MetricChange{Unsettled: true}
	got := unsettled([]BenchCompare{{Name: "steady"}, {Name: "bytes", Bytes: up}, {Name: "allocs", Allocs: up}, {Name: "both", Allocs: up, Bytes: up}})
	if len(got) != 3 || got[0].Name != "allocs" || got[1].Name != "both" || got[2].Name != "bytes" {
		t.Fatalf("got %+v", got)
	}
}

func TestCompareIsExactAtTheThreshold(t *testing.T) {
	th := DefaultThresholds()
	th.AllocsPct = 7
	if got := CompareRuns([]BenchRun{run("p", "BenchmarkX", 100, 0)}, []BenchRun{run("p", "BenchmarkX", 107, 0)}, th)[0]; got.Failed() {
		t.Errorf("a rise of exactly 7%% is not over 7%%: %+v", got.Allocs)
	}
	if got := CompareRuns([]BenchRun{run("p", "BenchmarkX", 100, 0)}, []BenchRun{run("p", "BenchmarkX", 108, 0)}, th)[0]; !got.Failed() {
		t.Errorf("8%% is over 7%%: %+v", got.Allocs)
	}
}

// Time can run out in the middle of the second measurement. Its few samples cannot
// fail a benchmark, so they must not replace a rise that is already settled.
func TestShortSecondMeasurementKeepsAFailure(t *testing.T) {
	flags := func(first int, again int) ReportInput {
		dir := t.TempDir()
		lines := func(name, result string, n int, extra ...string) *string {
			text := "pkg: example.com/app\n" + strings.Repeat("BenchmarkDo \t 100\t 5 ns/op\t "+result+"\n", n) + strings.Join(extra, "")
			path := filepath.Join(dir, name)
			writeFile(t, path, text)
			return &path
		}
		fs := flag.NewFlagSet("", flag.ContinueOnError)
		cf := addCompareFlags(fs)
		// allocs/op is steady. One stray B/op sample asks for a second look.
		cf.baseBench = lines("base", "0 B/op\t 0 allocs/op", first)
		cf.headBench = lines("head", "128 B/op\t 1 allocs/op", first-1, "BenchmarkDo \t 100\t 5 ns/op\t 900 B/op\t 1 allocs/op\n")
		cf.baseAgain = lines("base.again", "0 B/op\t 0 allocs/op", again)
		cf.headAgain = lines("head.again", "128 B/op\t 1 allocs/op", again)
		in, err := cf.load()
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	for _, again := range []int{0, 1, 2, 3, 10} {
		if got := flags(5, again).compare()[0]; !got.Allocs.Failed {
			t.Errorf("%d samples in the second measurement: %+v", again, got)
		}
	}
}
