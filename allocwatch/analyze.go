package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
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
	BaseRev     string // finds renames and added lines with git when set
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
	// Ran has the analyzers that finished on head for at least one module.
	Ran []string `json:"ran"`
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

// analyzer runs one tool on one module. An error means the tool did not finish,
// so the findings returned with it are real but may not be all of them.
type analyzer struct {
	name string
	run  func(root string, m Module) ([]Finding, error)
	// baseReruns is how many more times to look on base for a finding that only
	// head has. It is for tools that can miss a problem that is there.
	baseReruns int
}

// RunAnalysis runs each enabled analyzer on head and base and returns the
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
	// The tools run in other directories and print real paths.
	for _, dir := range []*string{&cfg.Work, &cfg.Root, &cfg.BaseRoot} {
		if *dir == "" {
			continue
		}
		real, err := realDir(*dir)
		if err != nil {
			return AnalyzeResult{}, err
		}
		*dir = real
	}
	deadline := time.Now().Add(cfg.Budget)
	mods, err := ScanRepo(cfg.Root)
	if err != nil {
		return AnalyzeResult{}, err
	}
	var baseMods []Module
	if cfg.BaseRoot != "" {
		if baseMods, err = ScanRepo(cfg.BaseRoot); err != nil {
			return AnalyzeResult{}, fmt.Errorf("could not read base: %w", err)
		}
	}

	var change *Change
	if cfg.BaseRev != "" {
		if change, err = LoadChange(cfg.Root, cfg.BaseRev); err != nil {
			return AnalyzeResult{}, err
		}
	}

	tools := toolset{dir: filepath.Join(cfg.Work, "tools")}
	if err := os.MkdirAll(tools.dir, 0o755); err != nil {
		return AnalyzeResult{}, err
	}

	var list []analyzer
	if cfg.Vet {
		list = append(list, analyzer{name: "vet", run: func(root string, m Module) ([]Finding, error) {
			return runVet(root, m, deadline)
		}})
	}
	if cfg.Staticcheck {
		list = append(list, analyzer{name: "staticcheck", run: func(root string, m Module) ([]Finding, error) {
			bin, err := tools.staticcheck(deadline)
			if err != nil {
				return nil, err
			}
			return runStaticcheck(bin, root, m, deadline)
		}})
	}
	if cfg.Govuln {
		list = append(list, analyzer{name: "govulncheck", run: func(root string, m Module) ([]Finding, error) {
			bin, err := tools.govulncheck(deadline)
			if err != nil {
				return nil, err
			}
			return runGovulncheck(bin, root, m, deadline)
		}})
	}
	if cfg.Tidy {
		list = append(list, analyzer{name: "tidy", run: func(root string, m Module) ([]Finding, error) {
			return runTidy(root, m, deadline)
		}})
	}
	if cfg.Race {
		list = append(list, analyzer{name: "race", baseReruns: 2, run: func(root string, m Module) ([]Finding, error) {
			if !hasCCompiler() {
				return nil, errors.New("no C compiler is installed, and the race detector needs one")
			}
			return runRace(root, m, deadline)
		}})
	}
	for i, a := range list {
		run := a.run
		list[i].run = func(root string, m Module) ([]Finding, error) {
			if len(m.Dirs) == 0 && a.name != "tidy" {
				return nil, nil // a module without packages is clean
			}
			if time.Now().After(deadline) {
				return nil, errBudget
			}
			return run(root, m)
		}
	}
	out := compareSides(list, cfg.Root, mods, cfg.BaseRoot, baseMods, change)
	var off []string
	for _, a := range []struct {
		name string
		on   bool
	}{{"vet", cfg.Vet}, {"staticcheck", cfg.Staticcheck}, {"govulncheck", cfg.Govuln}, {"tidy", cfg.Tidy}, {"race", cfg.Race}} {
		if !a.on {
			off = append(off, a.name)
		}
	}
	if len(off) > 0 && len(mods) > 0 {
		out.Skipped = append(out.Skipped, skipNote(strings.Join(off, ", "), "turned off for this check"))
	}
	return out, nil
}

