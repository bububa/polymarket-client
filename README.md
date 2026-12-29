# polymarket-client

[![Go Reference](https://pkg.go.dev/badge/github.com/bububa/polymarket-client.svg)](https://pkg.go.dev/github.com/bububa/polymarket-client)
[![GitHub Release](https://img.shields.io/github/v/release/bububa/polymarket-client)](https://github.com/bububa/polymarket-client/releases/latest)
[![CI](https://github.com/bububa/polymarket-client/actions/workflows/go.yml/badge.svg)](https://github.com/bububa/polymarket-client/actions/workflows/go.yml)

> Go SDK for [Polymarket](https://polymarket.com) — the decentralized prediction market platform on Polygon.

![banner](./docs/assets/banner.png)

[Predictions migration notes](./docs/predictions-migration-2026-12-27.md) cover the breaking changes from v1.4.0. Fee schedules now come from `gamma.Market.FeeSchedule` or `clob.ClobMarketInfo.FeeDetails`. Track stream continuity with `Sequence()` and poll Relayer transactions by `TransactionID`.

## Features

- **CLOB v2 & Protocol V2** — market data, Exchange V3 domain `"3"` signing, V2 positions, order management, wallet-wide order queries/cancels, session keys, rewards, builder APIs
- **WebSocket & PolyBolt support** — `clob/ws` (live order book, beta v2 endpoints, `level`, 24h proactive lifetime rotation, stale detection) and `clob/ws/polybolt` (authenticated crypto/equity/TWAP prices, `market_status`, close-code-aware reconnect)
- **Three-tier auth + readonly keys** — public (no auth), L1 (EIP-712 signatures), L2 (API key + passphrase + HMAC), plus readonly API key support
- **Predictions APIs** — CLOB, Data API v2 (all 22 `/v2/*` endpoints), Gamma, Combos RFQ, Relayer, Bridge
- **Perps** — [market data](./docs/perps-market-data.md), [credentials and account reads](./docs/perps-account.md), [HTTP and WebSocket trading](./docs/perps-trading.md), and [funding, Builder, competitions, and BLP](./docs/perps-stage4.md)
- **Deposit wallet & Session Keys** — `POLY_1271` & ERC-6492 session-signer order signing, `GET /balance-allowance/update` (`CONDITIONAL-V2`), `WALLET-CREATE`, `WALLET` batch requests, session-signer authorization/revocation, CTF & Protocol V2 helpers
- **CTF transaction helpers** — direct RPC, SAFE/PROXY relayer, and deposit-wallet WALLET execution paths
- **Zero live dependencies in tests** — most tests use `httptest.NewServer` and generated golden vectors; no live Polymarket calls are required
- **Ethereum signing support** — EIP-712, relayer, Safe/proxy, and ERC-7739-style deposit wallet order signatures

## Installation

```bash
go get github.com/bububa/polymarket-client
```

Requires **Go 1.26+**.

## Quick Start

### Read-Only (No Auth Required)

```go
package main

import (
    "context"
    "fmt"

    "github.com/bububa/polymarket-client/clob"
)

func main() {
    client := clob.NewClient("") // defaults to CLOB v2 host

    // Fetch market data (NegRisk is *bool so omitted fields are distinguishable from false)
    marketInfo := clob.ClobMarketInfo{ConditionID: "0xabc123"}
    if err := client.GetClobMarketInfo(context.Background(), &marketInfo); err != nil {
        panic(err)
    }
    negRisk := marketInfo.NegRisk != nil && *marketInfo.NegRisk
    fmt.Printf("Market: %s (version=%s, negRisk=%v)\n", marketInfo.ConditionID, marketInfo.Version, negRisk)

    // Get order book (out must have AssetID set)
    // Use BestBid() / BestAsk() instead of Bids[0] / Asks[0], because CLOB orderbooks
    // are not guaranteed to place the best price at index 0.
    book := clob.OrderBookSummary{AssetID: clob.String("token-id-here")}
    if err := client.GetOrderBook(context.Background(), &book); err != nil {
        panic(err)
    }
    if bestBid, ok := book.BestBid(); ok {
        fmt.Printf("Best bid: %v\n", bestBid.Price)
    }
    if bestAsk, ok := book.BestAsk(); ok {
        fmt.Printf("Best ask: %v\n", bestAsk.Price)
    }
}
```

### Trading (L2 Authentication Required)

The easiest way to trade is using the `OrderBuilder`, which handles price
conversion, tick-size validation, and market option lookups automatically:

```go
package main

import (
    "context"
    "fmt"

    "github.com/bububa/polymarket-client/clob"
)

func main() {
    signer, err := clob.ParsePrivateKey("your-private-key-hex")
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

    b := clob.NewOrderBuilder(client)

    // Place a limit order (auto-fetches tickSize and negRisk)
    var resp clob.PostOrderResponse
    err = b.CreateAndPostOrderForToken(context.Background(), &clob.OrderArgsV2{
        TokenID: "your-token-id",
        Price:   "0.50",   // price per share
        Size:    "10.0",   // number of shares
        Side:    clob.Buy,
    }, clob.GTC, nil, &resp)
    if err != nil {
        panic(err)
    }
    if !resp.IsAccepted() {
        fmt.Printf("Order rejected (%s) %s\n", resp.ErrorCode(), resp.ErrorMsg)
        return
    }
    fmt.Printf("Order placed %s\n", resp.OrderID)
}
```

For advanced use cases (pre-fetched market options, custom tick-size handling):

```go
b := clob.NewOrderBuilder(client)

// Advanced: manually supply tickSize and negRisk
args := &clob.OrderArgsV2{
    TokenID: "your-token-id",
    Price:   "0.50",
    Size:    "10.0",
    Side:    clob.Buy,
}
opts := &clob.CreateOrderOptions{TickSize: "0.01", NegRisk: false}

var order clob.SignedOrder
if err := b.BuildOrder(args, opts, &order); err != nil {
    panic(err)
}

// Submit the same signed order after checking its exchange approval.
if err := client.CheckOrderApproval(ctx, &order, opts); err != nil {
    return err
}
var resp clob.PostOrderResponse
err := client.PostOrder(ctx, &clob.PostOrderRequest{
    Owner: client.Credentials().Key,
    Order: order,
    OrderType: clob.GTC,
}, &resp)
```

> **Note**: `OrderBuilder` only constructs, validates, signs, and optionally
> submits orders. It does **not** check balance, allowance, or reserved
> open-order capacity. The caller is responsible for ensuring sufficient
> funds before posting.

### Read placement results

Always check the returned error before inspecting a receipt. If `errors.Is(err, clob.ErrInvalidOrderDetails)`, keep the accepted receipt and reconcile its fills before taking further action. A negative amount or blank trade ID does not reverse acceptance. If `errors.Is(err, clob.ErrOrderResultUnknown)`, reconcile affected orders before retrying. When response and request counts match, valid receipts keep their indices even if another element is invalid. If counts differ, results are in server order only. Reconcile every order before retrying. For a valid receipt use `resp.IsAccepted()` to distinguish an accepted order from a placement rejection.

`resp.ErrorCode()` classifies single and batch receipts without changing their JSON fields. It returns `clob.OrderErrorNone` for accepted orders and `clob.OrderErrorUnknown` for unrecognized rejections. Use the [typed rejection codes](docs-site/api/clob.md#order-rejection-codes) for branching. `resp.ErrorMsg` is a plain string containing the venue's text. It may be empty for a canceled or unmatched order. JSON exports include `errorMsg` even when empty. Acceptance requires the exact lowercase placement status and an empty message. Reconcile a connection loss after writing the request before retrying.

`MakingAmount` and `TakingAmount` are optional `*clob.Decimal` values. The alias points to `shared.Decimal`, which embeds `decimal.Decimal` and writes exact values as JSON strings in wire units. Check for `nil` before using them. A supplied empty string counts as zero. For six-decimal fixed-point values, `resp.MakingAmount.Shift(-6)` converts to display units. Read `OpenOrder.SizeMatched` for cumulative fills. Order queries return `Price`, `OriginalSize` and `SizeMatched` as exact `clob.Decimal` values. CLOB `Trade` and user-channel `TradeEvent` use the same type for price and size, as do `MakerOrder.Price` and `MakerOrder.MatchedAmount`. Compare them using `Equal` or `Cmp` on the embedded decimal. See the [migration notes](docs/predictions-migration-2026-12-27.md) for nullable market fields.

`hashes, err := client.WaitForOrderFillSettlement(ctx, &resp)` waits only for trade IDs in the placement receipt. It recognizes both `TRADE_STATUS_CONFIRMED` and `CONFIRMED`, skips failed fills, returns `clob.ErrOrderFillsFailed` when all fail and defaults to a 30-second timeout if the context has no deadline. A timeout leaves the placement unchanged.

### Check approvals before posting

Structured Protocol V2 IDs automatically select ExchangeV3 and domain `"3"` for both order builders, `SignOrder` and `SignDepositWalletOrder`. Set `NegRisk` for V1 negative-risk markets. For a session key, configure `clob.WithSessionWallet(wallet)` with the trusted deposit wallet address from your account configuration. This enables session signing and binds the wallet for order signing, single and batch submission, wallet batch signing and approval checks. Use an owner client for `GetSessionSigners`. Owner checks use the signer's EOA, proxy, Safe or derived Beacon/UUPS wallet.

Market SELL orders round shares down to two decimal places and use the tick's proceeds precision to protect the price floor. At tick `0.0025`, selling `1.01` shares at `0.3725` requests exactly `0.376225`. A manually omitted tick keeps four-decimal upward rounding. Automatic helpers require valid tick and applicable NegRisk responses.

Use the same market options for signing and checking. `CheckOrderApproval` reads the authenticated account's cached allowances. It never increases an allowance, sends a transaction or checks available funds. The BUY check applies the maximum pUSD allowance rule announced for December 29, 2026. SELL checks the position operator for the selected exchange.

```go
var order clob.SignedOrder
if err := b.BuildOrder(args, opts, &order); err != nil {
    return err
}
if err := client.CheckOrderApproval(ctx, &order, opts); err != nil {
    var approval *clob.OrderApprovalError
    if errors.As(err, &approval) {
        log.Printf("check %s approval for %s (reported amount %q)",
            approval.AssetType, approval.Spender.Hex(), approval.Amount)
    }
    return err
}
```

After an independent approval or revocation, call `UpdateBalanceAllowance` and handle errors before checking again. An empty successful refresh carries no balance information.

### Using Other APIs

```go
// Data API v2 — positions, trades, activity, PnL, prices history (no auth)
import "github.com/bububa/polymarket-client/data"

dataClient := data.New(data.Config{})
var positionsPage data.Page[data.Position]
_ = dataClient.GetPositions(ctx, &data.PositionParams{User: "0x...", Limit: 50}, &positionsPage)

// Gamma API — events, markets search, clarifications, tiers (no auth)
import "github.com/bububa/polymarket-client/gamma"

gammaClient := gamma.New(gamma.Config{})
var announcements gamma.MarketNotificationsPage
_ = gammaClient.ListMarketNotifications(ctx, &gamma.MarketNotificationParams{Limit: 20}, &announcements)
var eventPage gamma.EventKeysetPage
_ = gammaClient.ListEventsKeyset(ctx, &gamma.EventKeysetParams{Limit: 100}, &eventPage)
var marketPage gamma.MarketKeysetPage
_ = gammaClient.ListMarketsKeyset(ctx, &gamma.MarketKeysetParams{Limit: 100}, &marketPage)
eventTags, _ := gammaClient.GetEventTags(ctx, 123)
marketTags, _ := gammaClient.GetMarketTags(ctx, 456)

// Relayer API — submit signed transactions (Relayer API key or Builder credentials)
import "github.com/bububa/polymarket-client/relayer"

relayerClient := relayer.New(relayer.Config{
    Credentials: &relayer.Credentials{
        APIKey:  "...",
        Address: "0x...",
    },
})

// Bridge API — deposit, withdraw, cursor-paginated status (optional X-Builder-Code)
import "github.com/bububa/polymarket-client/bridge"

bridgeClient := bridge.New(bridge.Config{
    BuilderCode: "0x00000000000000000000000000000000000000000000000000000000abcd1234",
})
var assets bridge.SupportedAssetsResponse
_ = bridgeClient.GetSupportedAssets(ctx, &assets)
```

### Deposit Wallet Relayer Examples

Deposit wallets use the relayer `WALLET-CREATE` and `WALLET` flows. The CLOB package provides chain-aware wrappers so callers do not need to hard-code the Polygon deposit wallet factory.

Deploy a deterministic deposit wallet:

```go
client := clob.NewClient("",
    clob.WithSigner(signer),
    clob.WithChainID(clob.PolygonChainID),
    clob.WithRelayerClient(relayer.New(relayer.Config{
        Credentials: &relayer.Credentials{
            APIKey:  "relayer-api-key",
            Address: signer.Address().Hex(),
        },
    })),
)

var deployResp relayer.SubmitTransactionResponse
if err := client.DeployDepositWallet(ctx, &deployResp); err != nil {
    panic(err)
}
fmt.Println("relayer tx:", deployResp.TransactionID)
```

For CTF operations, prefer the high-level convenience methods instead of manually building a generic `WALLET` batch. They build the CTF calldata, wrap it in a deposit-wallet `WALLET` request, sign it, and submit it through the configured relayer:

```go
contracts, err := clob.Contracts(clob.PolygonChainID)
if err != nil {
    panic(err)
}

var resp relayer.SubmitTransactionResponse
err = client.SplitPositionWithDepositWallet(ctx, &clob.SplitPositionRequest{
    CollateralToken:    contracts.Collateral,
    ParentCollectionID: common.Hash{},
    ConditionID:        conditionID,
    Partition:          clob.BinaryPartition(),
    Amount:             big.NewInt(1_000_000),
}, &clob.DepositWalletCTFArgs{
    DepositWallet: "0xDepositWalletAddress",
    Deadline:      strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
    Metadata:      "split-position",
}, &resp)
if err != nil {
    panic(err)
}
```

Use `DepositWalletBatch` / `DepositWalletBatchRelayerRequest` only when you need a generic wallet batch that is not already covered by a CTF helper. If `Nonce` is empty, the client fetches `type=WALLET` nonce from the configured relayer. Pass `Nonce` explicitly for deterministic tests or offline request construction.

## Package Overview

| Package                                                  | Purpose                                                           | Default Host                                            | Auth Required                               |
| -------------------------------------------------------- | ----------------------------------------------------------------- | ------------------------------------------------------- | ------------------------------------------- |
| [`clob`](#clob-package)                                  | CLOB v2 & Protocol V2 — orders, markets, positions, session keys  | `https://clob.polymarket.com`                           | Depends on endpoint                         |
| [`clob/ws`](#websocket-clobws)                           | WebSocket live order book, prices & user events                   | `wss://ws-subscriptions-clob.polymarket.com`            | L2 (user only)                              |
| [`clob/ws/polybolt`](#polybolt-websocket-clobwspolybolt) | PolyBolt live crypto/equity/TWAP prices & esports feeds           | `wss://ws-live-v2.polymarket.com/ws`                    | CLOB credentials or access token (+ CL key) |
| [`combo`](#combo-package)                                | Combo market discovery and maker RFQ REST                         | `https://combos-rfq-api.polymarket.com`                 | Maker writes only                           |
| [`combo/ws`](#combo-package)                             | Authenticated Combo RFQ quoter session                            | `wss://combos-rfq-gateway-quoter.polymarket.com/ws/rfq` | CLOB credentials                            |
| [`relayer`](#relayer-package)                            | Submit signed on-chain transactions & session-key authorizations  | `https://relayer-v2.polymarket.com`                     | API key / Builder                           |
| [`data`](#using-other-apis)                              | Data API v2 — positions, snapshots, trades, activity, PnL, prices | `https://data-api.polymarket.com`                       | None                                        |
| [`gamma`](#using-other-apis)                             | Market search, events, tags, clarifications, tiers, profiles      | `https://gamma-api.polymarket.com`                      | None                                        |
| [`bridge`](#using-other-apis)                            | Bridge API — deposit, withdraw, quotes, paginated status          | `https://bridge.polymarket.com`                         | None                                        |
| [`perps`](./docs/perps-development.md)                    | Perps market data, trading, funding, Builder, and account programs | `https://api.perpetuals.polymarket.com`                  | Public / proxy credentials / signer         |
| [`perps/ws`](./docs/perps-account.md#私有-websocket)        | Perps public and authenticated account streams                    | `wss://ws.perpetuals.polymarket.com/v1/ws`               | Proxy credentials for private topics        |
| `shared`                                                 | Shared scalar types including `Decimal` and `String`              | —                                                       | —                                           |

## Authentication

Polymarket uses three authentication levels:

| Level            | Description   | How It Works                                        | Endpoints                                                      |
| ---------------- | ------------- | --------------------------------------------------- | -------------------------------------------------------------- |
| **AuthNone (0)** | Public access | No headers                                          | Market data, orderbook, prices                                 |
| **AuthL1 (1)**   | Wallet-signed | EIP-712 signature of timestamp + nonce              | `CreateAPIKey`, `DeriveAPIKey`                                 |
| **AuthL2 (2)**   | Full trading  | API key + passphrase + HMAC-SHA256 + signer address | Orders, trades, balance/allowance, heartbeats, session signers |

L2 auth requires BOTH a `polyauth.Signer` (from your private key) AND `Credentials` (API key, secret, passphrase).

### Creating API Keys

```go
signer, err := clob.ParsePrivateKey("your-private-key-hex")
if err != nil {
    panic(err)
}

client := clob.NewClient("",
    clob.WithSigner(signer),
    clob.WithChainID(clob.PolygonChainID),
)

// Create new API key (L1 — wallet-signed)
var creds clob.Credentials
err = client.CreateAPIKey(ctx, nonce, &creds)
// Use returned credentials for L2 requests
```

### Signature Types and Wallet Models

CLOB v2 orders support multiple wallet/signature modes:

| Signature type | Constant                  | Typical maker/signer shape                                                                        |
| -------------- | ------------------------- | ------------------------------------------------------------------------------------------------- |
| EOA            | `SignatureTypeEOA`        | `maker`/`signer` are the EOA signer                                                               |
| Proxy          | `SignatureTypeProxy`      | `maker` is the proxy/funder wallet                                                                |
| Safe           | `SignatureTypeGnosisSafe` | `maker` is the Safe/funder wallet                                                                 |
| Deposit wallet | `SignatureTypePoly1271`   | `maker` and `signer` are the deposit wallet; the cryptographic signer is the owner/session signer |

For deposit-wallet CLOB orders, derive the deterministic deposit wallet from the owner signer, approve trading contracts from that deposit wallet through a relayer `WALLET` batch, refresh the CLOB balance/allowance cache with `signature_type=3`, then post the order with `SignatureTypePoly1271`.

```go
package main

import (
    "context"
    "fmt"
    "math/big"
    "strconv"
    "strings"
    "time"

    "github.com/bububa/polymarket-client/clob"
    "github.com/bububa/polymarket-client/relayer"
    "github.com/ethereum/go-ethereum/accounts/abi"
    "github.com/ethereum/go-ethereum/common"
)

func main() {
    ctx := context.Background()

    signer, err := clob.ParsePrivateKey("your-owner-or-session-private-key")
    if err != nil {
        panic(err)
    }

    clobCreds := clob.Credentials{
        Key:        "your-clob-api-key",
        Secret:     "your-clob-api-secret",
        Passphrase: "your-clob-api-passphrase",
    }

    relayerClient := relayer.New(relayer.Config{
        Credentials: &relayer.Credentials{
            APIKey:  "your-relayer-api-key",
            Address: signer.Address().Hex(),
        },
        // BuilderCredentials can be used instead when your relayer account uses
        // builder-key authentication.
    })

    client := clob.NewClient("",
        clob.WithCredentials(clobCreds),
        clob.WithSigner(signer),
        clob.WithChainID(clob.PolygonChainID),
        clob.WithRelayerClient(relayerClient),
    )

    // Defaults to ERC-1967 Beacon derivation (use DeriveUupsDepositWalletAddress
    // for legacy UUPS wallets, or client.ResolveDepositWalletAddress(ctx, owner)
    // to auto-detect via factory beacon() on-chain).
    depositWallet, err := client.DeriveDepositWalletAddress()
    if err != nil {
        panic(err)
    }
    fmt.Println("deposit wallet:", depositWallet.Hex())

    // Deploy once. If your wallet was already deployed by onboarding, you can
    // skip this and keep using the derived address.
    var deployResp relayer.SubmitTransactionResponse
    if err := client.DeployDepositWallet(ctx, &deployResp); err != nil {
        panic(err)
    }

    contracts, err := clob.Contracts(clob.PolygonChainID)
    if err != nil {
        panic(err)
    }

    erc20ABI, err := abi.JSON(strings.NewReader(`[{"inputs":[{"name":"spender","type":"address"},{"name":"amount","type":"uint256"}],"name":"approve","outputs":[{"name":"","type":"bool"}],"stateMutability":"nonpayable","type":"function"}]`))
    if err != nil {
        panic(err)
    }

    maxUint256 := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
    approveData, err := erc20ABI.Pack("approve", contracts.Exchange, maxUint256)
    if err != nil {
        panic(err)
    }

    // This approval is executed by the deposit wallet, not by the owner EOA.
    var approveResp relayer.SubmitTransactionResponse
    err = client.DepositWalletBatch(ctx, &clob.DepositWalletBatchArgs{
        DepositWallet: depositWallet.Hex(),
        Deadline:      strconv.FormatInt(time.Now().Add(10*time.Minute).Unix(), 10),
        Calls: []relayer.DepositWalletCall{
            {
                Target: contracts.Collateral.Hex(),
                Value:  "0",
                Data:   "0x" + common.Bytes2Hex(approveData),
            },
        },
        Metadata: "approve-pusd-for-clob-exchange",
    }, &approveResp)
    if err != nil {
        panic(err)
    }

    var allowance clob.BalanceAllowanceResponse
    err = client.UpdateBalanceAllowance(ctx, &clob.BalanceAllowanceParams{
        AssetType:     clob.AssetCollateral,
        SignatureType: clob.SignatureTypePoly1271,
    }, &allowance)
    if err != nil {
        panic(err)
    }

    b := clob.NewOrderBuilder(client)
    sigType := clob.SignatureTypePoly1271

    var orderResp clob.PostOrderResponse
    err = b.CreateAndPostOrderForToken(ctx, &clob.OrderArgsV2{
        TokenID:       "token-id",
        Price:         "0.42",
        Size:          "10",
        Side:          clob.Buy,
        SignatureType: &sigType,
        Maker:         depositWallet.Hex(),
    }, clob.GTC, nil, &orderResp)
    if err != nil {
        panic(err)
    }
    fmt.Printf("order placed: %s\n", orderResp.OrderID)
}
```

For negative-risk markets, approve `contracts.NegRiskExchange` from the deposit wallet and build/post the order with `NegRisk: true`.

For manual order construction, the important fields are the same: set `SignatureTypePoly1271` and set `Maker` to the derived deposit wallet address. The SDK fills `Signer` as the same deposit wallet and signs the `POLY_1271` / ERC-7739-wrapped order signature:

```go
sigType := clob.SignatureTypePoly1271
depositWallet, err := client.DeriveDepositWalletAddress()
if err != nil {
    panic(err)
}

var order clob.SignedOrder
err = b.BuildOrder(&clob.OrderArgsV2{
    TokenID:       "token-id",
    Price:         "0.42",
    Size:          "10",
    Side:          clob.Buy,
    SignatureType: &sigType,
    Maker:         depositWallet.Hex(),
}, &clob.CreateOrderOptions{
    TickSize: "0.01",
    NegRisk:  false,
}, &order)
if err != nil {
    panic(err)
}
```

After funding or changing approvals for a deposit wallet, refresh balance/allowance state with `signature_type=3`:

```go
var allowance clob.BalanceAllowanceResponse
err := client.UpdateBalanceAllowance(ctx, &clob.BalanceAllowanceParams{
    AssetType:     clob.AssetCollateral,
    SignatureType: clob.SignatureTypePoly1271,
}, &allowance)
if err != nil {
    panic(err)
}

// Conditional-token allowance refresh also includes token_id.
err = client.UpdateBalanceAllowance(ctx, &clob.BalanceAllowanceParams{
    AssetType:     clob.AssetConditional,
    TokenID:       "token-id",
    SignatureType: clob.SignatureTypePoly1271,
}, &allowance)
```

## CLOB Package

### Market Data (No Auth)

| Method                                               | Endpoint                       | Description                          |
| ---------------------------------------------------- | ------------------------------ | ------------------------------------ |
| `GetOk`                                              | `/ok`                          | Health check                         |
| `GetVersion`                                         | `/version`                     | API version                          |
| `GetServerTime`                                      | `/time`                        | Server timestamp                     |
| `GetGeoblock`                                        | `/api/geoblock`                | Geographic restriction status        |
| `GetSimplifiedMarkets`                               | `/simplified-markets`          | Paginated markets (simplified)       |
| `GetSamplingMarkets`                                 | `/sampling-markets`            | Paginated sampled markets            |
| `GetSamplingSimplifiedMarkets`                       | `/sampling-simplified-markets` | Paginated sampled simplified markets |
| `GetMarketByToken`                                   | `/markets-by-token/:id`        | Single market by token ID            |
| `GetClobMarketInfo`                                  | `/clob-markets/:id`            | CLOB metadata for market             |
| `GetOrderBook`                                       | `/book`                        | Order book for token                 |
| `GetOrderBooks` / `GetOrderBooksByQuery`             | `/books` (POST)                | Batch order books                    |
| `GetMidpoint`                                        | `/midpoint`                    | Midpoint price for token             |
| `GetMidpoints` / `GetMidpointsByQuery`               | `/midpoints` (POST)            | Batch midpoint prices                |
| `GetPrice`                                           | `/price`                       | Quote by token + side                |
| `GetPrices` / `GetPricesByQuery`                     | `/prices` (POST)               | Batch quotes by side                 |
| `GetSpread`                                          | `/spread`                      | Bid-ask spread for token             |
| `GetSpreads`                                         | `/spreads`                     | Batch spreads (POST)                 |
| `GetLastTradePrice`                                  | `/last-trade-price`            | Most recent trade for token          |
| `GetLastTradesPrices` / `GetLastTradesPricesByQuery` | `/last-trades-prices` (POST)   | Batch last trade prices (max 500)    |
| `GetTickSize`                                        | `/tick-size`                   | Min price increment by token         |
| `GetTickSizeByTokenID`                               | `/tick-size/:id`               | Min price increment by token ID      |
| `GetNegRisk` / `GetNegRiskByTokenID`                 | `/neg-risk`, `/neg-risk/:id`   | Neg-risk flag for token              |
| `GetMarketTradesEvents`                              | `/markets/live-activity/:id`   | Live trade activity for market       |
| `GetMarketsLiveActivity`                             | `/markets/live-activity`       | Batch live trade activity (POST)     |

The four market-data `ByQuery` methods above send read-only POST arrays because the documented GET queries returned HTTP 400. Supply a side for every price request. For both quotes, pass `[]clob.BookParams{{TokenID: id, Side: clob.Buy}, {TokenID: id, Side: clob.Sell}}` to `GetPrices`. Check returned token IDs because a batch may omit unavailable books.

### Orders & Trading (AuthL2)

| Method                                           | Endpoint                        | Description                                                                              |
| ------------------------------------------------ | ------------------------------- | ---------------------------------------------------------------------------------------- |
| `GetRateLimitTier`                               | `/v1/user/rate-limit-tier`      | Current API key rate-limit tier (incl. `RateLimitMultiplier` & `EffectiveLimits`)        |
| `PostOrder`                                      | `/order`                        | Submit single order (supports `postOnly`, `deferExec`, `PostOrderResponse.IsAccepted()`) |
| `PostOrders`                                     | `/orders`                       | Submit batch orders (1..15 orders; per-order JSON flags)                                 |
| `CancelOrder`                                    | `/order`                        | Cancel by order ID                                                                       |
| `CancelOrders`                                   | `/orders`                       | Cancel multiple orders (1..1000 IDs)                                                     |
| `CancelAll`                                      | `/cancel-all`                   | Cancel all orders for the current API key                                                |
| `CancelMarketOrders`                             | `/cancel-market-orders`         | Cancel by market                                                                         |
| `CancelWalletOrders`                             | `/cancel-wallet-orders`         | Cancel deposit-wallet orders across API keys / session keys                              |
| `GetOrder`                                       | `/data/order/:id`               | Get order by ID                                                                          |
| `GetOpenOrders`                                  | `/data/orders`                  | List open orders from the current page                                                   |
| `GetOpenOrdersPage`                              | `/data/orders`                  | Return paginated open orders (`asset_id` requires `market`)                              |
| `GetWalletOpenOrders`                            | `/data/wallet-open-orders`      | List deposit-wallet open orders across API keys / session keys                           |
| `GetTrades`                                      | `/data/trades`                  | List user trades. Repeated cursors return `ErrTradeCursorRepeated`                       |
| `WaitForOrderFillSettlement`                     | `/data/trades?id=…`             | Wait for placement fills and return confirmed hashes                                     |
| `IsOrderScoring`                                 | `/order-scoring`                | Check if order is scoring                                                                |
| `AreOrdersScoring` / `AreOrdersScoringByQuery`   | `/orders-scoring` (POST/GET)    | Batch scoring check                                                                      |
| `GetBalanceAllowance`                            | `/balance-allowance`            | Token balance + allowance (`COLLATERAL`/`CONDITIONAL`/`CONDITIONAL-V2`)                  |
| `CheckOrderApproval`                             | `GET /balance-allowance`        | Read-only check for a signed order and its exchange                                      |
| `UpdateBalanceAllowance`                         | `GET /balance-allowance/update` | Refresh token allowance (`signature_type=0..3` always sent)                              |
| `GetNotifications`                               | `/notifications`                | User notifications (`signature_type` supported)                                          |
| `DropNotifications`                              | `/notifications`                | Mark notifications read                                                                  |
| `SendHeartbeat`                                  | `POST /v1/heartbeats`           | Send rotating heartbeat (`heartbeat_id`)                                                 |
| `GetSessionSigners`                              | `GET /v1/user/session-signers`  | List deposit-wallet session signers                                                      |
| `AuthorizeSessionSigner` / `RevokeSessionSigner` | Relayer `/v1/session-signers/*` | Manage deposit-wallet session keys                                                       |

### Auth & Account Management

| Method                 | Auth | Description                  |
| ---------------------- | ---- | ---------------------------- |
| `CreateAPIKey`         | L1   | Generate new API key         |
| `DeriveAPIKey`         | L1   | Derive API key from nonce    |
| `GetAPIKeys`           | L2   | List active API keys         |
| `DeleteAPIKey`         | L2   | Revoke active API key        |
| `GetClosedOnlyMode`    | L2   | Check restricted mode status |
| `CreateBuilderAPIKey`  | L2   | Generate builder API key     |
| `GetBuilderAPIKeys`    | L2   | List builder API keys        |
| `RevokeBuilderAPIKey`  | L2   | Revoke builder API key       |
| `CreateReadonlyAPIKey` | L2   | Generate read-only API key   |
| `GetReadonlyAPIKeys`   | L2   | List read-only API keys      |
| `DeleteReadonlyAPIKey` | L2   | Revoke read-only API key     |

### OrderBuilder (Recommended for Trading)

The `OrderBuilder` provides a high-level API that automatically fetches
`tickSize` and `negRisk` from the CLOB API, so you don't need to supply them:

```go
b := clob.NewOrderBuilder(client)

// Limit order — auto-fetches tickSize + negRisk
var resp clob.PostOrderResponse
err := b.CreateAndPostOrderForToken(ctx, &clob.OrderArgsV2{
    TokenID: "token-id",
    Price:   "0.50",
    Size:    "10.0",
    Side:    clob.Buy,
}, clob.GTC, nil, &resp)

// Market order — Amount is USDC for BUY, shares for SELL
err = b.CreateAndPostMarketOrderForToken(ctx, &clob.MarketOrderArgsV2{
    TokenID: "token-id",
    Price:   "0.50",   // worst-price limit
    Amount:  "100",    // BUY: USDC to spend / SELL: shares to sell
    Side:    clob.Buy,
}, clob.FOK, nil, &resp)
```

`MaxSpend` on market BUYs estimates a fee-inclusive budget. Token-based builders require `Price` by default. Set `AutoPrice: true` to derive an omitted price from order-book depth. Depth pricing accumulates fees across consumed asks and rounds the final maker amount down to cents. For a price alone, call `client.EstimateMarketPrice(ctx, &args, clob.FOK)` with an empty price. To keep the budgeted principal, call `client.PreviewMarketOrder(ctx, &args, clob.FOK, &preview)` and check `preview.CanBuildExplicit` before passing `&preview.Order` to the builder. A positive `min_order_size` is required for depth pricing. Set `ConservativeBudget: true` with `MaxSpend` to reserve fees across the price grid. This is still an estimate. Copying only the price loses the per-level fee calculation. An explicit `Price` always sets the maximum BUY price or minimum SELL price, even with `AutoPrice` enabled. See [market order pricing and fee inputs](docs-site/api/clob.md#market-orders).

**Token-based builders** (auto-fetch market options, build + sign only):

```go
// Build only (no submit)
var order, marketOrder clob.SignedOrder
err := b.BuildOrderForToken(ctx, &clob.OrderArgsV2{...}, &order)
err = b.BuildMarketOrderForToken(ctx, &clob.MarketOrderArgsV2{...}, &marketOrder)
```

**Advanced builders** (manually supply tickSize and negRisk):

```go
args := &clob.OrderArgsV2{TokenID: "...", Price: "0.50", Size: "10.0", Side: clob.Buy}
opts := &clob.CreateOrderOptions{TickSize: "0.01", NegRisk: false}

var order, marketOrder clob.SignedOrder
var resp clob.PostOrderResponse
err := b.BuildOrder(args, opts, &order)
err = b.BuildMarketOrder(&clob.MarketOrderArgsV2{...}, opts, &marketOrder)
err = b.CreateAndPostOrder(ctx, args, opts, clob.GTC, nil, &resp)
err = b.CreateAndPostMarketOrder(ctx, mktArgs, opts, clob.FOK, nil, &resp)
```

**Order types**: `GTC`, `GTD` for limit orders; `FOK`, `FAK` for market orders.

> `postOnly` (`PostOrderOptions{PostOnly: &t}`) is only valid with `GTC`/`GTD`. Pairing `postOnly` with `FOK`/`FAK` returns an error. `deferExec` is an independent flag and may be used with `FOK`/`FAK`.

### Combo package

For the [Builder Gateway](docs-site/api/combo.md), inspect `FailureReason()` on create and status responses. An invalid quote with a known ID returns `*combo.RFQValidationError`. Check the reported ID before retrying. `combo.ErrRemoteBuilderSigning` indicates a failure before submission.

```go
identity := combo.Identity{
    SignerAddress: signerAddress,
    MakerAddress: makerAddress,
    SignatureType: clob.SignatureTypeEOA,
}

rest := combo.NewClient("",
    combo.WithCredentials(credentials),
    combo.WithSigner(signer),
    combo.WithIdentity(identity),
)

var markets combo.MarketPage
err := rest.GetMarkets(ctx, &combo.MarketParams{Limit: 50}, &markets)

rfq := combows.New(
    combows.WithCredentials(credentials),
    combows.WithSigner(signer),
    combows.WithIdentity(identity),
)
session, err := rfq.Open(ctx)
if err != nil { /* handle */ }
defer session.Close()

for event := range session.Events() {
    request, ok := event.(*combows.QuoteRequestEvent)
    if !ok { continue }
    var ref combows.QuoteReference
    err = session.Quote(ctx, request, &combo.QuoteOptions{Price: "0.45"}, &ref)
}
```

For a POLY_1271 deposit wallet, the API credentials still belong to the owner
EOA while the order identity belongs to the wallet:

```go
identity := combo.Identity{
    SignerAddress: depositWalletAddress,
    MakerAddress: depositWalletAddress,
    SignatureType: clob.SignatureTypePoly1271,
}
rest := combo.NewClient("",
    combo.WithCredentials(credentials),
    combo.WithSigner(ownerSigner),
    combo.WithAuthAddress(ownerSigner.Address().Hex()),
    combo.WithIdentity(identity),
)
```

### Rewards (AuthL2 + Public)

| Method                            | Auth | Description                   |
| --------------------------------- | ---- | ----------------------------- |
| `GetEarningsForUserForDay`        | L2   | User rewards for a date       |
| `GetTotalEarningsForUserForDay`   | L2   | Total user rewards for a date |
| `GetRewardPercentages`            | L2   | Reward percentage multipliers |
| `GetUserEarningsAndMarketsConfig` | L2   | Earnings + market config      |
| `GetCurrentRewards`               | None | Active reward campaigns       |
| `GetRewardsForMarket`             | None | Rewards for a market          |

### Builder APIs (Public)

| Method              | Auth | Description                                        |
| ------------------- | ---- | -------------------------------------------------- |
| `GetBuilderTrades`  | None | Builder referral trade history                     |
| `GetBuilderFees`    | None | Builder fee summary by code                        |
| `GetCurrentRebates` | None | Maker rebates for a date and nonzero maker address |

### CTF On-Chain Helpers

The CTF helpers build and execute `splitPosition`, `mergePositions`, `redeemPositions`, neg-risk redemption, and neg-risk `convertPositions` transactions.

| Path                 | Methods                                                                                                                                                                                                                                                   | Description                                                        |
| -------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------ |
| Build only           | `BuildSplitPositionTx`, `BuildMergePositionsTx`, `BuildRedeemPositionsTx`, `BuildRedeemNegRiskTx`, `BuildConvertPositionsTx`                                                                                                                              | Build `CTFTransaction{To, Data}` without submitting                |
| Direct RPC           | `SplitPosition`, `MergePositions`, `RedeemPositions`, `RedeemNegRisk`, `ConvertPositions`                                                                                                                                                                 | Sign and submit through a configured RPC URL                       |
| SAFE / PROXY relayer | `BuildCTFRelayerRequest`, `SubmitCTFRelayerTransaction`, `SplitPositionRelayer`, `MergePositionsRelayer`, `RedeemPositionsRelayer`, `RedeemNegRiskRelayer`, `ConvertPositionsRelayer`                                                                     | Sign and submit existing CTF calldata through legacy relayer flows |
| Deposit wallet       | `CTFDepositWalletTransactionRequest`, `SubmitCTFDepositWalletTransaction`, `SplitPositionWithDepositWallet`, `MergePositionsWithDepositWallet`, `RedeemPositionsWithDepositWallet`, `RedeemNegRiskWithDepositWallet`, `ConvertPositionsWithDepositWallet` | Wrap CTF calldata in a deposit-wallet `WALLET` request             |

Prefer the operation-level deposit wallet helpers for CTF actions. They are safer than manually assembling a `CTFTransaction` because they validate the operation request, build the calldata, wrap it in a deposit-wallet `WALLET` request, sign it, and submit it in one call.

Split a binary market position through a deposit wallet:

```go
contracts, err := clob.Contracts(clob.PolygonChainID)
if err != nil {
    panic(err)
}

amount := big.NewInt(1_000_000) // pUSD base units

var resp relayer.SubmitTransactionResponse
err = client.SplitPositionWithDepositWallet(ctx, &clob.SplitPositionRequest{
    CollateralToken:    contracts.Collateral,
    ParentCollectionID: common.Hash{}, // top-level Polymarket markets
    ConditionID:        conditionID,
    Partition:          clob.BinaryPartition(),
    Amount:             amount,
}, &clob.DepositWalletCTFArgs{
    DepositWallet: "0xDepositWalletAddress",
    Deadline:      strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
    Metadata:      "split-position",
}, &resp)
if err != nil {
    panic(err)
}
```

Merge a full binary outcome set back into collateral:

```go
err = client.MergePositionsWithDepositWallet(ctx, &clob.MergePositionsRequest{
    CollateralToken:    contracts.Collateral,
    ParentCollectionID: common.Hash{},
    ConditionID:        conditionID,
    Partition:          clob.BinaryPartition(),
    Amount:             amount,
}, &clob.DepositWalletCTFArgs{
    DepositWallet: "0xDepositWalletAddress",
    Deadline:      strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
    Metadata:      "merge-positions",
}, &resp)
```

Redeem resolved positions:

```go
err = client.RedeemPositionsWithDepositWallet(ctx, &clob.RedeemPositionsRequest{
    CollateralToken:    contracts.Collateral,
    ParentCollectionID: common.Hash{},
    ConditionID:        conditionID,
    IndexSets:          clob.BinaryPartition(),
}, &clob.DepositWalletCTFArgs{
    DepositWallet: "0xDepositWalletAddress",
    Deadline:      strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
    Metadata:      "redeem-positions",
}, &resp)
```

Redeem a neg-risk market through the neg-risk adapter:

```go
err = client.RedeemNegRiskWithDepositWallet(ctx, &clob.RedeemNegRiskRequest{
    ConditionID: conditionID,
}, &clob.DepositWalletCTFArgs{
    DepositWallet: "0xDepositWalletAddress",
    Deadline:      strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
    Metadata:      "redeem-neg-risk",
}, &resp)
```

Convert selected NO positions into the complementary YES positions and pUSD.
The helper targets `NegRiskCTFCollateralAdapter`, which delegates the conversion
to the legacy Neg Risk Adapter and wraps collateral output back into pUSD:

```go
err = client.ConvertPositionsWithDepositWallet(ctx, &clob.ConvertPositionsRequest{
    MarketID: marketID,
    IndexSet: big.NewInt(1), // bit zero selects the first question's NO position
    Amount:   big.NewInt(1_000_000),
}, &clob.DepositWalletCTFArgs{
    DepositWallet: "0xDepositWalletAddress",
    Deadline:      strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
    Metadata:      "convert-neg-risk-positions",
}, &resp)
```

For lower-level control, `CTFDepositWalletTransactionRequest` can wrap an already-built `CTFTransaction`, but most callers should use the `*WithDepositWallet` helpers above. `BuildCTFRelayerRequest` intentionally handles only SAFE / PROXY relayer flows.

### WebSocket (`clob/ws`)

```go
import "github.com/bububa/polymarket-client/clob/ws"

wsClient := ws.New(
    ws.WithAutoReconnect(true),
    // Optional: force reconnect if no WebSocket message is received for 2 minutes
    ws.WithStaleTimeout(2*time.Minute),
    ws.WithStaleCheckInterval(10*time.Second),
    // Optional: auth for user-channel subscriptions
    ws.WithCredentials(&clob.Credentials{
        Key:        "your-api-key",
        Secret:     "your-api-secret",
        Passphrase: "your-api-passphrase",
    }),
)
defer wsClient.Close()

// Connect to market channel (for order book, prices, etc.)
if err := wsClient.ConnectMarket(ctx); err != nil {
    panic(err)
}

// Subscribe to order book
err = wsClient.SubscribeOrderBook(ctx, []string{"token-id"})
// Subscribe to price changes
err = wsClient.SubscribePrices(ctx, []string{"token-id"})

// Use a separate client for the authenticated user channel (ConnectUser replaces an active market connection)
userClient := ws.New(
    ws.WithAutoReconnect(true),
    ws.WithCredentials(&clob.Credentials{
        Key:        "your-api-key",
        Secret:     "your-api-secret",
        Passphrase: "your-api-passphrase",
    }),
)
defer userClient.Close()
err = userClient.ConnectUser(ctx)
err = userClient.SubscribeOrders(ctx, []string{"market-condition-id"})

// Read events
for event := range wsClient.Events() {
    fmt.Printf("Event: %+v\n", event)
}
// Read errors
for err := range wsClient.Errors() {
    fmt.Printf("Error: %v\n", err)
}
```

**Market subscriptions** (no auth): `SubscribeOrderBook`, `SubscribePrices`, `SubscribeMidpoints`, `SubscribeLastTradePrice`, `SubscribeTickSizeChange`, `SubscribeBestBidAsk`, `SubscribeNewMarkets`, `SubscribeMarketResolutions`.

**User subscriptions** (auth required, via `ConnectUser`): `SubscribeUserEvents`, `SubscribeOrders`, `SubscribeTrades`.

Each subscribe method accepts `ctx context.Context` and a slice of asset IDs (market) or market condition IDs (user). Market asset IDs are trimmed, blank entries are ignored, and duplicate entries are de-duped by the client.

On an open market connection, adding new market asset IDs sends a Polymarket subscription update instead of opening a new socket. Order book subscriptions request `initial_dump` when order book ownership is first added for an asset. The client automatically reconnects on read failures with exponential backoff; market reconnect replay sends one current canonical asset subscription, while user-channel reconnect replay keeps the stored user subscriptions. Stale detection is disabled by default; enable `WithStaleTimeout` when you want the client to force reconnect a socket that stays open but stops receiving messages. Heartbeat messages count as received messages for stale detection.

### PolyBolt WebSocket (`clob/ws/polybolt`)

The `polybolt` subpackage replaces the retired RTDS WebSocket and connects to
`wss://ws-live-v2.polymarket.com/ws`. It streams `price.crypto`, `price.equity`,
`price.crypto.twap`, `price.equity.twap`, `price.polymarket`, and `esports.series`
over one connection.

```go
import (
    "github.com/bububa/polymarket-client/clob"
    "github.com/bububa/polymarket-client/clob/ws/polybolt"
)

client := polybolt.New(polybolt.Config{
    Credentials: &clob.Credentials{
        Key:        "your-clob-api-key",
        Secret:     "your-clob-api-secret",
        Passphrase: "your-clob-api-passphrase",
    },
    ChainlinkAPIKey: "your-chainlink-username", // required for Chainlink & TWAP feeds
})
defer client.Close()

if err := client.Connect(ctx); err != nil {
    panic(err)
}

acks, err := client.Subscribe(ctx,
    polybolt.CryptoPriceSubscription("btcusd", polybolt.ProviderChainlink),
    polybolt.CryptoTwapSubscription("btcusd", polybolt.ProviderChainlink),
    polybolt.EquityPriceSubscription("aapl", polybolt.ProviderPyth),
)
if err != nil {
    panic(err)
}
fmt.Printf("served providers: %+v\n", acks)

var pt polybolt.EquityPoint
for env := range client.Events() {
    if env.Channel == polybolt.ChannelPriceEquity && !env.Snapshot {
        if err := env.DecodeEquityPoint(&pt); err == nil {
            fmt.Printf("%s = %s (status=%s, source=%s)\n", pt.Symbol, pt.FullAccuracyValue, pt.MarketStatus, pt.Source)
        }
    }
}
```

PolyBolt requires explicit `provider` (`chainlink`, `pyth`, or `binance`) on every price subscription and canonical lowercase USD symbols (e.g. `btcusd`, never `btcusdt` or `btc/usd`). The client handles close codes per specification: `4003` (draining) reconnects after a random 0–10s delay, while `4001`, `4008`, and `1008` stop automatic reconnection.

## Relayer Package

The `relayer` package exposes the raw Relayer v2 client and wire types used by the CLOB convenience wrappers.

```go
relayerClient := relayer.New(relayer.Config{
    Credentials: &relayer.Credentials{
        APIKey:  "relayer-api-key",
        Address: "0xOwnerAddress",
    },
})
```

Supported relayer transaction types:

| Type            | Constant                        | Purpose                                      |
| --------------- | ------------------------------- | -------------------------------------------- |
| `PROXY`         | `relayer.NonceTypeProxy`        | Legacy proxy-wallet relayer transaction      |
| `SAFE`          | `relayer.NonceTypeSafe`         | Safe relayer transaction                     |
| `SAFE-CREATE`   | `relayer.NonceTypeSafeCreate`   | Deploy Gnosis Safe via EIP-712 `CreateProxy` |
| `WALLET-CREATE` | `relayer.NonceTypeWalletCreate` | Deploy deterministic deposit wallet          |
| `WALLET`        | `relayer.NonceTypeWallet`       | Execute signed deposit-wallet batch          |

`relayer.SubmitTransactionRequest` uses optional fields so wallet flows do not send empty legacy fields. `SignatureParams` is a pointer and is set for `SAFE`, `SAFE-CREATE`, and `PROXY` requests (omitted for `WALLET` / `WALLET-CREATE`). For chain-aware deposit-wallet flows, prefer the CLOB wrappers (`DeployDepositWallet`, `DepositWalletBatch`, and CTF deposit-wallet helpers), because contract addresses live in `clob.Contracts(chainID)`.

## Development

```bash
# Build
go build -v ./...

# Run tests (all offline — httptest.NewServer)
go test -v ./...

# Tidy dependencies
go mod tidy
```

### Test Files

The unified Python SDK fixtures in `testdata/golden/polymarket-client` cover all four Exchange V3 signature types, a session order, and owner/session WALLET batches. Regenerate them in a separate Python 3.12 environment with `polymarket-client==0.24.0` and `eth-account==0.13.7` using `python scripts/generate_golden_vectors/generate_unified_sdk.py`. Normal tests read the local JSON.

Golden vectors under `testdata/golden/py-clob-client-v2` compare selected CLOB v2 order signing paths against Polymarket's Python SDK, including deposit-wallet `POLY_1271` order signatures.

| File                            | Coverage                                                         |
| ------------------------------- | ---------------------------------------------------------------- |
| `clob/auth_test.go`             | Auth header generation, HMAC signatures                          |
| `clob/client_test.go`           | CLOB v2 endpoints, flexible JSON parsing                         |
| `clob/ctf_test.go`              | CTF relayer transaction submission                               |
| `clob/ctf_validation_test.go`   | CTF builder input validation and panic prevention                |
| `clob/deposit_wallet_*_test.go` | Deposit wallet signing, relayer, CTF, and batch helpers          |
| `clob/amount_test.go`           | Amount calculation, tick validation, bytes32 checks              |
| `clob/order_builder_test.go`    | OrderBuilder price invariants, market order semantics, deferExec |
| `clob/sign_order_test.go`       | V2 signing, domain hash, expiration handling                     |
| `relayer/client_test.go`        | Relayer documented endpoints                                     |
| `shared/flex_test.go`           | Flexible JSON scalar serialization                               |

## License

[MIT](LICENSE)
