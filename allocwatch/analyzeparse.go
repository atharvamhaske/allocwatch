package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	vetLine   = regexp.MustCompile(`^(?:vet:\s+)?(.+?):(\d+)(?::(\d+))?:\s+(.*)$`)
	raceHead  = regexp.MustCompile(`(?i)^WARNING: DATA RACE`)
	framePath = regexp.MustCompile(`^\s*(.+\.go):(\d+)`)
	raceSide  = regexp.MustCompile(`(?i)^(?:previous )?(?:atomic )?(?:read|write) at 0x`)
	tidyMod   = regexp.MustCompile(`(?m)^--- current/go\.mod`)
	tidySum   = regexp.MustCompile(`(?m)^--- current/go\.sum`)
	// raceWrap is what go adds to a function name for a closure in it. The import
	// path and the name of a function can look the same, so those come first.
	raceWrap = regexp.MustCompile(`((?:^|/)[^/.]+\.[^/]*?)(?:\.func|\.gowrap|\.deferwrap|-range)\d[^/]*$`)
)

func parseVetOutput(root, module string, raw []byte) []Finding {
	var out []Finding
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "go:") {
			continue
		}
		m := vetLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		file := moduleRel(root, module, m[1])
		if file == "" {
			continue
		}
		msg := strings.TrimSpace(m[4])
		rule := vetRule(msg)
		out = append(out, Finding{
			File:     file,
			Line:     n,
			Analyzer: "vet",
			Rule:     rule,
			Message:  msg,
			URL:      "https://pkg.go.dev/cmd/vet",
		})
	}
	return out
}

func vetRule(msg string) string {
	msg = strings.ToLower(msg)
	switch {
	case strings.Contains(msg, "printf") || strings.Contains(msg, "format"):
		return "printf"
	case strings.Contains(msg, "unreachable"):
		return "unreachable"
	case strings.Contains(msg, "copylock") || strings.Contains(msg, "copies lock"):
		return "copylocks"
	case strings.Contains(msg, "nilness") || strings.Contains(msg, "nil "):
		return "nilness"
	default:
		return "vet"
	}
}

type staticcheckJSON struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Location struct {
		File   string `json:"file"`
		Line   int    `json:"line"`
		Column int    `json:"column"`
	} `json:"location"`
	Message string `json:"message"`
}

func parseStaticcheckJSON(root, module string, raw []byte) ([]Finding, error) {
	var out []Finding
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		var row staticcheckJSON
		if err := dec.Decode(&row); err != nil {
			if err == io.EOF {
				return out, nil
			}
			// staticcheck can mix a compile error with JSON. Keep what parsed.
			return out, err
		}
		if row.Code == "" && row.Message == "" {
			continue
		}
		file := moduleRel(root, module, row.Location.File)
		url := ""
		if row.Code != "" {
			url = "https://staticcheck.dev/docs/checks/#" + row.Code
		}
		out = append(out, Finding{
			File:     file,
			Line:     row.Location.Line,
			Analyzer: "staticcheck",
			Rule:     row.Code,
			Message:  row.Message,
			URL:      url,
		})
	}
}

type vulnMessage struct {
	OSV *struct {
		ID      string `json:"id"`
		Summary string `json:"summary"`
		Details string `json:"details"`
	} `json:"osv"`
	Finding *struct {
		OSV          string      `json:"osv"`
		FixedVersion string      `json:"fixed_version"`
		Trace        []vulnFrame `json:"trace"`
	} `json:"finding"`
}

type vulnFrame struct {
	Package  string `json:"package"`
	Function string `json:"function"`
	Receiver string `json:"receiver"`
	Position *struct {
		Filename string `json:"filename"`
		Line     int    `json:"line"`
	} `json:"position"`
}

func (f vulnFrame) name() string {
	name := f.Function
	if f.Receiver != "" {
		name = strings.TrimPrefix(f.Receiver, "*") + "." + name
	}
	if f.Package != "" {
		name = f.Package + "." + name
	}
	return name
}

