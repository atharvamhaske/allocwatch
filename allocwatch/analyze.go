package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	staticcheckPkg     = "honnef.co/go/tools/cmd/staticcheck@v0.8.2"
	govulncheckPkg     = "golang.org/x/vuln/cmd/govulncheck@v1.11.0"
	staticcheckVersion = "v0.8.2"
	govulncheckVersion = "v1.11.0"
	maxToolOutput      = 8 << 20
	defaultAnalyzeTime = 8 * time.Minute
)

// AnalyzeConfig is the static analysis stage. Each analyzer can be turned off
// with its environment toggle. A missing tool is recorded and never fails.
type AnalyzeConfig struct {
	Root        string
	BaseRoot    string
	Work        string
	Vet         bool
	Staticcheck bool
	Govuln      bool
	Tidy        bool
	Race        bool
	Budget      time.Duration
}

// AnalyzeResult is the compared findings plus skip notes for the log.
type AnalyzeResult struct {
	Findings []Finding `json:"findings"`
	Skipped  []string  `json:"skipped"`
}

func envOn(name string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return fallback
	}
	switch strings.ToLower(v) {
	case "0", "false", "off", "no":
		return false
	default:
		return true
	}
}

func analyzeBudget() time.Duration {
	v := strings.TrimSpace(os.Getenv("ALLOCWATCH_STATIC_BUDGET"))
	if v == "" {
		return defaultAnalyzeTime
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return defaultAnalyzeTime
	}
	if d > 20*time.Minute {
		return 20 * time.Minute
	}
	return d
}

// RunAnalysis runs each enabled analyzer on base and head and returns the
// findings that head has, marked new or existing.
func RunAnalysis(cfg AnalyzeConfig) (AnalyzeResult, error) {
	if cfg.Budget <= 0 {
		cfg.Budget = defaultAnalyzeTime
	}
	if cfg.Work == "" {
		return AnalyzeResult{}, fmt.Errorf("analyze needs a work directory")
	}
	if err := os.MkdirAll(cfg.Work, 0o755); err != nil {
		return AnalyzeResult{}, err
	}
	deadline := time.Now().Add(cfg.Budget)
	mods, err := ScanRepo(cfg.Root)
	if err != nil {
		return AnalyzeResult{}, err
	}
	var baseMods []Module
	if cfg.BaseRoot != "" {
		baseMods, _ = ScanRepo(cfg.BaseRoot)
	}

	tools := toolset{dir: filepath.Join(cfg.Work, "tools")}
	if err := os.MkdirAll(tools.dir, 0o755); err != nil {
		return AnalyzeResult{}, err
	}

	var skipped []string
	head := []Finding{}
	base := []Finding{}

	runSide := func(root string, modules []Module, into *[]Finding) {
		if root == "" || len(modules) == 0 {
			return
		}
		if cfg.Vet {
			if time.Now().After(deadline) {
				skipped = append(skipped, skipNote("vet", "the static analysis time budget ran out"))
			} else {
				rows, note := runVet(root, modules, deadline)
				*into = append(*into, rows...)
				if note != "" {
					skipped = append(skipped, note)
				}
			}
		}
		if cfg.Staticcheck {
			if time.Now().After(deadline) {
				skipped = append(skipped, skipNote("staticcheck", "the static analysis time budget ran out"))
			} else if bin, err := tools.staticcheck(deadline); err != nil {
				skipped = append(skipped, skipNote("staticcheck", err.Error()))
			} else {
				rows, note := runStaticcheck(bin, root, modules, deadline)
				*into = append(*into, rows...)
				if note != "" {
					skipped = append(skipped, note)
				}
			}
		}
		if cfg.Govuln {
			if time.Now().After(deadline) {
				skipped = append(skipped, skipNote("govulncheck", "the static analysis time budget ran out"))
			} else if bin, err := tools.govulncheck(deadline); err != nil {
				skipped = append(skipped, skipNote("govulncheck", err.Error()))
			} else {
				rows, note := runGovulncheck(bin, root, modules, deadline)
				*into = append(*into, rows...)
				if note != "" {
					skipped = append(skipped, note)
				}
			}
		}
		if cfg.Tidy {
			if time.Now().After(deadline) {
				skipped = append(skipped, skipNote("tidy", "the static analysis time budget ran out"))
			} else {
				rows, note := runTidy(root, modules, cfg.Work, deadline)
				*into = append(*into, rows...)
				if note != "" {
					skipped = append(skipped, note)
				}
			}
		}
		if cfg.Race {
			if time.Now().After(deadline) {
				skipped = append(skipped, skipNote("race", "the static analysis time budget ran out"))
			} else if !hasCCompiler() {
				skipped = append(skipped, skipNote("race", "no C compiler is installed, and the race detector needs one"))
			} else {
				rows, note := runRace(root, modules, deadline)
				*into = append(*into, rows...)
				if note != "" {
					skipped = append(skipped, note)
				}
			}
		}
	}

	// Head first so a budget skip still reports what the pull request has.
	runSide(cfg.Root, mods, &head)
	runSide(cfg.BaseRoot, baseMods, &base)

	out := AnalyzeResult{
		Findings: DiffFindings(base, head),
		Skipped:  uniqueStrings(skipped),
	}
	if out.Findings == nil {
		out.Findings = []Finding{}
	}
	if out.Skipped == nil {
		out.Skipped = []string{}
	}
	return out, nil
}

