package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// BenchLoc is the source position of a Benchmark function.
type BenchLoc struct {
	Package string
	Name    string
	File    string
	Line    int
}

// FindBenchmarks walks root and returns every Benchmark function, with a
// path relative to root. Directories named vendor, testdata, .git and
// .chainguard and allocwatch are skipped.
func FindBenchmarks(root string) ([]BenchLoc, error) {
	root, err := realDir(root)
	if err != nil {
		return nil, err
	}
	var out []BenchLoc
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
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
		if !strings.HasSuffix(path, "_test.go") || !fileBuilds(path) {
			return nil
		}
		locs, err := benchmarksInFile(root, path)
		if err != nil {
			return err
		}
		out = append(out, locs...)
		return nil
	})
	return out, err
}

// realDir is a directory without symbolic links in it. A walk does not enter a
// root that is a link, and the tools print the real path of a file.
func realDir(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}

func skipDir(name string) bool {
	switch name {
	case ".git", "vendor", "testdata", "node_modules", ".chainguard":
		return true
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// isToolDir skips the copied AllocWatch comparer so its own tests are not
// treated as the repository under check.
func isToolDir(path string) bool {
	return fileExists(filepath.Join(path, "run.sh")) && fileExists(filepath.Join(path, "parse.go"))
}

func benchmarksInFile(root, path string) ([]BenchLoc, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		// A broken test file should not crash location lookup. The later
		// go test run will fail loudly if the package cannot build.
		return nil, nil
	}
	pkgPath, err := packageImportPath(root, filepath.Dir(path))
	if err != nil {
		pkgPath = filepath.Dir(path)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		rel = path
	}
	rel = filepath.ToSlash(rel)

	var out []BenchLoc
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name == nil {
			continue
		}
		if !strings.HasPrefix(fn.Name.Name, "Benchmark") {
			continue
		}
		if !isBenchmarkFunc(fn) {
			continue
		}
		pos := fset.Position(fn.Pos())
		out = append(out, BenchLoc{
			Package: pkgPath,
			Name:    fn.Name.Name,
			File:    rel,
			Line:    pos.Line,
		})
	}
	return out, nil
}

func isBenchmarkFunc(fn *ast.FuncDecl) bool {
	return takesPointerTo(fn, "B")
}

// takesPointerTo reports whether the one parameter of a function is *name or
// *pkg.name. A file can import testing under any name, so like go test this does
// not look at pkg.
func takesPointerTo(fn *ast.FuncDecl, name string) bool {
	if fn.Type == nil || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
		return false
	}
	ptr, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	switch t := ptr.X.(type) {
	case *ast.Ident:
		return t.Name == name
	case *ast.SelectorExpr:
		return t.Sel.Name == name
	}
	return false
}

func packageImportPath(root, dir string) (string, error) {
	modRoot, modPath, err := nearestModule(root, dir)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(modRoot, dir)
	if err != nil {
		return "", err
	}
	if rel == "." {
		return modPath, nil
	}
	return modPath + "/" + filepath.ToSlash(rel), nil
}

func nearestModule(root, dir string) (string, string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	for {
		modFile := filepath.Join(dir, "go.mod")
		if data, err := os.ReadFile(modFile); err == nil {
			path := modulePathFromGoMod(string(data))
			if path == "" {
				return "", "", fmt.Errorf("no module path in %s", modFile)
			}
			return dir, path, nil
		}
		if dir == root {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", "", fmt.Errorf("no go.mod above %s", dir)
}

// modulePathFromGoMod reads the module line in all the forms go.mod allows:
// plain, quoted, with a comment, and as a block.
func modulePathFromGoMod(text string) string {
	inBlock := false
	for _, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "//")
		fields := strings.Fields(line)
		if !inBlock {
			if len(fields) < 2 || fields[0] != "module" {
				continue
			}
			fields = fields[1:]
			if fields[0] == "(" {
				inBlock = true
				continue
			}
		}
		if len(fields) > 0 {
			return strings.Trim(fields[0], "\"`")
		}
	}
	return ""
}

func lookupLoc(locs []BenchLoc, pkg, name string) (BenchLoc, bool) {
	want := parentBenchName(name)
	// nameTwins adds the folder to a path that two packages share.
	path, dir, twin := strings.Cut(strings.TrimSuffix(pkg, ")"), " (")
	for _, loc := range locs {
		if loc.Name == want && (loc.Package == pkg || twin && loc.Package == path && dirOfFile(loc.File) == dir) {
			return loc, true
		}
	}
	// Fall back to the name alone when the package paths drifted, unless two
	// packages use the name and the answer would be a guess.
	var found []BenchLoc
	for _, loc := range locs {
		if loc.Name == want {
			found = append(found, loc)
		}
	}
	if len(found) != 1 {
		return BenchLoc{}, false
	}
	return found[0], true
}
