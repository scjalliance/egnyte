package egnyte

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// maxRetryDelay caps the exponential-backoff fallback used by wait. It does
// not cap an explicit Retry-After hint, since Egnyte can legitimately ask for
// a longer wait than this.
const maxRetryDelay = 30 * time.Second

// Client talks to the Egnyte Public API. Once authenticated, a Client is safe
// for concurrent use of its read methods. Authenticate writes the token field
// unsynchronized and must never run concurrently with any other method call
// on the same Client, including another Authenticate call.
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

		// Token endpoint throttles with 409; also honor the shared throttle
		// contract (429/503, 403+X-Mashery-Error-Code, 2xx error-body bug).
		masheryCode := resp.Header.Get("X-Mashery-Error-Code")
		if resp.StatusCode == http.StatusConflict || isThrottled(resp.StatusCode, masheryCode, respBody) {
			delayHint = parseRetryAfter(resp.Header.Get("Retry-After"))
			lastErr = &APIError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode), MasheryErrorCode: masheryCode}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &APIError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode), MasheryErrorCode: masheryCode}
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
	if status >= 200 && status < 300 && bytes.Contains(body, []byte("<h1>Developer Over")) {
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

// backoffDelay returns the sleep before a retry: an explicit Retry-After hint
// (used as-is, uncapped) when positive, else capped exponential backoff
// (base × 2^(attempt-1), clamped to maxRetryDelay).
func backoffDelay(base time.Duration, attempt int, hint time.Duration) time.Duration {
	if hint > 0 {
		return hint
	}
	d := base * time.Duration(1<<uint(attempt-1))
	if d > maxRetryDelay {
		d = maxRetryDelay
	}
	return d
}

// wait sleeps before a retry: the Retry-After hint if present, else capped
// exponential backoff (baseDelay × 2^(attempt-1)). Cancellable via ctx.
func (c *Client) wait(ctx context.Context, attempt int, hint time.Duration) error {
	d := backoffDelay(c.baseDelay, attempt, hint)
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
