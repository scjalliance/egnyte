# Egnyte Go Client Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A generic, policy-free `github.com/scjalliance/egnyte` Go client for the Egnyte Public API — ROPC auth + read-only user listing — mirroring the bamboohr client's conventions, published MIT/public.

**Architecture:** Flat package (stdlib only), `Config`+`New`, ROPC `Authenticate` storing a Bearer token, an internal `do()` with retry/backoff, typed `APIError`, and `ListUsers`/`ListAllUsers`/`GetUser`. All tests use `httptest` (no live calls). A `cmd/egnyte` smoke tool exercises real creds and doubles as the `externalId` sampler.

**Tech Stack:** Go 1.26, standard library only, `httptest` for tests, GitHub Actions CI.

## Global Constraints

- Go 1.26+, **stdlib only** (no third-party deps). gofmt + Effective Go. Conventional commits.
- Module path `github.com/scjalliance/egnyte`; MIT license; public repo.
- Policy-free: name Egnyte's fields, return verbatim; no org-specific knowledge (no SCJ identifiers, no business rules).
- Auth: OAuth2 resource-owner password grant → `POST <baseURL>/puboauth/token`, form-encoded `grant_type=password`,`client_id`,`client_secret`,`username`,`password`. Bearer token on every API call.
- Base URL: `https://<Domain>.egnyte.com` (overridable via `Config.BaseURL` for tests).
- User endpoints: `GET /pubapi/v2/users?startIndex=&count=` (count ≤100, startIndex ≥1), `GET /pubapi/v2/users/{id}`. List envelope: `{totalResults,itemsPerPage,startIndex,resources[]}`.
- Throttle detection (retryable): HTTP 429/503; HTTP 403 with `X-Mashery-Error-Code` ∈ {`ERR_403_DEVELOPER_OVER_QPS`,`ERR_403_DEVELOPER_OVER_RATE`}; **2xx whose body contains `Developer Over`** (known bug). Honor `Retry-After` (integer seconds) else capped exponential backoff.
- Hard (non-retry) errors → `*APIError`: plain 403 (real forbidden), 401 (token expired/invalid — caller re-`Authenticate`s; no auto-refresh), any other non-2xx.
- `CLAUDE.md` is a regular file containing `@AGENTS.md` (current convention), NOT a symlink.
- Never commit secrets. Local creds via `envwith -f ~/.secrets/egnyte.env -- <cmd>`.

---

### Task 1: Repo scaffold + Config

**Files:**
- Create: `~/Projects/egnyte/go.mod`, `doc.go`, `config.go`, `config_test.go`, `LICENSE`, `.gitignore`, `AGENTS.md`, `CLAUDE.md`, `README.md`, `.github/workflows/ci.yml`
- (design + plan already at `docs/superpowers/{specs,plans}/`)

**Interfaces:**
- Produces: `Config{Domain, ClientID, ClientSecret string; BaseURL, UserAgent string; HTTPClient *http.Client; MaxRetries *int}`; `(Config).validate() error`; `(*Config).applyDefaults()`; `(Config).baseURL() string`.

- [ ] **Step 1: Initialize the repo**

```bash
cd ~/Projects/egnyte
git init
go mod init github.com/scjalliance/egnyte
# LICENSE: copy the sibling client's MIT license verbatim (same org/holder)
cp ~/Projects/bamboohr/LICENSE ./LICENSE
```

- [ ] **Step 2: Write `.gitignore`, `AGENTS.md`, `CLAUDE.md`, CI**

`.gitignore`:
```
# Secrets — never commit
.secrets/
*.env
!*.env.example
# Go build output
/bin/
/dist/
/egnyte
*.test
*.out
coverage.*
# Credentials
*-credentials.json
gcp-key*.json
# OS / editor
.DS_Store
*.swp
.idea/
.vscode/

# SDD scratch (ledger, briefs, reports)
.superpowers/
```

`AGENTS.md`:
```markdown
# Agent Instructions — egnyte

Generic, policy-free Go client for the Egnyte Public API (`github.com/scjalliance/egnyte`).
Built first for the identity-sync service; OSS/public, so keep it free of any SCJ-specific
identifiers or business rules — those belong in the consumer.

## Stack & conventions
- Go 1.26+, stdlib only (no third-party deps). gofmt + Effective Go. Conventional commits.
- OAuth2 resource-owner password grant (`Authenticate`); Bearer token on every call.
- Read-only users (list + get). No writes / files / groups — added when a consumer needs them.
- Throttle contract: 429/503, or 403 + `X-Mashery-Error-Code`, or the 2xx-with-error-body bug.

## Credentials (local dev)
`~/.secrets/egnyte.env`, loaded via `envwith -f ~/.secrets/egnyte.env -- <cmd>`
(never `source` — fish). Never commit secrets.

## Docs
`README.md` (quick start), `docs/superpowers/` (design spec + plan).
```

`CLAUDE.md` (regular file, exactly):
```
@AGENTS.md
```

`.github/workflows/ci.yml`:
```yaml
name: ci
on:
  push:
  pull_request:
jobs:
  build-test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: '1.26'
          check-latest: true
      - name: gofmt
        run: |
          unformatted=$(gofmt -l .)
          if [ -n "$unformatted" ]; then
            echo "::error::gofmt needed on:"; echo "$unformatted"; exit 1
          fi
      - name: vet
        run: go vet ./...
      - name: build
        run: go build ./...
      - name: test
        run: go test ./... -race
```

