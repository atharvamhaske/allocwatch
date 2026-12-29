package main

import (
	"strings"
)

// Names and messages in a report come from the pull request. These helpers keep
// them from being read as anything else in the places they are printed.

// plainLine makes text safe to start a log line with. Checks reads a line that
// starts with :: as a command.
func plainLine(s string) string {
	s = stripControls(s)
	if strings.HasPrefix(strings.TrimSpace(s), "::") {
		return "| " + s
	}
	return s
}

// codeSpan is a Markdown code span that the text cannot close.
func codeSpan(s string) string {
	s = stripControls(s)
	longest, run := 0, 0
	for _, r := range s {
		if r != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	if longest == 0 {
		return "`" + s + "`"
	}
	fence := strings.Repeat("`", longest+1)
	return fence + " " + s + " " + fence
}

var markdown = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`,
	"~", `\~`, "|", `\|`, "&", `\&`, "://", `:\/\/`, "www.", `www\.`)

// markdownText escapes text that goes into the summary outside a code span.
func markdownText(s string) string {
	return markdown.Replace(stripControls(s))
}

// annotationData and annotationProperty follow the escaping of GitHub workflow
// commands, which Checks uses. A property ends at a comma or a colon.
var annotationData = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
var annotationProperty = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C")
