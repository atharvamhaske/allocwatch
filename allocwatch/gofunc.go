package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func buildGofunc(root, baseRoot string, doc Document, meta ReportMeta) GofuncJS {
	out := GofuncJS{
		Available: gofuncPresent(),
		LabURL:    "https://gofunc.xyz/lab",
		Steps:     []GofuncStep{},
	}
	if doc.Verdict != "fail" {
		out.Steps = append(out.Steps, GofuncStep{
			Title:   "Optional follow-up",
			CLI:     "gofunc trace -dir . -- go test ./...",
			OpenURL: "https://gofunc.xyz/lab/timeline",
			MCP: map[string]any{
				"tool": "run",
				"arguments": map[string]any{
					"dir":     absOr(root, "."),
					"entry":   ".",
					"mode":    "trace",
					"command": []string{"go", "test", "./..."},
				},
			},
			Note: "gofunc is optional. AllocWatch still passes or fails without it.",
		})
		return out
	}

	for _, bench := range doc.Benchmarks {
		if bench.Verdict != "regressed" {
			continue
		}
		dir := absOr(root, bench.Dir)
		baseFile, headFile, note := captureBenchProfiles(root, baseRoot, meta.ProfileDir, bench)
		if headFile != "" {
			summary := ""
			if out.Available {
				summary = inspectWithGofunc(headFile)
			}
			out.Steps = append(out.Steps, GofuncStep{
				Title:   "Inspect allocations for " + bench.Name,
				CLI:     "gofunc inspect " + headFile,
				File:    headFile,
				OpenURL: "https://gofunc.xyz/lab/profiles",
				Summary: summary,
				Note:    note,
				MCP: map[string]any{
					"tool": "inspect",
					"arguments": map[string]any{
						"path": headFile,
					},
				},
			})
			if baseFile != "" {
				out.Steps = append(out.Steps, GofuncStep{
					Title:   "Compare the base allocation profile for " + bench.Name,
					CLI:     "gofunc inspect " + baseFile,
					File:    baseFile,
					OpenURL: "https://gofunc.xyz/lab/profiles",
					MCP: map[string]any{
						"tool": "inspect",
						"arguments": map[string]any{
							"path": baseFile,
						},
					},
				})
			}
		}
		out.Steps = append(out.Steps, GofuncStep{
			Title:   "Trace the tests in " + bench.Package,
			CLI:     fmt.Sprintf("gofunc trace -dir %s -- go test . -count=1", dir),
			OpenURL: "https://gofunc.xyz/lab/timeline",
			MCP: map[string]any{
				"tool": "run",
				"arguments": map[string]any{
					"dir":     dir,
					"entry":   ".",
					"mode":    "trace",
					"command": []string{"go", "test", ".", "-count=1"},
				},
			},
			Note: "Use this when a goroutine leak needs a wait reason and a stack. gofunc is not required for the check.",
		})
	}
	if len(out.Steps) == 0 {
		out.Steps = append(out.Steps, GofuncStep{
			Title:   "Inspect the pull request with gofunc",
			CLI:     "gofunc trace -dir . -- go test ./...",
			OpenURL: "https://gofunc.xyz/lab",
			MCP: map[string]any{
				"tool": "run",
				"arguments": map[string]any{
					"dir":  absOr(root, "."),
					"mode": "trace",
				},
			},
		})
	}
	return out
}

func gofuncPresent() bool {
	_, err := exec.LookPath("gofunc")
	return err == nil
}

func absOr(root, rel string) string {
	if rel == "" || rel == "." {
		abs, err := filepath.Abs(root)
		if err != nil {
			return root
		}
		return abs
	}
	return filepath.Join(root, filepath.FromSlash(rel))
}

func safeBenchName(name string) bool {
	if !strings.HasPrefix(name, "Benchmark") || strings.Contains(name, "..") {
		return false
	}
	for _, c := range name {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '/' {
			continue
		}
		return false
	}
	return true
}

func captureBenchProfiles(root, baseRoot, dir string, bench BenchJS) (string, string, string) {
	if dir == "" || !safeBenchName(bench.Name) {
		return "", "", "profile capture skipped: unsafe benchmark name"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", "could not create the profile directory"
	}
	slug := strings.ReplaceAll(bench.Name, "/", "_")
	head := filepath.Join(dir, "head-"+slug+".alloc.pprof")
	note := runMemProfile(absOr(root, bench.Dir), bench.Name, head)
	base := ""
	if baseRoot != "" {
		candidate := filepath.Join(dir, "base-"+slug+".alloc.pprof")
		if msg := runMemProfile(absOr(baseRoot, bench.Dir), bench.Name, candidate); msg == "" {
			base = candidate
		} else if note == "" {
			note = msg
		}
	}
	if _, err := os.Stat(head); err != nil {
		head = ""
	}
	return base, head, note
}

func runMemProfile(pkgDir, bench, out string) string {
	if _, err := os.Stat(pkgDir); err != nil {
		return "profile capture skipped: package directory is missing"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test",
		"-bench=^"+bench+"$",
		"-benchmem",
		"-count=1",
		"-benchtime=20x",
		"-run=^$",
		"-memprofile="+out,
		".",
	)
	cmd.Dir = pkgDir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		return "profile capture failed: " + msg
	}
	if _, err := os.Stat(out); err != nil {
		return "profile capture finished without a profile file"
	}
	return ""
}

func inspectWithGofunc(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gofunc", "inspect", path)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		return ""
	}
	text := strings.TrimSpace(buf.String())
	if len(text) > 4000 {
		text = text[:4000]
	}
	return text
}