- [ ] **Step 3: Write `doc.go`**

```go
// Package egnyte is a generic, policy-free Go client for the Egnyte Public API.
//
// It provides OAuth2 (resource-owner password grant) authentication, transport,
// typed errors, retry/backoff, and pagination, plus read access to the user
// directory. It carries no organization-specific knowledge: callers name the
// fields they want and interpret the values themselves.
package egnyte
```

- [ ] **Step 4: Write the failing `config_test.go`**

```go
package egnyte

import "testing"

func TestConfigValidate(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		ok   bool
	}{
		{"ok", Config{Domain: "acme", ClientID: "id", ClientSecret: "sec"}, true},
		{"missing domain", Config{ClientID: "id", ClientSecret: "sec"}, false},
		{"missing clientID", Config{Domain: "acme", ClientSecret: "sec"}, false},
		{"missing secret", Config{Domain: "acme", ClientID: "id"}, false},
		{"domain with scheme", Config{Domain: "https://acme.egnyte.com", ClientID: "id", ClientSecret: "sec"}, false},
		{"domain with slash", Config{Domain: "acme/x", ClientID: "id", ClientSecret: "sec"}, false},
	}
	for _, tc := range cases {
		err := tc.cfg.validate()
		if tc.ok && err != nil {
			t.Errorf("%s: validate() = %v, want nil", tc.name, err)
		}
		if !tc.ok && err == nil {
			t.Errorf("%s: validate() = nil, want error", tc.name)
		}
	}
}

func TestConfigBaseURLDefault(t *testing.T) {
	c := Config{Domain: "acme", ClientID: "id", ClientSecret: "sec"}
	c.applyDefaults()
	if got := c.baseURL(); got != "https://acme.egnyte.com" {
		t.Fatalf("baseURL = %q, want https://acme.egnyte.com", got)
	}
}

func TestConfigBaseURLOverride(t *testing.T) {
	c := Config{Domain: "acme", ClientID: "id", ClientSecret: "sec", BaseURL: "http://127.0.0.1:1234/"}
	c.applyDefaults()
	if got := c.baseURL(); got != "http://127.0.0.1:1234" {
		t.Fatalf("baseURL = %q, want trailing slash trimmed", got)
	}
}
```

- [ ] **Step 5: Run test to verify it fails**

Run: `cd ~/Projects/egnyte && go test ./... 2>&1 | head`
Expected: FAIL — `undefined: Config` / build error.

- [ ] **Step 6: Write `config.go`**

```go
package egnyte

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	defaultMaxRetries = 3
	defaultTimeout    = 30 * time.Second
)

// Config configures a Client. Domain, ClientID, and ClientSecret are required;
// the rest default.
type Config struct {
	Domain       string       // required; the <x> in https://<x>.egnyte.com (no scheme/slash)
	ClientID     string       // required; Egnyte app key (OAuth client_id)
	ClientSecret string       // required
	BaseURL      string       // default https://{Domain}.egnyte.com; override for tests
	UserAgent    string       // optional
	HTTPClient   *http.Client // default: &http.Client{Timeout: defaultTimeout}
	MaxRetries   *int         // default 3; pointer so 0 is distinguishable from unset
}

func (c Config) validate() error {
	if c.Domain == "" {
		return fmt.Errorf("egnyte: Domain is required")
	}
	if strings.ContainsAny(c.Domain, "/:") {
		return fmt.Errorf("egnyte: Domain must be a bare subdomain, not a URL")
	}
	if c.ClientID == "" {
		return fmt.Errorf("egnyte: ClientID is required")
	}
	if c.ClientSecret == "" {
		return fmt.Errorf("egnyte: ClientSecret is required")
	}
	return nil
}

func (c *Config) applyDefaults() {
	if c.BaseURL == "" {
		c.BaseURL = "https://" + c.Domain + ".egnyte.com"
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	if c.HTTPClient == nil {
		c.HTTPClient = &http.Client{Timeout: defaultTimeout}
	}
	if c.MaxRetries == nil {
		n := defaultMaxRetries
		c.MaxRetries = &n
	}
}

// baseURL returns the API base URL (defaults applied).
func (c Config) baseURL() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return "https://" + c.Domain + ".egnyte.com"
}
```

- [ ] **Step 7: Run tests to verify they pass**

Run: `cd ~/Projects/egnyte && go test ./... && go vet ./... && gofmt -l .`
Expected: PASS; vet clean; gofmt lists nothing.

- [ ] **Step 8: Write an initial `README.md`**

```markdown
# egnyte

Generic Go client for the [Egnyte Public API](https://developers.egnyte.com/).
Policy-free: you name the fields, you interpret the values. Built for SCJ's
identity-sync; suitable for general use. Read-only user directory access.

## Install

    go get github.com/scjalliance/egnyte

## Quick start

    c, err := egnyte.New(egnyte.Config{Domain: "acme", ClientID: id, ClientSecret: secret})
    if err != nil { /* ... */ }
    if err := c.Authenticate(ctx, username, password); err != nil { /* ... */ }

    users, err := c.ListAllUsers(ctx) // paginates transparently
    // one user:
    u, err := c.GetUser(ctx, 12345)

Errors are typed — `*egnyte.APIError` carries the HTTP status and, when present,
the `X-Mashery-Error-Code`.

## Docs

- [Design spec](docs/superpowers/specs/2026-07-01-egnyte-client-design.md)
- [Implementation plan](docs/superpowers/plans/2026-07-01-egnyte-client.md)
```

