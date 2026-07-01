# Egnyte Go client — design

**Date:** 2026-07-01
**Status:** Approved in shape (Emmaly, 2026-07-01: read-only users, mirror bamboohr client,
ROPC internal-app auth) → spec review → implementation plan.

## Context

A generic, policy-free Go client for the **Egnyte Public API**, built first as its own
published repo (`github.com/scjalliance/egnyte`) so `identity-sync` can consume it for an
Egnyte observed-state pull (the pull is a separate sub-project). Mirrors the layout,
conventions, and quality bar of the existing `github.com/scjalliance/bamboohr` client:
flat package, `Config`+`New`, typed errors, retry/backoff, `httptest`-based tests, small
`cmd/` smoke tool, MIT, public.

**Scope decision (Emmaly, 2026-07-01): read-only users.** Auth + list users (paginated) +
get single user. No writes (create/update/deactivate), no files/groups/permissions. Write
support is added later, when the Egnyte reconciler is built (pull-first, YAGNI).

**Policy-free:** the client names Egnyte's fields and returns them verbatim; callers
(identity-sync) decide joins, normalization, and meaning.

## API facts (researched 2026-07-01; cite on change)

- **Auth:** OAuth2 **resource-owner password grant** (Egnyte's documented flow for internal
  apps). `POST https://<domain>.egnyte.com/puboauth/token`, form-encoded
  `client_id`, `client_secret`, `username`, `password`, `grant_type=password`. Response
  `{"access_token","token_type":"bearer",...}`. Every API call sends
  `Authorization: Bearer <token>`.
  - **Token expiry:** password-grant tokens have a finite lifetime (~30 days per docs) and
    the password grant issues **no refresh token** — you re-authenticate, not refresh. A
    `401` means re-auth. For a per-run pull this is a non-issue (we `Authenticate()` fresh
    each run and finish in seconds), so the client does **no** auto-refresh; it just returns
    the `401` as an `*APIError` and callers re-`Authenticate`. (Password change / revocation
    also invalidates.)
- **Base URL:** per-domain subdomain — `https://<domain>.egnyte.com`. API paths under
  `/pubapi/`; user management is **v2**: `/pubapi/v2/users`.
- **List users:** `GET /pubapi/v2/users?startIndex=<1-based>&count=<≤100>`. Envelope:
  `{ "totalResults": int, "itemsPerPage": int, "startIndex": int, "resources": [user…] }`
  (lowercase `resources`). Paginate by arithmetic: increment `startIndex` by `itemsPerPage`
  until `startIndex > totalResults`. Returns active **and** inactive users (`active` bool).
  `filter` param exists (Eq only, on `email`/`externalId`/`userName`) — not needed here.
- **Get single user:** `GET /pubapi/v2/users/{id}` (id = integer native PK).
- **User fields (verbatim):** `id` (int, immutable native PK), `userName`, `externalId`
  (consumer-supplied; may be empty or hold an AD/SSO/immutable id — org-dependent),
  `email`, `name.{givenName,familyName,formatted}`, `active` (bool), `locked` (bool),
  `userType` (`admin`/`power`/`standard`), `authType` (`ad`/`sso`/`egnyte`), `idpUserId`
  (SSO subject), `userPrincipalName` (AD UPN), `isServiceAccount` (bool). Other
  audit/metadata fields exist and are tolerated but not surfaced.
- **Rate limits:** 2 calls/sec + 1000 calls/day **per token**. Regular-endpoint throttling
  → **HTTP 403** with header `X-Mashery-Error-Code` ∈ {`ERR_403_DEVELOPER_OVER_QPS`,
  `ERR_403_DEVELOPER_OVER_RATE`} and a `Retry-After` header (seconds). Responses also carry
  headroom headers `X-AccessToken-QPS-Allotted` / `X-AccessToken-Quota-Allotted`. Token
  endpoint has its own limit; throttling there returns **409** (some sources say 429) with
  `Retry-After`.
