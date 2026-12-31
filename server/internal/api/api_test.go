package api

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"allocwatch/server/internal/store"
)

type fixture struct {
	t     testing.TB
	h     http.Handler
	store *store.SQLite
	log   *bytes.Buffer
	token string
}

func newFixture(t testing.TB) *fixture {
	t.Helper()
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	outside := t.TempDir()
	web := filepath.Join(outside, "dist")
	for name, text := range map[string]string{
		"secret.txt":             "outside the web root",
		"dist/index.html":        "<!doctype html><title>AllocWatch</title>",
		"dist/assets/app-1a2.js": "console.log(1)",
		"dist/.env":              "HIDDEN=1",
		"dist/.git/config":       "[core]",
	} {
		path := filepath.Join(outside, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../secret.txt", filepath.Join(web, "link.txt")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(web)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })

	f := &fixture{t: t, store: st, log: &bytes.Buffer{}}
	f.h = New(st, root.FS(), slog.New(slog.NewTextHandler(f.log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	f.token = f.addRepo("acme/api")
	return f
}

func (f *fixture) addRepo(name string) string {
	f.t.Helper()
	token, cred := NewToken()
	if err := f.store.CreateRepo(context.Background(), name, cred); err != nil {
		f.t.Fatal(err)
	}
	return token
}

func sample(t testing.TB) string {
	t.Helper()
	raw, err := os.ReadFile("../report/testdata/fail.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (f *fixture) post(token, body string, headers ...string) *httptest.ResponseRecorder {
	f.t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/reports", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

func (f *fixture) get(target string) *httptest.ResponseRecorder {
	f.t.Helper()
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
	return w
}

func decode[T any](t testing.TB, w *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	return out
}

func TestUploadThenRead(t *testing.T) {
	f := newFixture(t)
	w := f.post(f.token, sample(t))
	if w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	posted := decode[struct {
		ID   int64
		Repo string
	}](t, w)
	if posted.Repo != "acme/api" || posted.ID == 0 {
		t.Fatalf("%+v", posted)
	}
	if again := f.post(f.token, sample(t)); again.Code != http.StatusOK {
		t.Fatalf("the same report again: %d %s", again.Code, again.Body)
	}

	repos := decode[struct{ Repos []store.Repo }](t, f.get("/api/v1/repos"))
	if len(repos.Repos) != 1 || repos.Repos[0].Runs != 1 || repos.Repos[0].LastRun.Verdict != "fail" {
		t.Fatalf("repos %+v", repos)
	}
	runs := decode[struct {
		Runs []store.Run
		Next *int64
	}](t, f.get("/api/v1/repos/acme/api/runs"))
	if len(runs.Runs) != 1 || runs.Runs[0].ID != posted.ID || runs.Next != nil {
		t.Fatalf("runs %+v", runs)
	}
	run := decode[store.RunReport](t, f.get(fmt.Sprintf("/api/v1/repos/acme/api/runs/%d", posted.ID)))
	var got, want map[string]any
	if err := errors.Join(json.Unmarshal(run.Report, &got), json.Unmarshal([]byte(sample(t)), &want)); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("report changed\nwant %v\ngot  %v", want, got)
	}
	benches := decode[struct{ Benchmarks []store.Benchmark }](t, f.get("/api/v1/repos/acme/api/benchmarks"))
	if len(benches.Benchmarks) != 1 || benches.Benchmarks[0].Name != "BenchmarkEncode" {
		t.Fatalf("benchmarks %+v", benches)
	}
	history := decode[struct{ Points []store.Point }](t,
		f.get("/api/v1/repos/acme/api/history?package=allocwatch/demo&benchmark=BenchmarkEncode"))
	if len(history.Points) != 1 || *history.Points[0].Allocs.Base != 9 || *history.Points[0].Allocs.Head != 15 {
		t.Fatalf("history %+v", history)
	}
}

func TestUploadNeedsAValidToken(t *testing.T) {
	f := newFixture(t)
	id, secret := f.token[4:20], f.token[21:]
	unknown, _ := NewToken()
	other := f.addRepo("acme/web")
	for name, header := range map[string]string{
		"none":                "",
		"empty bearer":        "Bearer ",
		"basic":               "Basic " + f.token,
		"bare token":          f.token,
		"unknown token":       "Bearer " + unknown,
		"right id, no secret": "Bearer awt_" + id + "_",
		"right id, zeroes":    "Bearer awt_" + id + "_" + strings.Repeat("0", 64),
		"another repo secret": "Bearer awt_" + id + "_" + other[21:],
		"unknown id":          "Bearer awt_0000000000000000_" + secret,
		"upper case":          "Bearer " + strings.ToUpper(f.token),
		"trailing text":       "Bearer " + f.token + "x",
		"two spaces":          "Bearer  " + f.token,
		"sql":                 "Bearer awt_' OR 1=1 --_" + secret,
	} {
		t.Run(name, func(t *testing.T) {
			w := f.post("", sample(t), "Authorization", header)
			if w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatalf("%d %v", w.Code, w.Header())
			}
			if got := decode[map[string]string](t, w)["error"]; got != errUnauthorized.Error() {
				t.Fatalf("the reply tells callers apart: %q", got)
			}
		})
	}
	t.Run("two headers", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/reports", strings.NewReader(sample(t)))
		r.Header["Authorization"] = []string{"Bearer " + unknown, "Bearer " + f.token}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatal(w.Code)
		}
	})
	t.Run("token in the query", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/reports?token="+f.token, strings.NewReader(sample(t)))
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatal(w.Code)
		}
	})
	if runs, err := f.store.ListRuns(context.Background(), "acme/api", 0, 5); err != nil || len(runs) != 0 {
		t.Fatalf("a rejected upload was stored: %v %v", runs, err)
	}
}

func TestRotatedTokenStopsWorking(t *testing.T) {
	f := newFixture(t)
	fresh, cred := NewToken()
	if err := f.store.SetCredential(context.Background(), "acme/api", cred); err != nil {
		t.Fatal(err)
	}
	if w := f.post(f.token, sample(t)); w.Code != http.StatusUnauthorized {
		t.Fatalf("old token: %d", w.Code)
	}
	if w := f.post(fresh, sample(t)); w.Code != http.StatusCreated {
		t.Fatalf("new token: %d", w.Code)
	}
}

func TestATokenOnlyWritesToItsRepository(t *testing.T) {
	f := newFixture(t)
	web := f.addRepo("acme/web")
	if w := f.post(web, sample(t)); w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), "acme/web") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := f.get("/api/v1/repos/acme/api/runs/1"); w.Code != http.StatusNotFound {
		t.Fatalf("run 1 is visible through another repository: %d", w.Code)
	}
}

