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

func TestDoContextCancelDuringRetry(t *testing.T) {
	reqArrived := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case reqArrived <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := testClient(t, srv)
	c.baseDelay = 2 * time.Second

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- c.do(ctx, http.MethodGet, "x", nil, nil)
	}()

	select {
	case <-reqArrived:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for first request")
	}
	cancel()

	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("do did not return promptly after cancel during backoff wait")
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