// parseGovulncheckJSON returns one finding for each vulnerability. govulncheck
// prints one for each vulnerable function that the module reaches.
func parseGovulncheckJSON(root, module string, raw []byte) ([]Finding, error) {
	summaries := map[string]string{}
	reached := map[string][]string{}
	var findings []Finding
	var cut error
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		var msg vulnMessage
		if err := dec.Decode(&msg); err != nil {
			if err != io.EOF {
				cut = err
			}
			break
		}
		if msg.OSV != nil && msg.OSV.ID != "" {
			summaries[msg.OSV.ID] = firstNonEmpty(msg.OSV.Summary, msg.OSV.Details)
		}
		// Source mode reports a finding for a module even when no symbol is
		// reached. Keep only traces that name a function: those are reachable.
		if msg.Finding == nil || msg.Finding.OSV == "" || !reachableVuln(msg.Finding.Trace) {
			continue
		}
		id := msg.Finding.OSV
		if _, ok := reached[id]; !ok {
			file, line := vulnSite(root, module, msg.Finding.Trace)
			findings = append(findings, Finding{
				File:     file,
				Line:     line,
				Analyzer: "govulncheck",
				Rule:     id,
				URL:      "https://pkg.go.dev/vuln/" + id,
				Match:    []string{id},
			})
		}
		// The first frame is the vulnerable function, and the last one is ours.
		if name := msg.Finding.Trace[0].name(); !slices.Contains(reached[id], name) {
			reached[id] = append(reached[id], name)
		}
	}
	for i, f := range findings {
		names := reached[f.Rule]
		text := f.Rule + ": " + firstNonEmpty(summaries[f.Rule], "known vulnerability") + " (reaches " + names[0]
		if more := len(names) - 1; more > 0 {
			text += fmt.Sprintf(" and %d more", more)
		}
		findings[i].Message = text + ")"
	}
	return findings, cut
}

func reachableVuln(trace []vulnFrame) bool {
	for _, frame := range trace {
		if frame.Function != "" {
			return true
		}
	}
	return false
}

// vulnSite is the place in the repository that reaches the vulnerable function.
func vulnSite(root, module string, trace []vulnFrame) (string, int) {
	for i := len(trace) - 1; i >= 0; i-- {
		if at := trace[i].Position; at != nil && at.Filename != "" {
			if file := moduleRel(root, module, at.Filename); file != "" {
				return file, at.Line
			}
		}
	}
	return "", 0
}

// parseTidyDiff reads go mod tidy -diff, which has one part for each file.
func parseTidyDiff(module string, diff []byte) []Finding {
	name, msg := "go.mod", "go.mod or go.sum is not tidy"
	if !tidyMod.Match(diff) {
		if !tidySum.Match(diff) {
			return nil
		}
		name, msg = "go.sum", "go.sum is not tidy"
	}
	return []Finding{{
		File:     path.Join(module, name),
		Line:     1,
		Analyzer: "tidy",
		Rule:     "mod-tidy",
		Message:  msg,
		URL:      "https://go.dev/ref/mod#go-mod-tidy",
		// One key for the module, so a module that base left untidy never
		// fails a pull request that changes its requirements. Base and head are
		// compared module by module, so the key does not have to name it.
		Key: findingKey("tidy", "mod-tidy", "", ""),
	}}
}

func parseRaceOutput(root, module, pkg string, raw []byte) []Finding {
	text := string(raw)
	if !raceHead.MatchString(text) && !strings.Contains(text, "WARNING: DATA RACE") {
		return nil
	}
	var out []Finding
	chunks := strings.Split(text, "WARNING: DATA RACE")
	for _, chunk := range chunks[1:] {
		file, line, sites := raceSites(root, module, chunk)
		if len(sites) == 0 {
			sites = []string{pkg}
		}
		msg := "data race"
		if pkg != "" {
			msg = "data race in " + pkg
		}
		out = append(out, Finding{
			File:     file,
			Line:     line,
			Analyzer: "race",
			Rule:     "data-race",
			Message:  msg,
			URL:      "https://go.dev/doc/articles/race_detector",
			Match:    sites,
		})
	}
	return out
}

