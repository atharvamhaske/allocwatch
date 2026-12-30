package main

import (
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// LeakResult is the goroutine delta recorded for one package.
type LeakResult struct {
	Package string
	Dir     string
	Delta   int
	Status  string // measured, skipped-testmain, missing
	Sites   []LeakSite
}

// LeakSite is a place in the repository that started goroutines which outlived
// the tests. File is empty when no frame of the stack is in the repository.
type LeakSite struct {
	File  string `json:"file"`
	Line  int    `json:"line"`
	Func  string `json:"func"`
	Count int    `json:"count"`
}

// LeakFinding is a package whose head leak is worse than base.
type LeakFinding struct {
	Package   string
	Dir       string
	File      string
	Line      int
	BaseDelta int
	HeadDelta int
	BaseKnown bool
}

const probeFileName = "allocwatch_goroutine_probe_test.go"

// PackageName reads the Go package name from the first non-test .go file,
// or from a _test.go file if that is all the directory has.
func PackageName(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var testName string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || !fileBuilds(filepath.Join(dir, e.Name())) {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.PackageClauseOnly)
		if err != nil {
			continue
		}
		name := f.Name.Name
		if strings.HasSuffix(e.Name(), "_test.go") {
			if testName == "" {
				testName = strings.TrimSuffix(name, "_test")
			}
			continue
		}
		return name, nil
	}
	if testName != "" {
		return testName, nil
	}
	return "", fmt.Errorf("no Go package in %s", dir)
}

func dirHasTestMain(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), "_test.go") || !fileBuilds(filepath.Join(dir, e.Name())) {
			continue
		}
		info, err := inspectGoFile(filepath.Join(dir, e.Name()))
		if err == nil && info != nil && info.hasTestMain {
			return true
		}
	}
	return false
}

// WriteProbe writes a TestMain that records leftover goroutines.
// The result path is baked into the file so the test process does not
// need an environment variable that a repo test might also read.
func WriteProbe(pkgDir, probePath, resultPath string) error {
	if dirHasTestMain(pkgDir) {
		return errHasTestMain
	}
	pkg, err := PackageName(pkgDir)
	if err != nil {
		return err
	}
	if !safeIdent(pkg) {
		return fmt.Errorf("refusing package name %q", pkg)
	}
	if err := checkResultPath(resultPath); err != nil {
		return err
	}
	src := probeSource(pkg, resultPath)
	return os.WriteFile(probePath, []byte(src), 0o644)
}

var errHasTestMain = fmt.Errorf("package already has TestMain")

func safeIdent(name string) bool {
	if name == "" {
		return false
	}
	for i, c := range name {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' {
			continue
		}
		if i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}