type toolset struct {
	dir        string
	staticBin  string
	govulnBin  string
	staticErr  error
	govulnErr  error
	staticDone bool
	govulnDone bool
}

func (t *toolset) staticcheck(deadline time.Time) (string, error) {
	if t.staticDone {
		return t.staticBin, t.staticErr
	}
	t.staticDone = true
	t.staticBin, t.staticErr = t.ensure("staticcheck", staticcheckPkg, staticcheckVersion, deadline)
	return t.staticBin, t.staticErr
}

func (t *toolset) govulncheck(deadline time.Time) (string, error) {
	if t.govulnDone {
		return t.govulnBin, t.govulnErr
	}
	t.govulnDone = true
	t.govulnBin, t.govulnErr = t.ensure("govulncheck", govulncheckPkg, govulncheckVersion, deadline)
	return t.govulnBin, t.govulnErr
}

func (t *toolset) ensure(name, pkg, version string, deadline time.Time) (string, error) {
	dest := filepath.Join(t.dir, name)
	if fileExists(dest) {
		return dest, nil
	}
	if p, err := exec.LookPath(name); err == nil && toolHasVersion(p, version) {
		return p, nil
	}
	remain := time.Until(deadline)
	if remain < 15*time.Second {
		return "", fmt.Errorf("not enough time left to install %s", name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), minDuration(remain, 3*time.Minute))
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "install", pkg)
	cmd.Env = append(os.Environ(),
		"GOBIN="+t.dir,
		"GOTOOLCHAIN=local",
	)
	var errBuf bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("could not install %s %s: %s", name, version, clipText(msg, 240))
	}
	if !fileExists(dest) {
		return "", fmt.Errorf("%s installed but the binary is missing", name)
	}
	return dest, nil
}

func toolHasVersion(bin, version string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		cmd = exec.CommandContext(ctx, bin, "version")
		out, err = cmd.CombinedOutput()
		if err != nil {
			return false
		}
	}
	return strings.Contains(string(out), strings.TrimPrefix(version, "v")) || strings.Contains(string(out), version)
}

func runVet(root string, mods []Module, deadline time.Time) ([]Finding, string) {
	var out []Finding
	for _, m := range mods {
		raw, err := runModuleTool(root, m, deadline, "go", "vet", "./...")
		if err != nil && len(raw) == 0 {
			return out, skipNote("vet", err.Error())
		}
		out = append(out, parseVetOutput(root, m.Dir, raw)...)
	}
	return out, ""
}