- [ ] **Step 9: Commit (scaffold + design/plan docs)**

```bash
cd ~/Projects/egnyte
git add -A
git commit -m "feat: repo scaffold + Config (Egnyte client)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01L1ihZvHf49Eu19aW42h5zt"
```

---

### Task 2: Client core — `errors.go`, `do()`, `wait()`, `isThrottled()`

**Files:**
- Create: `client.go`, `errors.go`, `client_test.go`

**Interfaces:**
- Consumes: `Config` (Task 1).
- Produces: `Client` struct (with unexported `cfg Config`, `token string`, `baseDelay time.Duration`); `New(Config) (*Client, error)`; `(*Client).do(ctx, method, path string, body, out any) error`; `APIError{Status int, Message, MasheryErrorCode string}` with `Error() string`; unexported `isThrottled(status int, masheryCode string, body []byte) bool`, `wait`, `parseRetryAfter`, `urlFor`. Package-test helper `testClient(t, srv)` sets `BaseURL`, a token, and a tiny `baseDelay`.

- [ ] **Step 1: Write the failing `client_test.go`**

```go
package egnyte

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// testClient builds a Client pointed at srv with a preset token (bypassing auth)
// and a tiny retry delay.
func testClient(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	c, err := New(Config{Domain: "acme", ClientID: "id", ClientSecret: "sec", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c.token = "test-token"
	c.baseDelay = time.Millisecond
	return c
}

func TestDoSetsBearerAndAccept(t *testing.T) {
	var gotAuth, gotAccept, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotAccept, gotPath = r.Header.Get("Authorization"), r.Header.Get("Accept"), r.URL.Path
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)

	var out map[string]any
	if err := c.do(context.Background(), http.MethodGet, "pubapi/v2/ping", nil, &out); err != nil {
		t.Fatalf("do: %v", err)
	}
	if gotAuth != "Bearer test-token" {
		t.Fatalf("Authorization = %q, want Bearer test-token", gotAuth)
	}
	if gotAccept != "application/json" {
		t.Fatalf("Accept = %q", gotAccept)
	}
	if gotPath != "/pubapi/v2/ping" {
		t.Fatalf("path = %q", gotPath)
	}
	if out["ok"] != true {
		t.Fatalf("decode failed: %v", out)
	}
}

func TestDoRequiresToken(t *testing.T) {
	c, _ := New(Config{Domain: "acme", ClientID: "id", ClientSecret: "sec"})
	if err := c.do(context.Background(), http.MethodGet, "x", nil, nil); err == nil {
		t.Fatal("do without token = nil error, want error")
	}
}

func TestDoPlain403IsHardError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error":"forbidden"}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	err := c.do(context.Background(), http.MethodGet, "x", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 403 {
		t.Fatalf("err = %v, want *APIError 403", err)
	}
}

func TestDo401IsHardError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := testClient(t, srv)
	err := c.do(context.Background(), http.MethodGet, "x", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 401 {
		t.Fatalf("err = %v, want *APIError 401", err)
	}
}

func TestDoRetriesThrottle403ThenOK(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 3 {
			w.Header().Set("X-Mashery-Error-Code", "ERR_403_DEVELOPER_OVER_QPS")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	if err := c.do(context.Background(), http.MethodGet, "x", nil, nil); err != nil {
		t.Fatalf("do: %v", err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
}

func TestDoRetries429ThenOK(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	if err := c.do(context.Background(), http.MethodGet, "x", nil, nil); err != nil {
		t.Fatalf("do: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

func TestDoRetries2xxThrottleBody(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 2 {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`<h1>Developer Over Qps</h1>`))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	var out map[string]any
	if err := c.do(context.Background(), http.MethodGet, "x", nil, &out); err != nil {
		t.Fatalf("do: %v", err)
	}
	if calls != 2 || out["ok"] != true {
		t.Fatalf("calls=%d out=%v", calls, out)
	}
}

func TestDoRetriesExhausted(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := testClient(t, srv)
	err := c.do(context.Background(), http.MethodGet, "x", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 429 {
		t.Fatalf("err = %v, want *APIError 429 after retries", err)
	}
	if calls != 4 {
		t.Fatalf("calls = %d, want 4 (1 + 3 retries)", calls)
	}
}

func TestDoContextCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := testClient(t, srv)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.do(ctx, http.MethodGet, "x", nil, nil); err == nil {
		t.Fatal("expected context error")
	}
}

func TestIsThrottled(t *testing.T) {
	cases := []struct {
		status  int
		mashery string
		body    string
		want    bool
	}{
		{429, "", "", true},
		{503, "", "", true},
		{403, "ERR_403_DEVELOPER_OVER_QPS", "", true},
		{403, "ERR_403_DEVELOPER_OVER_RATE", "", true},
		{403, "", `{"error":"forbidden"}`, false},
		{200, "", `<h1>Developer Over Qps</h1>`, true},
		{200, "", `{"ok":true}`, false},
		{404, "", "", false},
	}
	for _, tc := range cases {
		if got := isThrottled(tc.status, tc.mashery, []byte(tc.body)); got != tc.want {
			t.Errorf("isThrottled(%d,%q,%q) = %v, want %v", tc.status, tc.mashery, tc.body, got, tc.want)
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd ~/Projects/egnyte && go test ./... 2>&1 | head`
Expected: FAIL — `undefined: Client`/`New`/`APIError`/`isThrottled`.

