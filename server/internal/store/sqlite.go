package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"allocwatch/server/internal/report"
)

//go:embed migrations/*.sql
var migrations embed.FS

type SQLite struct {
	db  *sql.DB
	now func() time.Time
	// writing holds one value while a transaction runs. SQLite allows one writer
	// and makes the others poll, and in a burst some of them run out of time.
	writing chan struct{}
}

var _ Store = (*SQLite)(nil)

// OpenSQLite opens or creates the database file and brings its tables up to date.
func OpenSQLite(ctx context.Context, path string) (*SQLite, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// SQLite would create the file readable by everyone. The -wal and -shm
	// files copy the mode of this one.
	f, err := os.OpenFile(abs, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	f.Close()

	dsn := url.URL{Scheme: "file", OmitHost: true, Path: abs}
	q := url.Values{"_txlock": {"immediate"}}
	q["_pragma"] = []string{"busy_timeout(5000)", "journal_mode(WAL)", "synchronous(NORMAL)", "foreign_keys(1)"}
	dsn.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	s := &SQLite{db: db, now: time.Now, writing: make(chan struct{}, 1)}
	if err := s.migrateWhenFree(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	return s, nil
}

func (s *SQLite) Close() error { return s.db.Close() }

// Ping reads the tables that every page needs. Pinging the driver alone does not
// touch the file, and neither does a query that finds its pages in memory.
func (s *SQLite) Ping(ctx context.Context) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA shrink_memory`); err != nil {
		return err
	}
	var repos, runs int64
	return conn.QueryRowContext(ctx, `SELECT (SELECT COALESCE(MAX(id), 0) FROM repos),
		(SELECT COALESCE(MAX(id), 0) FROM runs)`).Scan(&repos, &runs)
}

// migrateWhenFree waits for another process that opens the same new file. The
// switch to WAL mode can report a busy database without waiting for busy_timeout.
func (s *SQLite) migrateWhenFree(ctx context.Context) error {
	for stop := time.Now().Add(busyWait); ; {
		err := s.migrate(ctx)
		if code := errorCode(err); code&0xff != sqlite3.SQLITE_BUSY || time.Now().After(stop) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

const busyWait = 5 * time.Second

// errorCode is the SQLite result code of an error, or zero.
func errorCode(err error) int {
	var sqlErr *sqlite.Error
	if errors.As(err, &sqlErr) {
		return sqlErr.Code()
	}
	return 0
}

func (s *SQLite) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	newest := 0
	for _, file := range files {
		prefix, _, _ := strings.Cut(filepath.Base(file), "_")
		version, err := strconv.Atoi(prefix)
		if err != nil {
			return fmt.Errorf("bad migration name %s", file)
		}
		newest = max(newest, version)
		text, err := migrations.ReadFile(file)
		if err != nil {
			return err
		}
		if err := s.applyMigration(ctx, version, string(text)); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(file), err)
		}
	}
	var applied int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&applied); err != nil {
		return err
	}
	if applied > newest {
		return fmt.Errorf("the database is at version %d, and this server knows only version %d", applied, newest)
	}
	return nil
}

func (s *SQLite) applyMigration(ctx context.Context, version int, text string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var done int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&done); err != nil || done > 0 {
			return err
		}
		if _, err := tx.ExecContext(ctx, text); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, version, s.stamp())
		return err
	})
}

func (s *SQLite) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	select {
	case s.writing <- struct{}{}:
		defer func() { <-s.writing }()
	case <-ctx.Done():
		return ctx.Err()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLite) stamp() string { return s.now().UTC().Format(time.RFC3339) }

func (s *SQLite) CreateRepo(ctx context.Context, name string, cred Credential) error {
	if !ValidRepoName(name) {
		return fmt.Errorf("%q is not an owner/name repository", name)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO repos (name, token_id, token_hash, created_at) VALUES (?, ?, ?, ?)`,
		name, cred.ID, cred.Hash, s.stamp())
	if errorCode(err) != sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return err
	}
	if _, err := s.repoID(ctx, name); errors.Is(err, ErrNotFound) {
		return ErrTokenUsed
	} else if err != nil {
		return err
	}
	return ErrExists
}

func (s *SQLite) SetCredential(ctx context.Context, name string, cred Credential) error {
	res, err := s.db.ExecContext(ctx, `UPDATE repos SET token_id = ?, token_hash = ? WHERE name = ?`, cred.ID, cred.Hash, name)
	if errorCode(err) == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return ErrTokenUsed
	}
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