// WriteOverlay writes a go test -overlay file that adds the probe into pkgDir
// without changing the repository checkout.
func WriteOverlay(pkgDir, probePath, overlayPath string) error {
	pkgDir, err := filepath.Abs(pkgDir)
	if err != nil {
		return err
	}
	probePath, err = filepath.Abs(probePath)
	if err != nil {
		return err
	}
	virtual := filepath.Join(pkgDir, probeFileName)
	payload := map[string]map[string]string{
		"Replace": {
			virtual: probePath,
		},
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return os.WriteFile(overlayPath, data, 0o644)
}

func checkResultPath(path string) error {
	if path == "" || strings.ContainsAny(path, "\n\r\x00") {
		return fmt.Errorf("invalid result path")
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("result path must be absolute")
	}
	return nil
}

// probeSource imports under names of its own, because the package under test may
// already use the short ones.
func probeSource(pkg, resultPath string) string {
	// strconv.Quote keeps the path a valid Go string even if it has quotes.
	return strings.NewReplacer("PACKAGE", pkg, "RESULT", strconv.Quote(resultPath)).Replace(probeText)
}

// The probe tells goroutines apart by their number, which Go never uses twice.
// It leaves out the ones the runtime starts, and the one that os/signal starts
// for the first Notify and keeps until the process ends.
const probeText = `package PACKAGE

import (
	allocwatchbytes "bytes"
	allocwatchos "os"
	allocwatchruntime "runtime"
	allocwatchtesting "testing"
	allocwatchtime "time"
)

func TestMain(m *allocwatchtesting.M) {
	before := map[string]bool{}
	for _, stack := range allocwatchStacks() {
		before[allocwatchID(stack)] = true
	}
	code := m.Run()
	left := allocwatchLeft(before)
	// Goroutines that are still shutting down are not leaks. Give them time.
	for end := allocwatchtime.Now().Add(2 * allocwatchtime.Second); len(left) > 0 && allocwatchtime.Now().Before(end); {
		left = allocwatchLeft(before)
	}
	_ = allocwatchos.WriteFile(RESULT, allocwatchbytes.Join(left, []byte("\n\n")), 0o644)
	allocwatchos.Exit(code)
}

func allocwatchLeft(before map[string]bool) [][]byte {
	allocwatchruntime.GC()
	allocwatchtime.Sleep(30 * allocwatchtime.Millisecond)
	allocwatchruntime.GC()
	allocwatchtime.Sleep(30 * allocwatchtime.Millisecond)
	var left [][]byte
	for _, stack := range allocwatchStacks() {
		if !before[allocwatchID(stack)] &&
			!allocwatchbytes.Contains(stack, []byte("\ncreated by runtime.")) &&
			!allocwatchbytes.Contains(stack, []byte("\nos/signal.loop(")) &&
			!allocwatchbytes.Contains(stack, []byte("\nos/signal.signal_recv(")) {
			left = append(left, stack)
		}
	}
	return left
}

func allocwatchStacks() [][]byte {
	buf := make([]byte, 1<<20)
	for {
		n := allocwatchruntime.Stack(buf, true)
		if n < len(buf) || len(buf) >= 1<<28 {
			return allocwatchbytes.Split(allocwatchbytes.TrimSpace(buf[:n]), []byte("\n\n"))
		}
		buf = make([]byte, 2*len(buf))
	}
}

func allocwatchID(stack []byte) string {
	head, _, _ := allocwatchbytes.Cut(stack, []byte(" ["))
	return string(head)
}
`

var goroutineHead = regexp.MustCompile(`(?m)^goroutine \d+ `)

// leakSites reads the stacks the probe wrote. It returns how many goroutines are
// left and where the repository started them.
func leakSites(root string, dump []byte) (int, []LeakSite) {
	starts := goroutineHead.FindAllIndex(dump, -1)
	var sites []LeakSite
	for i, at := range starts {
		end := len(dump)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		site := startOf(root, string(dump[at[0]:end]))
		known := slices.IndexFunc(sites, func(s LeakSite) bool { return s.File == site.File && s.Line == site.Line })
		if known < 0 {
			sites = append(sites, site)
			known = len(sites) - 1
		}
		sites[known].Count++
	}
	slices.SortStableFunc(sites, func(a, b LeakSite) int { return b.Count - a.Count })
	return len(starts), sites[:min(len(sites), 50)]
}

// startOf finds the line in the repository that led to a goroutine. The best one
// is behind "created by". When a library started it, the stacks of its ancestors
// have the call into that library. The frames of the goroutine come last.
func startOf(root, stack string) LeakSite {
	lines := strings.Split(stack, "\n")
	created := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "created by ") })
	for _, from := range []int{max(created, 0), 0} {
		for i := from; i+1 < len(lines); i++ {
			if !strings.HasPrefix(lines[i+1], "\t") {
				continue
			}
			place, _, _ := strings.Cut(strings.TrimSpace(lines[i+1]), " +0x")
			colon := strings.LastIndex(place, ":")
			if colon < 0 {
				continue
			}
			line, err := strconv.Atoi(place[colon+1:])
			file := relToRoot(root, place[:colon])
			if err != nil || file == "" || pathpkg.Base(file) == probeFileName || strings.HasPrefix(file, "vendor/") || strings.Contains(file, "/vendor/") {
				continue
			}
			fn, _, _ := strings.Cut(strings.TrimPrefix(lines[i], "created by "), " in goroutine ")
			if open := strings.LastIndex(fn, "("); open > 0 && strings.HasSuffix(fn, ")") {
				fn = fn[:open]
			}
			return LeakSite{File: file, Line: line, Func: bareFunc(fn)}
		}
	}
	return LeakSite{}
}

// CompareLeaks fails a package when head leftover goroutines exceed base
// leftover goroutines by more than slack. A missing base result is treated
// as zero leftover goroutines.
func CompareLeaks(base, head []LeakResult, slack int) []LeakFinding {
	baseMap := map[string]LeakResult{}
	for _, r := range base {
		baseMap[r.Package] = r
	}
	var out []LeakFinding
	for _, h := range head {
		if h.Status != "measured" {
			continue
		}
		b, ok := baseMap[h.Package]
		baseDelta := 0
		baseKnown := false
		if ok && b.Status == "measured" {
			baseDelta = b.Delta
			baseKnown = true
		}
		if h.Delta > baseDelta+slack && h.Delta > 0 {
			site := newSite(b.Sites, h.Sites)
			out = append(out, LeakFinding{
				Package:   h.Package,
				Dir:       h.Dir,
				BaseDelta: baseDelta,
				HeadDelta: h.Delta,
				BaseKnown: baseKnown,
				File:      site.File,
				Line:      site.Line,
			})
		}
	}
	return out
}

// newSite picks the place that starts the most goroutines base does not start. It
// goes by function, because a change can move the lines.
func newSite(base, head []LeakSite) LeakSite {
	perFunc := func(sites []LeakSite, s LeakSite) (n int) {
		for _, o := range sites {
			if o.File == s.File && o.Func == s.Func {
				n += o.Count
			}
		}
		return n
	}
	var best LeakSite
	most := 0
	for _, s := range head {
		if rise := perFunc(head, s) - perFunc(base, s); s.File != "" && rise > most {
			best, most = s, rise
		}
	}
	return best
}

// placeLeaks gives a leak without a place in the repository a file of the
// package, because an annotation needs one.
func placeLeaks(root string, leaks []LeakFinding) []LeakFinding {
	for i, leak := range leaks {
		if leak.File == "" {
			leaks[i].File, leaks[i].Line = packageFile(root, leak.Dir), 1
		}
	}
	return leaks
}

func packageFile(root, pkgDir string) string {
	entries, _ := os.ReadDir(filepath.Join(root, filepath.FromSlash(pkgDir)))
	found := pkgDir
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
			found = pathpkg.Join(pkgDir, e.Name())
			if strings.HasSuffix(e.Name(), "_test.go") {
				break
			}
		}
	}
	return found
}
