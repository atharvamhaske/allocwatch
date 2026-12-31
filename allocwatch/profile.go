package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Profiling reruns the benchmark, so a pull request that regresses
	// hundreds of rows must not turn into hundreds of extra runs.
	maxProfiled    = 10
	maxProfileIter = 1000
	// Below this many iterations, setup work drowns the per-op numbers.
	minSiteIter    = 20
	profileTimeout = 2 * time.Minute
)

// AllocSite is a function that allocates more on head than on base.
type AllocSite struct {
	Function string `json:"function"`
	Allocs   int    `json:"allocs"`
}

type benchProfile struct {
	base, head string
	sites      []AllocSite
	note       string
}

// profileBench saves an allocation profile for one benchmark on head and base
// and lists the functions behind the rise. It never changes the verdict.
func profileBench(root, baseRoot, dir, slug string, b BenchJS, stop time.Time) benchProfile {
	iter := profileIterations(b)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return benchProfile{note: "Could not create the profile directory."}
	}
	head := filepath.Join(dir, slug+".head.alloc.pprof")
	if err := runMemProfile(root, b, iter, head, stop); err != nil {
		return benchProfile{note: "Could not profile head: " + oneLine(err.Error(), 300)}
	}
	out := benchProfile{head: head}
	if baseRoot == "" {
		return out
	}
	base := filepath.Join(dir, slug+".base.alloc.pprof")
	if err := runMemProfile(baseRoot, b, iter, base, stop); err != nil {
		out.note = "Could not profile base: " + oneLine(err.Error(), 300)
		return out
	}
	out.base = base
	if iter >= minSiteIter {
		out.sites = allocSites(base, head, iter)
	}
	return out
}

// profileIterations aims for about two seconds of work, and always uses the
// same count on both sides so the two profiles can be subtracted.
func profileIterations(b BenchJS) int {
	slowest := 0.0
	for _, v := range []*float64{b.Ns.Base, b.Ns.Head} {
		if v != nil {
			slowest = math.Max(slowest, *v)
		}
	}
	if slowest <= 0 {
		return 100
	}
	return int(math.Min(maxProfileIter, math.Max(1, 2e9/slowest)))
}

func benchPattern(name string) string {
	parts := strings.Split(name, "/")
	for i, p := range parts {
		parts[i] = "^" + regexp.QuoteMeta(p) + "$"
	}
	return strings.Join(parts, "/")
}

func profileArgs(name string, iter int, out string) []string {
	return []string{
		"test", "-run=^$", "-bench=" + benchPattern(name), "-count=1",
		"-benchtime=" + strconv.Itoa(iter) + "x",
		// The default rate samples about one allocation per 512 KiB, which
		// misses small benchmarks entirely.
		"-memprofilerate=1", "-memprofile=" + out, ".",
	}
}

func runMemProfile(root string, b BenchJS, iter int, out string, stop time.Time) error {
	pkgDir := joinRoot(root, b.Dir)
	bin, err := os.CreateTemp("", "allocwatch-bench-*")
	if err != nil {
		return err
	}
	bin.Close()
	defer os.Remove(bin.Name())

	ctx, cancel := context.WithTimeout(context.Background(), min(profileTimeout, time.Until(stop)))
	defer cancel()
	args := profileArgs(b.Name, iter, out)
	// -memprofile makes go test keep the test binary in the package directory.
	args = append(args[:1:1], append([]string{"-vet=off", "-o", bin.Name()}, args[1:]...)...)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = pkgDir
	cmd.Env = append(os.Environ(), "GOWORK="+goWorkFor(root, pkgDir))
	var text bytes.Buffer
	cmd.Stdout, cmd.Stderr = &text, &text
	if err := runGroup(cmd); err != nil {
		return fmt.Errorf("%w: %s", err, lastBytes(text.String(), 300))
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		return err
	}
	trimmed, err := keepAllocTypes(raw)
	if err != nil {
		return err
	}
	return os.WriteFile(out, trimmed, 0o600)
}

// goWorkFor returns the go.work that lists the module of pkgDir, or "off".
func goWorkFor(root, pkgDir string) string {
	work := filepath.Join(root, "go.work")
	if !fileExists(work) {
		return "off"
	}
	modDir, _, err := nearestModule(root, pkgDir)
	if err != nil {
		return work
	}
	if known, ok := workFor.Load(modDir); ok {
		return known.(string)
	}
	found := work
	defer func() { workFor.Store(modDir, found) }()
	cmd := exec.Command("go", "list", "-m", "-f", "{{.Dir}}")
	cmd.Dir = filepath.Dir(work)
	cmd.Env = append(os.Environ(), "GOWORK="+work)
	text, err := cmd.Output()
	if err != nil || slices.Contains(strings.Split(strings.TrimSpace(string(text)), "\n"), modDir) {
		return found
	}
	found = "off"
	return found
}

