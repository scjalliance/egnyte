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
