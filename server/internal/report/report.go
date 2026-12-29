// Package report reads and checks AllocWatch schema 1 and schema 2 reports.
// The fields are described in allocwatch/SCHEMA.md. Schema 1 reports have no
// findings array. Schema 2 adds findings and stays readable here.
package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	Schema1 = 1
	Schema  = 2
)

// Limits on what one report can hold. They are far above what a real run
// writes and keep one upload from creating a huge number of rows.
const (
	maxRows     = 5000
	maxSites    = 20
	maxHints    = 50
	maxSteps    = 200
	maxFindings = 2000
	maxName     = 1024
	maxText     = 8192
	maxValue    = 1e18
)

type Document struct {
	Schema      int             `json:"schema"`
	Tool        string          `json:"tool"`
	Verdict     string          `json:"verdict"`
	GeneratedAt string          `json:"generatedAt"`
	Meta        Meta            `json:"meta"`
	Thresholds  Thresholds      `json:"thresholds"`
	Benchmarks  Rows[Benchmark] `json:"benchmarks"`
	Leaks       Rows[Leak]      `json:"leaks"`
	Findings    Rows[Finding]   `json:"findings"`
	Skipped     Rows[Skip]      `json:"skipped"`
	Hints       []string        `json:"hints"`
	Gofunc      Gofunc          `json:"gofunc"`
}

// Rows stops decoding at maxRows. Two megabytes of "{}," is 700,000 rows, and
// that would become hundreds of megabytes of structs before any check ran.
type Rows[T any] []T

func (r *Rows[T]) UnmarshalJSON(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	start, err := dec.Token()
	if err != nil {
		return err
	}
	*r = nil
	if start == nil {
		return nil
	}
	if start != json.Delim('[') {
		return errors.New("expected an array")
	}
	rows := Rows[T]{}
	for dec.More() {
		if len(rows) == maxRows {
			return fmt.Errorf("an array has more than %d rows", maxRows)
		}
		var row T
		if err := dec.Decode(&row); err != nil {
			return err
		}
		rows = append(rows, row)
	}
	*r = rows
	return nil
}

type Meta struct {
	BaseSHA   string `json:"baseSha"`
	HeadSHA   string `json:"headSha"`
	GoVersion string `json:"goVersion"`
	Count     int    `json:"count"`
	Benchtime string `json:"benchtime"`
	RepoURL   string `json:"repoUrl"`
	Workspace string `json:"workspace"`
}

type Thresholds struct {
	AllocsPct      float64 `json:"allocsPct"`
	AllocsMin      float64 `json:"allocsMin"`
	BytesPct       float64 `json:"bytesPct"`
	BytesMin       float64 `json:"bytesMin"`
	GoroutineSlack int     `json:"goroutineSlack"`
}

type Metric struct {
	Base   *float64 `json:"base"`
	Head   *float64 `json:"head"`
	Delta  *float64 `json:"delta"`
	Pct    *float64 `json:"pct"`
	Failed bool     `json:"failed"`
}

type Site struct {
	Function string `json:"function"`
	Allocs   int    `json:"allocs"`
}

type Benchmark struct {
	Package   string `json:"package"`
	Name      string `json:"name"`
	Dir       string `json:"dir"`
	File      string `json:"file"`
	Line      int    `json:"line"`
	Status    string `json:"status"`
	Verdict   string `json:"verdict"`
	Allocs    Metric `json:"allocs"`
	Bytes     Metric `json:"bytes"`
	Ns        Metric `json:"ns"`
	Sites     []Site `json:"sites,omitempty"`
	Reproduce string `json:"reproduce,omitempty"`
}