func runStaticcheck(bin, root string, mods []Module, deadline time.Time) ([]Finding, string) {
	var out []Finding
	for _, m := range mods {
		raw, err := runModuleTool(root, m, deadline, bin, "-f", "json", "./...")
		rows, parseErr := parseStaticcheckJSON(root, m.Dir, raw)
		if parseErr != nil && len(rows) == 0 {
			if err != nil {
				return out, skipNote("staticcheck", firstNonEmpty(err.Error(), parseErr.Error()))
			}
			return out, skipNote("staticcheck", parseErr.Error())
		}
		out = append(out, rows...)
	}
	return out, ""
}

func runGovulncheck(bin, root string, mods []Module, deadline time.Time) ([]Finding, string) {
	var out []Finding
	for _, m := range mods {
		raw, err := runModuleTool(root, m, deadline, bin, "-format", "json", "./...")
		rows, parseErr := parseGovulncheckJSON(root, m.Dir, raw)
		if parseErr != nil && len(rows) == 0 {
			reason := parseErr.Error()
			if err != nil {
				reason = err.Error()
			}
			if looksLikeNetwork(reason) || looksLikeNetwork(string(raw)) {
				return out, skipNote("govulncheck", "could not reach the vulnerability database")
			}
			return out, skipNote("govulncheck", reason)
		}
		out = append(out, rows...)
	}
	return out, ""
}

func runTidy(root string, mods []Module, work string, deadline time.Time) ([]Finding, string) {
	var out []Finding
	for i, m := range mods {
		if time.Now().After(deadline) {
			return out, skipNote("tidy", "the static analysis time budget ran out")
		}
		src := moduleAbs(root, m.Dir)
		dst := filepath.Join(work, fmt.Sprintf("tidy-%d", i))
		if err := copyModule(src, dst); err != nil {
			return out, skipNote("tidy", err.Error())
		}
		beforeMod, _ := os.ReadFile(filepath.Join(dst, "go.mod"))
		beforeSum, _ := os.ReadFile(filepath.Join(dst, "go.sum"))
		_, err := runInDir(dst, m.Vendor, deadline, "go", "mod", "tidy")
		if err != nil {
			return out, skipNote("tidy", err.Error())
		}
		afterMod, _ := os.ReadFile(filepath.Join(dst, "go.mod"))
		afterSum, _ := os.ReadFile(filepath.Join(dst, "go.sum"))
		diff := tidyDiff(beforeMod, afterMod, beforeSum, afterSum)
		out = append(out, parseTidyDiff(m.Dir, diff)...)
	}
	return out, ""
}

func runRace(root string, mods []Module, deadline time.Time) ([]Finding, string) {
	var out []Finding
	for _, m := range mods {
		raw, err := runModuleToolEnv(root, m, deadline, []string{"CGO_ENABLED=1"}, "go", "test", "-race", "-vet=off", "-count=1", "-timeout", "3m", "./...")
		rows := parseRaceOutput(root, m.Dir, m.Path, raw)
		out = append(out, rows...)
		if err != nil && len(rows) == 0 {
			text := string(raw) + " " + err.Error()
			if strings.Contains(text, "-race requires") || strings.Contains(text, "gcc") || strings.Contains(text, "C compiler") {
				return out, skipNote("race", "the race detector could not start")
			}
			// A failing test is not a race finding. The leak stage already
			// ran the tests. Skip race rather than fail the check twice.
			return out, skipNote("race", "tests did not finish under the race detector")
		}
	}
	return out, ""
}

func runModuleTool(root string, m Module, deadline time.Time, args ...string) ([]byte, error) {
	return runModuleToolEnv(root, m, deadline, nil, args...)
}

func runModuleToolEnv(root string, m Module, deadline time.Time, extraEnv []string, args ...string) ([]byte, error) {
	dir := moduleAbs(root, m.Dir)
	return runInDirEnv(dir, m.Vendor, deadline, extraEnv, args...)
}

