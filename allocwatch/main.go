package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/build"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: allocwatch <scan|probe|sites|failures|limit|noisy|analyze|report|upload> ...")
		os.Exit(2)
	}
	build.Default.BuildTags = tagsFrom(os.Getenv("GOFLAGS"))
	var err error
	switch os.Args[1] {
	case "scan":
		err = cmdScan(os.Args[2:])
	case "probe":
		err = cmdProbe(os.Args[2:])
	case "sites":
		err = cmdSites(os.Args[2:])
	case "failures":
		err = cmdFailures(os.Args[2:])
	case "analyze":
		err = cmdAnalyze(os.Args[2:])
	case "noisy":
		err = cmdNoisy(os.Args[2:])
	case "report", "limit":
		run := cmdReport
		if os.Args[1] == "limit" {
			run = cmdLimit
		}
		code, runErr := run(os.Args[2:])
		if runErr != nil {
			fmt.Fprintf(os.Stderr, "allocwatch: %v\n", runErr)
			os.Exit(2)
		}
		os.Exit(code)
	case "upload":
		err = cmdUpload(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "allocwatch: %v\n", err)
		os.Exit(2)
	}
}

// tagsFrom reads the build tags out of GOFLAGS, so the scan picks the same files
// as go does. go lets an entry have quotes around it, and the last -tags wins.
func tagsFrom(flags string) []string {
	var tags []string
	for _, m := range tagsFlag.FindAllStringSubmatch(flags, -1) {
		tags = strings.FieldsFunc(m[1]+m[2]+m[3], func(r rune) bool { return r == ',' || r == ' ' })
	}
	return tags
}

var tagsFlag = regexp.MustCompile(`(?:^|\s)(?:'--?tags=([^']*)'|"--?tags=([^"]*)"|--?tags=(\S*))`)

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
	if len(mods) == 0 {
		fmt.Println("none")
		return nil
	}
	fmt.Print(FormatScan(mods))
	return nil
}

func cmdAnalyze(args []string) error {
	fs := flag.NewFlagSet("analyze", flag.ContinueOnError)
	root := fs.String("root", ".", "head repository root")
	baseRoot := fs.String("base-root", "", "base checkout")
	baseRev := fs.String("base-rev", "", "base revision, to follow renamed files")
	work := fs.String("work", "", "temporary directory for tools")
	out := fs.String("out", "", "write findings JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *work == "" || *out == "" {
		return fmt.Errorf("analyze needs -work and -out")
	}
	res, err := RunAnalysis(AnalyzeConfig{
		Root:        *root,
		BaseRoot:    *baseRoot,
		BaseRev:     *baseRev,
		Work:        *work,
		Vet:         envOn("ALLOCWATCH_VET", true),
		Staticcheck: envOn("ALLOCWATCH_STATICCHECK", true),
		Govuln:      envOn("ALLOCWATCH_GOVULNCHECK", true),
		Tidy:        envOn("ALLOCWATCH_TIDY", true),
		Race:        envOn("ALLOCWATCH_RACE", true),
		Budget:      analyzeBudget(),
	})
	if err != nil {
		return err
	}
	return writeAnalyzeJSON(*out, res)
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

// cmdFailures prints the benchmarks that failed on head, one per line: what base
// says about it, a tab, and the name.
func cmdFailures(args []string) error {
	if len(args) != 5 {
		return fmt.Errorf("usage: allocwatch failures <procs> <head output> <base output> <crashed on head> <crashed on base>")
	}
	procs, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("failures: bad number of procs %q", args[0])
	}
	head, err := os.ReadFile(args[1])
	if err != nil {
		return err
	}
	base, err := os.ReadFile(args[2])
	if err != nil {
		return err
	}
	rows, err := failures(head, base, args[3], args[4], procs)
	for _, r := range rows {
		fmt.Printf("%s\t%s\n", r.Base, r.Name)
	}
	return err
}

// cmdSites prints how many goroutines a probe found, a tab, and where they start.
func cmdSites(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: allocwatch sites <root> <file from the probe>")
	}
	dump, err := os.ReadFile(args[1])
	if err != nil {
		return err
	}
	count, sites := leakSites(args[0], dump)
	raw, err := json.Marshal(append([]LeakSite{}, sites...))
	if err != nil {
		return err
	}
	fmt.Printf("%d\t%s\n", count, raw)
	return nil
}

// compareFlags are the inputs that decide which benchmarks changed. noisy and
// report share them, so both always reach the same answer.
type compareFlags struct {
	baseBench, headBench, notes              *string
	baseAgain, headAgain                     *string
	allocsPct, allocsMin, bytesPct, bytesMin *string
	procs                                    *int
}