// workFor remembers the answer for each module directory, because go list takes
// a while and every analyzer asks again.
var workFor sync.Map

// allocSites subtracts base from head with go tool pprof, which ships with Go.
// Any failure means the report has no site list, never a failed check.
func allocSites(base, head string, iter int) []AllocSite {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "tool", "pprof", "-top", "-nodecount=40",
		"-nodefraction=0", "-sample_index=alloc_objects", "-diff_base="+base, head)
	text, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parseTop(string(text), iter)
}

// parseTop reads the flat column of pprof -top and turns totals into allocs/op.
func parseTop(text string, iter int) []AllocSite {
	var out []AllocSite
	inTable := false
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "flat" && fields[1] == "flat%" {
			inTable = true
			continue
		}
		if !inTable || len(fields) < 6 {
			continue
		}
		total, err := strconv.ParseFloat(fields[0], 64)
		if err != nil {
			continue
		}
		perOp := int(math.Round(total / float64(iter)))
		if perOp < 1 {
			continue
		}
		name := strings.TrimSuffix(strings.Join(fields[5:], " "), " (inline)")
		out = append(out, AllocSite{Function: name, Allocs: perOp})
		if len(out) == 8 {
			break
		}
	}
	return out
}

// keepAllocTypes drops the inuse_objects and inuse_space sample types.
// gofunc ranks a profile by its last sample type, so with the inuse types in
// place an allocation profile is ranked by what is still live at exit.
func keepAllocTypes(raw []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("read profile: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(zr, 64<<20))
	if err != nil {
		return nil, fmt.Errorf("read profile: %w", err)
	}
	const (
		fieldSampleType    = 1
		fieldSample        = 2
		fieldDefaultSample = 14
	)
	var out []byte
	types := 0
	err = eachField(data, func(num int, whole, body []byte) error {
		switch num {
		case fieldSampleType:
			types++
			if types > 2 {
				return nil
			}
		case fieldSample:
			sample, err := firstTwoValues(body)
			if err != nil {
				return err
			}
			out = append(out, fieldSample<<3|2)
			out = binary.AppendUvarint(out, uint64(len(sample)))
			out = append(out, sample...)
			return nil
		case fieldDefaultSample:
			return nil
		}
		out = append(out, whole...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if types != 4 {
		return nil, fmt.Errorf("expected 4 sample types in a memory profile, found %d", types)
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(out); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func firstTwoValues(sample []byte) ([]byte, error) {
	const fieldValue = 2
	var out, values []byte
	kept := 0
	keep := func(v uint64) {
		if kept < 2 {
			values = binary.AppendUvarint(values, v)
			kept++
		}
	}
	err := eachField(sample, func(num int, whole, body []byte) error {
		if num != fieldValue {
			out = append(out, whole...)
			return nil
		}
		for len(body) > 0 {
			v, n := binary.Uvarint(body)
			if n <= 0 {
				return errBadProfile
			}
			keep(v)
			body = body[n:]
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out = append(out, fieldValue<<3|2)
	out = binary.AppendUvarint(out, uint64(len(values)))
	return append(out, values...), nil
}

var errBadProfile = errors.New("profile is not a valid pprof file")

// eachField walks one protobuf message. whole is the field with its tag, and
// body is the payload: the bytes of a length-delimited field or a raw varint.
func eachField(msg []byte, fn func(num int, whole, body []byte) error) error {
	for len(msg) > 0 {
		tag, n := binary.Uvarint(msg)
		if n <= 0 {
			return errBadProfile
		}
		start, end := n, 0
		switch tag & 7 {
		case 0:
			_, m := binary.Uvarint(msg[n:])
			if m <= 0 {
				return errBadProfile
			}
			end = n + m
		case 1:
			end = n + 8
		case 2:
			size, m := binary.Uvarint(msg[n:])
			if m <= 0 || size > uint64(len(msg)) {
				return errBadProfile
			}
			start = n + m
			end = start + int(size)
		case 5:
			end = n + 4
		default:
			return errBadProfile
		}
		if end > len(msg) {
			return errBadProfile
		}
		if err := fn(int(tag>>3), msg[:end], msg[start:end]); err != nil {
			return err
		}
		msg = msg[end:]
	}
	return nil
}

func lastBytes(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = s[len(s)-n:]
	}
	return s
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		s = s[:n]
	}
	return strings.ToValidUTF8(s, "")
}
