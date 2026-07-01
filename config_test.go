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
