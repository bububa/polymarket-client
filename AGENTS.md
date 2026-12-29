# AGENTS.md — polymarket-client

Go SDK for Polymarket Predictions and Perps on Polygon. Library only — no binaries.

## Commands

```bash
go build -v ./...     # compile
go test -v ./...      # tests; no live API required
go mod tidy           # clean up go.mod
gofmt -w .            # format changed Go files
```

`go.mod` declares Go `1.26.0`. Use Go 1.26+ when developing locally.

For golden vector maintenance:

```bash
make
```

Golden-vector generation uses Python and the official `py-clob-client-v2` reference implementation. Do not require this for normal unit tests.

## Package Map

| Package              | Purpose                                                                                           | Auth Required        |
| -------------------- | ------------------------------------------------------------------------------------------------- | -------------------- |
| `clob/`              | CLOB v2 & Protocol V2 API — orders, markets, positions, session keys, CTF & V2 helpers            | Mixed (0–2, readonly)|
| `clob/ws/`           | WebSocket for live order book / order updates (incl. beta v2 endpoints & lifetime rotation)       | L2 for user channel  |
| `clob/ws/polybolt/`  | PolyBolt WebSocket for crypto/equity/TWAP reference prices, polymarket BBA, and esports series    | CLOB creds + CL key  |
| `combo/` & `combo/ws`| Combinatorial RFQ REST & authenticated quoter WebSocket                                           | L2 for maker writes  |
| `relayer/`           | Relayer API wire client — submit signed SAFE/PROXY/WALLET requests & session-key authorizations   | API key / Builder    |
| `data/`              | Read-only Data API v2 (22 `/v2/*` endpoints, cursor pagination, snake_case)                       | None                 |
| `gamma/`             | Read-only Gamma market-data API (markets, events, search, clarifications, tiers)                  | None                 |
| `bridge/`            | Bridge API (deposit/withdraw with `X-Builder-Code`, quotes, cursor-paginated status)              | None                 |
| `perps/`             | Perpetual futures REST — market data, accounts, proxy management, trading, funding, and Builder | Public / proxy credentials / signer |
| `perps/ws/`          | Perps WebSocket — public and private streams, and signed trading commands                        | Perps proxy credentials for private topics |
| `shared/`            | Shared scalar types (`String`, `Int`, `Float64`, `Time`)                                          | —                    |
| `internal/polyhttp/` | HTTP client with `AuthLevel` (`0=None`, `1=L1`, `2=L2`), structured `APIError` & `Retry-After`    | —                    |
| `internal/polyauth/` | EIP-712 signing, L1/L2 header generation, low-level hash signing                                  | —                    |

## WebSocket Reliability

`clob/ws` automatically reconnects on read failures when `WithAutoReconnect(true)` is active (the default) and replays stored subscriptions after reconnect.

Market/User channels use client text `PING` by default via `WithHeartbeatInterval`; server `PING`/`ping` frames are answered with text `pong`.

Optional stale detection is opt-in:

```go
client := ws.New(
    ws.WithStaleTimeout(2*time.Minute),
    ws.WithStaleCheckInterval(10*time.Second),
)
```

`WithStaleTimeout` forces reconnect when no WebSocket message is received for the configured duration. Any successfully read non-empty message, including heartbeat messages, refreshes the stale timer. Keep it disabled by default because quiet subscriptions can legitimately have long gaps.

For CLOB WebSocket v2 beta endpoints (`/beta/ws/market`, `/beta/ws/user`) and proactive rotation ahead of the 24-hour connection lifetime limit, configure `ws.WithBetaEndpoint(true)`, `ws.WithMarketLevel(level)`, and `ws.WithMaxConnectionLifetime(23 * time.Hour)`.

For reference prices (`price.crypto`, `price.equity`, `price.crypto.twap`, `price.equity.twap`), use `clob/ws/polybolt` (`wss://ws-live-v2.polymarket.com/ws`). Legacy `clob/ws/rtds` has been deleted. PolyBolt uses server-side WebSocket pings (no client text `PING` loop), requires CLOB credentials (plus `ChainlinkAPIKey` for Chainlink/TWAP feeds), requires explicit `provider` on every price filter, and enforces close-code reconnect semantics (`4003` jittered reconnect, `4008`/`4001`/`1008` stop).

## Client Construction Pattern