- [ ] **Step 3: Write `errors.go`**

```go
package egnyte

import "fmt"

// APIError is a non-2xx (or throttle) response from the Egnyte API.
// MasheryErrorCode carries the X-Mashery-Error-Code header when present.
type APIError struct {
	Status           int
	Message          string
	MasheryErrorCode string
}

func (e *APIError) Error() string {
	if e.MasheryErrorCode != "" {
		return fmt.Sprintf("egnyte: http %d: %s (%s)", e.Status, e.Message, e.MasheryErrorCode)
	}
	return fmt.Sprintf("egnyte: http %d: %s", e.Status, e.Message)
}
```

- [ ] **Step 4: Write `client.go`**

```go
package egnyte

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Client talks to the Egnyte Public API. Not safe for concurrent Authenticate.
type Client struct {
	cfg       Config
	token     string        // Bearer access token, set by Authenticate
	baseDelay time.Duration // base backoff between retries (overridable in tests)
}

// New validates the config, applies defaults, and returns a Client.
// Call Authenticate before any API method.
func New(c Config) (*Client, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	c.applyDefaults()
	return &Client{cfg: c, baseDelay: 500 * time.Millisecond}, nil
}

func (c *Client) urlFor(path string) string {
	return c.cfg.baseURL() + "/" + path
}

// isThrottled reports whether a response should be retried as a rate-limit.
// Egnyte throttles as 429/503, or 403 + X-Mashery-Error-Code, or (known bug) a
// 2xx whose body is the throttle HTML ("<h1>Developer Over ...</h1>").
func isThrottled(status int, masheryCode string, body []byte) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return true
	case http.StatusForbidden:
		return masheryCode == "ERR_403_DEVELOPER_OVER_QPS" || masheryCode == "ERR_403_DEVELOPER_OVER_RATE"
	}
	if status >= 200 && status < 300 && bytes.Contains(body, []byte("Developer Over")) {
		return true
	}
	return false
}

// do performs an authenticated JSON request with retry/backoff on throttling and
// decodes a 2xx JSON body into out (if non-nil). Non-2xx (and unretried throttle)
// → *APIError. Requires Authenticate to have run.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	if c.token == "" {
		return fmt.Errorf("egnyte: not authenticated (call Authenticate first)")
	}
	var bodyBytes []byte
	if body != nil {
		var err error
		if bodyBytes, err = json.Marshal(body); err != nil {
			return fmt.Errorf("egnyte: marshal body: %w", err)
		}
	}

	maxAttempts := *c.cfg.MaxRetries + 1
	var lastErr error
	var delayHint time.Duration
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			if err := c.wait(ctx, attempt, delayHint); err != nil {
				return err
			}
		}

		req, err := http.NewRequestWithContext(ctx, method, c.urlFor(path), bytesReader(bodyBytes))
		if err != nil {
			return fmt.Errorf("egnyte: new request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/json")
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.cfg.UserAgent != "" {
			req.Header.Set("User-Agent", c.cfg.UserAgent)
		}

		resp, err := c.cfg.HTTPClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("egnyte: %s %s: %w", method, path, err)
			delayHint = 0
			continue
		}
		respBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		masheryCode := resp.Header.Get("X-Mashery-Error-Code")

		if isThrottled(resp.StatusCode, masheryCode, respBody) {
			delayHint = parseRetryAfter(resp.Header.Get("Retry-After"))
			lastErr = &APIError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode), MasheryErrorCode: masheryCode}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &APIError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode), MasheryErrorCode: masheryCode}
		}
		if out != nil {
			if err := json.Unmarshal(respBody, out); err != nil {
				return fmt.Errorf("egnyte: decode response: %w", err)
			}
		}
		return nil
	}
	return lastErr
}

// wait sleeps before a retry: the Retry-After hint if present, else capped
// exponential backoff (baseDelay × 2^(attempt-1)). Cancellable via ctx.
func (c *Client) wait(ctx context.Context, attempt int, hint time.Duration) error {
	d := hint
	if d <= 0 {
		d = c.baseDelay * time.Duration(1<<uint(attempt-1))
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func bytesReader(b []byte) io.Reader {
	if b == nil {
		return nil
	}
	return bytes.NewReader(b)
}

// parseRetryAfter handles integer-seconds Retry-After only; HTTP-date values
// fall back to exponential backoff (return 0).
func parseRetryAfter(h string) time.Duration {
	if h == "" {
		return 0
	}
	if secs, err := strconv.Atoi(h); err == nil {
		return time.Duration(secs) * time.Second
	}
	return 0
}
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd ~/Projects/egnyte && go test ./... -race && go vet ./... && gofmt -l .`
Expected: PASS; vet clean; gofmt lists nothing.

- [ ] **Step 6: Commit**