func TestTokenIsStoredOnlyAsAHash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := store.OpenSQLite(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	token, cred := NewToken()
	if err := st.CreateRepo(context.Background(), "acme/api", cred); err != nil {
		t.Fatal(err)
	}
	st.Close()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, cred.Hash) || bytes.Contains(raw, []byte(token[21:])) {
		t.Fatal("the database should hold the hash and never the secret")
	}
}

// countingReader fails the test if the server reads a body it should refuse.
type countingReader struct{ n atomic.Int64 }

func (c *countingReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	c.n.Add(int64(len(p)))
	return len(p), nil
}

func TestBodyLimits(t *testing.T) {
	f := newFixture(t)
	if w := f.post(f.token, strings.Repeat(" ", MaxReportBytes+1)); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized: %d %s", w.Code, w.Body)
	}
	big := strings.Replace(sample(t), `"BenchmarkEncode"`, `"`+strings.Repeat("a", MaxReportBytes)+`"`, 1)
	if w := f.post(f.token, big); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized JSON: %d", w.Code)
	}
	padded := sample(t) + strings.Repeat(" ", MaxReportBytes)
	if w := f.post(f.token, padded); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized after a valid report: %d %s", w.Code, w.Body)
	}

	endless := &countingReader{}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/reports", endless)
	r.ContentLength = -1
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || endless.n.Load() != 0 {
		t.Fatalf("read %d bytes before checking the token, status %d", endless.n.Load(), w.Code)
	}
	r = httptest.NewRequest(http.MethodPost, "/api/v1/reports", endless)
	r.ContentLength = -1
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+f.token)
	w = httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != http.StatusRequestEntityTooLarge || endless.n.Load() > 2*MaxReportBytes {
		t.Fatalf("endless body: status %d after %d bytes", w.Code, endless.n.Load())
	}
}

func TestSlowUploadTimesOut(t *testing.T) {
	f := newFixture(t)
	srv := httptest.NewUnstartedServer(f.h)
	srv.Config.ReadTimeout = 200 * time.Millisecond
	srv.Start()
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "POST /api/v1/reports HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\n"+
		"Content-Type: application/json\r\nContent-Length: 5000\r\n\r\n{\"schema\":", f.token)
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusRequestTimeout || bytes.Contains(body, []byte("127.0.0.1")) {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
}