// raceSites reads the two accesses in one race report. Each site is the file
// and function in the repository that touched the memory. Line numbers and
// closure numbers are left out, because an unrelated edit moves them.
func raceSites(root, module, chunk string) (string, int, []string) {
	var file string
	var line int
	var sites []string
	lines := strings.Split(chunk, "\n")
	for i := 0; i < len(lines); i++ {
		if !raceSide.MatchString(strings.TrimSpace(lines[i])) {
			continue
		}
		top := ""
		for i++; i+1 < len(lines) && strings.TrimSpace(lines[i]) != ""; i += 2 {
			fn := strings.TrimSuffix(strings.TrimSpace(lines[i]), "()")
			fn = raceWrap.ReplaceAllString(fn, "$1")
			if top == "" {
				top = fn
			}
			if path, n := framePos(root, module, lines[i+1]); path != "" {
				if file == "" {
					file, line = path, n
				}
				top = path + siteSep + bareFunc(fn)
				break
			}
		}
		// The detector prints "[failed to restore the stack]" when it lost one.
		if top != "" && top[0] != '[' {
			sites = append(sites, top)
		}
	}
	return file, line, sites
}

// siteSep sits between the file and the function of a race site.
const siteSep = "\x00"

// bareFunc drops the import path from a function name. The file already says
// which package it is, and a moved package has another path.
func bareFunc(fn string) string {
	end := strings.IndexAny(fn, "([")
	if end < 0 {
		end = len(fn)
	}
	slash := strings.LastIndex(fn[:end], "/") + 1
	if _, name, ok := strings.Cut(fn[slash:], "."); ok {
		return name
	}
	return fn
}

func framePos(root, module, row string) (string, int) {
	m := framePath.FindStringSubmatch(row)
	if m == nil {
		return "", 0
	}
	n, _ := strconv.Atoi(m[2])
	return moduleRel(root, module, m[1]), n
}

// testsCutShort reports whether some tests never ran, so a race in them would
// not have been seen.
func testsCutShort(raw []byte) bool {
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "panic: ") || strings.HasPrefix(line, "fatal error: ") ||
			strings.HasSuffix(line, "[build failed]") || strings.HasSuffix(line, "[setup failed]") {
			return true
		}
	}
	return false
}

func skipNote(analyzer, reason string) string {
	reason = clipText(stripControls(reason), 1000)
	if reason == "" {
		reason = "the tool did not run"
	}
	return fmt.Sprintf("Skipped: %s: %s", analyzer, reason)
}

// skips collects the modules an analyzer could not finish, so one reason that
// holds for all of them is one note.
type skips struct {
	reasons []string
	modules map[string][]string
}

func (s *skips) add(m Module, reason string) {
	reason = clipText(stripControls(reason), 300)
	if s.modules == nil {
		s.modules = map[string][]string{}
	}
	if len(s.modules[reason]) == 0 {
		s.reasons = append(s.reasons, reason)
	}
	s.modules[reason] = append(s.modules[reason], clipText(stripControls(firstNonEmpty(m.Path, m.Dir)), 120))
}

// notes names the modules in every note. all is how many modules there are.
func (s *skips) notes(analyzer string, all int) []string {
	var out []string
	for _, reason := range s.reasons {
		who := s.modules[reason]
		names := strings.Join(who[:min(len(who), 5)], ", ")
		if more := len(who) - 5; more > 0 {
			names += fmt.Sprintf(" and %d more", more)
		}
		if all > 1 && len(who) == all {
			names = fmt.Sprintf("all %d modules", all)
		}
		out = append(out, skipNote(analyzer, names+": "+reason))
	}
	return out
}