type Leak struct {
	Package    string `json:"package"`
	Dir        string `json:"dir"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	BaseDelta  *int   `json:"baseDelta"`
	HeadDelta  *int   `json:"headDelta"`
	BaseStatus string `json:"baseStatus"`
	HeadStatus string `json:"headStatus"`
	Verdict    string `json:"verdict"`
	Reason     string `json:"reason"`
}

type Skip struct {
	Package string `json:"package"`
	Reason  string `json:"reason"`
}

type Finding struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Analyzer string `json:"analyzer"`
	Rule     string `json:"rule"`
	Message  string `json:"message"`
	URL      string `json:"url"`
	Status   string `json:"status"`
}

type MCPCall struct {
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments"`
}

type Step struct {
	Title   string  `json:"title"`
	CLI     string  `json:"cli"`
	MCP     MCPCall `json:"mcp"`
	File    string  `json:"file,omitempty"`
	OpenURL string  `json:"openUrl"`
	Note    string  `json:"note,omitempty"`
}

type Gofunc struct {
	Available bool       `json:"available"`
	LabURL    string     `json:"labUrl"`
	Steps     Rows[Step] `json:"steps"`
}

// Decode reads exactly one report and validates it. Fields the schema does not
// name are dropped, so only checked data is ever stored.
func Decode(r io.Reader) (Document, error) {
	var doc Document
	dec := json.NewDecoder(r)
	if err := dec.Decode(&doc); err != nil {
		return Document{}, fmt.Errorf("not valid JSON for a report: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err != nil {
			return Document{}, fmt.Errorf("could not read past the report: %w", err)
		}
		return Document{}, errors.New("there is extra data after the report")
	}
	return doc, doc.Validate()
}

// Counts returns how many benchmarks regressed, how many packages leaked, and
// how many static analysis findings are new.
func (d Document) Counts() (regressed, leaked int) {
	regressed, leaked, _ = d.Totals()
	return regressed, leaked
}

// Totals is Counts plus the number of new static analysis findings.
func (d Document) Totals() (regressed, leaked, findings int) {
	for _, b := range d.Benchmarks {
		if b.Verdict == "regressed" {
			regressed++
		}
	}
	for _, l := range d.Leaks {
		if l.Verdict == "leaked" {
			leaked++
		}
	}
	for _, f := range d.Findings {
		if f.Status == "new" {
			findings++
		}
	}
	return regressed, leaked, findings
}