`clob` and `combo` use `NewClient(host, opts...)` with functional options; `data`, `gamma`, `bridge`, `relayer`, and `clob/ws/polybolt` use `New(Config{})`; `clob/ws` and `combo/ws` use `New(opts...)`:

```go
// Minimal read-only CLOB client:
client := clob.NewClient("") // defaults to CLOB v2 host

// Data / Gamma clients:
dataClient := data.New(data.Config{})
gammaClient := gamma.New(gamma.Config{})

// Trading client:
signer, err := clob.ParsePrivateKey("0x...")
if err != nil {
    panic(err)
}

client := clob.NewClient("",
    clob.WithCredentials(clob.Credentials{
        Key:        "your-api-key",
        Secret:     "your-api-secret",
        Passphrase: "your-api-passphrase",
    }),
    clob.WithSigner(signer),
    clob.WithChainID(clob.PolygonChainID), // 137
)
```

Avoid importing `internal/polyauth` from README or external examples. Use exported `clob.ParsePrivateKey` or exported package-level helpers.

## Auth Levels

- **AuthNone (0)** — public endpoints such as market data, order book, prices.
- **AuthL1 (1)** — EIP-712 signed L1 headers, for example `CreateAPIKey` / `DeriveAPIKey`.
- **AuthL2 (2)** — requires both `Signer` and `Credentials` (API key, secret, passphrase). Used for order/trade/account endpoints.

L2 auth without credentials returns:

```text
polymarket: api credentials are required for level 2 authenticated request
```

Perps uses `perps.New(Config{})` and `perps/ws.New(opts...)`. Perps proxy credentials authorize private reads and subscriptions; the signer required for a write depends on the operation. See the [Perps account guide](docs/perps-account.md) and [trading guide](docs/perps-trading.md).

## Signature Types and Wallet Modes

CLOB v2 order signing supports these signature types:

| Signature type            | Value | Meaning                    |
| ------------------------- | ----: | -------------------------- |
| `SignatureTypeEOA`        |   `0` | Direct EOA signing         |
| `SignatureTypeProxy`      |   `1` | Polymarket proxy wallet    |
| `SignatureTypeGnosisSafe` |   `2` | Safe wallet                |
| `SignatureTypePoly1271`   |   `3` | Deposit wallet / POLY_1271 |

### Deposit wallet / POLY_1271

Deposit-wallet orders are not ordinary EOA order signatures. They use an ERC-7739 wrapped `POLY_1271` signature.

Required order shape:

```text
signatureType = 3
maker = deposit wallet address
signer = deposit wallet address
cryptographic signer = owner/session signer
```

High-level `OrderBuilder` supports this path when `SignatureTypePoly1271` is set and `Maker` is the deposit wallet address:

```go
sigType := clob.SignatureTypePoly1271

var order clob.SignedOrder
err := builder.BuildOrder(&clob.OrderArgsV2{
    TokenID:       tokenID,
    Price:         "0.42",
    Size:          "10",
    Side:          clob.Buy,
    SignatureType: &sigType,
    Maker:         depositWallet.Hex(),
}, &clob.CreateOrderOptions{TickSize: "0.01"}, &order)
```

`SignOrder` also dispatches to the deposit-wallet signing path when `SignatureTypePoly1271` is present. Do not route deposit-wallet orders through the legacy EOA/SAFE/PROXY signing assumptions.

### Protocol V2 (Exchange V3 / Domain `"3"`) and Session Keys

Protocol V2 markets (`gamma.Market.Version == "v2"`, using `PositionIDs` instead of `ClobTokenIDs`) settle through `ExchangeV3` (`Contracts(chainID).ExchangeV3`) with EIP-712 domain version `"3"`. Pass `clob.WithSignOrderProtocolV2(true)` (or `clob.WithSignOrderDomainVersion("3")`) to `SignOrder`, or set `CreateOrderOptions{ProtocolV2: true}` in `OrderBuilder` (`OrderBuilder.GetMarketOptions` also auto-detects V2 position IDs via `clob.IsV2PositionID`).

When signing orders with a Deposit Wallet session signer, pass `clob.WithSignOrderSessionSigner(true)` (or wrap with `clob.WrapSessionSignerOrderSignature`) to apply the ERC-6492 suffix (`0x6492...6492`). Authorize/revoke session signers via `client.AuthorizeSessionSigner` / `client.RevokeSessionSigner` and query active session signers via `client.GetSessionSigners`.