- **Known throttle bug (verified capture):** Egnyte can return a **2xx status with an HTML
  body `<h1>Developer Over Qps</h1>`** instead of a proper 403 — so throttle detection must
  inspect the body, not just the status code.
- **Apigee migration (~late 2025; exact date unconfirmed):** portal/account change only —
  existing API keys stay valid, endpoints unchanged, and current Egnyte docs + SDKs still
  branch on `X-Mashery-Error-Code`/403. No confirmed API-behavior change, but all
  hard-captured throttle evidence predates the cutover, so we hedge (429 + 2xx-body, below)
  and **confirm empirically on first live run**.

## Components (flat package, bamboohr conventions)

### `doc.go`
Package doc: generic policy-free client for the Egnyte Public API; auth, transport, typed
errors, retry/backoff, pagination, read access to users. No org-specific knowledge.

### `config.go` — `Config` + defaults
```go
type Config struct {
    Domain       string        // required; the <x> in https://<x>.egnyte.com
    ClientID     string        // required; Egnyte app key
    ClientSecret string        // required
    HTTPClient   *http.Client  // default: 30s timeout
    UserAgent    string        // optional
    MaxRetries   *int          // default: 3
}
```
- `validate()` — Domain/ClientID/ClientSecret non-empty; Domain has no scheme/slash.
- `applyDefaults()` — HTTPClient, MaxRetries.
- `baseURL()` → `https://<Domain>.egnyte.com`.

### `client.go` — `New`, `Authenticate`, `do`, `wait`
- `New(Config) (*Client, error)` — validate + defaults; `baseDelay` 500ms (overridable in tests).
- `Authenticate(ctx, username, password string) error` — form-POST `/puboauth/token`
  (ROPC), decode `access_token`, store on the client. 409/429 there → retry/backoff via
  `wait`. Non-2xx → `*APIError`. Empty token → error.
- `do(ctx, method, path, body, out)` — set `Authorization: Bearer <token>` (error if not yet
  authenticated), `Accept: application/json`; retry/backoff (bamboohr `wait`) when a response
  is **throttled**, defined as any of:
  - **429** or **503** (status), or
  - **403 whose `X-Mashery-Error-Code`** is a throttle code
    (`ERR_403_DEVELOPER_OVER_QPS`/`ERR_403_DEVELOPER_OVER_RATE`), or
  - a **2xx whose body is the throttle HTML** (`<h1>Developer Over …</h1>`) — the known bug.

  A small `isThrottled(status, header, bodyPrefix)` helper centralizes this. Plain 403
  (no throttle code, real body) → hard `*APIError` (genuine forbidden); **401 → hard
  `*APIError`** (token expired/invalid — caller re-`Authenticate`s; no auto-refresh). Honor
  `Retry-After`, else capped exponential backoff. The 429 + 2xx-body branches are the Apigee
  hedge. (Because the 2xx-body check must peek at the body before decoding, `do` reads the
  body into a buffer, runs the throttle check, then decodes from the buffer on success.)
- `wait(ctx, attempt, hint)` — `Retry-After` hint else `baseDelay × 2^(attempt-1)`; ctx-cancellable.

### `errors.go` — `APIError`
```go
type APIError struct {
    Status           int
    Message          string
    MasheryErrorCode string // X-Mashery-Error-Code, when present
}
func (e *APIError) Error() string
```

### `types.go` — `User`, `UserList`
```go
type User struct {
    ID                int
    UserName          string
    ExternalID        string
    Email             string
    Name              Name
    Active            bool
    Locked            bool
    UserType          string
    AuthType          string
    IdpUserID         string
    UserPrincipalName string
    IsServiceAccount  bool
}
type Name struct{ GivenName, FamilyName, Formatted string }
type UserList struct {
    TotalResults int
    ItemsPerPage int
    StartIndex   int
    Resources    []User
}
```
(JSON tags map Egnyte's `id`/`userName`/`externalId`/`email`/`name`/`active`/… — `idpUserId`,
`userPrincipalName`, `isServiceAccount` as documented.)

