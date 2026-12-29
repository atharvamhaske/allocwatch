package main

import (
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	pathpkg "path"
	"path/filepath"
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

func probeSource(pkg, resultPath string) string {
	// strconv.Quote keeps the path a valid Go string even if it has quotes.
	quoted := strconv.Quote(resultPath)
	return fmt.Sprintf(`package %s

import (
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	before := allocwatchGoroutines()
	code := m.Run()
	after := allocwatchGoroutines()
	// Goroutines that are still shutting down are not leaks. Give them time.
	for deadline := time.Now().Add(2 * time.Second); after > before && time.Now().Before(deadline); {
		after = allocwatchGoroutines()
	}
	delta := after - before
	if delta < 0 {
		delta = 0
	}
	_ = os.WriteFile(%s, []byte(strconv.Itoa(delta)+"\n"), 0o644)
	os.Exit(code)
}

func allocwatchGoroutines() int {
	runtime.GC()
	time.Sleep(30 * time.Millisecond)
	runtime.GC()
	time.Sleep(30 * time.Millisecond)
	return runtime.NumGoroutine()
}
`, pkg, quoted)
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
			out = append(out, LeakFinding{
				Package:   h.Package,
				Dir:       h.Dir,
				BaseDelta: baseDelta,
				HeadDelta: h.Delta,
				BaseKnown: baseKnown,
			})
		}
	}
	return out
}

// findGoStmt points at the first go statement of a package. When the goroutine
// starts elsewhere, it points at a test file, because an annotation needs a file.
func findGoStmt(root, pkgDir string) (string, int) {
	dir := filepath.Join(root, pkgDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return pkgDir, 1
	}
	// Non-test files first: a goroutine in the code matters more than one a test starts.
	slices.SortStableFunc(entries, func(a, b os.DirEntry) int {
		return strings.Count(a.Name(), "_test.go") - strings.Count(b.Name(), "_test.go")
	})
	fallback := pkgDir
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		fallback = pathpkg.Join(pkgDir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			trim := strings.TrimSpace(line)
			if strings.HasPrefix(trim, "go ") || strings.HasPrefix(trim, "go\t") {
				rel, relErr := filepath.Rel(root, path)
				if relErr != nil {
					rel = path
				}
				return filepath.ToSlash(rel), i + 1
			}
		}
	}
	return fallback, 1
}
