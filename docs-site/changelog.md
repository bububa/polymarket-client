---
outline: deep
---

# Changelog

## v1.6.0 (2026-12-29)

- Add [Perps REST and WebSocket clients](/api/perps) for perpetual futures, including market data, account queries, proxy management, trading, pUSD funding, and Builder fees.
- Support concurrent WebSocket orders, cancel-on-disconnect, subscription recovery, and bounded retries for identified `order_in_flight` cancellations.
- Add `shared.Slice[T]` to reject `null` and empty-object entries in JSON arrays without publishing a partial result.

## v1.5.1 (2026-12-28)

### Fixed

- Synchronize the PolyBolt 4008 policy-close test with successful connection establishment to prevent intermittent CI failures. The test continues to verify that a policy violation does not trigger reconnection.

### Dependencies

- Update `github.com/gorilla/websocket` to v1.5.3 and OpenTelemetry to v1.47.0, with the associated dependency updates including `github.com/stretchr/testify` v1.12.1.

## v1.5.0 (2026-12-28)

### Breaking changes

- Batch market-data `ByQuery` helpers send POST arrays. Price queries require explicit sides. Order books must match the requested asset. Depth pricing requires a positive minimum order size.
- Validate trade filters, complete trades, maker fills and empty page counts. Set `BeforeSet` or `AfterSet` to send Unix zero. Use `Decimal` for user `OrderEvent` prices and sizes.
- Keep strict PnL decoding inside the HTTP client to preserve fields beside embedded `UserPnlPoint`. Reject blank HTTP `fees`.
- Check `MarketOrderPreview.CanBuildExplicit` before rebuilding a preview. Round estimated platform fees to five places. BUY supports optional `ConservativeBudget` with `MaxSpend`.
- Preserve diagnostic IDs in `OrderReceiptError` and flag ambiguous gateway responses for reconciliation. RFQ signing also checks relative price error. `RFQRejectionCodeFromError` classifies gateway rejections separately from terminal outcomes.

- CLOB `Trade` and user `TradeEvent` now expose `Price` and `Size` as `Decimal`. `MakerOrder` uses `Decimal` for `Price` and `MatchedAmount`.
- Require pagination metadata on standard order and trade pages, verify trade filters and reject incomplete PnL points and invalid volume totals. GTD requires a positive expiry. GTC accepts missing, null, empty and zero expiry.
- Reject inconsistent micro-quotes. A received invalid create response with an RFQ ID now returns `*combo.RFQValidationError`. Unknown submissions still wrap `ErrRFQResultUnknown`.
- Use exact `Decimal` for `Price`, `OriginalSize` and `SizeMatched` on CLOB HTTP order reads. The three market timestamps `GameStartTime`, `EndDateISO`, `AcceptingOrderTimestamp` and Gamma `Market.FeeType` now use pointers.
- Validate RFQ amounts and maker echoes, order filters, GTD expiration, page counts, and user PnL and volume responses. Preserve accepted receipts with `ErrInvalidOrderDetails` for negative amounts or empty trade IDs.

- Builder RFQ quotes must match the condition and both outcome IDs derived from the requested legs. Automatic market pricing uses executable size and the fee-adjusted BUY budget at each ask.
- Require complete order query results and valid settlement hashes. Match placement statuses exactly, preserve empty `errorMsg` on export and reject whitespace-only placement amounts. A lost response after writing a submission now signals an unknown result.
- Reject negative or reversed user-volume windows and unsupported user PnL intervals or fidelities before network I/O.

- Gamma `Market.OutcomePrices` and `RelatedMarket.OutcomePrices` now use `shared.MarketPrices` with nullable elements. Check each price for `nil` before dereferencing.
- Session wallets bind order signing, placement and WALLET batches. `GetSessionSigners` requires an owner and verifies the response wallet. Unsupported nonempty ticks and incomplete automatic market settings now return errors.

- Market orders require a price by default. Set `MarketOrderArgsV2.AutoPrice` to enable order-book pricing for token helpers. Explicit BUY caps and SELL floors take precedence.
- `PostOrderResponse.MakingAmount` and `TakingAmount` now use `*clob.Decimal`, an alias of `*shared.Decimal` embedding `decimal.Decimal` in wire units. Check for nil before reading amounts. `ErrorMsg` is a plain string. Missing, null and empty messages all read as `""`.
- Builder RFQ signing requires the original verified response from `CreateRequest` for the configured wallet and chain. Both the maker amount and the total required balance must fit the requested budget.
- Removed Gamma `MarketMakerAddress` from both market filters. Data queries validate wallet addresses and normalize protocol IDs by endpoint. Split CSV input into one ID per slice element.
- Removed `gamma.Market.SecondsDelay`. Use `TakerDelayMs` when present. Gamma event and series relations and tag templates now use typed slices. `EventMetadata` is a map of raw JSON values.
- Structured V2 IDs select ExchangeV3 automatically. Session-key approval checks require `WithSessionWallet`. Tick-aware market BUY orders with explicit prices round shares down and reject amounts that can cross the next executable price.