func (s *SQLite) CredentialByID(ctx context.Context, tokenID string) (int64, string, []byte, error) {
	var (
		id   int64
		name string
		hash []byte
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, name, token_hash FROM repos WHERE token_id = ?`, tokenID).Scan(&id, &name, &hash)
	return id, name, hash, notFound(err)
}

func (s *SQLite) repoID(ctx context.Context, name string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM repos WHERE name = ?`, name).Scan(&id)
	return id, notFound(err)
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

const runColumns = `runs.id, runs.verdict, runs.base_sha, runs.head_sha, runs.go_version,
	runs.generated_at, runs.received_at, runs.benchmarks, runs.regressed, runs.leaked, runs.findings`

func (r *Run) scan(received *string) []any {
	return []any{&r.ID, &r.Verdict, &r.BaseSHA, &r.HeadSHA, &r.GoVersion,
		&r.GeneratedAt, received, &r.Benchmarks, &r.Regressed, &r.Leaked, &r.Findings}
}

func (s *SQLite) ListRepos(ctx context.Context) ([]Repo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT repos.name, repos.created_at,
		(SELECT COUNT(*) FROM runs WHERE runs.repo_id = repos.id), `+runColumns+`
		FROM repos LEFT JOIN runs ON runs.id = (SELECT MAX(id) FROM runs WHERE runs.repo_id = repos.id)
		ORDER BY repos.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Repo{}
	for rows.Next() {
		var (
			repo                                          Repo
			created                                       string
			id                                            sql.NullInt64
			verdict, base, head, goVersion, made, receive sql.NullString
			benchmarks, regressed, leaked, findings       sql.NullInt64
		)
		if err := rows.Scan(&repo.Name, &created, &repo.Runs, &id, &verdict, &base, &head, &goVersion,
			&made, &receive, &benchmarks, &regressed, &leaked, &findings); err != nil {
			return nil, err
		}
		if repo.CreatedAt, err = time.Parse(time.RFC3339, created); err != nil {
			return nil, err
		}
		if id.Valid {
			received, err := time.Parse(time.RFC3339, receive.String)
			if err != nil {
				return nil, err
			}
			repo.LastRun = &Run{
				ID: id.Int64, Verdict: verdict.String, BaseSHA: base.String, HeadSHA: head.String,
				GoVersion: goVersion.String, GeneratedAt: made.String, ReceivedAt: received,
				Benchmarks: int(benchmarks.Int64), Regressed: int(regressed.Int64), Leaked: int(leaked.Int64),
				Findings: int(findings.Int64),
			}
		}
		out = append(out, repo)
	}
	return out, rows.Err()
}

func (s *SQLite) AddRun(ctx context.Context, repoID int64, doc report.Document) (int64, bool, error) {
	raw, err := marshalReport(doc)
	if err != nil {
		return 0, false, err
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	regressed, leaked, findings := doc.Totals()

	var (
		id      int64
		created bool
	)
	err = s.tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT id FROM runs WHERE repo_id = ? AND digest = ?`, repoID, digest).Scan(&id)
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		created = true
		if err := tx.QueryRowContext(ctx, `INSERT INTO runs (repo_id, digest, verdict, base_sha, head_sha, go_version,
			generated_at, received_at, benchmarks, regressed, leaked, findings, report)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			repoID, digest, doc.Verdict, doc.Meta.BaseSHA, doc.Meta.HeadSHA, doc.Meta.GoVersion,
			doc.GeneratedAt, s.stamp(), len(doc.Benchmarks), regressed, leaked, findings, string(raw)).Scan(&id); err != nil {
			return err
		}
		insert, err := tx.PrepareContext(ctx, `INSERT INTO bench_points (repo_id, package, name, run_id, verdict,
			base_allocs, head_allocs, base_bytes, head_bytes) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer insert.Close()
		for _, b := range doc.Benchmarks {
			if _, err := insert.ExecContext(ctx, repoID, b.Package, b.Name, id, b.Verdict,
				b.Allocs.Base, b.Allocs.Head, b.Bytes.Base, b.Bytes.Head); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, false, err
	}
	return id, created, nil
}

func (s *SQLite) ListRuns(ctx context.Context, repo string, before int64, limit int) ([]Run, error) {
	repoID, err := s.repoID(ctx, repo)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+runColumns+` FROM runs
		WHERE repo_id = ? AND (? = 0 OR id < ?) ORDER BY id DESC LIMIT ?`, repoID, before, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		var (
			run      Run
			received string
		)
		if err := rows.Scan(run.scan(&received)...); err != nil {
			return nil, err
		}
		if run.ReceivedAt, err = time.Parse(time.RFC3339, received); err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func (s *SQLite) GetRun(ctx context.Context, repo string, id int64) (RunReport, error) {
	out := RunReport{Repo: repo}
	var received, raw string
	err := s.db.QueryRowContext(ctx, `SELECT `+runColumns+`, runs.report FROM runs
		JOIN repos ON repos.id = runs.repo_id WHERE repos.name = ? AND runs.id = ?`, repo, id).
		Scan(append(out.scan(&received), &raw)...)
	if err != nil {
		return RunReport{}, notFound(err)
	}
	out.Report = json.RawMessage(raw)
	out.ReceivedAt, err = time.Parse(time.RFC3339, received)
	return out, err
}

func (s *SQLite) ListBenchmarks(ctx context.Context, repo string) ([]Benchmark, error) {
	repoID, err := s.repoID(ctx, repo)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT p.package, p.name, latest.runs, p.run_id, p.verdict, p.head_allocs, p.head_bytes
		FROM (SELECT package, name, COUNT(*) AS runs, MAX(run_id) AS run_id
			FROM bench_points WHERE repo_id = ? GROUP BY package, name) AS latest
		JOIN bench_points AS p ON p.repo_id = ? AND p.package = latest.package AND p.name = latest.name AND p.run_id = latest.run_id
		ORDER BY p.package, p.name`, repoID, repoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Benchmark{}
	for rows.Next() {
		var b Benchmark
		if err := rows.Scan(&b.Package, &b.Name, &b.Runs, &b.LastRun, &b.Verdict, &b.Allocs, &b.Bytes); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// marshalReport stores the validated document. Schema 1 reports never had a
// findings field, so it is left out and an old upload round-trips unchanged.
func marshalReport(doc report.Document) ([]byte, error) {
	if doc.Schema != report.Schema1 {
		return json.Marshal(doc)
	}
	return json.Marshal(struct {
		Schema      int                           `json:"schema"`
		Tool        string                        `json:"tool"`
		Verdict     string                        `json:"verdict"`
		GeneratedAt string                        `json:"generatedAt"`
		Meta        report.Meta                   `json:"meta"`
		Thresholds  report.Thresholds             `json:"thresholds"`
		Benchmarks  report.Rows[report.Benchmark] `json:"benchmarks"`
		Leaks       report.Rows[report.Leak]      `json:"leaks"`
		Skipped     report.Rows[report.Skip]      `json:"skipped"`
		Hints       []string                      `json:"hints"`
		Gofunc      report.Gofunc                 `json:"gofunc"`
	}{
		Schema: doc.Schema, Tool: doc.Tool, Verdict: doc.Verdict, GeneratedAt: doc.GeneratedAt,
		Meta: doc.Meta, Thresholds: doc.Thresholds, Benchmarks: doc.Benchmarks, Leaks: doc.Leaks,
		Skipped: doc.Skipped, Hints: doc.Hints, Gofunc: doc.Gofunc,
	})
}

func (s *SQLite) History(ctx context.Context, repo, pkg, name string, limit int) ([]Point, error) {
	repoID, err := s.repoID(ctx, repo)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM (
		SELECT p.run_id, runs.head_sha, runs.generated_at, runs.received_at, p.verdict,
			p.base_allocs, p.head_allocs, p.base_bytes, p.head_bytes
		FROM bench_points AS p JOIN runs ON runs.id = p.run_id
		WHERE p.repo_id = ? AND p.package = ? AND p.name = ?
		ORDER BY p.run_id DESC LIMIT ?) ORDER BY run_id`, repoID, pkg, name, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var (
			p        Point
			received string
		)
		if err := rows.Scan(&p.RunID, &p.HeadSHA, &p.GeneratedAt, &received, &p.Verdict,
			&p.Allocs.Base, &p.Allocs.Head, &p.Bytes.Base, &p.Bytes.Head); err != nil {
			return nil, err
		}
		if p.ReceivedAt, err = time.Parse(time.RFC3339, received); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, nil
}
