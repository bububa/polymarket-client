# L2 Authentication — Full Trading

L2 is required for trading and account endpoints: placing orders, canceling, balance/allowance refreshes, heartbeats, wallet-wide order queries, and Combinatorial RFQ maker operations.

## Setup

L2 requires **both** a wallet signer (`clob.ParsePrivateKey`) AND API credentials:

```go
signer, err := clob.ParsePrivateKey("your-hex-private-key")
if err != nil {
    panic(err)
}

client := clob.NewClient("",
    clob.WithCredentials(clob.Credentials{
        Key:        "api-key-from-create-api-key",
        Secret:     "api-secret-from-create-api-key",
        Passphrase: "api-passphrase-from-create-api-key",
    }),
    clob.WithSigner(signer),
    clob.WithChainID(clob.PolygonChainID),
)
```

## What Gets Signed

For each L2 request, the client generates HMAC-SHA256 headers:

- `POLY_ADDRESS` — wallet address from the signer
- `POLY_API_KEY` — API key
- `POLY_PASSPHRASE` — API passphrase
- `POLY_TIMESTAMP` — Unix timestamp in seconds
- `POLY_SIGNATURE` — URL-safe base64 HMAC-SHA256 over `timestamp + method + path + body`

(Note: `POLY_NONCE` is an L1 header and is **not** sent on L2 requests.)

## Readonly API Keys

For read-only wallet monitoring (such as `GetWalletOpenOrders` or `GetTrades`), you can alternatively configure `clob.WithReadonlyAPIKey("your-readonly-key", "0xYourAddress")`.

## Error Messages

| Error | Cause | Fix |
|---|---|---|
| `"polymarket: signer is required for authenticated request"` | `WithSigner` not set | Add `clob.WithSigner(signer)` |
| `"polymarket: api credentials are required for level 2 authenticated request"` | `WithCredentials` not set | Add `clob.WithCredentials(...)` |
| `"decode API secret: ..."` / `"invalid base64url secret: ..."` | Invalid base64 secret | Verify the secret from `CreateAPIKey` response |
