---
outline: deep
---

# Changelog

## Unreleased

### Breaking Changes

- **Removed deprecated CLOB APIs**: deleted `GetPreMigrationOrders`, `GetPricesHistory`, `GetBatchPricesHistory` (`POST /batch-prices-history`, `410 Gone`), `GetFeeRate`, `GetFeeRateByTokenID` (`GET /fee-rate*`, deprecated Dec 9, 2026), `GetMarkets`, `GetMarket`, `GetBuilderFeeRate`, legacy single-market `/rfq/*` methods, legacy `POST /heartbeats`, `OpenOrder.AssociateTrades`, `ws.OrderEvent.AssociateTrades`, `RewardsMarketsMultiParams.EventIDs`, `V2Host`, and `AmoyHost`.
- **CLOB API fixes**: `UpdateBalanceAllowance` now uses `GET /balance-allowance/update` with query params and supports `CONDITIONAL-V2`; `PostOrderRequest` separates `postOnly` and `deferExec`; `PostOrders` enforces max 15 orders and removes query flags; `CancelOrders` and `CancelWalletOrders` both enforce max 1000; `PostOrderResponse.TradeIDs` uses `tradeIDs`; `SendHeartbeat` targets `POST /v1/heartbeats` with rotating `heartbeat_id`; `RewardsMarketsMultiParams.EventID` is `[]int`; `ClobMarketInfo.NegRisk` and nullable `FeeInfo` fields use pointers; `clob.APIError` is now an alias of `polyhttp.APIError` so `errors.As` matches errors across all 6 HTTP packages.
- **Deposit Wallet Beacon default**: `DeriveDepositWalletAddress` now defaults to ERC-1967 Beacon derivation (`DeriveBeaconDepositWalletAddress`); legacy UUPS derivation remains available via `DeriveUupsDepositWalletAddress` and on-chain auto-detection via `ResolveDepositWalletAddress`.
- **Data API v2 rewrite**: removed all retired v1 endpoints (`GetHealth`, `GetClosedPositions`, `GetMarketPositions`, `GetTraded`, `DownloadAccountingSnapshot`, `/v1/*`) and implemented all 22 `/v2/*` endpoints with `condition`, cursor pagination (`Page[T]`), and `snake_case` fields.
- **Replaced RTDS with PolyBolt**: deleted `clob/ws/rtds/` and added `clob/ws/polybolt/` (`wss://ws-live-v2.polymarket.com/ws`).
- **Combos RFQ, Relayer & Gamma fixes**: `combo.SubmitQuote`/`CancelQuote` write full `*RFQSnapshot` into their pre-allocated output; `combo.RespondLastLook` writes `*MakerConfirmationResult`; `relayer.Transaction.ProxyAddress` (`json:"proxyAddress"`) replaces `ProxyWallet`; `gamma.GetPublicProfile` uses `GET /public-profile?address=...` and `gamma.GetCommentsByUserAddress` uses `GET /comments/user_address/{user_address}`.

### Additions

