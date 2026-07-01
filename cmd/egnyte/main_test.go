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
