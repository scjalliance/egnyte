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
