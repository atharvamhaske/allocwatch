package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxFindingText = 1024
	// maxFindings is the size of a report. It limits old findings only.
	maxFindings = 2000
)

// Finding is one static analysis result. Status is new or existing after the
// base and head runs are matched. The key ignores line numbers so a finding
// that only moved is still the same finding.
type Finding struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Analyzer string `json:"analyzer"`
	Rule     string `json:"rule"`
	Message  string `json:"message"`
	URL      string `json:"url"`
	Status   string `json:"status"`
	Key      string `json:"-"`
	// Match replaces the key for a tool that can report one problem in many
	// ways. Base has the finding when it has any of these names. A race is
	// named by its two sites, and a vulnerability by its ID.
	Match []string `json:"-"`
}

var (
	lineCol   = regexp.MustCompile(`:\d+(?::\d+)?`)
	hexAddr   = regexp.MustCompile(`0x[0-9a-fA-F]+`)
	spaceRun  = regexp.MustCompile(`\s+`)
	digitRun  = regexp.MustCompile(`\b\d+\b`)
	safeHTTPS = regexp.MustCompile(`^https://[A-Za-z0-9._~:/?#\[\]@!$&'()*+,;=%-]+$`)
)

func (f Finding) stableKey() string {
	if f.Key != "" {
		return f.Key
	}
	return findingKey(f.Analyzer, f.Rule, f.File, f.Message)
}

func findingKey(analyzer, rule, file, message string) string {
	parts := []string{
		strings.TrimSpace(analyzer),
		strings.TrimSpace(rule),
		cleanRel(file),
		normalizeMessage(message),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:16])
}

func normalizeMessage(msg string) string {
	msg = strings.TrimSpace(msg)
	msg = hexAddr.ReplaceAllString(msg, "0xADDR")
	msg = lineCol.ReplaceAllString(msg, "")
	msg = digitRun.ReplaceAllString(msg, "N")
	msg = spaceRun.ReplaceAllString(msg, " ")
	return strings.ToLower(msg)
}

func safeFindingPath(file string) string {
	cleaned := cleanRel(file)
	if cleaned == "" || cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
		return ""
	}
	return cleaned
}

func cleanRel(file string) string {
	file = strings.TrimSpace(file)
	file = strings.ReplaceAll(file, "\\", "/")
	if file == "" {
		return ""
	}
	cleaned := path.Clean(file)
	if cleaned == "." {
		return ""
	}
	return cleaned
}

// DiffFindings marks each head finding as new or existing. A finding is
// existing when the same stable key was already present on base, or when base
// has any of its Match names. Keys are counted, so a second copy of an old
// finding is new. Match names are not.
func DiffFindings(base, head []Finding) []Finding {
	return (*Change)(nil).diff(base, head)
}

// diff is DiffFindings with what git knows. Base findings follow their file when
// it was renamed. When head has more copies of a finding than base, the new ones
// are those on lines the pull request added.
func (c *Change) diff(base, head []Finding) []Finding {
	seen := map[string]int{}
	named := map[string]bool{}
	for _, f := range base {
		f = c.moved(sanitizeFinding(f))
		seen[f.stableKey()]++
		for _, name := range f.Match {
			named[name] = true
		}
	}
	out := make([]Finding, len(head))
	take := func(added bool) {
		for i, f := range head {
			if f = sanitizeFinding(f); c.isAdded(f.File, f.Line) != added {
				continue
			}
			f.Status = "new"
			if key := f.stableKey(); len(f.Match) > 0 {
				if slices.ContainsFunc(f.Match, func(name string) bool { return named[name] }) {
					f.Status = "existing"
				}
			} else if seen[key] > 0 {
				f.Status = "existing"
				seen[key]--
			}
			out[i] = f
		}
	}
	take(false)
	take(true)
	return out
}

// capFindings drops old findings past the limit. New ones always stay, because
// they decide the result.
func capFindings(rows []Finding) (kept []Finding, dropped int) {
	room := max(0, maxFindings-len(newFindings(rows)))
	kept = rows[:0]
	for _, f := range rows {
		if f.Status != "new" {
			if room == 0 {
				dropped++
				continue
			}
			room--
		}
		kept = append(kept, f)
	}
	return kept, dropped
}

func newFindings(rows []Finding) []Finding {
	var out []Finding
	for _, f := range rows {
		if f.Status == "new" {
			out = append(out, f)
		}
	}
	return out
}

func sanitizeFinding(f Finding) Finding {
	f.File = clipText(safeFindingPath(f.File), 512)
	if f.Line < 0 {
		f.Line = 0
	}
	f.Analyzer = clipText(stripControls(f.Analyzer), 64)
	f.Rule = clipText(stripControls(f.Rule), 128)
	f.Message = clipText(stripControls(f.Message), maxFindingText)
	f.URL = httpsURL(f.URL)
	if f.Status != "new" && f.Status != "existing" {
		f.Status = ""
	}
	return f
}

func stripControls(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

func clipText(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n && len(s) <= n*4 {
		if len(s) <= n {
			return s
		}
	}
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func httpsURL(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 512 || !safeHTTPS.MatchString(s) || strings.Contains(s, "..") {
		return ""
	}
	return s
}

// findingHosts are the sites the analyzers point at.
var findingHosts = []string{"go.dev", "pkg.go.dev", "staticcheck.dev"}

// trustedURL returns a finding's URL when the page may link to it: the sites of
// the analyzers, and the repository when that is on GitHub.
func trustedURL(repoURL, s string) string {
	u, err := url.Parse(httpsURL(s))
	if err != nil || u.User != nil {
		return ""
	}
	repo := strings.TrimRight(httpsURL(repoURL), "/") + "/"
	if slices.Contains(findingHosts, u.Host) || u.Host == "github.com" && len(repo) > len("https://github.com/") && strings.HasPrefix(s, repo) {
		return s
	}
	return ""
}

// moduleRel turns a path a tool printed into one relative to the repository. The
// tools run in the module directory, so a relative path starts there.
func moduleRel(root, module, file string) string {
	file = strings.ReplaceAll(strings.TrimSpace(file), "\\", "/")
	switch {
	case file == "":
		return ""
	case path.IsAbs(file):
		return relToRoot(root, file)
	}
	return safeFindingPath(path.Join(module, file))
}

func relToRoot(root, file string) string {
	file = strings.TrimSpace(file)
	if file == "" {
		return ""
	}
	file = strings.ReplaceAll(file, "\\", "/")
	root = strings.ReplaceAll(root, "\\", "/")
	root = strings.TrimRight(root, "/")
	if root != "" && (file == root || strings.HasPrefix(file, root+"/")) {
		file = strings.TrimPrefix(file, root)
		file = strings.TrimPrefix(file, "/")
	}
	file = strings.TrimPrefix(file, "./")
	cleaned := cleanRel(file)
	if cleaned == "" || cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
		return ""
	}
	return cleaned
}
