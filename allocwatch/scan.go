package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Module is one go.mod tree inside the repository.
type Module struct {
	Dir      string // relative to repo root, "." for the root module
	Path     string
	Vendor   bool
	Packages []Package
	// Dirs is every package directory, relative to the module. Odd holds the
	// ones with a name that Go does not accept in an import path.
	Dirs []string
	Odd  []Package
}

// patterns are the packages to hand to a tool. One folder with an odd name makes
// go stop at ./..., so then the others are listed one by one.
func (m Module) patterns() []string {
	if len(m.Odd) == 0 {
		return []string{"./..."}
	}
	return m.Dirs
}

// Package is one directory that holds Go tests or benchmarks.
type Package struct {
	ImportPath  string
	Dir         string // relative to repo root
	HasBench    bool
	HasTest     bool
	HasTestMain bool
	PkgName     string
}

// ScanRepo finds modules and packages that AllocWatch should run.
func ScanRepo(root string) ([]Module, error) {
	root, err := realDir(root)
	if err != nil {
		return nil, err
	}
	modDirs, err := findModuleDirs(root)
	if err != nil {
		return nil, err
	}
	var mods []Module
	for _, modDir := range modDirs {
		data, err := os.ReadFile(filepath.Join(modDir, "go.mod"))
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(root, modDir)
		if err != nil {
			return nil, err
		}
		rel = filepath.ToSlash(rel)
		m := Module{
			Dir:    rel,
			Path:   modulePathFromGoMod(string(data)),
			Vendor: fileExists(filepath.Join(modDir, "vendor", "modules.txt")),
		}
		if err := m.scanPackages(root, modDir); err != nil {
			return nil, err
		}
		mods = append(mods, m)
	}
	nameTwins(mods)
	return mods, nil
}

// nameTwins adds the folder to the name of packages that share an import path, as
// in "example (a)". Results go by that name, and two modules can have the same path.
func nameTwins(mods []Module) {
	uses := map[string]int{}
	for _, m := range mods {
		for _, p := range m.Packages {
			uses[p.ImportPath]++
		}
	}
	for _, m := range mods {
		for i, p := range m.Packages {
			if uses[p.ImportPath] > 1 {
				m.Packages[i].ImportPath = fmt.Sprintf("%s (%s)", p.ImportPath, p.Dir)
			}
		}
	}
}

func findModuleDirs(root string) ([]string, error) {
	var dirs []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDir(d.Name()) && path != root {
				return filepath.SkipDir
			}
			if isToolDir(path) && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "go.mod" {
			dirs = append(dirs, filepath.Dir(path))
		}
		return nil
	})
	sort.Strings(dirs)
	return dirs, err
}

func (m *Module) scanPackages(root, modDir string) error {
	byDir := map[string]*Package{}
	err := filepath.WalkDir(modDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != modDir && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			if path != modDir && isToolDir(path) {
				return filepath.SkipDir
			}
			// Nested modules are scanned on their own.
			if path != modDir && fileExists(filepath.Join(path, "go.mod")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || !fileBuilds(path) {
			return nil
		}
		dir := filepath.Dir(path)
		info, err := inspectGoFile(path)
		if err != nil || info == nil {
			return nil
		}
		pkg := byDir[dir]
		if pkg == nil {
			rel, relErr := filepath.Rel(root, dir)
			if relErr != nil {
				return relErr
			}
			importPath := m.Path
			modRel, modRelErr := filepath.Rel(modDir, dir)
			if modRelErr != nil {
				return modRelErr
			}
			if modRel != "." {
				importPath = m.Path + "/" + filepath.ToSlash(modRel)
			}
			pkg = &Package{
				ImportPath: importPath,
				Dir:        filepath.ToSlash(rel),
			}
			byDir[dir] = pkg
		}
		if info.pkgName != "" && !strings.HasSuffix(info.pkgName, "_test") {
			pkg.PkgName = info.pkgName
		} else if pkg.PkgName == "" {
			pkg.PkgName = strings.TrimSuffix(info.pkgName, "_test")
		}
		if info.hasBench {
			pkg.HasBench = true
		}
		if info.hasTest {
			pkg.HasTest = true
		}
		if info.hasTestMain {
			pkg.HasTestMain = true
		}
		return nil
	})
	if err != nil {
		return err
	}
	dirs := make([]string, 0, len(byDir))
	for dir := range byDir {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		pkg := byDir[dir]
		rel, err := filepath.Rel(modDir, dir)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !importable(rel) || strings.ContainsFunc(pkg.Dir, unicode.IsControl) {
			m.Odd = append(m.Odd, *pkg)
			continue
		}
		m.Dirs = append(m.Dirs, "./"+rel)
		if pkg.HasBench || pkg.HasTest {
			m.Packages = append(m.Packages, *pkg)
		}
	}
	return nil
}

