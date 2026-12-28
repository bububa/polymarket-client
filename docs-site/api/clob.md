# clob Package

Go client for Polymarket CLOB v2 & Protocol V2 API.

**Default Host:** `https://clob.polymarket.com` (Staging: `clob.StagingHost`)  
**Auth:** Depends on endpoint (`AuthNone`, `AuthL1`, `AuthL2`, or Readonly API key)

## Market Data (AuthNone)

| Method | Description |
|---|---|
| `GetOk` | Health check (`GET /ok`) |
| `GetVersion` | API version (`GET /version`) |
| `GetServerTime` | Server timestamp (`GET /time`) |
| `GetGeoblock` | Geographic restriction status (`GET /api/geoblock`) |
| `GetSimplifiedMarkets` | Simplified market list (`GET /simplified-markets`) |
| `GetSamplingMarkets` / `GetSamplingSimplifiedMarkets` | Sampled markets |
| `GetClobMarketInfo` | Single market details (`GET /clob-markets/:id`, incl. `Version`, `NegRisk *bool`, `AcceptingOrders`) |
| `GetMarketByToken` | Market by token ID (`GET /markets-by-token/:id`) |
| `GetOrderBook` | Order book for a token (`GET /book` — use `BestBid()` / `BestAsk()`) |
| `GetOrderBooks` / `GetOrderBooksByQuery` | Batch order books (`POST /books`) |
| `GetMidpoint` | Midpoint price (`GET /midpoint`) |
| `GetMidpoints` / `GetMidpointsByQuery` | Batch midpoints (`POST /midpoints`) |
| `GetPrice` | Price by side (`GET /price`) |
| `GetPrices` / `GetPricesByQuery` | Batch prices (`POST /prices`) |
| `GetSpread` / `GetSpreads` | Bid-ask spread (`GET /spread`, `POST /spreads`) |
| `GetLastTradePrice` | Last trade (`GET /last-trade-price`) |
| `GetLastTradesPrices` / `GetLastTradesPricesByQuery` | Batch last trades (`POST /last-trades-prices`, max 500) |
| `GetTickSize` / `GetTickSizeByTokenID` | Tick size (`GET /tick-size`, `/tick-size/:id`) |
| `GetNegRisk` / `GetNegRiskByTokenID` | Neg-risk flag (`GET /neg-risk`, `/neg-risk/:id`) |
| `GetMarketTradesEvents` / `GetMarketsLiveActivity` | Live market activity snapshot (`GET /markets/live-activity/:id` / `POST /markets/live-activity`) |

### Batch market data

