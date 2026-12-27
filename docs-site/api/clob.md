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
| `GetOrderBooks` / `GetOrderBooksByQuery` | Batch order books (`POST /books` / `GET /books`) |
| `GetMidpoint` | Midpoint price (`GET /midpoint`) |
| `GetMidpoints` / `GetMidpointsByQuery` | Batch midpoints (`POST /midpoints` / `GET /midpoints`) |
| `GetPrice` | Price by side (`GET /price`) |
| `GetPrices` / `GetPricesByQuery` | Batch prices (`POST /prices` / `GET /prices`) |
| `GetSpread` / `GetSpreads` | Bid-ask spread (`GET /spread`, `POST /spreads`) |
| `GetLastTradePrice` | Last trade (`GET /last-trade-price`) |
| `GetLastTradesPrices` / `GetLastTradesPricesByQuery` | Batch last trades (`POST` / `GET` max 500) |
| `GetTickSize` / `GetTickSizeByTokenID` | Tick size (`GET /tick-size`, `/tick-size/:id`) |
| `GetNegRisk` / `GetNegRiskByTokenID` | Neg-risk flag (`GET /neg-risk`, `/neg-risk/:id`) |
| `GetMarketTradesEvents` / `GetMarketsLiveActivity` | Live market activity snapshot (`GET /markets/live-activity/:id` / `POST /markets/live-activity`) |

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
| `GetTrades` | User trade history (`GET /data/trades`; `Trade.MatchedAt()` prefers microsecond `MatchTimeMicro`) |
| `IsOrderScoring` | Check order scoring (`GET /order-scoring`) |
| `AreOrdersScoring` / `AreOrdersScoringByQuery` | Batch scoring check (`POST` / `GET /orders-scoring`) |
| `CheckOrderApproval` | Read the exchange allowance for BUY or operator approval for SELL without modifying the wallet |
| `GetBalanceAllowance` / `UpdateBalanceAllowance` | Query or refresh (`GET /balance-allowance/update`) balance/allowance (`COLLATERAL`, `CONDITIONAL`, `CONDITIONAL-V2`) |
| `SendHeartbeat` | Send rotating heartbeat (`POST /v1/heartbeats`) |
| `GetNotifications` / `DropNotifications` | Fetch or drop notifications (`Notification.DecodePayload()` supports typed `NotificationType` 1..11) |

### Order reads and session keys

Order reads default to L2. For a separate Builder client, pass `clob.WithBuilderOrderCredentials(builderCreds)` with `clob.Credentials` from `CreateBuilderAPIKey`. Only `GetOrder`, `GetOpenOrders` and `GetOpenOrdersPage` use the four Builder HMAC headers. The [order list reference](https://docs.polymarket.com/api-reference/trade/get-user-orders) describes Builder access, but its listed security scheme only specifies L2. The Builder-only header combination has been tested against a mock server.

Session authorization and revocation require a Beacon or UUPS wallet derived from the owner. Omitted scopes default to `ALL`. An explicit empty slice is rejected. By default these methods return the submission receipt. Set `WaitForReady: true` with L2 credentials to wait for authorization confirmation and matching active scopes and expiry, or for removal after revocation. Each polling stage defaults to 200 seconds without a context deadline. A failed operation or later polling error leaves a valid submission receipt available for reconciliation.

### Market orders

`BuildMarketOrderForToken` estimates a missing `Price` using FOK depth. `CreateAndPostMarketOrderForToken` uses the requested FOK or FAK policy. The client walks asks by increasing price for BUY and bids by decreasing price for SELL. FOK requires sufficient depth. FAK permits a partial fill down to the worst available level. Always supply `Price` for an explicit limit or an offline build.

Optional `MarketOrderArgsV2.MaxSpend` estimates the total BUY budget. The token helpers fetch platform fees and, for a nonzero builder code, the builder taker rate. For an offline build pass `CreateOrderOptions.BuyFees` with fractional rates. A verified fee-free market uses `&clob.MarketBuyFees{}`. The builder divides the budget by the cost per unit of principal and rounds down to cents. Actual fees depend on execution. The older `AdjustBuyAmountForFees` helper retains its conservative formula.

### Response handling

Check `err` first. `ErrOrderResultUnknown` means the placement receipt is incomplete. A malformed element leaves a gap at its zero-based response index. Only use request indices when the counts agree. On a count mismatch, results follow server order and all placements need reconciliation. Confirm the venue state before resubmitting. A valid rejection returns a receipt with `IsAccepted() == false`.

The maker and taker amounts are `decimal.Decimal` in the original response units. Use `HasMakingAmount`, `HasTakingAmount` and `HasErrorMsg` to detect omitted fields. An explicit empty amount string counts as present and decodes to zero. The three-key OpenAPI receipt remains valid. A zero amount alone cannot establish fill status. Decimal comparisons use `Equal` or `Cmp`. Use `WaitForOrderFillSettlement(ctx, &resp)` for fills at placement. Later fills on a resting order are outside that call. If all reported fills fail, the error wraps `ErrOrderFillsFailed`. With no trade IDs, the method returns the receipt's hashes without polling.

Use `receipt.MarshalReceiptJSON()` to preserve omitted amounts and error messages. Standard `json.Marshal` includes the zero values of those fields and keeps adjacent fields when the receipt is anonymously embedded. For decoding an enclosing record, use a named receipt field or an explicit decoder since `PostOrderResponse` implements `UnmarshalJSON`.

A successful `SendHeartbeat` requires a nonblank `heartbeat_id`. An invalid acknowledgment leaves the prior output intact. A repeated trade cursor returns `ErrTradeCursorRepeated` and no partial history.

## Protocol V2, Deposit Wallets & CTF Helpers

- `OrderBuilder`, `SignOrder` and `SignDepositWalletOrder` detect structured Protocol V2 asset IDs. `WithSignOrderProtocolV2(true)` explicitly selects ExchangeV3 and domain `"3"`. Preflight checks the original domain of a locally signed order. JSON serialization omits that domain, so supply the original market options after transport.
- Automatic helpers require `minimum_tick_size` and, for V1, an explicit `neg_risk` boolean. Both builders reject unsupported nonempty ticks.
- For market SELLs the builder rounds shares down to two decimal places, then rounds the minimum proceeds up to the precision for the tick. Ticks `0.1`, `0.01`, `0.005`, `0.0025`, `0.001` and `0.0001` use 3, 4, 5, 6, 5 and 6 decimal places respectively. An omitted manual tick uses four places.
- For market BUYs with a supported tick, shares round down to the corresponding precision. The builder rejects an implied price that could reach the next executable price at the finest tick. Without a tick, it retains conservative rounding. Use `BuildMarketOrderForToken` to fetch the current tick.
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
