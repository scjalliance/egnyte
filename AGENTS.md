# Agent Instructions — egnyte

Generic, policy-free Go client for the Egnyte Public API (`github.com/scjalliance/egnyte`).
Built first for the identity-sync service; OSS/public, so keep it free of any SCJ-specific
identifiers or business rules — those belong in the consumer.

## Stack & conventions
- Go 1.26+, stdlib only (no third-party deps). gofmt + Effective Go. Conventional commits.
- OAuth2 resource-owner password grant (`Authenticate`); Bearer token on every call.
- Users: read-only (list + get). No file operations — added when a consumer needs them.
- Groups, reads (v0.1.1+): `ListGroups`/`ListAllGroups` (paged to exhaustion) + `GetGroup`.
  **The group LIST does not inline members** — only `GetGroup` returns them, so a per-group
  read is required to build a roster. `GroupMember.value` decodes from a JSON string OR
  number (Egnyte sends a number) and normalizes to the decimal-string form, matching
  `strconv.Itoa(User.ID)`.
- Groups, writes (v0.2.0+): `CreateGroup` (POST, members inline), `RenameGroup`,
  `PatchGroupMembers` (adds carry no `operation`; removals carry `operation:"delete"`;
  an empty add+remove is a no-op making zero HTTP calls).
  **PATCH is partial, not whole-resource replace** — a body of `{schemas, displayName}`
  provably leaves the roster intact. That, and the additive-members semantic, are
  established EMPIRICALLY (recorded responses from the legacy Make automation this
  replaced), not from vendor documentation.
- Throttle contract: 429/503, or 403 + `X-Mashery-Error-Code`, or the 2xx-with-error-body bug.

## Credentials (local dev)
`~/.secrets/egnyte.env`, loaded via `envwith -f ~/.secrets/egnyte.env -- <cmd>`
(never `source` — fish). Never commit secrets.

## Docs
`README.md` (quick start), `docs/superpowers/` (design spec + plan).
