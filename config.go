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