func (d Document) Validate() error {
	c := &checker{}
	c.check(d.Schema == Schema1 || d.Schema == Schema, "schema", "must be 1 or 2")
	c.check(d.Tool == "allocwatch", "tool", `must be "allocwatch"`)
	c.oneOf("verdict", d.Verdict, "pass", "fail", "skipped")
	_, err := time.Parse(time.RFC3339, d.GeneratedAt)
	c.check(err == nil, "generatedAt", "must be an RFC 3339 time")

	c.check(sha.MatchString(d.Meta.BaseSHA), "meta.baseSha", "must be a full commit SHA")
	c.check(sha.MatchString(d.Meta.HeadSHA), "meta.headSha", "must be a full commit SHA")
	c.text("meta.goVersion", d.Meta.GoVersion, 64)
	c.text("meta.benchtime", d.Meta.Benchtime, 32)
	c.text("meta.workspace", d.Meta.Workspace, maxName)
	c.check(d.Meta.Count >= 0 && d.Meta.Count <= 1000, "meta.count", "is out of range")
	c.check(d.Meta.RepoURL == "" || httpsURL(d.Meta.RepoURL), "meta.repoUrl", "must be an https URL")

	for field, v := range map[string]float64{
		"allocsPct": d.Thresholds.AllocsPct, "allocsMin": d.Thresholds.AllocsMin,
		"bytesPct": d.Thresholds.BytesPct, "bytesMin": d.Thresholds.BytesMin,
		"goroutineSlack": float64(d.Thresholds.GoroutineSlack),
	} {
		c.check(inRange(v), "thresholds."+field, "is out of range")
	}

	c.rows("benchmarks", len(d.Benchmarks), maxRows, d.Benchmarks == nil)
	c.rows("leaks", len(d.Leaks), maxRows, d.Leaks == nil)
	if d.Schema == Schema1 {
		c.check(len(d.Findings) == 0, "findings", "is not part of schema 1")
	} else {
		c.rows("findings", len(d.Findings), maxFindings, d.Findings == nil)
	}
	c.rows("skipped", len(d.Skipped), maxRows, d.Skipped == nil)
	c.rows("hints", len(d.Hints), maxHints, d.Hints == nil)
	c.rows("gofunc.steps", len(d.Gofunc.Steps), maxSteps, d.Gofunc.Steps == nil)
	if c.err != nil {
		return c.err
	}

	seen := make(map[[2]string]bool, len(d.Benchmarks))
	for i, b := range d.Benchmarks {
		at := fmt.Sprintf("benchmarks[%d]", i)
		c.benchmark(at, b)
		key := [2]string{b.Package, b.Name}
		c.check(!seen[key], at, "repeats an earlier package and name")
		seen[key] = true
	}
	for i, l := range d.Leaks {
		c.leak(fmt.Sprintf("leaks[%d]", i), l)
	}
	for i, f := range d.Findings {
		c.finding(fmt.Sprintf("findings[%d]", i), f)
	}
	for i, s := range d.Skipped {
		at := fmt.Sprintf("skipped[%d]", i)
		c.text(at+".package", s.Package, maxName)
		c.text(at+".reason", s.Reason, maxText)
	}
	for i, h := range d.Hints {
		c.text(fmt.Sprintf("hints[%d]", i), h, maxText)
	}
	c.check(d.Gofunc.LabURL == "" || gofuncURL(d.Gofunc.LabURL), "gofunc.labUrl", "must be a gofunc.xyz URL")
	for i, s := range d.Gofunc.Steps {
		at := fmt.Sprintf("gofunc.steps[%d]", i)
		c.text(at+".title", s.Title, maxText)
		c.text(at+".cli", s.CLI, maxText)
		c.text(at+".file", s.File, maxText)
		c.text(at+".note", s.Note, maxText)
		c.oneOf(at+".mcp.tool", s.MCP.Tool, "inspect", "run")
		c.check(gofuncURL(s.OpenURL), at+".openUrl", "must be a gofunc.xyz URL")
	}

	regressed, leaked, findings := d.Totals()
	switch d.Verdict {
	case "fail":
		c.check(regressed+leaked+findings > 0, "verdict", "is fail, but nothing regressed, leaked, or introduced a finding")
	case "pass":
		c.check(regressed+leaked+findings == 0, "verdict", "is pass, but something regressed, leaked, or introduced a finding")
	case "skipped":
		c.check(len(d.Benchmarks)+len(d.Leaks)+len(d.Findings) == 0, "verdict", "is skipped, but the report has results")
	}
	return c.err
}

// checker keeps the first problem it finds.
type checker struct{ err error }

func (c *checker) check(ok bool, field, problem string) {
	if !ok && c.err == nil {
		c.err = fmt.Errorf("%s %s", field, problem)
	}
}

func (c *checker) text(field, s string, limit int) {
	c.check(len(s) <= limit, field, fmt.Sprintf("is longer than %d bytes", limit))
	c.check(strings.IndexFunc(s, unicode.IsControl) < 0, field, "has control characters")
}

func (c *checker) required(field, s string, limit int) {
	c.check(s != "", field, "is empty")
	c.text(field, s, limit)
}

func (c *checker) oneOf(field, s string, allowed ...string) {
	for _, a := range allowed {
		if s == a {
			return
		}
	}
	c.check(false, field, "must be one of "+strings.Join(allowed, ", "))
}

func (c *checker) rows(field string, n, limit int, missing bool) {
	c.check(!missing, field, "must be an array")
	c.check(n <= limit, field, fmt.Sprintf("has more than %d rows", limit))
}