```bash
cd ~/Projects/egnyte
git add client.go errors.go client_test.go
git commit -m "feat: client core — do() with throttle-aware retry + typed APIError

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01L1ihZvHf49Eu19aW42h5zt"
```

---

### Task 3: `Authenticate` (ROPC)

**Files:**
- Modify: `client.go` (add `Authenticate`)
- Create: `auth_test.go`

**Interfaces:**
- Consumes: `Client`, `do`/`wait`/`parseRetryAfter`/`isThrottled` (Task 2).
- Produces: `(*Client).Authenticate(ctx context.Context, username, password string) error` — POSTs the ROPC form to `<baseURL>/puboauth/token`, stores `access_token` on the client. Retries 409/429/503; non-2xx → `*APIError`; empty token → error.

- [ ] **Step 1: Write the failing `auth_test.go`**

```go
package egnyte

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func TestAuthenticateStoresTokenAndSendsForm(t *testing.T) {
	var gotPath, gotGrant, gotClientID, gotUser string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = r.ParseForm()
		gotGrant = r.PostForm.Get("grant_type")
		gotClientID = r.PostForm.Get("client_id")
		gotUser = r.PostForm.Get("username")
		w.Write([]byte(`{"access_token":"abc123","token_type":"bearer"}`))
	}))
	defer srv.Close()
	c, err := New(Config{Domain: "acme", ClientID: "cid", ClientSecret: "sec", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c.baseDelay = time.Millisecond
	if err := c.Authenticate(context.Background(), "svc@acme.com", "pw"); err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if c.token != "abc123" {
		t.Fatalf("token = %q, want abc123", c.token)
	}
	if gotPath != "/puboauth/token" {
		t.Fatalf("path = %q, want /puboauth/token", gotPath)
	}
	if gotGrant != "password" || gotClientID != "cid" || gotUser != "svc@acme.com" {
		t.Fatalf("form: grant=%q clientID=%q user=%q", gotGrant, gotClientID, gotUser)
	}
	// Content-Type must be form-encoded so ParseForm read PostForm above.
	_ = url.Values{}
}

func TestAuthenticateRetriesThrottleThenOK(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 2 {
			w.WriteHeader(http.StatusConflict) // 409 token-endpoint throttle
			return
		}
		w.Write([]byte(`{"access_token":"tok","token_type":"bearer"}`))
	}))
	defer srv.Close()
	c, _ := New(Config{Domain: "acme", ClientID: "cid", ClientSecret: "sec", BaseURL: srv.URL})
	c.baseDelay = time.Millisecond
	if err := c.Authenticate(context.Background(), "u", "p"); err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if calls != 2 || c.token != "tok" {
		t.Fatalf("calls=%d token=%q", calls, c.token)
	}
}

func TestAuthenticateNon2xxIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"invalid_grant"}`))
	}))
	defer srv.Close()
	c, _ := New(Config{Domain: "acme", ClientID: "cid", ClientSecret: "sec", BaseURL: srv.URL})
	c.baseDelay = time.Millisecond
	err := c.Authenticate(context.Background(), "u", "p")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 400 {
		t.Fatalf("err = %v, want *APIError 400", err)
	}
}

func TestAuthenticateEmptyTokenIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"token_type":"bearer"}`)) // no access_token
	}))
	defer srv.Close()
	c, _ := New(Config{Domain: "acme", ClientID: "cid", ClientSecret: "sec", BaseURL: srv.URL})
	if err := c.Authenticate(context.Background(), "u", "p"); err == nil {
		t.Fatal("Authenticate with empty token = nil error, want error")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd ~/Projects/egnyte && go test ./... 2>&1 | head`
Expected: FAIL — `c.Authenticate undefined`.

- [ ] **Step 3: Add `Authenticate` to `client.go`**

Add these imports to `client.go` (`net/url`, `strings`) and the method:

```go
// Authenticate obtains an OAuth2 access token via the resource-owner password
// grant and stores it on the client. Password-grant tokens carry no refresh
// token; a later 401 means the caller should Authenticate again.
func (c *Client) Authenticate(ctx context.Context, username, password string) error {
	form := url.Values{
		"grant_type":    {"password"},
		"client_id":     {c.cfg.ClientID},
		"client_secret": {c.cfg.ClientSecret},
		"username":      {username},
		"password":      {password},
	}
	tokenURL := c.cfg.baseURL() + "/puboauth/token"

	maxAttempts := *c.cfg.MaxRetries + 1
	var lastErr error
	var delayHint time.Duration
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			if err := c.wait(ctx, attempt, delayHint); err != nil {
				return err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
		if err != nil {
			return fmt.Errorf("egnyte: new token request: %w", err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		if c.cfg.UserAgent != "" {
			req.Header.Set("User-Agent", c.cfg.UserAgent)
		}
		resp, err := c.cfg.HTTPClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("egnyte: token request: %w", err)
			delayHint = 0
			continue
		}
		respBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		// Token endpoint throttles with 409 (and defensively 429/503).
		if resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
			delayHint = parseRetryAfter(resp.Header.Get("Retry-After"))
			lastErr = &APIError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &APIError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
		}
		var tok struct {
			AccessToken string `json:"access_token"`
		}
		if err := json.Unmarshal(respBody, &tok); err != nil {
			return fmt.Errorf("egnyte: decode token: %w", err)
		}
		if tok.AccessToken == "" {
			return fmt.Errorf("egnyte: token response had no access_token")
		}
		c.token = tok.AccessToken
		return nil
	}
	return lastErr
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd ~/Projects/egnyte && go test ./... -race && go vet ./... && gofmt -l .`
Expected: PASS; vet clean; gofmt clean.

