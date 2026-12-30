package main

import (
	"strings"
	"testing"
)

func TestParseDiff(t *testing.T) {
	c := parseRenames([]byte("M\x00a.go\x00R087\x00old name.go\x00new name.go\x00C100\x00a.go\x00copy.go\x00D\x00gone.go\x00R100\x00x\x00y\x00"))
	if c.basePath("new name.go") != "old name.go" || c.headPath("x") != "y" || c.basePath("copy.go") != "copy.go" || len(c.from) != 2 {
		t.Errorf("renames %+v", c)
	}
	c.added = parseAddedLines(strings.NewReader(`diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -3,0 +4,2 @@ func x() {
+++ b/fake.go
+two
@@ -9 +12 @@
-old
\ No newline at end of file
+new
@@ -20,2 +22,0 @@
-@@ -1 +1 @@
-gone
diff --git a/with space.go b/with space.go
--- a/with space.go
+++ b/with space.go	
@@ -0,0 +1 @@
+x
`))
	for _, want := range []struct {
		file string
		line int
		ok   bool
	}{{"a.go", 3, false}, {"a.go", 4, true}, {"a.go", 5, true}, {"a.go", 12, true}, {"a.go", 22, false}, {"with space.go", 1, true}, {"fake.go", 1, false}} {
		if got := c.isAdded(want.file, want.line); got != want.ok {
			t.Errorf("%s:%d added %v, want %v", want.file, want.line, got, want.ok)
		}
	}
}

func TestSecondCopyIsReportedOnTheNewLine(t *testing.T) {
	row := func(line int) Finding {
		return Finding{File: "a.go", Line: line, Analyzer: "vet", Rule: "printf", Message: "same"}
	}
	c := &Change{added: map[string][]span{"a.go": {{5, 6}}}}
	got := newFindings(c.diff([]Finding{row(9)}, []Finding{row(5), row(12)}))
	if len(got) != 1 || got[0].Line != 5 {
		t.Errorf("the copy on line 5 is the one the change added: %+v", got)
	}
}

func TestBareFunc(t *testing.T) {
	for in, want := range map[string]string{
		"example.com/demo.(*Store).Len":      "(*Store).Len",
		"example.com/a/b.Run":                "Run",
		"example.com/a.Map[example.com/b.T]": "Map[example.com/b.T]",
		"main.main":                          "main",
	} {
		if got := bareFunc(in); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}

// analyzeChange commits base and head and compares them the way run.sh does.
func analyzeChange(t *testing.T, cfg AnalyzeConfig, base map[string]string, change func(root string)) AnalyzeResult {
	t.Helper()
	root, baseRoot := t.TempDir(), t.TempDir()
	gitInit(t, root)
	writeFiles(t, root, base)
	writeFiles(t, baseRoot, base)
	gitCommit(t, root, "base")
	cfg.Root, cfg.BaseRoot, cfg.BaseRev, cfg.Work = root, baseRoot, gitHEAD(t, root), t.TempDir()
	change(root)
	gitCommit(t, root, "head")
	res, err := RunAnalysis(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestRenamesKeepOldFindings(t *testing.T) {
	const bug = "package work\n\nimport \"fmt\"\n\n// Name prints a name.\nfunc Name() { fmt.Printf(\"%d\", \"no\") }\n"
	const more = "\n// Other is new here.\nfunc Other() { fmt.Printf(\"%s\", 1) }\n"
	mv := func(t *testing.T, root, from, to string) {
		runGit(t, root, "mv", from, to)
	}
	for name, c := range map[string]struct {
		base   map[string]string
		change func(t *testing.T, root string)
		want   string
	}{
		"a file": {map[string]string{"go.mod": goMod, "a.go": bug}, func(t *testing.T, root string) {
			mv(t, root, "a.go", "b.go")
		}, ""},
		"a file with a new finding": {map[string]string{"go.mod": goMod, "a.go": bug}, func(t *testing.T, root string) {
			mv(t, root, "a.go", "b.go")
			writeFiles(t, root, map[string]string{"b.go": bug + more})
		}, "b.go"},
		"a directory": {map[string]string{"go.mod": goMod, "old/a.go": bug}, func(t *testing.T, root string) {
			mv(t, root, "old", "new")
		}, ""},
		"a module": {map[string]string{"old/go.mod": goMod, "old/a.go": bug}, func(t *testing.T, root string) {
			mv(t, root, "old", "new")
		}, ""},
		"a file into another module": {map[string]string{
			"x/go.mod": goMod, "x/a.go": bug, "x/b.go": "package work\n", "y/go.mod": strings.Replace(goMod, "app", "y", 1), "y/c.go": "package work\n",
		}, func(t *testing.T, root string) {
			mv(t, root, "x/a.go", "y/a.go")
		}, ""},
		"a new module around old code": {map[string]string{"go.mod": goMod, "sub/a.go": bug}, func(t *testing.T, root string) {
			writeFiles(t, root, map[string]string{"sub/go.mod": strings.Replace(goMod, "app", "sub", 1)})
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			res := analyzeChange(t, AnalyzeConfig{Vet: true}, c.base, func(root string) { c.change(t, root) })
			var got []string
			for _, f := range newFindings(res.Findings) {
				got = append(got, f.File)
			}
			if strings.Join(got, " ") != c.want || len(res.Findings) == 0 {
				t.Errorf("new findings in %q, want %q: %+v %q", got, c.want, res.Findings, res.Skipped)
			}
		})
	}
}

func TestRenamedFileKeepsItsOldRace(t *testing.T) {
	c := parseRenames([]byte("R100\x00store.go\x00pkg/store.go\x00"))
	base := parseRaceOutput("/tmp/repo", ".", "example.com/demo", []byte(raceReadPut))
	moved := strings.NewReplacer("/tmp/repo/store.go", "/tmp/repo/pkg/store.go", "example.com/demo.(", "example.com/demo/pkg.(").Replace(raceReadPut)
	head := parseRaceOutput("/tmp/repo", ".", "example.com/demo", []byte(moved))
	if got := newFindings(c.diff(base, head)); len(got) != 0 {
		t.Errorf("the race is on base too: %+v", got)
	}
	if got := newFindings(DiffFindings(base, head)); len(got) != 1 {
		t.Errorf("without the rename it is another race: %+v", got)
	}
}
