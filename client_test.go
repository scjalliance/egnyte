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
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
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
	if calls != 1 {
		t.Fatalf("calls = %d, want 1 (hard error must not be retried)", calls)
	}
}

func TestDo401IsHardError(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := testClient(t, srv)
	err := c.do(context.Background(), http.MethodGet, "x", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 401 {
		t.Fatalf("err = %v, want *APIError 401", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1 (hard error must not be retried)", calls)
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

func TestWaitCancelDuringBackoff(t *testing.T) {
	c, err := New(Config{Domain: "acme", ClientID: "id", ClientSecret: "sec"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c.baseDelay = 2 * time.Second // long fallback timer so a mid-sleep cancel is unambiguous
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond) // let wait() enter its select first
		cancel()
	}()
	start := time.Now()
	err = c.wait(ctx, 1, 0) // hint 0 → 2s exponential fallback; cancel must interrupt it
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("wait returned nil, want context error")
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("wait took %v, want prompt (<500ms) abort — timer not interrupted by cancel", elapsed)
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
		{200, "", `{"name":{"formatted":"Developer Over"}}`, false},
		{200, "", `{"ok":true}`, false},
		{404, "", "", false},
	}
	for _, tc := range cases {
		if got := isThrottled(tc.status, tc.mashery, []byte(tc.body)); got != tc.want {
			t.Errorf("isThrottled(%d,%q,%q) = %v, want %v", tc.status, tc.mashery, tc.body, got, tc.want)
		}
	}
}

func TestBackoffDelay(t *testing.T) {
	const base = 500 * time.Millisecond
	cases := []struct {
		name    string
		attempt int
		hint    time.Duration
		want    time.Duration
	}{
		{"hint uncapped", 1, 60 * time.Second, 60 * time.Second},
		{"no hint attempt 1 = base", 1, 0, 500 * time.Millisecond},
		{"no hint attempt 2 = 2x base", 2, 0, 1 * time.Second},
		{"no hint large attempt clamped", 20, 0, maxRetryDelay},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := backoffDelay(base, tc.attempt, tc.hint); got != tc.want {
				t.Errorf("backoffDelay(%v,%d,%v) = %v, want %v", base, tc.attempt, tc.hint, got, tc.want)
			}
		})
	}
}
