package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: allocwatch <scan|probe|report> ...")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "scan":
		err = cmdScan(os.Args[2:])
	case "probe":
		err = cmdProbe(os.Args[2:])
	case "report":
		code, reportErr := cmdReport(os.Args[2:])
		if reportErr != nil {
			fmt.Fprintf(os.Stderr, "allocwatch: %v\n", reportErr)
			os.Exit(2)
		}
		os.Exit(code)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "allocwatch: %v\n", err)
		os.Exit(2)
	}
}

func cmdScan(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	root := fs.String("root", ".", "repository root")
	if err := fs.Parse(args); err != nil {
		return err
	}
	mods, err := ScanRepo(*root)
	if err != nil {
		return err
	}
	if !repoHasBenchmarks(mods) {
		fmt.Println("none")
		return nil
	}
	fmt.Print(FormatScan(mods))
	return nil
}

func cmdProbe(args []string) error {
	fs := flag.NewFlagSet("probe", flag.ContinueOnError)
	pkgDir := fs.String("pkgdir", "", "package directory")
	out := fs.String("out", "", "probe file to write")
	result := fs.String("result", "", "absolute path for the leak result")
	overlay := fs.String("overlay", "", "optional overlay json path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *pkgDir == "" || *out == "" || *result == "" {
		return fmt.Errorf("probe needs -pkgdir, -out and -result")
	}
	err := WriteProbe(*pkgDir, *out, *result)
	if err == errHasTestMain {
		fmt.Println("skipped-testmain")
		return nil
	}
	if err != nil {
		return err
	}
	if *overlay != "" {
		if err := WriteOverlay(*pkgDir, *out, *overlay); err != nil {
			return err
		}
	}
	fmt.Println("ok")
	return nil
}

func cmdReport(args []string) (int, error) {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	root := fs.String("root", ".", "head repository root")
	baseBench := fs.String("base-bench", "", "base benchmark output")
	headBench := fs.String("head-bench", "", "head benchmark output")
	baseLeak := fs.String("base-leak", "", "base leak results")
	headLeak := fs.String("head-leak", "", "head leak results")
	allocsPct := fs.String("allocs-pct", "10", "allocs/op percent threshold")
	allocsMin := fs.String("allocs-min", "1", "allocs/op minimum absolute rise")
	bytesPct := fs.String("bytes-pct", "10", "B/op percent threshold")
	bytesMin := fs.String("bytes-min", "64", "B/op minimum absolute rise")
	leakSlack := fs.String("leak-slack", "0", "allowed extra leftover goroutines")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}

	th := DefaultThresholds()
	var err error
	if th.AllocsPct, err = parseNonNeg(*allocsPct, "allocs-pct"); err != nil {
		return 2, err
	}
	if th.AllocsMinAbs, err = parseNonNeg(*allocsMin, "allocs-min"); err != nil {
		return 2, err
	}
	if th.BytesPct, err = parseNonNeg(*bytesPct, "bytes-pct"); err != nil {
		return 2, err
	}
	if th.BytesMinAbs, err = parseNonNeg(*bytesMin, "bytes-min"); err != nil {
		return 2, err
	}
	slackF, err := parseNonNeg(*leakSlack, "leak-slack")
	if err != nil {
		return 2, err
	}

	in := ReportInput{
		Root:       *root,
		Thresholds: th,
		LeakSlack:  int(slackF),
	}
	if *baseBench != "" {
		in.BaseBench, err = loadBenchFile(*baseBench)
		if err != nil {
			return 2, err
		}
	}
	if *headBench != "" {
		in.HeadBench, err = loadBenchFile(*headBench)
		if err != nil {
			return 2, err
		}
	}
	in.BaseLeaks, err = loadLeakFile(*baseLeak)
	if err != nil {
		return 2, err
	}
	in.HeadLeaks, err = loadLeakFile(*headLeak)
	if err != nil {
		return 2, err
	}
	for _, r := range in.HeadLeaks {
		if r.Status == "skipped-testmain" {
			in.SkippedLeak = append(in.SkippedLeak, r.Package)
		}
	}

	failed, err := WriteReport(os.Stdout, in)
	if err != nil {
		return 2, err
	}
	if failed {
		return 1, nil
	}
	return 0, nil
}

func parseNonNeg(text, name string) (float64, error) {
	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	if v < 0 {
		return 0, fmt.Errorf("%s must be >= 0", name)
	}
	return v, nil
}
