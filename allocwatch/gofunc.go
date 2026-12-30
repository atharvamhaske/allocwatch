package main

import (
	"fmt"
	"io"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	labURL      = "https://gofunc.xyz/lab"
	profilesURL = "https://gofunc.xyz/lab/profiles"
	timelineURL = "https://gofunc.xyz/lab/timeline"
)

// addFollowUp profiles regressed benchmarks and writes the next commands to
// run. gofunc is never required: the commands are for a person or an agent.
func addFollowUp(root string, doc *Document, meta ReportMeta) {
	_, err := exec.LookPath("gofunc")
	doc.Gofunc = GofuncJS{Available: err == nil, LabURL: labURL, Steps: []GofuncStep{}}

	used := map[string]bool{}
	profiled := 0
	stop := time.Now().Add(meta.ProfileTime)
	for i := range doc.Benchmarks {
		b := &doc.Benchmarks[i]
		if b.Verdict != "regressed" {
			continue
		}
		b.Reproduce = reproduceCommand(*b)
		if meta.ProfileDir == "" || profiled == maxProfiled || time.Now().After(stop) {
			continue
		}
		profiled++
		p := profileBench(root, meta.BaseRoot, meta.ProfileDir, profileSlug(*b, used), *b, stop)
		b.Sites = p.sites
		if p.head == "" {
			continue
		}
		doc.Gofunc.Steps = append(doc.Gofunc.Steps, inspectStep("Inspect head allocations for "+b.Name, p.head, p.note))
		if p.base != "" {
			doc.Gofunc.Steps = append(doc.Gofunc.Steps, inspectStep("Compare with base for "+b.Name, p.base, ""))
		}
	}
	for _, leak := range doc.Leaks {
		if leak.Verdict == "leaked" {
			doc.Gofunc.Steps = append(doc.Gofunc.Steps, traceStep(root, leak))
		}
	}
}

func inspectStep(title, file, note string) GofuncStep {
	return GofuncStep{
		Title:   title,
		CLI:     "gofunc inspect " + shellQuote(file),
		File:    file,
		OpenURL: profilesURL,
		Note:    note,
		MCP:     map[string]any{"tool": "inspect", "arguments": map[string]any{"path": file}},
	}
}

func traceStep(root string, leak LeakJS) GofuncStep {
	rel, pkg := moduleOf(root, leak.Dir)
	mod := joinRoot(root, rel)
	return GofuncStep{
		Title:   "Trace the tests in " + leak.Package,
		CLI:     fmt.Sprintf("gofunc trace -dir %s -- go test %s", shellQuote(mod), shellQuote(pkg)),
		OpenURL: timelineURL,
		Note:    "The trace lists goroutines that are still waiting when the tests end, with the line they stopped at.",
		MCP: map[string]any{"tool": "run", "arguments": map[string]any{
			"dir": mod, "mode": "trace", "command": []string{"go", "test", pkg},
		}},
	}
}

// moduleOf splits a package directory into its module directory and a ./ path,
// both relative. gofunc copies the directory it is given before it runs, so
// that directory has to hold the go.mod.
func moduleOf(root, dir string) (string, string) {
	pkg := "."
	for at := path.Clean(filepath.ToSlash(dir)); ; at = path.Dir(at) {
		if at == "." || fileExists(filepath.Join(joinRoot(root, at), "go.mod")) {
			return at, pkg
		}
		if pkg == "." {
			pkg = "./" + path.Base(at)
		} else {
			pkg = "./" + path.Base(at) + "/" + strings.TrimPrefix(pkg, "./")
		}
	}
}

func reproduceCommand(b BenchJS) string {
	args := profileArgs(b.Name, profileIterations(b), "alloc.pprof")
	for i, a := range args {
		args[i] = shellQuote(a)
	}
	cmd := "go " + strings.Join(args, " ")
	if b.Dir != "." && b.Dir != "" {
		cmd = "cd " + shellQuote(b.Dir) + " && " + cmd
	}
	return cmd
}

// WriteFollowUp prints the same next steps to the log. The check does not declare
// any outputs, so on Chainguard Checks the log is all that is left of a run.
func WriteFollowUp(w io.Writer, root string, doc Document) {
	if doc.Verdict != "fail" {
		return
	}
	for _, b := range doc.Benchmarks {
		if b.Verdict != "regressed" {
			continue
		}
		fmt.Fprintln(w)
		if len(b.Sites) > 0 {
			fmt.Fprintf(w, "New allocations per op in %s:\n", b.Name)
			for _, s := range b.Sites {
				fmt.Fprintf(w, "  +%d  %s\n", s.Allocs, s.Function)
			}
		}
		fmt.Fprintf(w, "Profile %s on your machine, then open alloc.pprof at %s and pick alloc objects:\n  %s\n", b.Name, profilesURL, b.Reproduce)
	}
	for _, leak := range doc.Leaks {
		if leak.Verdict != "leaked" {
			continue
		}
		mod, pkg := moduleOf(root, leak.Dir)
		fmt.Fprintf(w, "\nFind the goroutine left by %s, if you have gofunc:\n  gofunc trace -dir %s -- go test %s\n",
			leak.Package, shellQuote(mod), shellQuote(pkg))
	}
}

var unsafeSlug = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// profileSlug names a profile after its package and benchmark. Two packages
// can hold the same benchmark name, so a repeat gets a number.
func profileSlug(b BenchJS, used map[string]bool) string {
	base := strings.Trim(unsafeSlug.ReplaceAllString(b.Dir+"-"+b.Name, "-"), "-")
	if len(base) > 100 {
		base = base[:100]
	}
	slug := base
	for i := 2; used[slug]; i++ {
		slug = base + "-" + strconv.Itoa(i)
	}
	used[slug] = true
	return slug
}

var plainArg = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

func shellQuote(s string) string {
	if plainArg.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func joinRoot(root, rel string) string {
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	return filepath.Join(root, filepath.FromSlash(rel))
}
