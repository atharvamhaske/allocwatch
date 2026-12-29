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
	"sort"
	"strings"
)

// Module is one go.mod tree inside the repository.
type Module struct {
	Dir      string // relative to repo root, "." for the root module
	Path     string
	Vendor   bool
	Packages []Package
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
	root, err := filepath.Abs(root)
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
		pkgs, err := scanModulePackages(root, modDir, m.Path)
		if err != nil {
			return nil, err
		}
		m.Packages = pkgs
		mods = append(mods, m)
	}
	return mods, nil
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

func scanModulePackages(root, modDir, modPath string) ([]Package, error) {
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
			importPath := modPath
			modRel, modRelErr := filepath.Rel(modDir, dir)
			if modRelErr != nil {
				return modRelErr
			}
			if modRel != "." {
				importPath = modPath + "/" + filepath.ToSlash(modRel)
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
		return nil, err
	}
	var out []Package
	for _, pkg := range byDir {
		if pkg.HasBench || pkg.HasTest {
			out = append(out, *pkg)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir < out[j].Dir })
	return out, nil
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
	if err != nil && f != nil && f.Name != nil && strings.HasSuffix(path, "_test.go") {
		// Keep a test file that does not parse in the list, so the build fails
		// with a message instead of the package dropping out without one.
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
	if fn.Type == nil || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
		return false
	}
	ts := typeString(fn.Type.Params.List[0].Type)
	return ts == "*testing.M" || ts == "*M"
}

func isTestFunc(fn *ast.FuncDecl) bool {
	if fn.Type == nil || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
		return false
	}
	ts := typeString(fn.Type.Params.List[0].Type)
	return ts == "*testing.T" || ts == "*T"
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
func FormatScan(root string, mods []Module) string {
	var b strings.Builder
	if fileExists(filepath.Join(root, "go.work")) {
		b.WriteString("workspace\tgo.work\n")
	}
	for _, m := range mods {
		vendor := 0
		if m.Vendor {
			vendor = 1
		}
		fmt.Fprintf(&b, "module\t%s\t%d\n", m.Dir, vendor)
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

func repoHasBenchmarks(mods []Module) bool {
	for _, m := range mods {
		for _, p := range m.Packages {
			if p.HasBench {
				return true
			}
		}
	}
	return false
}