For Protocol V2 position operations (pUSD/PositionManager approvals — pass `clob.MaxApprovalAmount()` for the Dec 29, 2026 `MAX_UINT256` pUSD allowance rule — `Router.split`/`merge`/`redeem`, `V2PositionBalance`, `V2GetPayout`), use the helpers in `clob/v2_positions.go`. Validate V2 `bytes31` condition IDs with `NormalizeV2ConditionID`. For Protocol V2 NegRisk operations (`Router.convert`, `horizontalSplit`, `horizontalMerge`), use the helpers in `clob/v2_neg_risk.go` (`NormalizeV2NegRiskEventID` / `ParseV2NegRiskConditionID`). For Protocol V2 Directional range-event operations (`Router.splitDirectional`, `mergeDirectional`), use `clob/v2_directional.go` (`NormalizeV2DirectionalEventID`, `ParseV2DirectionalConditionID`, `IsV2DirectionalConditionID`) and `combo.CollateralReturnClient` (`PlanDirectional`, `PlanDirectionalSplit`, `SubmitDirectional`).

## Balance / Allowance

`UpdateBalanceAllowance` is a `GET /balance-allowance/update` endpoint with query parameters and uses `BalanceAllowanceResponse`. `BalanceAllowanceParams.SignatureType` does **not** use `omitempty`, so explicit EOA (`0`) is always transmitted.

For deposit wallet collateral refresh:

```go
var out clob.BalanceAllowanceResponse

err := client.UpdateBalanceAllowance(ctx, &clob.BalanceAllowanceParams{
    AssetType:     clob.AssetCollateral,
    SignatureType: clob.SignatureTypePoly1271,
}, &out)
```

For conditional tokens (v1 CTF uses `AssetConditional`, Protocol V2 uses `AssetConditionalV2`):

```go
err := client.UpdateBalanceAllowance(ctx, &clob.BalanceAllowanceParams{
    AssetType:     clob.AssetConditionalV2, // or clob.AssetConditional for v1 CTF
    TokenID:       positionID,
    SignatureType: clob.SignatureTypePoly1271,
}, &out)
```

Keep `SignatureType` as a value field, not a pointer, unless the public API is intentionally changed.

## Relayer and Deposit Wallets

`relayer/` owns the wire types and raw `/submit` / `/nonce` API interaction. Chain-aware contract defaults belong in `clob/contracts.go`.

Do not hard-code deposit-wallet factory addresses in `relayer/`. Use `Contracts(chainID).DepositWalletFactory` from the `clob` package.

Current relayer transaction types:

```text
PROXY
SAFE
SAFE-CREATE
WALLET-CREATE
WALLET
```

`DeriveDepositWalletAddress` defaults to ERC-1967 Beacon derivation (`DeriveBeaconDepositWalletAddress`). Use `DeriveUupsDepositWalletAddress` for legacy UUPS wallets, or `client.ResolveDepositWalletAddress(ctx, owner)` to auto-detect on-chain via factory `beacon()`. For session-signer `WALLET` batches, set `SessionSigner: true` on `DepositWalletBatchArgs` / `DepositWalletCTFArgs` to wrap the batch signature in ERC-6492; nonce lookup prefers `/v1/account/transactions/params`.

`SubmitTransactionRequest.SignatureParams` should be a pointer:

```go
SignatureParams *relayer.SignatureParams `json:"signatureParams,omitempty"`
```

This is important because `WALLET-CREATE` and `WALLET` requests must omit `signatureParams`.

### Deploy a deposit wallet

Use the CLOB wrapper so the factory comes from `Contracts(chainID)`:

```go
var out relayer.SubmitTransactionResponse

err := client.DeployDepositWallet(ctx, &out)
```

### Generic deposit-wallet batch

For non-CTF wallet actions, use the deposit-wallet batch helper:

```go
var out relayer.SubmitTransactionResponse

err := client.DepositWalletBatch(ctx, &clob.DepositWalletBatchArgs{
    DepositWallet: depositWallet.Hex(),
    Deadline:      strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
    Calls: []relayer.DepositWalletCall{
        {
            Target: someContract.Hex(),
            Value:  "0",
            Data:   "0x...",
        },
    },
}, &out)
```

For CTF split / merge / redeem, prefer the CTF convenience methods below instead of manually building a generic batch.

## CTF Helpers

The CTF helpers have three execution modes:

