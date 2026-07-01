package egnyte

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAuthenticateStoresTokenAndSendsForm(t *testing.T) {
	var gotPath, gotGrant, gotClientID, gotClientSecret, gotUser, gotPassword string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
			t.Errorf("Content-Type = %q, want application/x-www-form-urlencoded", ct)
		}
		gotPath = r.URL.Path
		_ = r.ParseForm()
		gotGrant = r.PostForm.Get("grant_type")
		gotClientID = r.PostForm.Get("client_id")
		gotClientSecret = r.PostForm.Get("client_secret")
		gotUser = r.PostForm.Get("username")
		gotPassword = r.PostForm.Get("password")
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
	if gotClientSecret != "sec" {
		t.Fatalf("form: clientSecret=%q, want sec", gotClientSecret)
	}
	if gotPassword != "pw" {
		t.Fatalf("form: password=%q, want pw", gotPassword)
	}
}

func TestAuthenticateRetriesThrottleThenOK(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		masheryCode string
	}{
		{"409", http.StatusConflict, ""},
		{"429", http.StatusTooManyRequests, ""},
		{"503", http.StatusServiceUnavailable, ""},
		{"403_mashery", http.StatusForbidden, "ERR_403_DEVELOPER_OVER_QPS"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if atomic.AddInt32(&calls, 1) < 2 {
					if tc.masheryCode != "" {
						w.Header().Set("X-Mashery-Error-Code", tc.masheryCode)
					}
					w.WriteHeader(tc.status) // token-endpoint throttle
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
		})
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