func runInDir(dir string, vendor bool, deadline time.Time, args ...string) ([]byte, error) {
	return runInDirEnv(dir, vendor, deadline, nil, args...)
}

func runInDirEnv(dir string, vendor bool, deadline time.Time, extraEnv []string, args ...string) ([]byte, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("missing command")
	}
	if !safeAbsDir(dir) {
		return nil, fmt.Errorf("refusing to run in an unsafe directory")
	}
	remain := time.Until(deadline)
	if remain <= 0 {
		return nil, fmt.Errorf("the static analysis time budget ran out")
	}
	ctx, cancel := context.WithTimeout(context.Background(), remain)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), extraEnv...)
	cmd.Env = append(cmd.Env, "GOTOOLCHAIN=local")
	if vendor {
		cmd.Env = append(cmd.Env, "GOFLAGS=-mod=vendor")
	}
	var buf limitedBuffer
	buf.limit = maxToolOutput
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return buf.Bytes(), fmt.Errorf("timed out")
	}
	return buf.Bytes(), err
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len() >= b.limit {
		return len(p), nil
	}
	remain := b.limit - b.buf.Len()
	if len(p) > remain {
		_, _ = b.buf.Write(p[:remain])
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) Bytes() []byte { return b.buf.Bytes() }

func moduleAbs(root, dir string) string {
	if dir == "." || dir == "" {
		return root
	}
	return filepath.Join(root, filepath.FromSlash(dir))
}

func safeAbsDir(dir string) bool {
	if dir == "" || strings.Contains(dir, "\x00") {
		return false
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	st, err := os.Stat(abs)
	return err == nil && st.IsDir()
}

func hasCCompiler() bool {
	for _, name := range []string{"gcc", "cc", "clang"} {
		if _, err := exec.LookPath(name); err == nil {
			return true
		}
	}
	return false
}

func looksLikeNetwork(s string) bool {
	s = strings.ToLower(s)
	for _, part := range []string{"dial tcp", "no such host", "network is unreachable", "i/o timeout", "connection refused", "tls:", "proxyconnect", "vuln.go.dev", "403", "certificate"} {
		if strings.Contains(s, part) {
			return true
		}
	}
	return false
}

func tidyDiff(beforeMod, afterMod, beforeSum, afterSum []byte) string {
	var b strings.Builder
	if !bytes.Equal(bytes.TrimSpace(beforeMod), bytes.TrimSpace(afterMod)) {
		b.WriteString("go.mod changed\n")
		b.Write(afterMod)
		b.WriteByte('\n')
	}
	if !bytes.Equal(bytes.TrimSpace(beforeSum), bytes.TrimSpace(afterSum)) {
		b.WriteString("go.sum changed\n")
		b.Write(afterSum)
	}
	return b.String()
}

func copyModule(src, dst string) error {
	src, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		name := d.Name()
		if d.IsDir() {
			if skipDir(name) || name == "vendor" {
				return filepath.SkipDir
			}
			// Nested modules are tidied on their own.
			if fileExists(filepath.Join(path, "go.mod")) {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		outPath := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(in, 32<<20))
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func writeAnalyzeJSON(path string, res AnalyzeResult) error {
	raw, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

func loadAnalyzeJSON(path string) (AnalyzeResult, error) {
	if path == "" {
		return AnalyzeResult{Findings: []Finding{}, Skipped: []string{}}, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return AnalyzeResult{Findings: []Finding{}, Skipped: []string{}}, nil
		}
		return AnalyzeResult{}, err
	}
	var res AnalyzeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return AnalyzeResult{}, err
	}
	if res.Findings == nil {
		res.Findings = []Finding{}
	}
	if res.Skipped == nil {
		res.Skipped = []string{}
	}
	for i := range res.Findings {
		res.Findings[i] = sanitizeFinding(res.Findings[i])
	}
	return res, nil
}