- Removed the 14 legacy market and trade fee fields. Read `ClobMarketInfo.FeeDetails` or `gamma.Market.FeeSchedule`. Builder rates remain separate.
- Removed `ws.BookEvent.Hash` and `ws.PriceChangeEvent.Hash`. Use `Sequence()` per asset. Removed `relayer.SubmitTransactionResponse.TransactionHash`. Call `WaitTransaction` with `TransactionID` for the broadcast hash.
- Reward `Sponsored` fields now take `*bool`. The six multi-market min/max price, spread and volume fields take `*clob.Float64`. Use `new(false)` and `new(clob.Float64(0))` for explicit filters.
- PolyBolt `EsportsSeriesDoc.Games` and `RecentPlays` now contain `[]EsportsGame` and `[]EsportsPlay`.
- Invalid orders, empty cancellation and notification selectors, invalid wallet hashes, session keys, dates and unsupported Gamma/Data filters fail before transport. Nil outputs return `ErrNilOutput` on the corrected endpoints.

### Deprecated

- Gamma `GetMarkets` and `GetEvents` are scheduled for retirement. Use `ListMarketsKeyset` and `ListEventsKeyset`.

### Added and fixed

- Handle prefixed settlement statuses, retain raw REST trade status and deduplicate placement hashes.
- Add `PreviewMarketOrder` with requested depth price, executable order, unsigned amounts and budget estimates. Automatic pricing and previews check the book minimum against rounded shares.
- Add RFQ `FailureReason` methods, `RFQFailureReasonFromError` and `ErrRemoteBuilderSigning`. Preserve gateway details and distinguish local signing failures from ambiguous writes.
- Add read-only `EstimateMarketPrice`, aggregate BUY fees across order book levels and preserve output on signing errors.
- Add RFQ `MinReceiveE6`, requester identity fields and remote Builder signing. Preserve HTTP error details for truncated receipts and mark truncated 5xx submissions as uncertain.
- Normalize mixed-case PnL filters and restore support for quoted decimal formats in order reads.

- `clob.PostOrderResponse.ErrorCode()` classifies eleven placement rejection reasons for individual and batch orders. It preserves venue text and keeps HTTP errors separate. Accepted receipts return `clob.OrderErrorNone`.

- `SignDepositWalletOrder` shares protocol detection, domain recording and client session signing with `SignOrder`. Market SELL orders use the tick's amount precision and round proceeds up when needed to preserve the minimum price.
- Order receipts preserve missing and zero values through JSON encoding, including embedded receipts and slices. Order reads reject mismatched IDs and missing lists. CLOB, RFQ and relayer submissions report missing 2xx receipts as unknown outcomes.
- Order books expose `Version`. RFQ creation decodes `request.created_at` and `RFQConflict` exposes contradictory legs. Confirmed account and RFQ results require valid transaction hashes.
- Decode Gamma time offsets with seconds, sports line metadata, resolved team colors, event US IDs and market counts. Simplified CLOB markets expose `Version`.

- Added `WaitForOrderFillSettlement` and `Market.OutcomeAssets`. Added sampling market protocol versions, Gamma primary tag IDs, trading eligibility, resolution metadata and augmented NegRisk flags.
- Reject missing heartbeat acknowledgments, incomplete order and relayer receipts, and cyclic trade cursors. Validate all four automatic order helper outputs before fetching market data. Recheck session deadlines after nonce lookup.
- Decode English calendar dates on historical Gamma markets without changing other time fields.

- Added public Gamma `ListMarketNotifications`, typed Gamma metadata, `CheckOrderApproval`, `WithSessionSigner`, `RefreshOrderBook`, `WaitForComboFill` and `ExecutePlan`.
- Reused HTTP outputs no longer retain stale fields across successful calls. Read `ErrorAck.Message` for PolyBolt subscription errors, including per-feed `4012` denials.
- Normalized token lookups, scoped reward filters by endpoint, added Builder trade asset aliases and checked Protocol V2 signatures against the official unified Python SDK 0.24.0.

## v1.4.0 (2026-12-27)

### Breaking Changes

- **Go Best-Practices & Zero-Copy API Refactor (all 12 packages)**: converted direct non-trivial struct request/filter/args parameters to `*T` and struct/Page returns to caller-provided `out *T` with `ErrNilOutput` pre-checks before HTTP I/O; exported `data.ErrNotFound`, `polybolt.ErrEmptyPayload`, and `combo/ws.ErrSessionClosed`; pointerized `combo/ws` `Event` types (`*QuoteRequestEvent`, etc.) and `polybolt.Client.Events()` (`<-chan *Envelope` + `(*Envelope).Decode*(out *T) error`); unified all HTTP packages onto `internal/polyhttp` with 32 MiB bounded reads; eliminated reflection in `clob/`, fixed `clob/ws` & `polybolt` per-connection watchdog lifecycles, and collapsed redundant WebSocket JSON unmarshals.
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