func addCompareFlags(fs *flag.FlagSet) compareFlags {
	return compareFlags{
		baseBench: fs.String("base-bench", "", "base benchmark output"),
		headBench: fs.String("head-bench", "", "head benchmark output"),
		baseAgain: fs.String("base-recheck", "", "second base output for noisy benchmarks"),
		headAgain: fs.String("head-recheck", "", "second head output for noisy benchmarks"),
		notes:     fs.String("notes", "", "packages that could not be measured"),
		allocsPct: fs.String("allocs-pct", "10", "allocs/op percent threshold"),
		allocsMin: fs.String("allocs-min", "1", "allocs/op minimum absolute rise"),
		bytesPct:  fs.String("bytes-pct", "10", "B/op percent threshold"),
		bytesMin:  fs.String("bytes-min", "64", "B/op minimum absolute rise"),
		procs:     fs.Int("procs", 1, "GOMAXPROCS the benchmarks ran with"),
	}
}

func (f compareFlags) load() (ReportInput, error) {
	var in ReportInput
	var err error
	for _, v := range []struct {
		out        *float64
		text, name string
	}{
		{&in.Thresholds.AllocsPct, *f.allocsPct, "allocs-pct"},
		{&in.Thresholds.AllocsMinAbs, *f.allocsMin, "allocs-min"},
		{&in.Thresholds.BytesPct, *f.bytesPct, "bytes-pct"},
		{&in.Thresholds.BytesMinAbs, *f.bytesMin, "bytes-min"},
	} {
		if *v.out, err = parseNonNeg(v.text, v.name); err != nil {
			return in, err
		}
	}
	if in.BaseBench, err = loadBenchFile(*f.baseBench, *f.procs); err != nil {
		return in, err
	}
	if in.HeadBench, err = loadBenchFile(*f.headBench, *f.procs); err != nil {
		return in, err
	}
	if in.BaseRecheck, err = loadBenchFile(*f.baseAgain, *f.procs); err != nil {
		return in, err
	}
	if in.HeadRecheck, err = loadBenchFile(*f.headAgain, *f.procs); err != nil {
		return in, err
	}
	in.BaseRecheck = fullRechecks(in.BaseBench, in.BaseRecheck)
	in.HeadRecheck = fullRechecks(in.HeadBench, in.HeadRecheck)
	in.Notes, err = loadNotes(*f.notes)
	return in, err
}

// cmdNoisy lists the benchmarks that need another look, one per line: import
// path, iterations, name, and a -bench pattern that matches only that one.
func cmdNoisy(args []string) error {
	fs := flag.NewFlagSet("noisy", flag.ContinueOnError)
	cf := addCompareFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	in, err := cf.load()
	if err != nil {
		return err
	}
	for _, c := range unsettled(in.compare()) {
		fmt.Printf("%s\t%d\t%s\t%s\n", c.Package, sharedIterations(in, c), c.Name, benchPattern(c.Name))
	}
	return nil
}

// unsettled puts rises in allocs/op first, because there may not be time for all
// of them and B/op is the one that moves on its own.
func unsettled(cmps []BenchCompare) []BenchCompare {
	var allocs, bytes []BenchCompare
	for _, c := range cmps {
		if c.Allocs.Unsettled {
			allocs = append(allocs, c)
		} else if c.Bytes.Unsettled {
			bytes = append(bytes, c)
		}
	}
	return append(allocs, bytes...)
}

// sharedIterations is the lowest b.N either side used, so a second measurement
// takes no longer per round than the first.
func sharedIterations(in ReportInput, c BenchCompare) int {
	lowest := 0
	for _, r := range slices.Concat(in.BaseBench, in.HeadBench) {
		if r.Package != c.Package || r.Name != c.Name {
			continue
		}
		for _, s := range r.Samples {
			if lowest == 0 || s.Iterations < lowest {
				lowest = s.Iterations
			}
		}
	}
	return max(lowest, 1)
}