var (
	pathElem = regexp.MustCompile(`^[A-Za-z0-9._~+-]*[A-Za-z0-9_~+-]$`)
	// Go refuses names that Windows reserves on every system.
	reserved = regexp.MustCompile(`(?i)^(?:con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\.|$)`)
)

// importable reports whether Go accepts a directory in an import path.
func importable(rel string) bool {
	if rel == "." {
		return true
	}
	for _, elem := range strings.Split(rel, "/") {
		if !pathElem.MatchString(elem) || reserved.MatchString(elem) {
			return false
		}
	}
	return true
}

type fileInfo struct {
	pkgName     string
	hasBench    bool
	hasTest     bool
	hasTestMain bool
}

func inspectGoFile(path string) (*fileInfo, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil && f != nil && f.Name != nil {
		// Keep a file that does not parse in the list, so the build fails with a
		// message instead of the package dropping out without one.
		if !strings.HasSuffix(path, "_test.go") {
			return &fileInfo{pkgName: f.Name.Name}, nil
		}
		text, readErr := os.ReadFile(path)
		return &fileInfo{
			pkgName:  f.Name.Name,
			hasBench: bytes.Contains(text, []byte("\nfunc Benchmark")),
			hasTest:  bytes.Contains(text, []byte("\nfunc Test")),
		}, readErr
	}
	if err != nil {
		return nil, err
	}
	info := &fileInfo{pkgName: f.Name.Name}
	if !strings.HasSuffix(path, "_test.go") {
		return info, nil
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name == nil {
			continue
		}
		switch {
		case fn.Name.Name == "TestMain" && isTestMain(fn):
			info.hasTestMain = true
		case strings.HasPrefix(fn.Name.Name, "Benchmark") && isBenchmarkFunc(fn):
			info.hasBench = true
		case strings.HasPrefix(fn.Name.Name, "Test") && isTestFunc(fn):
			info.hasTest = true
		}
	}
	return info, nil
}

func isTestMain(fn *ast.FuncDecl) bool {
	return takesPointerTo(fn, "M")
}

func isTestFunc(fn *ast.FuncDecl) bool {
	return takesPointerTo(fn, "T")
}

// fileBuilds reports whether build tags and the file name select a file on this
// machine. go test would leave the others out.
func fileBuilds(path string) bool {
	ok, err := build.Default.MatchFile(filepath.Dir(path), filepath.Base(path))
	return err == nil && ok
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// FormatScan prints a line protocol the shell script can read.
// module <dir> <vendor:0|1>
// bench <moduleDir> <pkgDir> <importPath>
// leak <moduleDir> <pkgDir> <importPath> <pkgName> <hasTestMain:0|1>
// odd <importPath> <bench|leak>
func FormatScan(mods []Module) string {
	var b strings.Builder
	for _, m := range mods {
		for _, p := range m.Odd {
			name := strings.Trim(strconv.QuoteToGraphic(p.ImportPath), `"`)
			if p.HasBench {
				fmt.Fprintf(&b, "odd\t%s\tbench\n", name)
			} else if p.HasTest {
				fmt.Fprintf(&b, "odd\t%s\tleak\n", name)
			}
		}
		vendor := 0
		if m.Vendor {
			vendor = 1
		}
		if !strings.ContainsFunc(m.Dir, unicode.IsControl) {
			fmt.Fprintf(&b, "module\t%s\t%d\n", m.Dir, vendor)
		}
		for _, p := range m.Packages {
			if p.HasBench {
				fmt.Fprintf(&b, "bench\t%s\t%s\t%s\n", m.Dir, p.Dir, p.ImportPath)
			}
			if p.HasTest || p.HasBench {
				hasMain := 0
				if p.HasTestMain {
					hasMain = 1
				}
				fmt.Fprintf(&b, "leak\t%s\t%s\t%s\t%s\t%d\n", m.Dir, p.Dir, p.ImportPath, p.PkgName, hasMain)
			}
		}
	}
	return b.String()
}
