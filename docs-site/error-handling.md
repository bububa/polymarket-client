# Error Handling, Rate Limiting, and Retry Strategy

This SDK does **not** include built-in retry logic. Each call returns a standard Go `error`. Most packages default to `polyhttp.NewDefaultHTTPClient()` (**15-second** timeout), while `combo.NewBuilderRFQClient` defaults to **35s** and `combo.NewCollateralReturnClient` defaults to **2m**. Override the HTTP client via `WithHTTPClient` (`clob`, `combo`) or `Config{HTTPClient: ...}` (`data`, `gamma`, `bridge`, `relayer`, `combo.BuilderRFQConfig`, `combo.CollateralReturnConfig`).

## The `APIError` Type

Non-2xx HTTP responses across `clob`, `data`, `gamma`, `bridge`, `relayer`, and `combo` return `*clob.APIError` (an alias of `*polyhttp.APIError`):

```go
var apiErr *clob.APIError
if errors.As(err, &apiErr) {
    fmt.Printf("status: %d, code: %s\n", apiErr.StatusCode, apiErr.Code)
    fmt.Printf("message: %s, retryable: %v\n", apiErr.Message, apiErr.Retryable)
    fmt.Printf("trace_id: %s, retry_after: %s\n", apiErr.TraceID, apiErr.RetryAfter)
    fmt.Printf("raw body: %s\n", apiErr.Body)
}
```

When a `/v1/heartbeats` request fails due to a stale `heartbeat_id`, `apiErr.ExpectedHeartbeatID` carries the server's expected ID. For non-400 JSON error responses that omit `code` but return a pure lower-case or upper-case `snake_case` `error` identifier (e.g. `403 {"error":"NOT_ALLOWED"}`), `NewAPIError` automatically promotes that identifier to `apiErr.Code`.

## Order placement

Check the returned Go error before reading the output. For a valid receipt, `resp.IsAccepted()` reports acceptance and `resp.ErrorCode()` returns a [typed placement code](./api/clob.md#order-rejection-codes). Keep `resp.ErrorMsg` for diagnostics. A missing message alone cannot establish acceptance. For a successful batch call, inspect each item separately.

## Sentinel Errors

- `clob.ErrOrderResultUnknown` indicates an unusable placement receipt. Reconcile the affected orders before retrying.

- `clob.ErrOrderNotFound`: returned by `clob.Client.GetOrder` when the server responds with HTTP `200 null`.
- `data.ErrNotFound`: returned by `data.Client.GetUserStats` and `data.Client.GetUserLeaderboardRank` when the server responds with `{"data":null}`.
- `polybolt.ErrEmptyPayload`: returned by `(*Envelope).DecodeBestBidAsk` and `(*Envelope).DecodeEsportsSeries` on cold-token `[]` or `null` snapshots.
- `relayer.ErrTransactionNotFound`: wrapped by `relayer.Client.GetTransaction` when `/transaction` returns `[]` (`relayer.Client.WaitTransaction` automatically continues polling on this error).
- `ErrNilOutput`: exported by `clob`, `data`, `gamma`, `bridge`, `relayer`, `combo`, `combo/ws`, and `clob/ws/polybolt` when a caller passes a `nil` output pointer (validated before HTTP I/O).
- `combo/ws.ErrSessionClosed`: returned when an operation is attempted on a closed `combo/ws.Session`.

## Handle Status Codes by Category

```go
var apiErr *clob.APIError
if errors.As(err, &apiErr) {
    switch apiErr.StatusCode {
    case 429:
        // rate limited — honor apiErr.RetryAfterSeconds / apiErr.RetryAfter
    case 401, 403:
        // credentials invalid — re-authenticate
    case 500, 502, 503:
        // server error — retry with exponential backoff
    case 400:
        // bad request — check input (see apiErr.Parameter / apiErr.Code), do NOT retry
    }
}
```

## Customizing HTTP Timeouts

```go
client := clob.NewClient("",
    clob.WithHTTPClient(&http.Client{Timeout: 30 * time.Second}),
    clob.WithCredentials(creds),
    clob.WithSigner(signer),
    clob.WithChainID(clob.PolygonChainID),
)
```

## Rate Limits & Retry-After

Use `client.GetRateLimitTier(ctx, &tier)` (L2) to inspect your active API rate-limit tier (including `tier.RateLimitMultiplier` and `tier.EffectiveLimits`), or register `clob.WithRateLimitHandler(func(info *clob.RateLimitInfo) { ... })` to observe `Poly-RateLimit-Remaining`, `Poly-RateLimit-Reset`, `Poly-RateLimit-Tier`, and `Poly-RateLimit-Warning` headers on every CLOB response. On `429 Too Many Requests`, honor `apiErr.RetryAfter` (parsed automatically from HTTP `Retry-After` headers in seconds or HTTP-date format).

## Example

```go
func main() {
    client := clob.NewClient("",
        clob.WithHTTPClient(&http.Client{Timeout: 15 * time.Second}),
    )

    ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
    defer cancel()

    book := clob.OrderBookSummary{AssetID: clob.String("12345")}
    if err := client.GetOrderBook(ctx, &book); err != nil {
        var apiErr *clob.APIError
        if errors.As(err, &apiErr) && apiErr.StatusCode == 429 && apiErr.RetryAfter > 0 {
            time.Sleep(apiErr.RetryAfter)
        }
        panic(err)
    }
    if bestBid, ok := book.BestBid(); ok {
        fmt.Println("best bid:", bestBid.Price)
    }
}
```
