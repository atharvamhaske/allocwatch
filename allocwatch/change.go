package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Change is what git says the pull request did to the files: which ones moved,
// and which lines are new. A nil Change knows of neither.
type Change struct {
	from  map[string]string // path on head to path on base, for moved files
	to    map[string]string // the other way round
	added map[string][]span // lines on head that base does not have
}

type span struct{ first, last int }

// LoadChange compares the base revision with HEAD.
func LoadChange(root, base string) (*Change, error) {
	status, err := gitDiff(root, "--name-status", "-z", base, "HEAD")
	if err != nil {
		return nil, err
	}
	lines, err := gitDiff(root, "-U0", "--src-prefix=a/", "--dst-prefix=b/", base, "HEAD", "--", "*.go", "*go.mod", "*go.sum")
	if err != nil {
		return nil, err
	}
	c := parseRenames(status)
	c.added = parseAddedLines(bytes.NewReader(lines))
	return c, nil
}

func gitDiff(root string, args ...string) ([]byte, error) {
	args = append([]string{"-C", root, "-c", "core.quotePath=off", "diff", "-M", "--no-ext-diff", "--no-textconv", "--no-color"}, args...)
	var errBuf bytes.Buffer
	cmd := exec.Command("git", args...)
	cmd.Stderr = &errBuf
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git diff: %w: %s", err, oneLine(errBuf.String(), 200))
	}
	return out, nil
}

// parseRenames reads git diff --name-status -z. Every entry has one path, and a
// rename or a copy has two.
func parseRenames(raw []byte) *Change {
	c := &Change{from: map[string]string{}, to: map[string]string{}}
	parts := strings.Split(string(raw), "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		switch {
		case strings.HasPrefix(parts[i], "R") && i+2 < len(parts):
			c.from[parts[i+2]], c.to[parts[i+1]] = parts[i+1], parts[i+2]
			i++
		case strings.HasPrefix(parts[i], "C"):
			i++
		}
	}
	return c
}

var hunk = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

func parseAddedLines(r io.Reader) map[string][]span {
	out := map[string][]span{}
	file := ""
	skip := 0
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadString('\n')
		if err != nil && line == "" {
			return out
		}
		line = strings.TrimSuffix(line, "\n")
		if skip > 0 {
			// A changed line can look like a header, so the counts decide.
			if !strings.HasPrefix(line, `\`) {
				skip--
			}
			continue
		}
		if name, ok := strings.CutPrefix(line, "+++ b/"); ok {
			file = strings.TrimSuffix(name, "\t")
			continue
		}
		m := hunk.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		count := func(s string) int {
			if s == "" {
				return 1
			}
			n, _ := strconv.Atoi(s)
			return n
		}
		first, _ := strconv.Atoi(m[2])
		n := count(m[3])
		skip = count(m[1]) + n
		if n > 0 {
			out[file] = append(out[file], span{first, first + n - 1})
		}
	}
}

// basePath is where a file on head was on base.
func (c *Change) basePath(file string) string {
	if c != nil && c.from[file] != "" {
		return c.from[file]
	}
	return file
}

// headPath is where a file on base is on head.
func (c *Change) headPath(file string) string {
	if c != nil && c.to[file] != "" {
		return c.to[file]
	}
	return file
}

func (c *Change) isAdded(file string, line int) bool {
	if c == nil {
		return false
	}
	for _, s := range c.added[file] {
		if line >= s.first && line <= s.last {
			return true
		}
	}
	return false
}

// moved rewrites a finding from base to the paths that head uses.
func (c *Change) moved(f Finding) Finding {
	f.File = c.headPath(f.File)
	names := make([]string, len(f.Match))
	for i, name := range f.Match {
		if file, fn, ok := strings.Cut(name, siteSep); ok {
			name = c.headPath(file) + siteSep + fn
		}
		names[i] = name
	}
	f.Match = names
	return f
}

// baseModules are the modules on base to compare a head module with: the one in
// the same or the renamed directory, and any other that held a file which now has
// a finding here.
func (c *Change) baseModules(m Module, baseMods []Module, head []Finding, exists func(string) bool) []Module {
	var out []Module
	add := func(dir string) {
		for _, bm := range baseMods {
			if bm.Dir == dir {
				out = append(out, bm)
			}
		}
	}
	add(path.Dir(c.basePath(path.Join(m.Dir, "go.mod"))))
	for _, f := range head {
		old := c.basePath(f.File)
		if f.File == "" || !exists(old) {
			continue
		}
		owner := ownerOf(baseMods, old)
		known := owner == ""
		for _, bm := range out {
			known = known || bm.Dir == owner
		}
		if !known {
			add(owner)
		}
	}
	return out
}

// ownerOf is the directory of the module that holds a file, or empty.
func ownerOf(mods []Module, file string) string {
	owner := ""
	for _, m := range mods {
		inside := m.Dir == "." || strings.HasPrefix(file, m.Dir+"/")
		if inside && (owner == "" || owner == "." || len(m.Dir) > len(owner)) {
			owner = m.Dir
		}
	}
	return owner
}
