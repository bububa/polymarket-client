# relayer Package

Go client for the Polymarket Relayer API.

**Default Host:** `https://relayer-v2.polymarket.com`  
**Auth:** Relayer API key or Builder HMAC credentials

## Creating a Client

```go
client := relayer.New(relayer.Config{
    Credentials: &relayer.Credentials{
        APIKey:  "your-relayer-api-key",
        Address: "0xYourAddress",
    },
})
```

`SubmitTransaction` requires a nonempty `transactionID` and `state`. If the receipt is missing or malformed, the error wraps `relayer.ErrSubmissionUnknown`. Check recent transactions before retrying. The caller's prior output stays unchanged on failure.

`GetTransaction` accepts a single object or a list and requires exactly one match for the requested transaction ID. An empty list still returns `ErrTransactionNotFound`. `WaitTransaction` still returns on mined or confirmed transactions. For strict settlement, seed `AccountTransactionStatus.TransactionID` and optionally `TransactionHash` from submission, then call `WaitAccountTransaction(ctx, interval, &status)`. It requires a confirmed state and a 32-byte hash.

Session authorization and revocation require a transaction ID and an operation-specific status, including for custom relayers. Supplied transaction hashes must be 32-byte hex. A connection loss after writing the request or a truncated 2xx or 5xx submission receipt retains the transport error and wraps `ErrSubmissionUnknown`. An unusable receipt wraps `ErrSubmissionUnknown`. Check the registry and transaction before retrying. The default session submission timeout is five minutes. Custom HTTP clients and context deadlines remain in effect.

## Endpoints

| Method | Description |
|---|---|
| `SubmitTransaction` | Submit signed `SAFE`/`SAFE-CREATE`/`PROXY`/`WALLET`/`WALLET-CREATE` transaction (`POST /submit` — returns `TransactionID` and `State`; set `SafeSubmitTransactionArgs.SafeMultisend = relayer.SafeMultisendCallOnlyPolygon` for multi-call Directional Safe batches; use `WaitTransaction` to poll until mined/confirmed) |
| `DeploySafe` / `SafeCreateSubmitTransactionRequest` | Build and submit EIP-712 `CreateProxy` (`SAFE-CREATE`) Safe deployment transactions |
| `GetTransaction` / `WaitTransaction` | Get transaction by ID (`GET /transaction?id=...`; exposes `ProxyAddress`, returns `ErrTransactionNotFound` on `[]`) or poll until a terminal state |
| `GetRecentTransactions` | List recent transactions (`GET /transactions`) |
| `GetNonce` | Get next relayer nonce (`GET /nonce`) |
| `GetRelayPayload` | Get relayer address and nonce (`GET /relay-payload`; `SAFE`/`PROXY` builders prefer `/v1/account/transactions/params` with automatic fallback) |
| `IsDeployed` / `IsSafeDeployed` | Check whether a `SAFE` (default) or `WALLET` is deployed (`GET /deployed?address=...&type=...`) |
| `GetAPIKeys` | List relayer API keys (`GET /relayer/api/keys`) |
| `GetAccountTransactionParams` / `GetAccountTransaction` | Fetch deposit-wallet session-key tx params and track status |
| `AuthorizeSessionSigner` / `RevokeSessionSigner` | Submit signed deposit-wallet session-signer updates (with `Idempotency-Key`) |

## Authentication

Two auth modes are supported:

| Mode | Config | Headers |
|---|---|---|
| Relayer API key | `Credentials{APIKey, Address}` | `RELAYER_API_KEY`, `RELAYER_API_KEY_ADDRESS` |
| Builder API key | `BuilderCredentials{APIKey, Secret, Passphrase}` | `POLY_BUILDER_API_KEY`, `POLY_BUILDER_TIMESTAMP`, `POLY_BUILDER_PASSPHRASE`, `POLY_BUILDER_SIGNATURE` |

## Pre-Allocation Pattern

```go
var tx relayer.Transaction
tx.TransactionID = "tx-id"
err := client.GetTransaction(ctx, &tx)
fmt.Println(tx.TransactionHash, tx.ProxyAddress)

deployed := relayer.SafeDeployedResponse{Address: "0xDepositWallet"}
err = client.IsDeployed(ctx, &deployed, relayer.NonceTypeWallet)
```