### `users.go` — list + get
- `ListUsers(ctx, startIndex, count int) (UserList, error)` — one page; `count` clamped to
  ≤100 (Egnyte max); `startIndex` min 1.
- `ListAllUsers(ctx) ([]User, error)` — pages with `count=100` from `startIndex=1`,
  appends `Resources`, advances by `ItemsPerPage` (fallback: len(page)) until
  `startIndex > TotalResults` or a short/empty page. Guards against a zero `ItemsPerPage`
  to avoid an infinite loop.
- `GetUser(ctx, id int) (*User, error)` — `GET /pubapi/v2/users/{id}`.

### `cmd/` — smoke tool
Small `main` that reads `EGNYTE_DOMAIN`/`EGNYTE_CLIENT_ID`/`EGNYTE_CLIENT_SECRET`/
`EGNYTE_USERNAME`/`EGNYTE_PASSWORD` from env, authenticates, lists all users, prints
`id, email, externalId, active, authType` per user (so the first live run doubles as the
`externalId` sampling check identity-sync needs). Read-only.

### Repo scaffolding (mirror bamboohr)
`go.mod` (`module github.com/scjalliance/egnyte`, `go 1.26`), `README.md` (install +
quick start + docs links), `LICENSE` (MIT), `AGENTS.md` + `CLAUDE.md` (regular file
containing `@AGENTS.md` — current convention, **not** a symlink), `.gitignore`,
`.github/workflows` CI (build + `go test ./... -race`), `docs/superpowers/{specs,plans}`.

## Testing (`httptest`, no live calls)

- **Auth:** token endpoint returns `access_token`; client stores it and sends
  `Authorization: Bearer …` on the next call. Token 409/429 → retried then succeeds.
  Non-2xx token response → error. `do` before `Authenticate` → error.
- **ListAllUsers pagination:** fake server returns `totalResults` across multiple pages
  (e.g. 250 users, count=100 → 3 pages); assert all users collected, correct page count,
  terminates. Zero-`itemsPerPage` response → no infinite loop (bounded error/stop).
- **ListUsers:** count clamp (>100 → 100), startIndex floor (<1 → 1).
- **GetUser:** decodes a single user incl. nested `name`.
- **Throttle handling:** `403 + X-Mashery-Error-Code=ERR_403_DEVELOPER_OVER_QPS` → retried
  (with `baseDelay` shrunk in tests) then succeeds; **429** → retried; **2xx with body
  `<h1>Developer Over Qps</h1>`** → retried (the known-bug guard); **plain 403** (no mashery
  code, real body) → hard `*APIError` (no retry); **401** → hard `*APIError` (no retry);
  `*APIError.MasheryErrorCode` populated when present. `isThrottled` unit table.
- **Config.validate:** table (missing domain/clientID/secret; domain with scheme/slash).
- Whole module `go test ./... -race` green; `go vet`/`gofmt` clean; CI runs the same.

## Out of scope

Writes (create/update/deactivate users — future reconciler); files/folders/permissions,
groups, links, events; SCIM strict compliance; the authorization-code / implicit OAuth
flows (internal ROPC only); auto-refresh (tokens don't expire); the identity-sync pull
itself (separate sub-project consuming this client).

## Exit criteria

- `github.com/scjalliance/egnyte` published (repo + CI green + tag), MIT.
- `New`/`Authenticate` (ROPC) + `ListUsers`/`ListAllUsers`/`GetUser` + typed `APIError` +
  retry/backoff (429/503/throttle-403) + `Config` validation.
- `cmd/` smoke tool lists users (and surfaces `externalId`) from env creds.
- `go build/vet/gofmt` clean; `go test ./... -race` green (all `httptest`, no live calls).
- README + design + plan committed in-repo (bamboohr-style self-documentation).
