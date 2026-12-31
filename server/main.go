// Command server stores AllocWatch reports and serves the history of a
// repository's benchmarks.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"allocwatch/server/internal/api"
	"allocwatch/server/internal/store"
)

const usage = `usage:
  server serve [-addr host:port] [-db file] [-static dir]
  server repo add owner/name       create a repository and print its upload token
  server repo rotate owner/name    replace the upload token
  server repo list

ALLOCWATCH_ADDR, ALLOCWATCH_DB and ALLOCWATCH_STATIC set the same options.
With ALLOCWATCH_REPO and ALLOCWATCH_REPO_TOKEN set, serve adds that repository
with that token at start, for hosts that give no shell and no lasting disk`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "server: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "serve":
		return serve(ctx, args[1:], stderr)
	case "repo":
		return repo(ctx, args[1:], stdout)
	}
	return errors.New(usage)
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func serve(ctx context.Context, args []string, stderr io.Writer) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := flags.String("addr", env("ALLOCWATCH_ADDR", "127.0.0.1:8080"), "address to listen on")
	db := flags.String("db", env("ALLOCWATCH_DB", "allocwatch.db"), "SQLite database file")
	dir := flags.String("static", env("ALLOCWATCH_STATIC", ""), "directory of the built web app")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return unexpectedArg(flags.Arg(0))
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))

	st, err := store.OpenSQLite(ctx, *db)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := repoFromEnv(ctx, st, os.Getenv("ALLOCWATCH_REPO"), os.Getenv("ALLOCWATCH_REPO_TOKEN")); err != nil {
		return err
	}

	var web fs.FS
	if *dir != "" {
		// A Root cannot be left through .. or a symlink.
		root, err := os.OpenRoot(*dir)
		if err != nil {
			return fmt.Errorf("static directory: %w", err)
		}
		defer root.Close()
		web = root.FS()
	}

	srv := &http.Server{
		Handler:           api.New(st, web, log),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	log.Info("listening", "addr", ln.Addr().String(), "db", *db, "static", *dir)
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok && !tcp.IP.IsLoopback() {
		log.Warn("the read API has no login, so anyone who can reach this address can read every report")
	}

	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	stop, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(stop)
}

// repoFromEnv adds the repository named in the environment, or gives it the
// token from the environment if it is there already. The token is not logged.
func repoFromEnv(ctx context.Context, st store.Store, name, token string) error {
	if name == "" && token == "" {
		return nil
	}
	if name == "" || token == "" {
		return errors.New("set ALLOCWATCH_REPO and ALLOCWATCH_REPO_TOKEN together")
	}
	cred, err := api.ParseToken(token)
	if err != nil {
		return fmt.Errorf("ALLOCWATCH_REPO_TOKEN: %w", err)
	}
	if err := st.CreateRepo(ctx, name, cred); errors.Is(err, store.ErrExists) {
		return st.SetCredential(ctx, name, cred)
	} else if err != nil {
		return err
	}
	return nil
}

func repo(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("repo", flag.ContinueOnError)
	db := flags.String("db", env("ALLOCWATCH_DB", "allocwatch.db"), "SQLite database file")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	// The flag package stops at the first name, so a flag after it would be
	// dropped and the command would change the wrong database.
	names := 1
	if args[0] == "list" {
		names = 0
	}
	if flags.NArg() > names {
		return unexpectedArg(flags.Arg(names))
	}
	st, err := store.OpenSQLite(ctx, *db)
	if err != nil {
		return err
	}
	defer st.Close()

	name := flags.Arg(0)
	switch args[0] {
	case "list":
		repos, err := st.ListRepos(ctx)
		if err != nil {
			return err
		}
		for _, r := range repos {
			fmt.Fprintf(stdout, "%s\t%d runs\n", r.Name, r.Runs)
		}
		return nil
	case "add":
		token, cred := api.NewToken()
		if err := st.CreateRepo(ctx, name, cred); errors.Is(err, store.ErrExists) {
			return fmt.Errorf("%s already exists. Use repo rotate for a new token", name)
		} else if err != nil {
			return err
		}
		return printToken(stdout, name, token)
	case "rotate":
		token, cred := api.NewToken()
		if err := st.SetCredential(ctx, name, cred); errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("%q is not in the database", name)
		} else if err != nil {
			return err
		}
		return printToken(stdout, name, token)
	}
	return errors.New(usage)
}

func unexpectedArg(arg string) error {
	return fmt.Errorf("unexpected argument %q (flags go before the repository name)", arg)
}

func printToken(w io.Writer, name, token string) error {
	_, err := fmt.Fprintf(w, "Upload token for %s. It is shown once and only its hash is stored:\n%s\n", name, token)
	return err
}