// compareSides runs each analyzer on head, and on base only when head has
// something to compare. A finding is new only when base was fully analyzed and
// does not have it. When base did not finish, nobody can tell, so the finding
// is left out and counted in a skip note.
func compareSides(list []analyzer, root string, mods []Module, baseRoot string, baseMods []Module, change *Change) AnalyzeResult {
	onBase := func(file string) bool { return fileExists(filepath.Join(baseRoot, filepath.FromSlash(file))) }
	out := AnalyzeResult{Findings: []Finding{}, Skipped: []string{}, Ran: []string{}}
	for _, a := range list {
		var skipped skips
		ran := false
		for _, m := range mods {
			head, err := a.run(root, m)
			if err != nil {
				skipped.add(m, err.Error())
			} else if len(m.Dirs) > 0 || a.name == "tidy" {
				ran = true
			}
			if len(head) == 0 {
				continue
			}
			sources := change.baseModules(m, baseMods, head, onBase)
			if len(sources) == 0 {
				out.Findings = append(out.Findings, DiffFindings(nil, head)...)
				continue
			}
			var base []Finding
			var baseErr error
			for _, bm := range sources {
				rows, err := a.run(baseRoot, bm)
				base = append(base, rows...)
				baseErr = firstError(baseErr, err)
			}
			rows := change.diff(base, head)
			for i := 0; baseErr == nil && i < a.baseReruns && len(newFindings(rows)) > 0; i++ {
				for _, bm := range sources {
					more, _ := a.run(baseRoot, bm)
					base = append(base, more...)
				}
				rows = change.diff(base, head)
			}
			if baseErr != nil {
				known := rows[:0]
				for _, f := range rows {
					if f.Status == "existing" {
						known = append(known, f)
					}
				}
				if n := len(rows) - len(known); n > 0 {
					noun := "findings"
					if n == 1 {
						noun = "finding"
					}
					skipped.add(m, fmt.Sprintf("%d %s not compared, because base did not finish: %s", n, noun, baseErr))
				}
				rows = known
			}
			out.Findings = append(out.Findings, rows...)
		}
		if ran {
			out.Ran = append(out.Ran, a.name)
		}
		out.Skipped = append(out.Skipped, skipped.notes(a.name, len(mods))...)
	}
	var dropped int
	if out.Findings, dropped = capFindings(out.Findings); dropped > 0 {
		out.Skipped = append(out.Skipped, skipNote("old findings", fmt.Sprintf(
			"the report holds %d findings, so %d more that base also has are left out", maxFindings, dropped)))
	}
	return out
}

type toolset struct {
	dir        string
	sums       map[string][sha256.Size]byte // of the binaries installed in dir
	staticBin  string
	govulnBin  string
	staticErr  error
	govulnErr  error
	staticDone bool
	govulnDone bool
}

func (t *toolset) staticcheck(deadline time.Time) (string, error) {
	if t.staticDone {
		return t.staticBin, firstError(t.staticErr, t.unchanged(t.staticBin))
	}
	t.staticDone = true
	t.staticBin, t.staticErr = t.ensure("staticcheck", staticcheckPkg, staticcheckVersion, deadline)
	return t.staticBin, t.staticErr
}

func (t *toolset) govulncheck(deadline time.Time) (string, error) {
	if t.govulnDone {
		return t.govulnBin, firstError(t.govulnErr, t.unchanged(t.govulnBin))
	}
	t.govulnDone = true
	t.govulnBin, t.govulnErr = t.ensure("govulncheck", govulncheckPkg, govulncheckVersion, deadline)
	return t.govulnBin, t.govulnErr
}

func (t *toolset) ensure(name, pkg, version string, deadline time.Time) (string, error) {
	dest := filepath.Join(t.dir, name)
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
	// The flags and the workspace of the repository do not apply to a tool.
	cmd.Env = append(os.Environ(), "GOBIN="+t.dir, "GOTOOLCHAIN=local", "GOFLAGS=", "GOWORK=off")
	var errBuf bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &errBuf
	if err := runGroup(cmd); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("could not install %s %s: %s", name, version, clipText(msg, 240))
	}
	raw, err := os.ReadFile(dest)
	if err != nil {
		return "", fmt.Errorf("%s installed but the binary is missing", name)
	}
	if t.sums == nil {
		t.sums = map[string][sha256.Size]byte{}
	}
	t.sums[dest] = sha256.Sum256(raw)
	return dest, nil
}

