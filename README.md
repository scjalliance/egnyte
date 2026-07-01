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
