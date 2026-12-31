package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"allocwatch/server/internal/report"
)

func open(t testing.TB) *SQLite {
	t.Helper()
	s, err := OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func sample(t testing.TB, allocs float64) report.Document {
	t.Helper()
	raw, err := os.ReadFile("../report/testdata/fail.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := report.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	doc.Benchmarks[0].Allocs.Head = &allocs
	return doc
}

func addRepo(t testing.TB, s *SQLite, name string) int64 {
	t.Helper()
	ctx := context.Background()
	if err := s.CreateRepo(ctx, name, Credential{ID: "id-" + name, Hash: []byte("hash-" + name)}); err != nil {
		t.Fatal(err)
	}
	id, _, _, err := s.CredentialByID(ctx, "id-"+name)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func addRun(t testing.TB, s *SQLite, repoID int64, doc report.Document) int64 {
	t.Helper()
	id, created, err := s.AddRun(context.Background(), repoID, doc)
	if err != nil || !created {
		t.Fatalf("created %v err %v", created, err)
	}
	return id
}

func TestCredentials(t *testing.T) {
	ctx, s := context.Background(), open(t)
	addRepo(t, s, "acme/api")
	if err := s.CreateRepo(ctx, "acme/api", Credential{ID: "x", Hash: []byte("y")}); !errors.Is(err, ErrExists) {
		t.Fatalf("second create: %v", err)
	}
	if err := s.SetCredential(ctx, "acme/api", Credential{ID: "new", Hash: []byte("fresh")}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.CredentialByID(ctx, "id-acme/api"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the old token id still works: %v", err)
	}
	_, name, hash, err := s.CredentialByID(ctx, "new")
	if err != nil || name != "acme/api" || string(hash) != "fresh" {
		t.Fatalf("%s %s %v", name, hash, err)
	}
	if err := s.SetCredential(ctx, "acme/none", Credential{ID: "z", Hash: []byte("z")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rotate missing: %v", err)
	}
}

func TestATokenBelongsToOneRepository(t *testing.T) {
	ctx, s := context.Background(), open(t)
	addRepo(t, s, "acme/api")
	addRepo(t, s, "acme/web")
	used := Credential{ID: "id-acme/api", Hash: []byte("x")}
	if err := s.CreateRepo(ctx, "acme/new", used); !errors.Is(err, ErrTokenUsed) {
		t.Fatalf("create with a used token: %v", err)
	}
	if err := s.CreateRepo(ctx, "acme/api", used); !errors.Is(err, ErrExists) {
		t.Fatalf("create again with the same token: %v", err)
	}
	if err := s.SetCredential(ctx, "acme/web", used); !errors.Is(err, ErrTokenUsed) {
		t.Fatalf("rotate to a used token: %v", err)
	}
}

func TestConcurrentOpenOfANewFile(t *testing.T) {
	for range 40 {
		path := filepath.Join(t.TempDir(), "test.db")
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				s, err := OpenSQLite(context.Background(), path)
				if err != nil {
					t.Error(err)
					return
				}
				s.Close()
			})
		}
		wg.Wait()
	}
}

func TestWritersQueueAndHonorTheContext(t *testing.T) {
	s := open(t)
	repo, doc := addRepo(t, s, "acme/api"), sample(t, 15)
	s.writing <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := s.AddRun(ctx, repo, doc); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a queued write: %v", err)
	}
	<-s.writing
	addRun(t, s, repo, doc)
}

func TestRepoNames(t *testing.T) {
	s := open(t)
	for _, name := range []string{"", "acme", "acme/", "/api", "acme/api/x", "acme/..", "../api", "a b/c", "acme/'; DROP TABLE runs;--", "acme/a\n"} {
		if err := s.CreateRepo(context.Background(), name, Credential{ID: name, Hash: []byte("x")}); err == nil {
			t.Errorf("%q should be rejected", name)
		}
	}
}

func TestAddRunIsIdempotent(t *testing.T) {
	ctx, s := context.Background(), open(t)
	a, b := addRepo(t, s, "acme/api"), addRepo(t, s, "acme/web")
	doc := sample(t, 15)
	first := addRun(t, s, a, doc)
	again, created, err := s.AddRun(ctx, a, doc)
	if err != nil || created || again != first {
		t.Fatalf("again %d created %v err %v", again, created, err)
	}
	if other := addRun(t, s, b, doc); other == first {
		t.Fatal("two repositories share a run")
	}
	points, err := s.History(ctx, "acme/api", "allocwatch/demo", "BenchmarkEncode", 10)
	if err != nil || len(points) != 1 {
		t.Fatalf("points %+v err %v", points, err)
	}
}

func TestConcurrentUploadsOfOneReport(t *testing.T) {
	s := open(t)
	repo, doc := addRepo(t, s, "acme/api"), sample(t, 15)
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		ids     = map[int64]bool{}
		created int
	)
	for range 16 {
		wg.Go(func() {
			id, isNew, err := s.AddRun(context.Background(), repo, doc)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Error(err)
			}
			ids[id] = true
			if isNew {
				created++
			}
		})
	}
	wg.Wait()
	if len(ids) != 1 || created != 1 {
		t.Fatalf("ids %v created %d", ids, created)
	}
}