func TestUploadRejectsBadContent(t *testing.T) {
	f := newFixture(t)
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	_, _ = zw.Write([]byte(sample(t)))
	zw.Close()
	for name, tc := range map[string]struct {
		body    string
		headers []string
		want    int
	}{
		"form":        {"a=b", []string{"Content-Type", "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
		"no type":     {sample(t), []string{"Content-Type", ""}, http.StatusUnsupportedMediaType},
		"gzip":        {packed.String(), []string{"Content-Encoding", "gzip"}, http.StatusUnsupportedMediaType},
		"empty":       {"", nil, http.StatusUnprocessableEntity},
		"cut short":   {sample(t)[:200], nil, http.StatusUnprocessableEntity},
		"not json":    {"<html>", nil, http.StatusUnprocessableEntity},
		"two reports": {sample(t) + sample(t), nil, http.StatusUnprocessableEntity},
		"bad schema":  {strings.Replace(sample(t), `"schema": 1`, `"schema": 9`, 1), nil, http.StatusUnprocessableEntity},
		"deep nesting": {strings.Replace(sample(t), `"path":`, `"x": `+strings.Repeat("[", 20000)+strings.Repeat("]", 20000)+`, "path":`, 1),
			nil, http.StatusUnprocessableEntity},
	} {
		t.Run(name, func(t *testing.T) {
			if w := f.post(f.token, tc.body, tc.headers...); w.Code != tc.want {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		})
	}
	if w := f.post(f.token, sample(t), "Content-Type", "application/json; charset=utf-8"); w.Code != http.StatusCreated {
		t.Fatalf("charset: %d", w.Code)
	}
}

func TestReadsRejectBadInput(t *testing.T) {
	f := newFixture(t)
	f.post(f.token, sample(t))
	for target, want := range map[string]int{
		"/api/v1/repos/acme/api/runs?limit=0":                                                       http.StatusBadRequest,
		"/api/v1/repos/acme/api/runs?limit=201":                                                     http.StatusBadRequest,
		"/api/v1/repos/acme/api/runs?limit=1%3BDROP":                                                http.StatusBadRequest,
		"/api/v1/repos/acme/api/runs?before=-1":                                                     http.StatusBadRequest,
		"/api/v1/repos/acme/api/runs?before=x":                                                      http.StatusBadRequest,
		"/api/v1/repos/acme/api/runs/abc":                                                           http.StatusNotFound,
		"/api/v1/repos/acme/api/runs/0":                                                             http.StatusNotFound,
		"/api/v1/repos/acme/api/runs/99":                                                            http.StatusNotFound,
		"/api/v1/repos/acme/none/runs":                                                              http.StatusNotFound,
		"/api/v1/repos/acme/api/history":                                                            http.StatusBadRequest,
		"/api/v1/repos/acme/api/history?package=x&benchmark=y":                                      http.StatusNotFound,
		"/api/v1/repos/" + url.PathEscape("' OR 1=1 --") + "/api/runs":                              http.StatusNotFound,
		"/api/v1/repos/acme/api/history?package=" + url.QueryEscape("' OR '1'='1") + "&benchmark=y": http.StatusNotFound,
		"/api/v1/nope": http.StatusNotFound,
		"/api/":        http.StatusNotFound,
	} {
		w := f.get(target)
		if w.Code != want {
			t.Errorf("%s: %d, want %d", target, w.Code, want)
		}
		if decode[map[string]string](t, w)["error"] == "" {
			t.Errorf("%s: no error text", target)
		}
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/repos/acme/api/runs/1", nil))
	if w.Code < 400 {
		t.Fatalf("delete answered %d", w.Code)
	}
}

func TestRunsPage(t *testing.T) {
	f := newFixture(t)
	for i := range 5 {
		body := strings.Replace(sample(t), `"head": 15`, fmt.Sprintf(`"head": %d`, 20+i), 1)
		if w := f.post(f.token, body); w.Code != http.StatusCreated {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	type page struct {
		Runs []store.Run
		Next *int64
	}
	var seen []int64
	target := "/api/v1/repos/acme/api/runs?limit=2"
	for range 3 {
		p := decode[page](t, f.get(target))
		for _, r := range p.Runs {
			seen = append(seen, r.ID)
		}
		if p.Next == nil {
			break
		}
		target = fmt.Sprintf("/api/v1/repos/acme/api/runs?limit=2&before=%d", *p.Next)
	}
	if fmt.Sprint(seen) != "[5 4 3 2 1]" {
		t.Fatalf("pages gave %v", seen)
	}
}

func TestStaticFiles(t *testing.T) {
	f := newFixture(t)
	index := f.get("/")
	if index.Code != http.StatusOK || !strings.Contains(index.Body.String(), "AllocWatch") {
		t.Fatalf("index: %d %s", index.Code, index.Body)
	}
	if index.Header().Get("Cache-Control") != "no-cache" || index.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(index.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatalf("headers %v", index.Header())
	}
	asset := f.get("/assets/app-1a2.js")
	if asset.Code != http.StatusOK || !strings.Contains(asset.Header().Get("Cache-Control"), "immutable") ||
		!strings.HasPrefix(asset.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("asset: %d %v", asset.Code, asset.Header())
	}
	for _, target := range []string{"/assets", "/assets/", "/nope", "/.env", "/.git/config", "/link.txt"} {
		if w := f.get(target); w.Code == http.StatusOK {
			t.Errorf("%s answered 200: %s", target, w.Body)
		}
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("post to /: %d", w.Code)
	}
}

func TestUnknownPagesGetTheSite404(t *testing.T) {
	f := newFixture(t)
	page := "<!doctype html><h1>There is no page here.</h1>"
	h := New(f.store, fstest.MapFS{"404.html": {Data: []byte(page)}}, slog.New(slog.DiscardHandler))
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, target := range []string{"/nope", "/a/b", "/.env", "/assets/gone.js"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(method, target, nil))
			want := page
			if method == http.MethodHead {
				want = ""
			}
			if w.Code != http.StatusNotFound || w.Body.String() != want ||
				w.Header().Get("Content-Type") != "text/html; charset=utf-8" || w.Header().Get("Cache-Control") != "no-cache" {
				t.Errorf("%s %s: %d %v %q", method, target, w.Code, w.Header(), w.Body)
			}
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/nope", nil))
	if w.Code != http.StatusNotFound || decode[map[string]string](t, w)["error"] == "" {
		t.Errorf("api: %d %s", w.Code, w.Body)
	}
}

// A normal client cleans the path before it sends it, so this writes the
// request line by hand.
func TestStaticPathTraversal(t *testing.T) {
	f := newFixture(t)
	srv := httptest.NewServer(f.h)
	defer srv.Close()
	for _, target := range []string{
		"/../secret.txt", "/assets/../../secret.txt", "/..%2fsecret.txt", "/%2e%2e/secret.txt",
		"/%2e%2e%2fsecret.txt", "/..%5csecret.txt", "/assets/..%2f..%2fsecret.txt", "//secret.txt",
		"/....//secret.txt", "/%252e%252e/secret.txt", "/index.html%00.txt", "/link.txt", "/%2egit/config", "/./.env",
	} {
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n", target)
		res, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		conn.Close()
		if res.StatusCode == http.StatusOK || bytes.Contains(body, []byte("outside")) || bytes.Contains(body, []byte("HIDDEN")) {
			t.Errorf("%s answered %d: %s", target, res.StatusCode, body)
		}
	}
}

func TestServerWithoutAWebApp(t *testing.T) {
	f := newFixture(t)
	h := New(f.store, nil, slog.New(slog.DiscardHandler))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusNotFound {
		t.Fatal(w.Code)
	}
}

func TestLogsNeverHoldAToken(t *testing.T) {
	f := newFixture(t)
	f.post(f.token, sample(t))
	f.post(f.token+"x", sample(t))
	f.post(f.token, "{")
	f.post(f.token, strings.Repeat(" ", MaxReportBytes+1))
	f.get("/api/v1/repos?access_token=" + f.token)
	f.get("/api/v1/repos/acme/api/runs?limit=" + f.token)
	f.store.Close()
	if w := f.post(f.token, sample(t)); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "sql") {
		t.Fatalf("closed database: %d %s", w.Code, w.Body)
	}
	if w := f.get("/healthz"); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("health: %d", w.Code)
	}
	text := f.log.String()
	if n := strings.Count(text, "msg=request "); n != 8 {
		t.Fatalf("%d request lines in\n%s", n, text)
	}
	for _, part := range []string{f.token, f.token[21:], f.token[4:20], "Bearer"} {
		if strings.Contains(text, part) {
			t.Fatalf("the log holds %q:\n%s", part, text)
		}
	}
}

func TestLogCannotBeForged(t *testing.T) {
	f := newFixture(t)
	f.get("/x%0Atime=now%20level=INFO%20msg=forged")
	if n := strings.Count(f.log.String(), "\n"); n != 1 {
		t.Fatalf("one request wrote %d lines:\n%s", n, f.log)
	}
}

func TestNewTokenIsUnique(t *testing.T) {
	a, credA := NewToken()
	b, credB := NewToken()
	if a == b || credA.ID == credB.ID || !tokenForm.MatchString(a) {
		t.Fatalf("%s %s", a, b)
	}
}

func BenchmarkUpload(b *testing.B) {
	f := newFixture(b)
	body := sample(b)
	b.ReportAllocs()
	for b.Loop() {
		if w := f.post(f.token, body); w.Code >= 300 {
			b.Fatal(w.Code)
		}
	}
}
