package main

import "testing"

func run(pkg, name string, allocs, bytes float64) BenchRun {
	return BenchRun{
		Package: pkg,
		Name:    name,
		Samples: []Sample{{Allocs: allocs, Bytes: bytes}},
	}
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