// cmdLimit runs a command and kills it with all its children after a number of
// seconds. go test -timeout does not apply to benchmarks, so a benchmark that
// never ends would otherwise hang the check. SIGQUIT comes first, because a Go
// program answers it with the stacks that show which benchmark it was in.
func cmdLimit(args []string) (int, error) {
	if len(args) < 2 {
		return 2, fmt.Errorf("usage: allocwatch limit <seconds> <command> [args]")
	}
	seconds, err := strconv.Atoi(args[0])
	if err != nil || seconds < 1 {
		return 2, fmt.Errorf("limit: bad number of seconds %q", args[0])
	}
	cmd := exec.Command(args[1], args[2:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// Ending only the script that started this must end the command too.
	go func(parent int) {
		for os.Getppid() == parent {
			time.Sleep(200 * time.Millisecond)
		}
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}(os.Getppid())
	timedOut := make(chan struct{})
	var timer *time.Timer
	err = runWithSignals(cmd, func() {
		timer = time.AfterFunc(time.Duration(seconds)*time.Second, func() {
			close(timedOut)
			_ = cmd.Process.Signal(syscall.SIGQUIT)
			time.AfterFunc(quitGrace, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
		})
	})
	if timer == nil {
		return 2, err
	}
	timer.Stop()
	select {
	case <-timedOut:
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return limitExit, nil
	default:
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return 1, nil
	}
	return 0, err
}

// runWithSignals runs a command that has a process group of its own. A signal that
// ends allocwatch does not reach that group, so it kills the group first and is
// then obeyed. started runs once the command does.
func runWithSignals(cmd *exec.Cmd, started func()) error {
	stop := make(chan os.Signal, 1)
	for _, sig := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(sig) {
			signal.Notify(stop, sig)
		}
	}
	defer signal.Stop(stop)
	if err := cmd.Start(); err != nil {
		return err
	}
	started()
	done, caught := make(chan struct{}), make(chan struct{})
	defer close(done)
	go func() {
		select {
		case sig := <-stop:
			close(caught)
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			signal.Reset(sig)
			_ = syscall.Kill(os.Getpid(), sig.(syscall.Signal))
		case <-done:
		}
	}()
	err := cmd.Wait()
	select {
	case <-caught:
		select {} // the signal ends the program
	default:
		return err
	}
}

// limitExit is the exit code for a command that ran out of time, as in timeout(1).
const limitExit = 124

const quitGrace = 2 * time.Second

func cmdReport(args []string) (int, error) {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	cf := addCompareFlags(fs)
	root := fs.String("root", ".", "head repository root")
	baseLeak := fs.String("base-leak", "", "base leak results")
	headLeak := fs.String("head-leak", "", "head leak results")
	leakSlack := fs.String("leak-slack", "0", "allowed extra leftover goroutines")
	jsonPath := fs.String("json", "", "write schema 2 JSON report")
	findingsPath := fs.String("findings", "", "static analysis findings JSON")
	htmlPath := fs.String("html", "", "write a single-file HTML report")
	baseSHA := fs.String("base-sha", "", "base revision")
	headSHA := fs.String("head-sha", "", "head revision")
	goVersion := fs.String("go-version", "", "go version string")
	count := fs.Int("count", 5, "benchmark count")
	benchtime := fs.String("benchtime", "", "benchmark time")
	repoURL := fs.String("repo-url", "", "repository URL for file links")
	workspace := fs.String("workspace", "", "go.work or empty")
	profileDir := fs.String("profiles", "", "directory for optional allocation profiles")
	profileSeconds := fs.Int("profile-seconds", 600, "time for all profiles together")
	baseRoot := fs.String("base-root", "", "base checkout used only for optional profiles")
	skipped := fs.Bool("skipped", false, "write a skipped report and exit 0")
	skipReason := fs.String("skip-reason", "", "why the check skipped")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}

	in, err := cf.load()
	if err != nil {
		return 2, err
	}
	slackF, err := parseNonNeg(*leakSlack, "leak-slack")
	if err != nil {
		return 2, err
	}
	in.Root = *root
	in.LeakSlack = int(slackF)
	in.BaseLeaks, err = loadLeakFile(*baseLeak)
	if err != nil {
		return 2, err
	}
	in.HeadLeaks, err = loadLeakFile(*headLeak)
	if err != nil {
		return 2, err
	}
	analyzed, err := loadAnalyzeJSON(*findingsPath)
	if err != nil {
		return 2, err
	}
	in.Findings = analyzed.Findings
	in.AnalyzeSkipped = analyzed.Skipped
	in.AnalyzersRan = analyzed.Ran
	for _, r := range in.HeadLeaks {
		if r.Status == "skipped-testmain" {
			in.SkippedLeak = append(in.SkippedLeak, r.Package)
		}
	}

	meta := ReportMeta{
		BaseSHA:     *baseSHA,
		HeadSHA:     *headSHA,
		GoVersion:   *goVersion,
		Count:       *count,
		Benchtime:   *benchtime,
		RepoURL:     *repoURL,
		Workspace:   *workspace,
		ProfileDir:  *profileDir,
		ProfileTime: time.Duration(*profileSeconds) * time.Second,
		BaseRoot:    *baseRoot,
		Skipped:     *skipped,
		SkipReason:  *skipReason,
	}
	if *skipped {
		doc, _, err := BuildDocument(in, meta)
		if err != nil {
			return 2, err
		}
		if err := writeJSON(*jsonPath, doc); err != nil {
			return 2, err
		}
		if err := writeHTML(*htmlPath, doc); err != nil {
			return 2, err
		}
		fmt.Println("Skipped")
		return 0, nil
	}

	failed, err := WriteReport(os.Stdout, in)
	if err != nil {
		return 2, err
	}
	if *jsonPath != "" || *htmlPath != "" {
		doc, _, err := BuildDocument(in, meta)
		if err != nil {
			return 2, err
		}
		WriteFollowUp(os.Stdout, *root, doc)
		if err := writeJSON(*jsonPath, doc); err != nil {
			return 2, err
		}
		if err := writeHTML(*htmlPath, doc); err != nil {
			return 2, err
		}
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
	// The history server takes no larger number. NaN fails both comparisons.
	if !(v >= 0 && v <= 1e18) {
		return 0, fmt.Errorf("%s must be a number from 0 to 1e18", name)
	}
	return v, nil
}
