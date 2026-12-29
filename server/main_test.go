package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestRepoCommands(t *testing.T) {
	ctx, db := context.Background(), filepath.Join(t.TempDir(), "test.db")
	var out bytes.Buffer
	if err := run(ctx, []string{"repo", "add", "-db", db, "acme/api"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	first := regexp.MustCompile(`awt_[0-9a-f_]+`).FindString(out.String())
	if first == "" {
		t.Fatalf("no token in %q", out.String())
	}
	if err := run(ctx, []string{"repo", "add", "-db", db, "acme/api"}, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("second add: %v", err)
	}
	out.Reset()
	if err := run(ctx, []string{"repo", "rotate", "-db", db, "acme/api"}, &out, io.Discard); err != nil || strings.Contains(out.String(), first) {
		t.Fatalf("rotate: %v %q", err, out.String())
	}
	out.Reset()
	if err := run(ctx, []string{"repo", "list", "-db", db}, &out, io.Discard); err != nil || out.String() != "acme/api\t0 runs\n" {
		t.Fatalf("list: %v %q", err, out.String())
	}
	for _, args := range [][]string{nil, {"nope"}, {"repo"}, {"repo", "nope", "-db", db}, {"repo", "add", "-db", db}, {"repo", "rotate", "-db", db, "acme/none"}} {
		if err := run(ctx, args, io.Discard, io.Discard); err == nil {
			t.Errorf("%v should fail", args)
		}
	}
}

func TestServeStartsAndStops(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &syncBuffer{}
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"serve", "-addr", "127.0.0.1:0", "-db", filepath.Join(t.TempDir(), "test.db"), "-static", dir}, io.Discard, log)
	}()
	var addr string
	for deadline := time.Now().Add(10 * time.Second); addr == "" && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if m := regexp.MustCompile(`addr=(\S+)`).FindStringSubmatch(log.String()); m != nil {
			addr = m[1]
		}
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	for path, want := range map[string]string{"/": "hello", "/healthz": "{\"status\":\"ok\"}\n"} {
		res, err := client.Get(fmt.Sprintf("http://%s%s", addr, path))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(body) != want {
			t.Fatalf("%s: %q", path, body)
		}
	}
	if strings.Contains(log.String(), "no login") {
		t.Fatal("loopback should not warn")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