- **Protocol V2 & Directional Markets**: Polygon Exchange V3 contracts + `SafeMultisendCallOnly`, domain `"3"` order signing (`WithSignOrderProtocolV2`), ERC-6492 session signer wrapping (`WithOrderBuilderSessionSigner` & `DepositWalletBatchArgs.SessionSigner`), V2 position helpers (`clob/v2_positions.go`, incl. `MaxApprovalAmount()` for Dec 29 `MAX_UINT256` pUSD approvals), V2 NegRisk Router helpers (`clob/v2_neg_risk.go`: `convert`, `horizontalSplit`, `horizontalMerge`), V2 Directional Router helpers (`clob/v2_directional.go`: `NormalizeV2DirectionalEventID`, `ParseV2DirectionalConditionID`, `splitDirectional`, `mergeDirectional`), and `combo.CollateralReturnClient` Directional Plan API (`PlanDirectional`, `PlanDirectionalSplit`, `SubmitDirectional`).
- **Dec 2026 Contract & Telemetry Updates**: `RateLimitTierResponse.RateLimitMultiplier`/`EffectiveLimits`, `Trade.MatchTimeMicro`/`ws.TradeEvent.MatchTimeMicro` (`MatchedAt()`), `PostOrderResponse.IsAccepted()` (rejecting placement-time `status: "canceled"`), `ws.BookEvent`/`PriceChangeEvent` tolerant `Epoch`/`Seq` (`Sequence()`) + optional `Hash`, `polyhttp.NewAPIError` non-400 `snake_case` `Code` promotion, `data.Position.Metadata` + directional `ActivityType*` constants, and `gamma.Event.ModuleType` + `gamma.Market.Instrument()`.
- **Deposit Wallet Session Keys**: relayer authorization/revocation endpoints and CLOB `GetSessionSigners` / `AuthorizeSessionSigner` / `RevokeSessionSigner`.
- **CLOB additions**: `GetWalletOpenOrders`, `CancelWalletOrders`, `GetMarketsLiveActivity`, typed `NotificationType` 1..11 + `Notification.DecodePayload()`, `WithReadonlyAPIKey`, `GetGeoblock`, `GetRateLimitTier`, GET batch market-data endpoints, `OrderBookSummary.BestBid()`/`BestAsk()`, strict 180s GTD minimum expiration, and non-GTD expiration rejection.
- **Gamma additions**: `Market.Version`, `Market.PositionIDs`, `Market.OutcomeAssetIDs()`, `GetStatus`, `GetMarketTags`, `ListMarketClarifications`, `GetTakerTiers`, `GetMakerTiers`, full search & sports metadata.
- **Relayer, Combos & Bridge additions**: `relayer.DeploySafe` (`SAFE-CREATE`), `relayer.IsDeployed` (`SAFE` | `WALLET`), `/v1/account/transactions/params` preference with `/relay-payload` fallback, `combo.CollateralReturnClient`, `combo.BuilderRFQClient`, `bridge` `X-Builder-Code` header, `Tron` addresses, and `/status` cursor pagination (`StatusParams`, `NextCursor`).
- **CLOB WebSocket & PolyBolt additions**: `WithMarketLevel`, `WithBetaEndpoint`, `WithMaxConnectionLifetime`, lossless `DecodeEvent` (`*PriceChangeBatchEvent`) / `DecodeEvents`, `BookEvent`/`NewMarketEvent` metadata, `OrderStatus.IsCanceled()`, full all-markets/scoped user-channel sync, and PolyBolt 60 KB frame auto-splitting + 110 ms control-frame pacing.
- **Structured `APIError` & Rate-Limit Telemetry**: exposes `Code`, `Parameter`, `Retryable`, `TraceID`, `RetryAfter`, `RetryAfterSeconds`, and `ExpectedHeartbeatID` (including Gateway `{"code","message"}` envelopes), plus opt-in `clob.WithRateLimitHandler` for `Poly-RateLimit-*` headers.
- **Parity & Validation Hardening**: dual string/`SportsMetadata` decoding on `gamma.Event.Sport`, Type 6 `ChildCommentNotificationPayload`, `combo` ERC-6492 `SessionSigner` support (`QuoteOptions` & `SignTakerOrderOptions`), `relayer.ErrTransactionNotFound` retry in `WaitTransaction`, `PROXY` `/relay-payload` fallback & `ProxyWallet` auto-derivation, `clob/ws` atomic replay-before-swap, PolyBolt `SetAccessToken` & lifecycle/pacing hardening, and strict scalar/parameter validation across `shared`, `data`, `gamma`, and `bridge`.

## v1.0.1 – v1.3.7

- Pre-allocation getter API (`GetMarket`, `GetOrderBook`, `GetClobMarketInfo`, `SubmitTransaction`, CTF builders).
- Gamma `Market.ID`, `Event.ID`, `Series.ID`, and `Tag.ID` standardized as `shared.Int` (accepting JSON numbers or quoted numeric strings).
- `clob.OrderBuilder`, deposit wallet `POLY_1271` signing, `WALLET-CREATE`/`WALLET` relayer support, CTF & neg-risk `ConvertPositions` helpers, `combo` / `combo/ws` packages, Gamma keyset pagination, and `clob/ws` stale detection + `WithOrderBookInitialDump`.