| Mode                        | API                                                                                                                                                                     |
| --------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Direct RPC transaction      | `SplitPosition`, `MergePositions`, `RedeemPositions`, `RedeemNegRisk`, `ConvertPositions`                                                                               |
| Legacy relayer SAFE/PROXY   | `SplitPositionRelayer`, `MergePositionsRelayer`, `RedeemPositionsRelayer`, `RedeemNegRiskRelayer`, `ConvertPositionsRelayer`                                             |
| Deposit wallet WALLET batch | `SplitPositionWithDepositWallet`, `MergePositionsWithDepositWallet`, `RedeemPositionsWithDepositWallet`, `RedeemNegRiskWithDepositWallet`, `ConvertPositionsWithDepositWallet` |

### Prefer convenience methods for deposit-wallet CTF operations

```go
contracts, err := clob.Contracts(clob.PolygonChainID)
if err != nil {
    panic(err)
}

var out relayer.SubmitTransactionResponse

err = client.SplitPositionWithDepositWallet(ctx,
    &clob.SplitPositionRequest{
        CollateralToken:    contracts.Collateral,
        ParentCollectionID: common.Hash{},
        ConditionID:        conditionID,
        Partition:          clob.BinaryPartition(),
        Amount:             big.NewInt(1_000_000),
    },
    &clob.DepositWalletCTFArgs{
        DepositWallet: depositWallet.Hex(),
        Deadline:      strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
    },
    &out,
)
```

Merge:

```go
err = client.MergePositionsWithDepositWallet(ctx,
    &clob.MergePositionsRequest{
        CollateralToken:    contracts.Collateral,
        ParentCollectionID: common.Hash{},
        ConditionID:        conditionID,
        Partition:          clob.BinaryPartition(),
        Amount:             big.NewInt(1_000_000),
    },
    &clob.DepositWalletCTFArgs{
        DepositWallet: depositWallet.Hex(),
        Deadline:      strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
    },
    &out,
)
```

Redeem resolved positions:

```go
err = client.RedeemPositionsWithDepositWallet(ctx,
    &clob.RedeemPositionsRequest{
        CollateralToken:    contracts.Collateral,
        ParentCollectionID: common.Hash{},
        ConditionID:        conditionID,
        IndexSets:          clob.BinaryPartition(),
    },
    &clob.DepositWalletCTFArgs{
        DepositWallet: depositWallet.Hex(),
        Deadline:      strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
    },
    &out,
)
```

Neg-risk redeem:

```go
err = client.RedeemNegRiskWithDepositWallet(ctx,
    &clob.RedeemNegRiskRequest{
        ConditionID: conditionID,
    },
    &clob.DepositWalletCTFArgs{
        DepositWallet: depositWallet.Hex(),
        Deadline:      strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
    },
    &out,
)
```

### API boundary

Keep these entry points separate:

```text
BuildCTFRelayerRequest / SubmitCTFRelayerTransaction
  SAFE / PROXY only

CTFDepositWalletTransactionRequest / SubmitCTFDepositWalletTransaction
  deposit-wallet WALLET only
```

Do not add `WALLET` support to `CTFRelayerArgs`. If a user tries `NonceTypeWallet` or `NonceTypeWalletCreate` on the legacy CTF relayer path, return a clear error directing them to the deposit-wallet CTF API.

### CTF validation

CTF transaction builders must validate inputs before ABI packing. Never let invalid requests reach `abi.Pack` and trigger reflect panics.

Validate at least:

```text
out != nil
collateral token required where applicable
condition id required
partition / indexSets / amounts non-empty
amounts non-nil and positive
```

## OrderBuilder

Use `OrderBuilder` for trading whenever possible. It handles price conversion, tick-size validation, default signature type resolution, and signing.

```go
b := clob.NewOrderBuilder(client)

var resp clob.PostOrderResponse
err := b.CreateAndPostOrderForToken(ctx, &clob.OrderArgsV2{
    TokenID: "token-id",
    Price:   "0.50",
    Size:    "10.0",
    Side:    clob.Buy,
}, clob.GTC, nil, &resp)
```

Manual advanced build:

```go
args := &clob.OrderArgsV2{
    TokenID: "token-id",
    Price:   "0.50",
    Size:    "10.0",
    Side:    clob.Buy,
}
opts := &clob.CreateOrderOptions{TickSize: "0.01", NegRisk: false}

var order clob.SignedOrder
err := b.BuildOrder(args, opts, &order)
```

Market order semantics:

```text
BUY  market order Amount = USDC to spend
SELL market order Amount = shares to sell
```