// unchanged checks an installed tool before it runs again. Tests from the pull
// request run as the same user and could have replaced it.
func (t *toolset) unchanged(bin string) error {
	want, ok := t.sums[bin]
	if !ok {
		return nil
	}
	if raw, err := os.ReadFile(bin); err != nil || sha256.Sum256(raw) != want {
		return fmt.Errorf("the %s binary changed during the run", filepath.Base(bin))
	}
	return nil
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

func runVet(root string, m Module, deadline time.Time) ([]Finding, error) {
	raw, err := runModuleTool(root, m, deadline, append([]string{"go", "vet"}, m.patterns()...)...)
	rows := parseVetOutput(root, m.Dir, raw)
	if err == nil || nothingToCheck(raw) {
		return rows, nil
	}
	if !exited(err) || len(rows) == 0 {
		return rows, toolError(raw, err)
	}
	// go vet exits 1 for findings and for packages it could not load. With
	// -json it exits 0 for findings, so an error here means a broken package.
	if _, err := runModuleTool(root, m, deadline, append([]string{"go", "vet", "-json"}, m.patterns()...)...); err != nil {
		if exited(err) {
			err = errNoCompile
		}
		return rows, err
	}
	return rows, nil
}

func runStaticcheck(bin, root string, m Module, deadline time.Time) ([]Finding, error) {
	raw, err := runModuleTool(root, m, deadline, append([]string{bin, "-f", "json"}, m.patterns()...)...)
	rows, parseErr := parseStaticcheckJSON(root, m.Dir, raw)
	if !exited(err) || parseErr != nil || (err != nil && len(rows) == 0) {
		return rows, toolError(raw, firstError(err, parseErr))
	}
	for _, f := range rows {
		if f.Rule == "compile" {
			return rows, errNoCompile
		}
	}
	return rows, nil
}

func runGovulncheck(bin, root string, m Module, deadline time.Time) ([]Finding, error) {
	raw, err := runModuleTool(root, m, deadline, append([]string{bin, "-format", "json"}, m.patterns()...)...)
	rows, parseErr := parseGovulncheckJSON(root, m.Dir, raw)
	if nothingToCheck(raw) {
		return nil, nil
	}
	if err = firstError(err, parseErr); err == nil || !exited(err) {
		return rows, err
	}
	// The reason follows the JSON, which always names the database, so look
	// for a network error only in the part after it.
	if i := bytes.LastIndex(raw, []byte("govulncheck: ")); i >= 0 {
		reason := string(raw[i+len("govulncheck: "):])
		if strings.HasPrefix(reason, "loading packages:") {
			return rows, errNoCompile
		}
		if looksLikeNetwork(reason) {
			return rows, errors.New("could not reach the vulnerability database")
		}
		err = errors.New(clipText(spaceRun.ReplaceAllString(reason, " "), 200))
	}
	return rows, err
}

// nothingToCheck reads the messages for a module without any package.
func nothingToCheck(raw []byte) bool {
	for _, msg := range []string{"\nno packages to vet", "\nno packages to test", "govulncheck: no packages matched the provided patterns"} {
		if bytes.Contains(append([]byte("\n"), raw...), []byte(msg)) {
			return true
		}
	}
	return false
}

// runTidy asks go what it would change. It writes nothing, and it runs in place,
// so a replace with a relative path still points somewhere.
func runTidy(root string, m Module, deadline time.Time) ([]Finding, error) {
	var stdout, stderr limitedBuffer
	env := []string{"GOWORK=off", "GOFLAGS=" + withoutMod(os.Getenv("GOFLAGS"))}
	err := runTool(moduleAbs(root, m.Dir), deadline, env, &stdout, &stderr, "go", "mod", "tidy", "-diff")
	if rows := parseTidyDiff(m.Dir, stdout.Bytes()); len(rows) > 0 && exited(err) {
		return rows, nil
	}
	if bytes.Contains(stderr.Bytes(), []byte("not defined: -diff")) {
		return nil, errors.New("it needs Go 1.23 or newer")
	}
	if err != nil {
		return nil, toolError(stderr.Bytes(), err)
	}
	return nil, nil
}

func runRace(root string, m Module, deadline time.Time) ([]Finding, error) {
	raw, err := runModuleToolEnv(root, m, deadline, []string{"CGO_ENABLED=1"},
		append([]string{"go", "test", "-race", "-trimpath=false", "-vet=off", "-count=1", "-timeout", "3m"}, m.patterns()...)...)
	rows := parseRaceOutput(root, m.Dir, m.Path, raw)
	if err == nil || errors.Is(err, errBudget) || nothingToCheck(raw) {
		return rows, err
	}
	if len(rows) == 0 {
		text := string(raw) + " " + err.Error()
		if strings.Contains(text, "-race requires") || strings.Contains(text, "gcc") || strings.Contains(text, "C compiler") {
			return nil, errors.New("the race detector could not start")
		}
		// A failing test is not a race finding. The leak stage already
		// ran the tests. Skip race rather than fail the check twice.
		return nil, errors.New("tests did not finish under the race detector")
	}
	if errors.Is(err, errOutputCut) {
		return rows, err
	}
	if !exited(err) || testsCutShort(raw) {
		return rows, errors.New("tests did not finish under the race detector")
	}
	return rows, nil
}

var (
	errBudget    = errors.New("the static analysis time budget ran out")
	errNoCompile = errors.New("some packages did not compile")
	errOutputCut = errors.New("the tool printed more output than AllocWatch reads")
)

// exited reports whether a tool ran to its own end. A non-zero exit is normal
// for a tool that found something. A timeout or a kill is not.
func exited(err error) bool {
	var exit *exec.ExitError
	return err == nil || errors.As(err, &exit) && exit.ExitCode() > 0
}

// toolError prefers what the tool printed over a bare "exit status 1".
func toolError(raw []byte, err error) error {
	if !exited(err) {
		return err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "go: downloading ") || strings.HasPrefix(line, "go: finding ") {
			continue
		}
		if line != "" && line[0] != '#' && line[0] != '{' {
			return errors.New(clipText(line, 200))
		}
	}
	return err
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func runModuleTool(root string, m Module, deadline time.Time, args ...string) ([]byte, error) {
	return runModuleToolEnv(root, m, deadline, nil, args...)
}

func runModuleToolEnv(root string, m Module, deadline time.Time, extraEnv []string, args ...string) ([]byte, error) {
	var buf limitedBuffer
	err := runTool(moduleAbs(root, m.Dir), deadline, append(moduleEnv(root, m), extraEnv...), &buf, &buf, args...)
	if err != nil && exited(err) && buf.cut {
		err = errOutputCut
	}
	return buf.Bytes(), err
}

// moduleEnv makes a tool see a module the way go does in the repository: inside
// go.work when that lists it, and with its vendor folder when it does not.
func moduleEnv(root string, m Module) []string {
	work := goWorkFor(root, moduleAbs(root, m.Dir))
	flags := os.Getenv("GOFLAGS")
	if work == "off" && m.Vendor && !strings.Contains(flags, "-mod=") {
		flags = strings.TrimSpace(flags + " -mod=vendor")
	}
	return []string{"GOWORK=" + work, "GOFLAGS=" + flags}
}

func withoutMod(flags string) string {
	var out []string
	for _, f := range strings.Fields(flags) {
		if !strings.HasPrefix(strings.TrimLeft(f, "-"), "mod=") {
			out = append(out, f)
		}
	}
	return strings.Join(out, " ")
}

func runTool(dir string, deadline time.Time, env []string, stdout, stderr io.Writer, args ...string) error {
	if len(args) == 0 {
		return fmt.Errorf("missing command")
	}
	if !safeAbsDir(dir) {
		return fmt.Errorf("refusing to run in an unsafe directory")
	}
	remain := time.Until(deadline)
	if remain <= 0 {
		return errBudget
	}
	ctx, cancel := context.WithTimeout(context.Background(), remain)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), env...), "GOTOOLCHAIN=local")
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := runGroup(cmd)
	if ctx.Err() == context.DeadlineExceeded {
		return errBudget
	}
	return err
}

// stopWholeGroup makes the timeout of a command reach its children too. go test
// starts test binaries, and one that holds the output open would otherwise keep
// the check waiting after go itself is gone.
func stopWholeGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
}

// runGroup runs a command in a process group of its own. A signal that ends the
// check does not reach that group, so it is passed on before it is obeyed.
func runGroup(cmd *exec.Cmd) error {
	stopWholeGroup(cmd)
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
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case sig := <-stop:
			_ = cmd.Cancel()
			signal.Reset(sig)
			_ = syscall.Kill(os.Getpid(), sig.(syscall.Signal))
		case <-done:
		}
	}()
	return cmd.Wait()
}

// limitedBuffer keeps the first maxToolOutput bytes and drops the rest.
type limitedBuffer struct {
	buf bytes.Buffer
	cut bool // something was dropped
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	room := max(0, maxToolOutput-b.buf.Len())
	_, _ = b.buf.Write(p[:min(room, len(p))])
	b.cut = b.cut || len(p) > room
	return len(p), nil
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
