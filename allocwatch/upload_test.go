package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func reportFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUploadSendsTokenAndBody(t *testing.T) {
	var auth, body, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, path = r.Header.Get("Authorization"), r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":7,"repo":"acme/api"}`))
	}))
	defer srv.Close()
	msg, err := uploadReport(srv.URL+"/", reportFile(t, `{"schema":1}`), "awt_a_b")
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer awt_a_b" || body != `{"schema":1}` || path != uploadPath {
		t.Fatalf("auth %q body %q path %q", auth, body, path)
	}
	if msg != "uploaded run 7 for acme/api" {
		t.Fatal(msg)
	}
}

func TestUploadWithStoredSecretSendsNoHeader(t *testing.T) {
	sent := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, sent = r.Header["Authorization"]
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	if _, err := uploadReport(srv.URL, reportFile(t, "{}"), ""); err != nil {
		t.Fatal(err)
	}
	if sent {
		t.Fatal("the platform adds the header, so the client must not")
	}
}

func TestUploadDoesNotFollowRedirects(t *testing.T) {
	hits := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer srv.Close()
	if _, err := uploadReport(srv.URL, reportFile(t, "{}"), "awt_a_b"); err == nil {
		t.Fatal("a redirect is not a successful upload")
	}
	if hits != 0 {
		t.Fatal("the report followed a redirect to another host")
	}
}

func TestUploadErrorIsOneLineWithoutTheToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"token was\n::error::not accepted"}`))
	}))
	defer srv.Close()
	_, err := uploadReport(srv.URL, reportFile(t, "{}"), "awt_public_verysecret")
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "\n") || strings.Contains(err.Error(), "verysecret") {
		t.Fatalf("error %q", err)
	}
}

func TestUploadURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://aw.example.com":       "https://aw.example.com/api/v1/reports",
		"https://aw.example.com/team/": "https://aw.example.com/team/api/v1/reports",
		"http://127.0.0.1:8080":        "http://127.0.0.1:8080/api/v1/reports",
		"http://localhost:8080":        "http://localhost:8080/api/v1/reports",
		"http://[::1]:8080":            "http://[::1]:8080/api/v1/reports",
	} {
		if got, err := uploadURL(in); err != nil || got != want {
			t.Errorf("%s: got %s %v", in, got, err)
		}
	}
	for _, in := range []string{
		"", "aw.example.com", "http://aw.example.com", "http://127.0.0.1.example.com",
		"https://user:pw@aw.example.com", "https://aw.example.com?x=1", "file:///etc/passwd", "ftp://localhost",
	} {
		if got, err := uploadURL(in); err == nil {
			t.Errorf("%s should be rejected, got %s", in, got)
		}
	}
}

func TestUploadRejectsHeaderInjection(t *testing.T) {
	if _, err := uploadReport("http://127.0.0.1:1", reportFile(t, "{}"), "a\r\nX-Evil: 1"); err == nil || !strings.Contains(err.Error(), "characters") {
		t.Fatalf("err %v", err)
	}
}

func TestUploadNeedsAnAnswerFromAllocWatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>Sign in</html>"))
	}))
	defer srv.Close()
	if msg, err := uploadReport(srv.URL, reportFile(t, "{}"), "awt_a_b"); err == nil {
		t.Fatalf("a page of another site counts as an upload: %q", msg)
	}
}

func TestUploadWaitsForASleepingServer(t *testing.T) {
	if uploadTimeout < 75*time.Second {
		t.Fatalf("%s is too short for a server that takes about a minute to start", uploadTimeout)
	}
}

func TestUploadMeasuresTheReportWithoutIndentation(t *testing.T) {
	var got int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got = len(raw)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":7,"repo":"acme/api"}`))
	}))
	defer srv.Close()
	if _, err := uploadReport(srv.URL, reportFile(t, "{"+strings.Repeat(" ", maxUpload)+"}"), "awt_a_b"); err != nil || got != 2 {
		t.Fatalf("sent %d bytes, %v", got, err)
	}
	if _, err := uploadReport(srv.URL, reportFile(t, `"`+strings.Repeat("a", maxUpload)+`"`), "awt_a_b"); err == nil {
		t.Fatal("a report over the limit was sent")
	}
}
