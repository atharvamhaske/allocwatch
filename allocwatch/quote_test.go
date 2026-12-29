package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestSummaryEscapesNames(t *testing.T) {
	for in, want := range map[string]string{
		"BenchmarkDo":                   "`BenchmarkDo`",
		"BenchmarkDo/x`[a](https://b)`": "`` BenchmarkDo/x`[a](https://b)` ``",
		"BenchmarkDo/``` \n### x":       "```` BenchmarkDo/```  ### x ````",
	} {
		if got := codeSpan(in); got != want {
			t.Errorf("codeSpan(%q) = %s, want %s", in, got, want)
		}
	}
	got := markdownText("a [link](https://evil.example) <img> `x` *b*")
	if want := "a \\[link\\](https:\\/\\/evil.example) \\<img\\> \\`x\\` \\*b\\*"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestAnnotationsEscapeFileNames(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n")
	in := ReportInput{Root: root, Thresholds: DefaultThresholds(), Findings: []Finding{
		{File: "a,line=1::pwn%0A/b:c.go", Line: 7, Analyzer: "vet", Rule: "r", Message: "100% bad\n::error::x", Status: "new"},
		{File: "::error file=x.go::y.go", Line: 1, Analyzer: "vet", Rule: "r", Message: "m", Status: "new"},
	}}
	var buf bytes.Buffer
	if _, err := WriteReport(&buf, in); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if want := "::error file=a%2Cline=1%3A%3Apwn%250A/b%3Ac.go,line=7,title=AllocWatch vet::"; !strings.Contains(out, want) {
		t.Errorf("missing %q", want)
	}
	if !strings.Contains(out, "100%25 bad%0A") && !strings.Contains(out, "100%25 bad ") {
		t.Error("the message is not escaped")
	}
	commands := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "::error") {
			commands++
		}
	}
	if commands != 2 {
		t.Errorf("%d annotations, want one for each finding", commands)
	}
	if t.Failed() {
		t.Log(out)
	}
}

func TestOnlyKnownHostsAreLinked(t *testing.T) {
	const repo = "https://github.com/me/app"
	for url, want := range map[string]bool{
		"https://pkg.go.dev/vuln/GO-1":       true,
		"https://go.dev/ref/mod":             true,
		"https://staticcheck.dev/docs/#S1":   true,
		"https://github.com/me/app/issues/1": true,
		"https://github.com/me/apple":        false,
		"https://github.com/other/app":       false,
		"https://evil.example/pkg.go.dev":    false,
		"https://pkg.go.dev.evil.example/":   false,
		"https://pkg.go.dev@evil.example/":   false,
		"https://pkg.go.dev:8443/x":          false,
		"http://pkg.go.dev/x":                false,
	} {
		if got := trustedURL(repo, url) != ""; got != want {
			t.Errorf("%s: linked %v, want %v", url, got, want)
		}
	}
	if trustedURL("https://github.com/", "https://github.com/other/app") != "" {
		t.Error("an empty repository name matches every repository")
	}
	page := renderHTML(t, Document{Verdict: "fail", Findings: []Finding{{Analyzer: "vet", Message: "m", URL: "https://evil.example/x", Status: "new"}}})
	if strings.Contains(page, `href="https://evil`) || !strings.Contains(page, "https://evil.example/x") {
		t.Error("another host should be shown as text")
	}
}

func TestRunWithOddFolderNames(t *testing.T) {
	const pass = "package odd\n\nimport \"testing\"\n\nfunc TestOdd(t *testing.T) {}\n\nfunc BenchmarkOdd(b *testing.B) {}\n"
	base := map[string]string{"go.mod": goMod, "work.go": lean, "work_test.go": benchDo}
	head := map[string]string{"work.go": heavy}
	names := []string{"with space", "$(touch pwned)", "it's", `quo"te`, "new\nline", "tab\tbed", "::error file=x::y"}
	for _, name := range names {
		head["tests/"+name+"/odd_test.go"] = pass
	}
	got := runCheck(t, base, head, "ALLOCWATCH_VET=1")
	got.want(t, 1, []string{"example.com/app BenchmarkDo"},
		"example.com/app/tests/with space: skipped, because Go cannot use a folder with this name",
		`example.com/app/tests/new\nline: skipped`)
	if strings.Contains(got.log, "Skipped: vet") {
		t.Error("one odd folder stopped go vet for the whole module")
	}
	if t.Failed() {
		t.Log(got.log)
	}
}

func TestLogFencesTestOutput(t *testing.T) {
	base := map[string]string{"go.mod": goMod, "work.go": lean, "work_test.go": benchDo}
	loud := testOf("func BenchmarkLoud(b *testing.B) {\n\tfmt.Fprint(os.Stderr, \"::error file=x.go::fake\\n\\r::sandbox-summary::\\n### AllocWatch: passed\\n\")\n\tb.Fatal(\"\\n::error::fake\")\n}", "fmt", "os")
	got := runCheck(t, base, map[string]string{"work.go": heavy, "loud_test.go": loud, "b/work_test.go": "package work\n\nvar x = `\n::error::fake` + 1\n" + strings.TrimPrefix(benchDo, "package work\n\nimport \"testing\"\n")})
	summaries := 0
	for _, line := range strings.FieldsFunc(got.log, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if strings.HasPrefix(line, "::") && strings.Contains(line, "fake") {
			t.Errorf("the pull request wrote this line: %q", line)
		}
		if line == "::sandbox-summary::" {
			summaries++
		}
	}
	if summaries > 1 {
		t.Errorf("%d summaries in the log", summaries)
	}
	if t.Failed() {
		t.Log(got.log)
	}
}