The Go market-order amount calculation intentionally may diverge from `py-clob-client-v2` where tests document that divergence. Do not blindly change `computeMarketOrderAmounts` just to match Python without checking the intended Go semantics.

## Pagination

CLOB pagination uses `clob.Page[T]` (`shared.Page[T]`) with top-level `next_cursor` and `limit`, while Data API v2 uses `data.Page[T]` with nested `Pagination{Limit, HasMore, NextCursor}`.

`GetOpenOrdersPage` returns one page. Legacy `GetOpenOrders` should be treated as current-page convenience behavior only if documented that way in code comments.

## Key Dependencies

- `github.com/ethereum/go-ethereum` — EIP-712 signing, hash signing, Polygon RPC, ABI encoding.
- `github.com/coder/websocket` — WebSocket transport for `clob/ws`, `clob/ws/polybolt`, and `combo/ws`.
- `go.uber.org/atomic` — atomic state management in WebSocket clients.
- No code generation.
- No migrations.
- No binaries.

## Tests

Run all tests offline:

```bash
go test -v ./...
```

Important test areas:

| Area                               | Files / coverage                                                                                              |
| ---------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| HTTP Errors & Retry-After          | `internal/polyhttp/client_test.go`                                                                            |
| Auth                               | `clob/auth_test.go`                                                                                           |
| Client endpoints and flexible JSON | `clob/client_test.go`, `clob/client_v2_test.go`, `shared/flex_test.go`                                        |
| Order building and signing         | `clob/order_builder_test.go`, `clob/sign_order_test.go`, golden vector tests                                  |
| Protocol V2 & Session Keys         | `clob/v2_positions_test.go`, `clob/session_keys_test.go`, `relayer/session_keys_test.go`                      |
| Deposit wallet order signing       | `clob/deposit_wallet_signing_test.go`                                                                         |
| Deposit wallet relayer / CTF       | `clob/deposit_wallet*_test.go`, `relayer/types_test.go`, `relayer/deposit_wallet_test.go`                     |
| CTF calldata and safety            | `clob/ctf*_test.go`                                                                                           |
| Relayer, Combo, Bridge             | `relayer/client_test.go`, `relayer/proxy_test.go`, `relayer/safe_test.go`, `combo/client_test.go`, `bridge/client_test.go` |
| Data API v2 & Gamma                | `data/client_test.go`, `data/combo_test.go`, `gamma/client_test.go`                                           |
| WebSocket & PolyBolt               | `clob/ws/client_test.go`, `clob/ws/polybolt/client_test.go`                                                   |

All unit tests should use mocks or `httptest.NewServer`; do not require live Polymarket APIs or live RPC for normal CI.

## Golden Vectors

Golden vectors live under:

```text
testdata/golden/py-clob-client-v2/
```

They are generated from the official `py-clob-client-v2` reference implementation.

Use them for:

```text
CLOB v2 order signatures
SAFE / PROXY relayer signing
POLY_1271 deposit-wallet order signatures
```

Deposit-wallet WALLET batch signing should also get a golden vector if an official reference generator is available. Until then, tests only prove local structure and signing stability, not byte-for-byte parity with an official SDK.

## Conventions

- JSON serialization uses shared scalar types to handle Polymarket's string-encoded decimals.
- URL query parameters use explicit typed `toQuery()` / `appendQuery()` / `values()` helpers (no runtime `reflect` in hot paths).
- Direct non-trivial struct request/filter/args parameters take pointers (`*T`), and struct/Page responses accept caller-provided `out *T` pre-allocation with `ErrNilOutput` pre-checks before network I/O; collection returns (`([]T, error)`, `(map[K]V, error)`) and ergonomic constructors/variadics stay idiomatic.
- All HTTP packages (`clob`, `data`, `gamma`, `bridge`, `relayer`, `combo`) share `internal/polyhttp.Client` with bounded 32 MiB default response reads and `WriteHeaders` zero-map-alloc auth writers.
- Do not export or recommend imports from `internal/` packages in docs or examples.
- Keep chain-specific contract addresses in `clob/contracts.go`.
- Keep relayer wire schema in `relayer/types.go`.
- Prefer CTF deposit-wallet convenience methods over raw generic batch examples.
- Avoid changing public API shapes from values to pointers unless the semantic difference matters.
- Every public package should have a `doc.go` with a one-line description.

## Release

GoReleaser is configured with `builds: skip: true`. Tagging a release creates versioned module archives only.