- [ ] **Step 5: Commit**

```bash
cd ~/Projects/egnyte
git add client.go auth_test.go
git commit -m "feat: Authenticate via OAuth2 resource-owner password grant

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01L1ihZvHf49Eu19aW42h5zt"
```

---

### Task 4: `types.go` + `users.go` (ListUsers / ListAllUsers / GetUser)

**Files:**
- Create: `types.go`, `users.go`, `users_test.go`

**Interfaces:**
- Consumes: `Client`, `do` (Task 2).
- Produces: `User`, `Name`, `UserList` types; `(*Client).ListUsers(ctx, startIndex, count int) (UserList, error)`; `(*Client).ListAllUsers(ctx) ([]User, error)`; `(*Client).GetUser(ctx, id int) (*User, error)`.

- [ ] **Step 1: Write the failing `users_test.go`**

```go
package egnyte

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestGetUser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pubapi/v2/users/42" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Write([]byte(`{"id":42,"userName":"jdoe","email":"j@acme.com","externalId":"S-1-5-21",
			"name":{"givenName":"Jane","familyName":"Doe","formatted":"Jane Doe"},
			"active":true,"userType":"power","authType":"ad"}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	u, err := c.GetUser(context.Background(), 42)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if u.ID != 42 || u.Email != "j@acme.com" || u.ExternalID != "S-1-5-21" {
		t.Fatalf("user = %+v", u)
	}
	if u.Name.GivenName != "Jane" || u.Name.Formatted != "Jane Doe" || !u.Active || u.UserType != "power" {
		t.Fatalf("user fields = %+v", u)
	}
}