func (c *checker) relPath(field, s string) {
	c.text(field, s, maxName)
	ok := s == "" || (path.Clean(s) == s && !path.IsAbs(s) && s != ".." && !strings.HasPrefix(s, "../"))
	c.check(ok, field, "must be a path inside the repository")
}

func (c *checker) benchmark(at string, b Benchmark) {
	c.required(at+".package", b.Package, maxName)
	c.required(at+".name", b.Name, maxName)
	c.relPath(at+".dir", b.Dir)
	c.relPath(at+".file", b.File)
	c.check(b.Line >= 0, at+".line", "is negative")
	c.text(at+".reproduce", b.Reproduce, maxText)
	c.check(len(b.Sites) <= maxSites, at+".sites", fmt.Sprintf("has more than %d rows", maxSites))
	for _, s := range b.Sites {
		c.required(at+".sites.function", s.Function, maxName)
		c.check(s.Allocs > 0, at+".sites.allocs", "must be positive")
	}

	c.oneOf(at+".status", b.Status, "compared", "added", "removed")
	switch b.Status {
	case "compared":
		c.oneOf(at+".verdict", b.Verdict, "ok", "regressed")
	default:
		c.oneOf(at+".verdict", b.Verdict, b.Status)
	}
	c.check(!b.Ns.Failed, at+".ns.failed", "must be false, because timing never gates")
	c.check((b.Allocs.Failed || b.Bytes.Failed) == (b.Verdict == "regressed"), at+".verdict", "does not match its metrics")
	for _, m := range []struct {
		name string
		Metric
	}{{"allocs", b.Allocs}, {"bytes", b.Bytes}, {"ns", b.Ns}} {
		field := at + "." + m.name
		c.check((m.Base != nil) == (b.Status != "added"), field+".base", "does not match the status")
		c.check((m.Head != nil) == (b.Status != "removed"), field+".head", "does not match the status")
		c.check(m.Base == nil || inRange(*m.Base), field+".base", "is out of range")
		c.check(m.Head == nil || inRange(*m.Head), field+".head", "is out of range")
		c.check(m.Delta == nil || math.Abs(*m.Delta) <= maxValue, field+".delta", "is out of range")
	}
}

func (c *checker) finding(at string, f Finding) {
	c.relPath(at+".file", f.File)
	c.check(f.Line >= 0, at+".line", "is negative")
	c.required(at+".analyzer", f.Analyzer, 64)
	c.text(at+".rule", f.Rule, 128)
	c.required(at+".message", f.Message, maxText)
	c.check(f.URL == "" || httpsURL(f.URL), at+".url", "must be an https URL")
	c.oneOf(at+".status", f.Status, "new", "existing")
}

func (c *checker) leak(at string, l Leak) {
	c.required(at+".package", l.Package, maxName)
	c.relPath(at+".dir", l.Dir)
	c.relPath(at+".file", l.File)
	c.check(l.Line >= 0, at+".line", "is negative")
	c.text(at+".reason", l.Reason, maxText)
	c.oneOf(at+".baseStatus", l.BaseStatus, "measured", "skipped-testmain", "missing")
	c.oneOf(at+".headStatus", l.HeadStatus, "measured", "skipped-testmain", "missing")
	c.oneOf(at+".verdict", l.Verdict, "ok", "leaked", "skipped")
	c.check(l.BaseDelta == nil || *l.BaseDelta >= 0, at+".baseDelta", "is negative")
	c.check(l.HeadDelta == nil || *l.HeadDelta >= 0, at+".headDelta", "is negative")
}

var sha = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

func inRange(v float64) bool { return v >= 0 && v <= maxValue }

func httpsURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && len(s) <= maxName && u.Scheme == "https" && u.Host != "" && u.User == nil &&
		strings.IndexFunc(s, unicode.IsControl) < 0
}

func gofuncURL(s string) bool {
	u, err := url.Parse(s)
	return httpsURL(s) && err == nil && u.Host == "gofunc.xyz"
}
