# Contributing to polymarket-client

Thank you for contributing to the Polymarket Go SDK. This project is a **library only** -- no binaries, no `main` package. All contributions should keep it that way.

## Quick Start

```bash
go build -v ./...
go test -v ./...
go mod tidy
```

`go.mod` declares Go `1.26.0`; use Go `1.26+` locally and in CI.

## Testing Conventions

- Unit tests use `httptest.NewServer` and mocks -- no live API calls required.
- Run the full suite offline: `go test -v ./...`
- New tests **must** follow the same pattern. Use `httptest` to mock HTTP, never hit production endpoints.
- Table-driven tests are preferred. Use subtests for per-case isolation.

## Coding Standards

### Client Construction

- `clob/` and `combo/` use `NewClient(host, opts...)` with functional options.
- `data/`, `gamma/`, `relayer/`, `bridge/`, and `clob/ws/polybolt/` use `New(Config{})`.
- `clob/ws/` and `combo/ws/` use `New(opts...)`.

### Auth Levels

- **AuthNone (0)** -- public endpoints (market data, orderbook snapshots)
- **AuthL1 (1)** -- EIP-712 signed L1 headers (e.g. `CreateAPIKey`)
- **AuthL2 (2)** -- requires both `Signer` **and** `Credentials` (API key, secret, passphrase). All order/trade endpoints.

L2 auth without `Credentials` must return `"polymarket: api credentials are required for level 2 authenticated request"`.

### JSON Serialization

Polymarket returns decimals as JSON strings. Use the custom scalar types from `shared/` (`shared.Float64`, `shared.Int`, `shared.String`, `shared.Time`). Never use raw `float64` or `string` for numeric API fields.

### Pagination

CLOB paginated responses use `shared.Page[T]` (`next_cursor`, `limit`), Data API v2 uses `data.Page[T]` (`{data, pagination}`), and Gamma/Combo/Bridge follow their respective OpenAPI pagination envelopes.

### Query Parameters

URL query parameters use explicit typed `toQuery()` / `appendQuery()` / `values()` builders across all packages (`clob/`, `data/`, `gamma/`, `bridge/`, `relayer/`, `combo/`) with zero runtime reflection. Follow the existing package pattern rather than adding reflection or third-party serialization libraries.

### Request & Response Conventions

- Pass direct non-trivial request/filter/args structs as pointers (`*T`).
- Accept caller-provided `out *T` pre-allocation for struct and `Page` responses, guarding against `nil` with `ErrNilOutput` before making network calls. Keep collection returns (`([]T, error)`, `(map[K]V, error)`) idiomatic.

### Documentation

- Every **exported** type, function, method, and constant must have a godoc comment.
- Each public package must have a `doc.go` with a one-line package description.
- Examples in `doc.go` are strongly preferred.

## Adding New Endpoints

Mirror the existing patterns in the target package (`clob/client.go`, `data/client.go`, `gamma/client.go`, etc.):

1. Define request/response structs in the appropriate `types.go` / `requests.go` file.
2. Add a method on `*Client` with a clear verb-noun name (`GetClobMarketInfo`, `PostOrder`, etc.).
3. Pass the appropriate `AuthLevel` to `c.do` (`clob/`) or `polyhttp.Client` (`GetJSON`/`PostJSON`/`DeleteJSON`/`DoJSON`).
4. Add a table-driven test in the corresponding `*_test.go` file.
5. No unnecessary new dependencies.

## Adding New Packages

1. Create the package directory at the repo root (or under `internal/` if private).
2. Add `doc.go` with a one-line description.
3. Follow `NewClient(host, opts...)` or `New(Config{})` consistently.
4. All public types and functions must be documented.
5. Include at least one test using `httptest.NewServer`.

## Dependencies

- Direct external dependencies are `github.com/ethereum/go-ethereum`, `github.com/coder/websocket`, `go.uber.org/atomic`, and `github.com/stretchr/testify` (tests).
- Adding new dependencies requires justification in the PR description.
- Prefer the standard library over third-party packages.

## Pull Request Checklist

- [ ] `go build -v ./...` passes
- [ ] `go test -v ./...` passes
- [ ] `go mod tidy` is clean (no unused imports, go.sum is up to date)
- [ ] All exported symbols have godoc comments
- [ ] New tests use `httptest.NewServer` (no live API)
- [ ] Followed existing code style (gofmt, functional options, shared scalars)
- [ ] PR description explains *what* and *why*

## Branch Naming

Use descriptive, kebab-case names:

```
feature/add-rfq-endpoint
fix/orderbook-pagination
refactor/auth-header-generation
```

## Commit Messages

Use conventional commits:

```
feat(clob): add GetRFQPrices endpoint
fix(data): handle negative string-encoded decimals
docs(gamma): add package examples to doc.go
```

Scope in parentheses should match the package name (`clob`, `data`, `gamma`, `relayer`, `bridge`, `shared`, `internal`).
