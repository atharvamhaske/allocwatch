// Package store keeps repositories, their upload tokens, and their runs.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"allocwatch/server/internal/report"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrExists    = errors.New("already exists")
	ErrTokenUsed = errors.New("the token belongs to another repository")
)

// Store is everything the server needs from a database. SQLite is the only
// implementation today. Another one needs its own migrations and must pass the
// tests in this package.
type Store interface {
	// CreateRepo returns ErrExists when the name is taken, and ErrTokenUsed when
	// another repository has the token.
	CreateRepo(ctx context.Context, name string, cred Credential) error
	// SetCredential replaces the token of a repository. The old one stops
	// working at once. It returns ErrTokenUsed like CreateRepo.
	SetCredential(ctx context.Context, name string, cred Credential) error
	// CredentialByID finds the repository a token id belongs to.
	CredentialByID(ctx context.Context, tokenID string) (repoID int64, repo string, hash []byte, err error)

	ListRepos(ctx context.Context) ([]Repo, error)
	// AddRun stores one report. Sending the same report again returns the run
	// that already holds it, with created set to false.
	AddRun(ctx context.Context, repoID int64, doc report.Document) (id int64, created bool, err error)
	// ListRuns returns runs newest first. A before of zero starts at the newest.
	ListRuns(ctx context.Context, repo string, before int64, limit int) ([]Run, error)
	GetRun(ctx context.Context, repo string, id int64) (RunReport, error)
	ListBenchmarks(ctx context.Context, repo string) ([]Benchmark, error)
	// History returns the newest runs of one benchmark, oldest first.
	History(ctx context.Context, repo, pkg, name string, limit int) ([]Point, error)

	Ping(ctx context.Context) error
	Close() error
}

// Credential is what the database keeps of a token: a public id to look it up,
// and the SHA-256 of its secret half.
type Credential struct {
	ID   string
	Hash []byte
}

type Repo struct {
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	Runs      int       `json:"runs"`
	LastRun   *Run      `json:"lastRun"`
}

type Run struct {
	ID          int64     `json:"id"`
	Verdict     string    `json:"verdict"`
	BaseSHA     string    `json:"baseSha"`
	HeadSHA     string    `json:"headSha"`
	GoVersion   string    `json:"goVersion"`
	GeneratedAt string    `json:"generatedAt"`
	ReceivedAt  time.Time `json:"receivedAt"`
	Benchmarks  int       `json:"benchmarks"`
	Regressed   int       `json:"regressed"`
	Leaked      int       `json:"leaked"`
	Findings    int       `json:"findings"`
}

type RunReport struct {
	Run
	Repo   string          `json:"repo"`
	Report json.RawMessage `json:"report"`
}

// Benchmark is one benchmark with the values from its newest run.
type Benchmark struct {
	Package string   `json:"package"`
	Name    string   `json:"name"`
	Runs    int      `json:"runs"`
	LastRun int64    `json:"lastRun"`
	Verdict string   `json:"verdict"`
	Allocs  *float64 `json:"allocs"`
	Bytes   *float64 `json:"bytes"`
}

type Pair struct {
	Base *float64 `json:"base"`
	Head *float64 `json:"head"`
}

type Point struct {
	RunID       int64     `json:"runId"`
	HeadSHA     string    `json:"headSha"`
	GeneratedAt string    `json:"generatedAt"`
	ReceivedAt  time.Time `json:"receivedAt"`
	Verdict     string    `json:"verdict"`
	Allocs      Pair      `json:"allocs"`
	Bytes       Pair      `json:"bytes"`
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_-][A-Za-z0-9_.-]{0,99}$`)

// ValidRepoName accepts owner/name with the characters GitHub allows.
func ValidRepoName(name string) bool { return repoName.MatchString(name) }
