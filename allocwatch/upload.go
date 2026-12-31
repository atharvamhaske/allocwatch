package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"time"
)

const (
	uploadPath = "/api/v1/reports"
	maxUpload  = 2 << 20
	// A server on a free plan sleeps when idle and takes about a minute to start.
	uploadTimeout = 90 * time.Second
)

// cmdUpload sends one JSON report to an AllocWatch server. The token comes
// from the environment, because arguments show up in process lists.
func cmdUpload(args []string) error {
	fs := flag.NewFlagSet("upload", flag.ContinueOnError)
	server := fs.String("server", "", "AllocWatch server URL")
	file := fs.String("file", "", "report.json to upload")
	stored := fs.Bool("stored-secret", false, "send no token, because the platform adds it to the request")
	if err := fs.Parse(args); err != nil {
		return err
	}
	token := os.Getenv("ALLOCWATCH_TOKEN")
	if *stored {
		token = ""
	} else if token == "" {
		return errors.New("ALLOCWATCH_TOKEN is empty")
	}
	msg, err := uploadReport(*server, *file, token)
	if err != nil {
		return err
	}
	fmt.Println("AllocWatch: " + msg)
	return nil
}

func uploadReport(server, file, token string) (string, error) {
	target, err := uploadURL(server)
	if err != nil {
		return "", err
	}
	if token != "" && !tokenChars.MatchString(token) {
		return "", errors.New("ALLOCWATCH_TOKEN has characters a bearer token cannot have")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	// The file is indented for people. The server's limit is better spent on rows.
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return "", fmt.Errorf("%s is not a JSON report: %w", file, err)
	}
	body := compact.Bytes()
	if len(body) > maxUpload {
		return "", fmt.Errorf("report is %d bytes, and the server accepts %d", len(body), maxUpload)
	}
	req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "allocwatch")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{
		Timeout: uploadTimeout,
		// A redirect could carry the report, or the token, to another host.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	reply, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	var out struct {
		ID    int64  `json:"id"`
		Repo  string `json:"repo"`
		Error string `json:"error"`
	}
	_ = json.Unmarshal(reply, &out)
	if res.StatusCode < 300 && len(reply) > 0 && out.ID < 1 {
		return "", fmt.Errorf("server answered %d without a run id, so it may not be an AllocWatch server", res.StatusCode)
	}
	switch res.StatusCode {
	case http.StatusCreated:
		return fmt.Sprintf("uploaded run %d for %s", out.ID, oneLine(out.Repo, 200)), nil
	case http.StatusOK:
		return fmt.Sprintf("the server already has this report as run %d", out.ID), nil
	}
	if out.Error == "" {
		return "", fmt.Errorf("server answered %d", res.StatusCode)
	}
	return "", fmt.Errorf("server answered %d: %s", res.StatusCode, oneLine(out.Error, 200))
}

var tokenChars = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]+$`)

// uploadURL allows plain http only for this machine, so a token never crosses
// a network in the clear.
func uploadURL(server string) (string, error) {
	u, err := url.Parse(server)
	if err != nil || u.Host == "" {
		return "", errors.New("ALLOCWATCH_SERVER_URL must be a full URL such as https://allocwatch.example.com")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("ALLOCWATCH_SERVER_URL must not hold a user name, a query, or a fragment")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !isLoopback(u.Hostname())) {
		return "", errors.New("ALLOCWATCH_SERVER_URL must use https, except for localhost")
	}
	return u.JoinPath(uploadPath).String(), nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