func TestListUsersClampsParams(t *testing.T) {
	var gotStart, gotCount string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotStart = r.URL.Query().Get("startIndex")
		gotCount = r.URL.Query().Get("count")
		w.Write([]byte(`{"totalResults":0,"itemsPerPage":0,"startIndex":1,"resources":[]}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	if _, err := c.ListUsers(context.Background(), 0, 500); err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if gotStart != "1" {
		t.Fatalf("startIndex = %q, want 1 (floored)", gotStart)
	}
	if gotCount != "100" {
		t.Fatalf("count = %q, want 100 (clamped)", gotCount)
	}
}

func TestListAllUsersPaginates(t *testing.T) {
	const total = 250
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, _ := strconv.Atoi(r.URL.Query().Get("startIndex"))
		count, _ := strconv.Atoi(r.URL.Query().Get("count"))
		if start < 1 {
			start = 1
		}
		var buf string
		n := 0
		for i := start; i < start+count && i <= total; i++ {
			if n > 0 {
				buf += ","
			}
			buf += fmt.Sprintf(`{"id":%d,"email":"u%d@acme.com","active":true}`, i, i)
			n++
		}
		w.Write([]byte(fmt.Sprintf(`{"totalResults":%d,"itemsPerPage":%d,"startIndex":%d,"resources":[%s]}`, total, n, start, buf)))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	users, err := c.ListAllUsers(context.Background())
	if err != nil {
		t.Fatalf("ListAllUsers: %v", err)
	}
	if len(users) != total {
		t.Fatalf("len = %d, want %d", len(users), total)
	}
	if users[0].ID != 1 || users[total-1].ID != total {
		t.Fatalf("first/last = %d/%d", users[0].ID, users[total-1].ID)
	}
}

func TestListAllUsersZeroItemsPerPageTerminates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Pathological: claims 10 total but returns an empty page with itemsPerPage 0.
		w.Write([]byte(`{"totalResults":10,"itemsPerPage":0,"startIndex":1,"resources":[]}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	users, err := c.ListAllUsers(context.Background())
	if err != nil {
		t.Fatalf("ListAllUsers: %v", err)
	}
	if len(users) != 0 {
		t.Fatalf("len = %d, want 0 (must terminate, not loop)", len(users))
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd ~/Projects/egnyte && go test ./... 2>&1 | head`
Expected: FAIL — `undefined: User`/`ListUsers`/etc.

- [ ] **Step 3: Write `types.go`**

```go
package egnyte

// Name is an Egnyte user's structured name.
type Name struct {
	GivenName  string `json:"givenName"`
	FamilyName string `json:"familyName"`
	Formatted  string `json:"formatted"`
}

// User is an Egnyte user directory record (identity-relevant fields; other
// audit/metadata fields returned by the API are tolerated but not surfaced).
type User struct {
	ID                int    `json:"id"`
	UserName          string `json:"userName"`
	ExternalID        string `json:"externalId"`
	Email             string `json:"email"`
	Name              Name   `json:"name"`
	Active            bool   `json:"active"`
	Locked            bool   `json:"locked"`
	UserType          string `json:"userType"`
	AuthType          string `json:"authType"`
	IdpUserID         string `json:"idpUserId"`
	UserPrincipalName string `json:"userPrincipalName"`
	IsServiceAccount  bool   `json:"isServiceAccount"`
}

// UserList is the paged envelope returned by GET /pubapi/v2/users.
type UserList struct {
	TotalResults int    `json:"totalResults"`
	ItemsPerPage int    `json:"itemsPerPage"`
	StartIndex   int    `json:"startIndex"`
	Resources    []User `json:"resources"`
}
```

- [ ] **Step 4: Write `users.go`**

```go
package egnyte

import (
	"context"
	"net/url"
	"strconv"
)

const maxUserPageSize = 100

// ListUsers fetches one page of users. startIndex is 1-based (floored to 1);
// count is clamped to Egnyte's max of 100.
func (c *Client) ListUsers(ctx context.Context, startIndex, count int) (UserList, error) {
	if startIndex < 1 {
		startIndex = 1
	}
	if count < 1 || count > maxUserPageSize {
		count = maxUserPageSize
	}
	q := url.Values{}
	q.Set("startIndex", strconv.Itoa(startIndex))
	q.Set("count", strconv.Itoa(count))
	var list UserList
	if err := c.do(ctx, "GET", "pubapi/v2/users?"+q.Encode(), nil, &list); err != nil {
		return UserList{}, err
	}
	return list, nil
}

// ListAllUsers pages through the whole user directory (active and inactive).
func (c *Client) ListAllUsers(ctx context.Context) ([]User, error) {
	var out []User
	start := 1
	for {
		page, err := c.ListUsers(ctx, start, maxUserPageSize)
		if err != nil {
			return nil, err
		}
		out = append(out, page.Resources...)
		// Advance by the server-reported page size; fall back to len(resources).
		step := page.ItemsPerPage
		if step <= 0 {
			step = len(page.Resources)
		}
		// Terminate on a short/empty page or once past the total (guards against
		// a zero-step infinite loop).
		if step <= 0 || len(page.Resources) < maxUserPageSize {
			break
		}
		start += step
		if page.TotalResults > 0 && start > page.TotalResults {
			break
		}
	}
	return out, nil
}

// GetUser fetches one user by Egnyte's integer id.
func (c *Client) GetUser(ctx context.Context, id int) (*User, error) {
	var u User
	if err := c.do(ctx, "GET", "pubapi/v2/users/"+strconv.Itoa(id), nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd ~/Projects/egnyte && go test ./... -race && go vet ./... && gofmt -l .`
Expected: PASS; vet clean; gofmt clean.

- [ ] **Step 6: Commit**

```bash
cd ~/Projects/egnyte
git add types.go users.go users_test.go
git commit -m "feat: users — ListUsers/ListAllUsers/GetUser + types

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01L1ihZvHf49Eu19aW42h5zt"
```

---

### Task 5: `cmd/egnyte` smoke tool

**Files:**
- Create: `cmd/egnyte/main.go`, `cmd/egnyte/main_test.go`

**Interfaces:**
- Consumes: `egnyte.New`, `Authenticate`, `ListAllUsers`.
- Produces: `configFromEnv() (egnyte.Config, string, string, error)` returning config + username + password; a `main` that authenticates and prints `id,email,externalId,active,authType` per user.

- [ ] **Step 1: Write the failing `cmd/egnyte/main_test.go`**

```go
package main

import "testing"

func TestConfigFromEnvMissing(t *testing.T) {
	t.Setenv("EGNYTE_DOMAIN", "")
	t.Setenv("EGNYTE_CLIENT_ID", "")
	t.Setenv("EGNYTE_CLIENT_SECRET", "")
	t.Setenv("EGNYTE_USERNAME", "")
	t.Setenv("EGNYTE_PASSWORD", "")
	if _, _, _, err := configFromEnv(); err == nil {
		t.Fatal("configFromEnv with no env = nil error, want error")
	}
}

func TestConfigFromEnvOK(t *testing.T) {
	t.Setenv("EGNYTE_DOMAIN", "acme")
	t.Setenv("EGNYTE_CLIENT_ID", "cid")
	t.Setenv("EGNYTE_CLIENT_SECRET", "sec")
	t.Setenv("EGNYTE_USERNAME", "svc")
	t.Setenv("EGNYTE_PASSWORD", "pw")
	cfg, user, pass, err := configFromEnv()
	if err != nil {
		t.Fatalf("configFromEnv: %v", err)
	}
	if cfg.Domain != "acme" || cfg.ClientID != "cid" || cfg.ClientSecret != "sec" || user != "svc" || pass != "pw" {
		t.Fatalf("cfg=%+v user=%q pass=%q", cfg, user, pass)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd ~/Projects/egnyte && go test ./cmd/... 2>&1 | head`
Expected: FAIL — `undefined: configFromEnv`.

- [ ] **Step 3: Write `cmd/egnyte/main.go`**

```go
// Command egnyte is a thin CLI over the egnyte client for manual smoke testing.
// Reads EGNYTE_DOMAIN/EGNYTE_CLIENT_ID/EGNYTE_CLIENT_SECRET/EGNYTE_USERNAME/
// EGNYTE_PASSWORD from the environment (load via:
// envwith -f ~/.secrets/egnyte.env -- egnyte). Read-only: lists all users.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/scjalliance/egnyte"
)

func configFromEnv() (egnyte.Config, string, string, error) {
	cfg := egnyte.Config{
		Domain:       os.Getenv("EGNYTE_DOMAIN"),
		ClientID:     os.Getenv("EGNYTE_CLIENT_ID"),
		ClientSecret: os.Getenv("EGNYTE_CLIENT_SECRET"),
	}
	user := os.Getenv("EGNYTE_USERNAME")
	pass := os.Getenv("EGNYTE_PASSWORD")
	if cfg.Domain == "" || cfg.ClientID == "" || cfg.ClientSecret == "" || user == "" || pass == "" {
		return cfg, "", "", fmt.Errorf("EGNYTE_DOMAIN, EGNYTE_CLIENT_ID, EGNYTE_CLIENT_SECRET, EGNYTE_USERNAME, EGNYTE_PASSWORD must be set")
	}
	return cfg, user, pass, nil
}

func main() {
	cfg, user, pass, err := configFromEnv()
	if err != nil {
		fatal(err)
	}
	c, err := egnyte.New(cfg)
	if err != nil {
		fatal(err)
	}
	ctx := context.Background()
	if err := c.Authenticate(ctx, user, pass); err != nil {
		fatal(err)
	}
	users, err := c.ListAllUsers(ctx)
	if err != nil {
		fatal(err)
	}
	fmt.Printf("# %d users\n", len(users))
	fmt.Println("id\temail\texternalId\tactive\tauthType")
	for _, u := range users {
		fmt.Printf("%d\t%s\t%s\t%t\t%s\n", u.ID, u.Email, u.ExternalID, u.Active, u.AuthType)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "egnyte:", err)
	os.Exit(1)
}
```

- [ ] **Step 4: Run tests + full suite**

Run: `cd ~/Projects/egnyte && go test ./... -race && go vet ./... && gofmt -l . && go build ./...`
Expected: PASS; vet clean; gofmt clean; build clean.

- [ ] **Step 5: Commit**

```bash
cd ~/Projects/egnyte
git add cmd/
git commit -m "feat: cmd/egnyte smoke tool (list users, sample externalId)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01L1ihZvHf49Eu19aW42h5zt"
```

---

### Task 6: Live smoke test + publish (CONFIRMATION-GATED)

**Files:** none (verification + publish only).

**Interfaces:** none.

> **This task performs an outward-facing action (creating/pushing a public GitHub repo) and a live API call with real credentials. The controller MUST confirm with the human before the publish step. The live smoke is safe (read-only) but uses real creds.**

- [ ] **Step 1: Live smoke test (read-only) — verify auth + list + sample externalId**

Run: `cd ~/Projects/egnyte && envwith -f ~/.secrets/egnyte.env -- go run ./cmd/egnyte 2>&1 | head -40`
Expected: `# N users` then a header row and per-user lines. **Capture whether `externalId` is populated** and, if so, what shape (AD SID, GUID, BambooHR-like number, or empty) — this decides whether sub-project 2 (the pull) gains a one-hop `externalId` join tier beyond email. Report the finding; do not print full user PII beyond what the tool emits.

- [ ] **Step 2: Create the GitHub repo + push (confirm first)**

After human confirmation:
```bash
cd ~/Projects/egnyte
gh repo create scjalliance/egnyte --public --source=. --remote=origin --push
```
(If the repo already exists: `git remote add origin https://github.com/scjalliance/egnyte.git && git push -u origin main`.)

- [ ] **Step 3: Tag v0.1.0**

```bash
cd ~/Projects/egnyte
git tag v0.1.0
git push origin v0.1.0
```

- [ ] **Step 4: Verify CI green**

Run: `gh run list --repo scjalliance/egnyte --limit 1`
Expected: the `ci` workflow succeeds (gofmt/vet/build/test).

---

## Self-Review

**Spec coverage:**
- `doc.go`/`config.go`/`New`/validate/defaults/baseURL → Task 1. ✓
- `errors.go` `APIError`, `do()` with throttle-aware retry (429/503/403-mashery/2xx-body), `isThrottled`, `wait`, `parseRetryAfter`, 401/plain-403 hard → Task 2. ✓
- `Authenticate` ROPC (form POST, store token, 409/429/503 retry, empty-token error) → Task 3. ✓
- `types.go` (User/Name/UserList), `ListUsers` (clamp), `ListAllUsers` (paginate + zero-step guard), `GetUser` → Task 4. ✓
- `cmd/egnyte` smoke tool (+ externalId sampling) → Task 5. ✓
- Scaffolding (go.mod, LICENSE MIT, .gitignore, AGENTS.md, CLAUDE.md=@AGENTS.md, CI, README) → Task 1. ✓
- Publish MIT/public + tag + CI green + live smoke → Task 6 (confirmation-gated). ✓
- Token expiry / no-refresh / 401→re-auth: `do` returns 401 as hard `*APIError`, `Authenticate` re-obtains; documented in code comment (Task 3). ✓

**Placeholder scan:** No TBD/TODO; every code step has complete code; every command has expected output.

**Type consistency:** `Config.baseURL()` used by `urlFor` (Task 2) + `Authenticate` (Task 3); `isThrottled(int,string,[]byte)` defined Task 2, tested Task 2; `Client{cfg,token,baseDelay}` fields used across Tasks 2–3; `User`/`UserList`/`Name` defined Task 4 used by users.go + tests; `testClient(t,srv)` defined in client_test.go (Task 2) reused by users_test.go (Task 4) — same package. `configFromEnv` returns `(Config, string, string, error)` consistently in Task 5 impl + test.