`GetOrderBooksByQuery`, `GetMidpointsByQuery`, `GetPricesByQuery` and `GetLastTradesPricesByQuery` accept the same Go inputs as before. They send read-only POST arrays directly. The [documented GET queries](https://docs.polymarket.com/api-reference/market-data/get-market-prices-query-parameters) returned HTTP 400 during verification. The SDK does not send GET bodies or retry after failure. This change does not affect order scoring.

Specify `Buy` or `Sell` for `GetPrice` and every [price batch](https://docs.polymarket.com/api-reference/market-data/get-market-prices-request-body) entry. Use two entries for both directions. Omitting a side on the wire returned only SELL in public checks. Books, midpoints and last trades can omit the side.

```go
prices, err := client.GetPrices(ctx, []clob.BookParams{
    {TokenID: id, Side: clob.Buy},
    {TokenID: id, Side: clob.Sell},
})
if err != nil {
    return err
}
bid, hasBid := prices[id][clob.Buy]
ask, hasAsk := prices[id][clob.Sell]
if !hasBid || !hasAsk {
    return fmt.Errorf("missing quote for %s", id)
}
fmt.Println(bid, ask)
```

`GetOrderBook` rejects an absent or mismatched `asset_id` and preserves the previous output. A batch may return fewer books when a token has no book. Match results by ID. To verify all four public calls outside ordinary CI, use two active tokens with recent trades and both sides available.

```sh
go test -tags live ./clob -run '^TestLiveBatchQuotes$' -count=1 -args -live-tokens="$TOKEN_A,$TOKEN_B"
```

## Auth, Keys & Session Signers

| Method | Auth | Description |
|---|---|---|
| `CreateAPIKey` / `DeriveAPIKey` | L1 | Create or derive API credentials |
| `GetAPIKeys` / `DeleteAPIKey` | L2 | List or revoke the current API key |
| `CreateReadonlyAPIKey` / `GetReadonlyAPIKeys` / `DeleteReadonlyAPIKey` | L2 | Manage read-only API keys |
| `GetClosedOnlyMode` | L2 | Check ban / closed-only status |
| `GetRateLimitTier` | L2 | Inspect current rate-limit tier (`GET /v1/user/rate-limit-tier`, incl. `RateLimitMultiplier` & `EffectiveLimits`) |
| `GetSessionSigners` | L2 | List authorized deposit-wallet session signers (`GET /v1/user/session-signers`) |
| `AuthorizeSessionSigner` / `RevokeSessionSigner` | Relayer | Authorize or revoke deposit-wallet session signers |

## Orders & Trading (AuthL2)

| Method | Description |
|---|---|
| `PostOrder` | Place single order (`POST /order`, supports independent `PostOnly` and `DeferExec`; check `resp.IsAccepted()` to detect placement-time `canceled` status) |
| `PostOrders` | Place batch orders (`POST /orders`, 1..15 orders, per-order JSON flags) |
| `WaitForOrderFillSettlement` | Wait for placement fills and return distinct confirmed hashes |
| `CancelOrder` | Cancel by ID (`DELETE /order`) |
| `CancelOrders` | Cancel multiple (`DELETE /orders`, 1..1000 IDs) |
| `CancelAll` | Cancel all orders for the current API key (`DELETE /cancel-all`) |
| `CancelMarketOrders` | Require market, asset ID, or both (`DELETE /cancel-market-orders`) |
| `CancelWalletOrders` | Cancel deposit-wallet orders across API/session keys (`DELETE /cancel-wallet-orders`, 1..1000 hashes or all=true) |
| `GetOrder` | Get order by ID (`GET /data/order/:id`) |
| `GetOpenOrders` / `GetOpenOrdersPage` | Current page of open orders (`GET /data/orders`; `asset_id` requires `market`) |
| `GetWalletOpenOrders` | Deposit-wallet open orders across API/session keys (`GET /data/wallet-open-orders`) |
| `GetTrades` / `GetTradesPage` | All pages / one page of user trade history (`GET /data/trades`; `Trade.MatchedAt()` prefers microsecond `MatchTimeMicro`) |
| `IsOrderScoring` | Check order scoring (`GET /order-scoring`) |
| `AreOrdersScoring` / `AreOrdersScoringByQuery` | Batch scoring check (`POST` / `GET /orders-scoring`) |
| `CheckOrderApproval` | Read the exchange allowance for BUY or operator approval for SELL without modifying the wallet |
| `GetBalanceAllowance` / `UpdateBalanceAllowance` | Query or refresh (`GET /balance-allowance/update`) balance/allowance (`COLLATERAL`, `CONDITIONAL`, `CONDITIONAL-V2`) |
| `SendHeartbeat` | Send rotating heartbeat (`POST /v1/heartbeats`) |
| `GetNotifications` / `DropNotifications` | Fetch or drop notifications (`Notification.DecodePayload()` supports typed `NotificationType` 1..11) |

### Order reads and session keys

The `Market` fields `AcceptingOrderTimestamp`, `EndDateISO` and `GameStartTime` use `*Time`. Check for nil before calling `Time()`.

Order reads default to L2. For a separate Builder client, pass `clob.WithBuilderOrderCredentials(builderCreds)` with `clob.Credentials` from `CreateBuilderAPIKey`. Only `GetOrder`, `GetOpenOrders` and `GetOpenOrdersPage` use the four Builder HMAC headers. The [order list reference](https://docs.polymarket.com/api-reference/trade/get-user-orders) describes Builder access, but its listed security scheme only specifies L2. The Builder-only header combination has been tested against a mock server.

Session authorization and revocation require a Beacon or UUPS wallet derived from the owner. Omitted scopes default to `ALL`. An explicit empty slice is rejected. By default these methods return the submission receipt. Set `WaitForReady: true` with L2 credentials to wait for authorization confirmation and matching active scopes and expiry, or for removal after revocation. Each polling stage defaults to 200 seconds without a context deadline. A failed operation or later polling error leaves a valid submission receipt available for reconciliation.

### Market orders

Supply `Price` for a maximum BUY price or minimum SELL price. A missing price fails locally by default. Set `AutoPrice: true` only when you want to accept the price selected from current depth. A supplied price takes precedence even then. Offline builds always require `Price`.

```go
args := clob.MarketOrderArgsV2{
    TokenID: tokenID,
    Side: clob.Buy,
    Amount: "10",
    AutoPrice: true,
}
var order clob.SignedOrder
err := builder.BuildMarketOrderForTokenWithType(ctx, &args, clob.FAK, &order)
```

`BuildMarketOrderForToken` defaults to FOK depth. `BuildMarketOrderForTokenWithType` and `CreateAndPostMarketOrderForToken` use the requested FOK or FAK policy. Depth uses the maker amount rounded down to two decimals. A SELL of 10.009 shares only needs bids for 10 shares. For a BUY with `MaxSpend`, the builder accumulates the cost of filled levels, including platform and builder fees. It uses the remaining budget to size the final level and rounds the total principal down to cents. FOK requires sufficient depth. FAK can reach the last available price for a partial fill. Estimated BUY shares round down to the supported precision. Explicit BUY limits also guard against reaching the next executable price on the finest tick grid. SELL proceeds round up only as needed to preserve the price floor. `OrderBookSummary.Version` contains the protocol version when supplied. Automatic pricing rejects a book whose version conflicts with the token protocol.

Optional `MarketOrderArgsV2.MaxSpend` estimates the total BUY budget. The token helpers fetch platform fees and, for a nonzero builder code, the builder taker rate. For an offline build pass `CreateOrderOptions.BuyFees` with fractional rates. A verified fee-free market uses `&clob.MarketBuyFees{}`. Explicit-price builds use the supplied price for the whole estimate. For example, with a 5% rate, exponent 1, no builder fee and a budget of 10, taking 10 shares at 0.10 before reaching 0.90 allows a total principal of 9.91. Actual fees depend on execution. The older `AdjustBuyAmountForFees` helper retains its conservative formula.

The client rounds the aggregate [platform fee](https://docs.polymarket.com/trading/fees) to five places, treating values below 0.00001 as zero. It keeps builder fees separate. If rounding pushes the estimate over budget, the client subtracts one cent of principal and selects the depth again. Settlement may round individual fills differently.

For a more conservative BUY estimate, combine `ConservativeBudget: true` with `MaxSpend` and a known tick. The client reserves fees at the lowest tick for exponents through 1. For larger exponents it uses the platform rate as an upper bound on the fee per dollar. Builder fees are included. This reduces principal even when the displayed depth looks cheaper. With a 0.01 tick, a 5% rate, exponent 1 and no builder fee, the conservative principal for a budget of 10 is 9.52. Neither mode enforces a venue-side spending cap.

Both read-only estimators use the [public order book](https://docs.polymarket.com/trading/place-orders). Neither needs credentials. Leave `Price` empty. An empty order type selects FOK. The calls leave the original arguments unchanged. Build methods replace their output only after successful signing.

Use `EstimateMarketPrice` for the executable price alone. **Copying only the price into a budgeted BUY recalculates fees at that price.** In the example above that would select 9.95 of principal instead of 9.91. Use `PreviewMarketOrder` to keep the per-level calculation through signing.

```go
args := clob.MarketOrderArgsV2{
    TokenID: tokenID, Side: clob.Buy, Amount: "100", MaxSpend: "10",
}
var preview clob.MarketOrderPreview
if err := client.PreviewMarketOrder(ctx, &args, clob.FOK, &preview); err != nil {
    return err
}
fmt.Println(preview.Order.Price, preview.Order.Amount, preview.EstimatedTotal)
if !preview.CanBuildExplicit {
    return fmt.Errorf("cannot safely represent the explicit price at this size")
}
var signed clob.SignedOrder
return clob.NewOrderBuilder(client).BuildMarketOrderForToken(ctx, &preview.Order, &signed)
```

- `CanBuildExplicit` checks the amount against the explicit price protection at the current tick. It does not guarantee execution. With a tick of 0.1, a BUY of 4.58 at 0.90 gives 5.088 shares. Its effective ratio reaches 0.9001, so the explicit check fails even without a book change.
- `Order` holds an explicit price and the executable maker amount. `MaxSpend` and `ConservativeBudget` are cleared after budgeting and `AutoPrice` is off. The builder still checks the explicit BUY ceiling and SELL floor. A small BUY that could cross the next price can fail this check. Refresh the preview if the market changes.
- `RequestedPrice` uses the original request before rounding or budgeting, as in the official SDK depth estimator. For 5.009 USD and 10 shares at 0.50, `Order.Price` is 0.50. If the next ask is 0.60, `RequestedPrice` is 0.60. It stays empty if raw FOK depth is insufficient or only the additional levels for the original amount are invalid. Invalid levels used for the executable amount still fail the preview.
- `MakerAmount` and `TakerAmount` are unsigned six-decimal integers. Previews and automatic builds require a positive `min_order_size` and compare it to the final BUY taker shares or SELL maker shares. Explicit-price and offline builds do not fetch book depth.
- `EstimatedFees` and `EstimatedTotal` are populated only for BUY with `MaxSpend`. In the example they are 0.08955 and 9.99955. When `Partial` is true, the FAK estimates cover only visible liquidity. A preview cannot guarantee execution or actual spending.

### Response handling

Check `err` first. `ErrInvalidOrderDetails` means an accepted receipt has a negative amount or a blank trade ID. The affected receipt stays available in the output, including its ID, amounts and original message. Use the order ID to reconcile fills. Never resubmit solely because of this error. For a batch, inspect each returned item and all joined errors. `ErrOrderResultUnknown` means the placement receipt is incomplete. A malformed element leaves a gap at its zero-based response index. Only use request indices when the counts agree. On a count mismatch, results follow server order and all placements need reconciliation. Confirm the venue state before resubmitting. A valid rejection returns a receipt with `IsAccepted() == false`.

`MakingAmount` and `TakingAmount` are `*clob.Decimal` values in the original response units. Both use [shared.Decimal](./types.md#decimal). Check for nil before reading them. The HTTP methods reject explicit null and whitespace-only amounts. An explicit empty amount string counts as present and decodes to zero. The three-key OpenAPI receipt remains valid. A zero amount alone cannot establish fill status. Decimal comparisons use `Equal` or `Cmp`. Use `WaitForOrderFillSettlement(ctx, &resp)` for fills at placement. Later fills on a resting order are outside that call. If all reported fills fail, the error wraps `ErrOrderFillsFailed`. With no trade IDs, the method returns the receipt's hashes without polling. Both paths deduplicate hashes in first-seen order and validate each as `0x` followed by 64 hex digits. The poller recognizes `CONFIRMED` and `FAILED` with or without `TRADE_STATUS_`. Other statuses remain pending. `Trade.Status` keeps the original text.

`TradeParams` validates nonblank identifiers, condition IDs, supplied maker addresses and nonnegative Unix timestamps. Zero timestamps are omitted unless `BeforeSet` or `AfterSet` is true. ID-only lookups remain valid. The client requires the trade identity, taker order, market, asset, both sides, outcome, owner, maker, timestamps, bucket, status, positive size and a price in (0, 1]. As in the unified SDK, `maker_orders` must be an array, possibly empty. Each maker fill needs its order, owner, maker, asset, side, outcome, positive matched amount and valid price. Validation finishes before replacing the output.

`GetTradesPage` checks IDs and explicit `id`, `market` and `asset_id` filters. As in the SDK settlement helper, lookup by trade ID works without a maker parameter even though the [reference](https://docs.polymarket.com/api-reference/trade/get-trades) marks `maker_address` required. The client does not assume that the returned maker is the caller. Standard trade and open-order pages require `data`, `limit`, `count` and `next_cursor`. A bare array or a named `trades` or `orders` list is also accepted. The official trade example reports two trades with one row, so the client preserves the reported trade count. A trade count cannot be smaller than the returned list or positive on an empty page. Open-order counts must match the array length. An explicit `data: null` cannot fall back to a named list.

`Trade.Price`, `Trade.Size`, `MakerOrder.Price` and `MakerOrder.MatchedAmount` are exact `clob.Decimal` values. Use `trade.Price.String()` to display them. The owner is a UUID. The maker address identifies a wallet. The primary and secondary tokens in `MarketByToken` denote outcomes such as Yes/No or Over/Under, independent of resolution.

Standard `json.Marshal` preserves absent amounts, explicit zeros and adjacent fields in embedded records. When decoding stored JSON, use a fresh destination because the standard decoder keeps existing values for omitted fields. The HTTP methods decode into fresh values. `GetOrder` verifies the requested ID. Single orders and list rows require identity, market, asset, side, status, price, both sizes, outcome, order type and creation time. The HTTP order models use `Decimal` for price and both sizes. The client accepts decimal strings such as `".42"` and `"00.42"`, and numeric JSON values. The side must be BUY or SELL, price must be positive and at most 1, and matched size must be between zero and the positive original size. Regular orders require the owner UUID. Wallet rows require the signer and allow an absent owner. For both, GTC expiration can be omitted, null, empty, `"0"` or `0`. Check `Expiration.IsZero()` for no expiry. GTD requires a positive expiry. Rows must match supplied order ID, market, asset and session-key filters where applicable. Wallet pages require `data` and `next_cursor`, including on empty pages.

With the standard Go transport, a request write followed by a connection loss before headers, or a truncated 2xx or 5xx receipt, wraps both `ErrOrderResultUnknown` and the underlying transport error. A truncated error response retains the HTTP status, partial body and available trace ID through `errors.As(err, &apiErr)` with `var apiErr *clob.APIError`. Custom transports need to report `httptrace.WroteRequest` for pre-header failures. A local validation error, a pre-write dial failure or an explicit HTTP rejection does not produce that sentinel.

A 502 or 504 without a venue code, or a non-JSON 5xx from the gateway, also wraps `ErrOrderResultUnknown`. Inspect `*clob.APIError` for HTTP details. For an undecodable receipt use `errors.As(err, &detail)` with `var detail *clob.OrderReceiptError`. Its `OrderID` is an unverified lookup hint. The previous output may belong to an older request. Reconcile before retrying.

### Order rejection codes

After a successful HTTP call, use `ErrorCode()` on the single receipt or on each valid batch item. The method returns a `clob.OrderResponseErrorCode` computed from the receipt. It leaves `success`, `status`, `orderID`, `errorMsg` and amounts unchanged. No code is added to the JSON. `ErrorMsg` is a plain string. Absent, null and empty messages read as `""`. JSON exports always include `errorMsg`. Nil trade and transaction lists are omitted and explicit empty arrays remain `[]`. An absent amount stays absent, so a minimal HTTP receipt can still lack amounts required by the official SDK models.

```go
if err := client.PostOrder(ctx, &req, &resp); err != nil {
    return err
}
switch resp.ErrorCode() {
case clob.OrderErrorNone:
    fmt.Println("Accepted", resp.OrderID)
case clob.OrderErrorInsufficientBalance:
    fmt.Println("Check balance and allowance", resp.ErrorMsg)
default:
    fmt.Println(resp.ErrorCode(), resp.Status, resp.ErrorMsg)
}
```

| Constant in `clob` | Value | Meaning |
|---|---|---|
| `OrderErrorNone` | `""` | Accepted, including delayed orders |
| `OrderErrorUnmatched` | `unmatched` | Unmatched at placement |
| `OrderErrorMarketNotReady` | `market_not_ready` | Market cannot process new orders yet |
| `OrderErrorInsufficientBalance` | `not_enough_balance` | Insufficient balance or allowance |
| `OrderErrorInvalidNonce` | `invalid_nonce` | Invalid nonce |
| `OrderErrorInvalidExpiration` | `invalid_expiration` | Invalid expiration |
| `OrderErrorPostOnlyWouldCross` | `post_only_would_cross` | Post-only order would cross the book |
| `OrderErrorPostOnlyMode` | `post_only_mode` | Market restricted to post-only orders and cancellations |
| `OrderErrorFOKNotFilled` | `fok_not_filled` | FOK order could not fill completely |
| `OrderErrorFAKNotFilled` | `fak_not_filled` | FAK order found no matching orders |
| `OrderErrorCanceled` | `canceled` | Canceled at placement without a more specific reason |
| `OrderErrorUnknown` | `unknown` | Unrecognized rejection or nil receipt |

`IsAccepted()` determines acceptance. For other receipts, `unmatched` takes precedence. Specific venue messages, including a balance or allowance message with extra detail, take precedence over `canceled`. The [Python SDK](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/models/clob/order_response.py#L152) supplies the code names used here. The [TypeScript SDK](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/bindings/src/clob/order-response.ts#L184) calls the combined balance and allowance reason `insufficient_balance_or_allowance`. Acceptance requires `success: true`, a nonblank order ID, an exactly empty message and the exact status `live`, `matched` or `delayed`. A whitespace-only message is preserved and cannot indicate acceptance. An unexpected status on an otherwise successful placement needs reconciliation.

`OrderErrorUnknown` describes a receipt whose rejection reason could not be classified. `ErrOrderResultUnknown` is a submission error that requires reconciliation. Check the returned Go error before using the receipt. HTTP failures use `APIError.Code` when available.


A successful `SendHeartbeat` requires a nonblank `heartbeat_id`. An invalid acknowledgment leaves the prior output intact. A repeated trade cursor returns `ErrTradeCursorRepeated` and no partial history.

## Protocol V2, Deposit Wallets & CTF Helpers

- `OrderBuilder`, `SignOrder` and `SignDepositWalletOrder` detect structured Protocol V2 asset IDs. `WithSignOrderProtocolV2(true)` explicitly selects ExchangeV3 and domain `"3"`. Preflight checks the original domain of a locally signed order. JSON serialization omits that domain, so supply the original market options after transport.
- Automatic helpers require `minimum_tick_size` and, for V1, an explicit `neg_risk` boolean. Both builders reject unsupported nonempty ticks.
- For market SELLs the builder rounds shares down to two decimal places, then rounds the minimum proceeds up to the precision for the tick. Ticks `0.1`, `0.01`, `0.005`, `0.0025`, `0.001` and `0.0001` use 3, 4, 5, 6, 5 and 6 decimal places respectively. An omitted manual tick uses four places.
- For market BUYs with a supported tick, shares round down to the corresponding precision. For an explicit BUY cap the builder rejects an implied price that could reach the next executable price at the finest tick. Without a tick, it retains conservative rounding. Use `BuildMarketOrderForToken` to fetch the current tick.
- **Deposit Wallet derivation & session-signer batches**: `DeriveDepositWalletAddress` defaults to ERC-1967 Beacon derivation (`DeriveBeaconDepositWalletAddress`); use `DeriveUupsDepositWalletAddress` for legacy UUPS wallets or `ResolveDepositWalletAddress` to auto-detect on-chain via factory `beacon()`. Set `SessionSigner: true` on `DepositWalletBatchArgs` / `DepositWalletCTFArgs` for ERC-6492-wrapped `WALLET` batches.
- **Protocol V2 position ops**: `NormalizeV2ConditionID`, `MaxApprovalAmount()` (returns `MAX_UINT256`, required for pUSD approvals starting Dec 29, 2026), `BuildV2SplitPositionTx`, `BuildV2MergePositionsTx`, `BuildV2RedeemPositionTx`, RPC/Relayer/DepositWallet wrappers, `V2PositionBalance`, `V2GetPayout`.
- **Protocol V2 NegRisk Router ops**: `NormalizeV2NegRiskEventID`, `ParseV2NegRiskConditionID`, `BuildV2ConvertTx` / `V2Convert*`, `BuildV2HorizontalSplitTx` / `V2HorizontalSplit*`, and `BuildV2HorizontalMergeTx` / `V2HorizontalMerge*` (direct RPC, SAFE/PROXY Relayer, and Deposit Wallet).
- **Protocol V2 Directional Router ops**: `NormalizeV2DirectionalEventID`, `ParseV2DirectionalConditionID`, `IsV2DirectionalConditionID`, `BuildV2SplitDirectionalTx` / `V2SplitDirectional*`, and `BuildV2MergeDirectionalTx` / `V2MergeDirectional*` (direct RPC, SAFE/PROXY Relayer, and Deposit Wallet).
- **Legacy v1 CTF helpers**: `SplitPosition*`, `MergePositions*`, `RedeemPositions*`, `RedeemNegRisk*`, `ConvertPositions*`.
- **Combinatorial RFQ**: use the dedicated `combo` and `combo/ws` packages (legacy single-market `/rfq/*` endpoints have been removed).

## Builder & Rewards API (AuthL2 + Public)

| Method | Auth | Description |
|---|---|---|
| `CreateBuilderAPIKey` / `GetBuilderAPIKeys` / `RevokeBuilderAPIKey` | L2 | Manage builder API keys |
| `GetBuilderTrades` | None | Builder trade history |
| `GetBuilderFees` | None | Builder fee summary by code (`GET /fees/builder-fees/{builderCode}`) |
| `GetCurrentRebates` | None | Maker rebates for a date and nonzero maker address |
| `GetEarningsForUserForDay` / `GetTotalEarningsForUserForDay` | L2 | User daily earnings (incl. `native_earnings` & `sponsored_earnings`) |
| `GetRewardPercentages` / `GetUserEarningsAndMarketsConfig` | L2 | Reward percentages & markets |
| `GetCurrentRewards` / `GetRewardsMarketsMulti` / `GetRewardsForMarket` | None | Public active reward campaigns |

## Request checks

Use `clob.WithSessionWallet(wallet)` with a trusted Deposit Wallet address for signing, single and batch order submission, WALLET batch signing and `CheckOrderApproval`. `GetSessionSigners` requires an owner client and verifies that the returned wallet matches the owner's Beacon or UUPS address. `clob.WithSessionSigner(true)` alone enables signing but provides no wallet binding for approval checks. This defaults to POLY_1271 and blocks wallet-wide cancellation and session management. Only the owner may cancel across sessions, using 1–1000 order hashes or `All: true`. A nil `SessionKeys` slice omits the filter. An explicit list requires 1–50 EVM addresses. `DropNotifications` requires nonblank IDs.

For reward filters, `nil` omits the key. Use `new(false)` for `Sponsored` and `new(clob.Float64(0))` for a zero threshold. Use `GetTotalEarningsForUserForDayWithParams` for per-asset totals. Read market fees from `ClobMarketInfo.FeeDetails`. `GetBuilderFees` reports separate builder rates.