func TestRunsPageNewestFirst(t *testing.T) {
	ctx, s := context.Background(), open(t)
	repo := addRepo(t, s, "acme/api")
	var ids []int64
	for i := range 5 {
		ids = append(ids, addRun(t, s, repo, sample(t, float64(20+i))))
	}
	page, err := s.ListRuns(ctx, "acme/api", 0, 2)
	if err != nil || len(page) != 2 || page[0].ID != ids[4] || page[1].ID != ids[3] {
		t.Fatalf("page %+v err %v", page, err)
	}
	page, err = s.ListRuns(ctx, "acme/api", ids[3], 10)
	if err != nil || len(page) != 3 || page[0].ID != ids[2] {
		t.Fatalf("page %+v err %v", page, err)
	}
	if page[0].Regressed != 1 || page[0].Leaked != 1 || page[0].Benchmarks != 1 || page[0].Verdict != "fail" {
		t.Fatalf("counts %+v", page[0])
	}
	if _, err := s.ListRuns(ctx, "acme/none", 0, 2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing repo: %v", err)
	}
}

func TestGetRunStaysInsideTheRepository(t *testing.T) {
	ctx, s := context.Background(), open(t)
	a := addRepo(t, s, "acme/api")
	addRepo(t, s, "acme/web")
	doc := sample(t, 15)
	id := addRun(t, s, a, doc)
	got, err := s.GetRun(ctx, "acme/api", id)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := marshalReport(doc)
	if !bytes.Equal(got.Report, want) || got.HeadSHA != doc.Meta.HeadSHA {
		t.Fatalf("run %+v", got)
	}
	if _, err := s.GetRun(ctx, "acme/web", id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read a run through another repository: %v", err)
	}
}

func TestHistoryKeepsTheNewestPointsInOrder(t *testing.T) {
	ctx, s := context.Background(), open(t)
	repo := addRepo(t, s, "acme/api")
	for i := range 6 {
		addRun(t, s, repo, sample(t, float64(20+i)))
	}
	points, err := s.History(ctx, "acme/api", "allocwatch/demo", "BenchmarkEncode", 3)
	if err != nil {
		t.Fatal(err)
	}
	var got []float64
	for _, p := range points {
		got = append(got, *p.Allocs.Head)
	}
	if fmt.Sprint(got) != "[23 24 25]" || *points[0].Allocs.Base != 9 || points[0].Bytes.Head == nil {
		t.Fatalf("history %v", got)
	}
	if _, err := s.History(ctx, "acme/api", "allocwatch/demo", "BenchmarkNone", 3); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing benchmark: %v", err)
	}
}

func TestAddedAndRemovedBenchmarksKeepNulls(t *testing.T) {
	ctx, s := context.Background(), open(t)
	repo := addRepo(t, s, "acme/api")
	doc := sample(t, 15)
	b := &doc.Benchmarks[0]
	b.Status, b.Verdict = "removed", "removed"
	b.Allocs.Head, b.Bytes.Head, b.Ns.Head, b.Allocs.Failed, b.Bytes.Failed = nil, nil, nil, false, false
	addRun(t, s, repo, doc)
	list, err := s.ListBenchmarks(ctx, "acme/api")
	if err != nil || len(list) != 1 || list[0].Allocs != nil || list[0].Verdict != "removed" || list[0].Runs != 1 {
		t.Fatalf("list %+v err %v", list, err)
	}
}

