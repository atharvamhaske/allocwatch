// Package api is the HTTP side of the AllocWatch server.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strconv"

	"allocwatch/server/internal/report"
	"allocwatch/server/internal/store"
)

const (
	MaxReportBytes = 2 << 20

	defaultLimit = 50
	maxLimit     = 200
)

type Server struct {
	store store.Store
	log   *slog.Logger
	mux   *http.ServeMux
}

// New builds the server. web holds the built frontend and may be nil.
func New(st store.Store, web fs.FS, log *slog.Logger) http.Handler {
	s := &Server{store: st, log: log, mux: http.NewServeMux()}
	s.mux.HandleFunc("POST /api/v1/reports", s.postReport)
	s.mux.HandleFunc("GET /api/v1/repos", s.listRepos)
	s.mux.HandleFunc("GET /api/v1/repos/{owner}/{name}/runs", s.listRuns)
	s.mux.HandleFunc("GET /api/v1/repos/{owner}/{name}/runs/{id}", s.getRun)
	s.mux.HandleFunc("GET /api/v1/repos/{owner}/{name}/benchmarks", s.listBenchmarks)
	s.mux.HandleFunc("GET /api/v1/repos/{owner}/{name}/history", s.history)
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "no such endpoint or method")
	})
	s.mux.Handle("/", static(web))
	return s.logged(secured(s.mux))
}

func (s *Server) postReport(w http.ResponseWriter, r *http.Request) {
	// The token comes first, so nobody without one can make the server read
	// and parse a body.
	repoID, repo, err := s.authenticate(r)
	if errors.Is(err, errUnauthorized) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "send the report as application/json")
		return
	}
	if r.Header.Get("Content-Encoding") != "" {
		writeError(w, http.StatusUnsupportedMediaType, "send the report without compression")
		return
	}
	doc, err := report.Decode(http.MaxBytesReader(w, r.Body, MaxReportBytes))
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		writeError(w, http.StatusRequestEntityTooLarge, "the report is larger than 2 MiB")
		return
	case errors.Is(err, os.ErrDeadlineExceeded):
		writeError(w, http.StatusRequestTimeout, "the report took too long to arrive")
		return
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		writeError(w, http.StatusUnprocessableEntity, "the report is empty or cut short")
		return
	case err != nil:
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	id, created, err := s.store.AddRun(r.Context(), repoID, doc)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"id": id, "repo": repo})
}

func (s *Server) listRepos(w http.ResponseWriter, r *http.Request) {
	repos, err := s.store.ListRepos(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repos": repos})
}

func (s *Server) listRuns(w http.ResponseWriter, r *http.Request) {
	limit, ok := intParam(w, r, "limit", defaultLimit, 1, maxLimit)
	if !ok {
		return
	}
	before, ok := intParam(w, r, "before", 0, 1, 1<<62)
	if !ok {
		return
	}
	repo := repoParam(r)
	// One extra row tells whether another page exists.
	runs, err := s.store.ListRuns(r.Context(), repo, before, int(limit)+1)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var next *int64
	if len(runs) > int(limit) {
		runs = runs[:limit]
		next = &runs[limit-1].ID
	}
	writeJSON(w, http.StatusOK, map[string]any{"repo": repo, "runs": runs, "next": next})
}

func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	run, err := s.store.GetRun(r.Context(), repoParam(r), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) listBenchmarks(w http.ResponseWriter, r *http.Request) {
	repo := repoParam(r)
	benchmarks, err := s.store.ListBenchmarks(r.Context(), repo)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repo": repo, "benchmarks": benchmarks})
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	limit, ok := intParam(w, r, "limit", defaultLimit, 1, maxLimit)
	if !ok {
		return
	}
	q := r.URL.Query()
	pkg, name := q.Get("package"), q.Get("benchmark")
	if pkg == "" || name == "" {
		writeError(w, http.StatusBadRequest, "package and benchmark are required")
		return
	}
	repo := repoParam(r)
	points, err := s.store.History(r.Context(), repo, pkg, name, int(limit))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repo": repo, "package": pkg, "benchmark": name, "points": points})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		s.log.Error("health check", "err", err)
		writeError(w, http.StatusServiceUnavailable, "the database is not reachable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// fail answers 404 for a missing row. Anything else is logged here and hidden
// from the caller.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	s.log.Error("request failed", "method", r.Method, "route", r.Pattern, "err", err)
	writeError(w, http.StatusInternalServerError, "something went wrong on the server")
}

func repoParam(r *http.Request) string { return r.PathValue("owner") + "/" + r.PathValue("name") }

func intParam(w http.ResponseWriter, r *http.Request, name string, fallback, low, high int64) (int64, bool) {
	text := r.URL.Query().Get(name)
	if text == "" {
		return fallback, true
	}
	v, err := strconv.ParseInt(text, 10, 64)
	if err != nil || v < low || v > high {
		writeError(w, http.StatusBadRequest, name+" is out of range")
		return 0, false
	}
	return v, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