func TestListRepos(t *testing.T) {
	ctx, s := context.Background(), open(t)
	addRepo(t, s, "acme/web")
	repo := addRepo(t, s, "acme/api")
	addRun(t, s, repo, sample(t, 15))
	last := addRun(t, s, repo, sample(t, 16))
	repos, err := s.ListRepos(ctx)
	if err != nil || len(repos) != 2 {
		t.Fatalf("repos %+v err %v", repos, err)
	}
	if repos[0].Name != "acme/api" || repos[0].Runs != 2 || repos[0].LastRun == nil || repos[0].LastRun.ID != last {
		t.Fatalf("first %+v", repos[0])
	}
	if repos[1].Runs != 0 || repos[1].LastRun != nil {
		t.Fatalf("second %+v", repos[1])
	}
}

// Every string a caller controls goes through a placeholder, so SQL in it is
// only ever compared as text.
func TestSQLInValuesIsPlainText(t *testing.T) {
	ctx, s := context.Background(), open(t)
	repo := addRepo(t, s, "acme/api")
	evil := `x'); DROP TABLE runs; --`
	doc := sample(t, 15)
	doc.Benchmarks[0].Name = evil
	addRun(t, s, repo, doc)
	points, err := s.History(ctx, "acme/api", "allocwatch/demo", evil, 5)
	if err != nil || len(points) != 1 {
		t.Fatalf("points %+v err %v", points, err)
	}
	for _, name := range []string{`' OR '1'='1`, `acme/api' --`, `acme/api" OR 1=1`} {
		if _, err := s.ListRuns(ctx, name, 0, 5); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
		if _, _, _, err := s.CredentialByID(ctx, name); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.ListRuns(ctx, "acme/api", 0, 5); err != nil {
		t.Fatal(err)
	}
}

func TestReopenKeepsDataAndMigratesOnce(t *testing.T) {
	ctx := context.Background()
	// The path has characters that mean something in a SQLite URI.
	path := filepath.Join(t.TempDir(), "a?b #1%20.db")
	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	addRun(t, s, addRepo(t, s, "acme/api"), sample(t, 15))
	s.Close()

	s, err = OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	runs, err := s.ListRuns(ctx, "acme/api", 0, 5)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs %+v err %v", runs, err)
	}
	if time.Since(runs[0].ReceivedAt) > time.Minute {
		t.Fatalf("received at %v", runs[0].ReceivedAt)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("database mode %v", info.Mode())
	}
}

func TestRefusesANewerDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (999, '')`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := OpenSQLite(ctx, path); err == nil || !strings.Contains(err.Error(), "version 999") {
		t.Fatalf("err %v", err)
	}
}

func TestFailedMigrationLeavesNothingBehind(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if err := s.applyMigration(ctx, 3, `CREATE TABLE half (id INTEGER); SELECT nope FROM nowhere;`); err == nil {
		t.Fatal("expected an error")
	}
	var name string
	err := s.db.QueryRow(`SELECT name FROM sqlite_master WHERE name = 'half'`).Scan(&name)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("the failed migration kept a table: %q %v", name, err)
	}
}

func BenchmarkHistory(b *testing.B) {
	s := open(b)
	repo := addRepo(b, s, "acme/api")
	for i := range 50 {
		addRun(b, s, repo, sample(b, float64(20+i)))
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.History(context.Background(), "acme/api", "allocwatch/demo", "BenchmarkEncode", 50); err != nil {
			b.Fatal(err)
		}
	}
}

func TestPingNoticesABrokenFile(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Ping(ctx); err != nil {
		t.Fatalf("empty database: %v", err)
	}
	addRun(t, s, addRepo(t, s, "acme/api"), sample(t, 15))
	// Closing moves the pages from the -wal file into the database.
	s.Close()
	if s, err = OpenSQLite(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for range 3 {
		if err := s.Ping(ctx); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte{0xa5}, int(info.Size())), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Ping(ctx); err == nil {
		t.Fatal("ping says a database of garbage is fine")
	}
}
