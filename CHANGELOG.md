# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [v1.6.0] - 2026-12-29

### Added

- Add `perps` and `perps/ws` for perpetual futures market data, account queries, proxy management, signed trading, Polygon pUSD funding, Builder fees, and account programs.
- Support concurrent Perps WebSocket trading, cancel-on-disconnect, subscription recovery, and explicit resync events. Add bounded retries for identified `order_in_flight` cancellation results and HTTP controls for active TWAPs.
- Add `shared.Slice[T]` for JSON arrays that reject `null` and empty-object records before publishing a response.

## [v1.5.1] - 2026-12-28

### Fixed

- Synchronize the PolyBolt 4008 policy-close test with successful connection establishment to prevent intermittent CI failures. The test continues to verify that a policy violation does not trigger reconnection.

### Dependencies

- Update `github.com/gorilla/websocket` to v1.5.3 and OpenTelemetry to v1.47.0, with the associated dependency updates including `github.com/stretchr/testify` v1.12.1.

## [v1.5.0] - 2026-12-28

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

## [v1.4.0] - 2026-12-27

### Breaking Changes

- **Go Best-Practices & Zero-Copy API Refactor (all 12 packages)**:
  - **Pointer inputs & `out *T` pre-allocation for struct/Page APIs**: Converted direct non-trivial struct request/filter/args parameters to `*T` and struct/Page return methods to caller-provided `out *T` across `clob`, `data`, `gamma`, `bridge`, `relayer`, `combo`, `combo/ws`, and `clob/ws/polybolt` (while keeping slice/map returns `([]T, error)` / `(map[K]V, error)`, constructors `New(Config)`, `WithCredentials`/`WithIdentity`, and variadic optional params idiomatic). Exported `ErrNilOutput` guards across packages before HTTP I/O.
  - **Sentinel errors for empty/null payloads**: Added `data.ErrNotFound` (`GetUserStats`, `GetUserLeaderboardRank`) and `polybolt.ErrEmptyPayload` (`DecodeBestBidAsk`, `DecodeEsportsSeries`), plus `combo/ws.ErrSessionClosed`.
  - **Pointerized WebSocket events & zero-copy tick decoding**: Switched `combo/ws` `Event` implementations to pointer receivers (`*QuoteRequestEvent`, `*ConfirmationRequestEvent`, `*ExecutionUpdateEvent`, `*TradeEvent`, `*UnknownEvent`), switched `polybolt.Client.Events()` to `<-chan *Envelope` with `(*Envelope).Decode*(out *T) error`, and converted `clob.WithRateLimitHandler` to `func(*RateLimitInfo)` and `clob.Contracts` to return `(*ContractConfig, error)`.
  - **Removed deprecated/retired CLOB endpoints and fields**:
  - Deleted `GetPreMigrationOrders` (`/data/pre-migration-orders`), `GetPricesHistory` (`/prices-history`), `GetBatchPricesHistory` (`POST /batch-prices-history`, `410 Gone` since Dec 11, 2026; use `data.Client.GetPricesHistory`), `GetFeeRate` / `GetFeeRateByTokenID` (`GET /fee-rate`, `/fee-rate/{token_id}`, deprecated Dec 9, 2026; read `ClobMarketInfo.FeeDetails` or `gamma.Market.FeeSchedule`), `GetMarkets` (`/markets`), `GetMarket` (`/markets/:id`), `GetBuilderFeeRate` (`/builder/fee-rate`), legacy single-market `/rfq/*` methods & types (use `combo` and `combo/ws` for combinatorial RFQs), legacy `POST /heartbeats`, `OpenOrder.AssociateTrades`, `ws.OrderEvent.AssociateTrades`, `RewardsMarketsMultiParams.EventIDs`, `V2Host`, and `AmoyHost`.
  - Changed `RewardsMarketsMultiParams.EventID` from `[]string` to `[]int`.
  - Fixed `UpdateBalanceAllowance` from `POST` JSON to `GET /balance-allowance/update` with query parameters; `BalanceAllowanceParams.SignatureType` is always serialized so explicit EOA `0` is never omitted.
  - Replaced `OrderBuilder` `deferExec *bool` parameter with `*PostOrderOptions` separating `PostOnly` and `DeferExec` JSON fields; only `PostOnly` is restricted on `FOK`/`FAK`.
  - Removed query flags from `PostOrders(ctx, reqs)` (now per-order JSON fields) and enforced official batch limits (`PostOrders` max 15, `CancelOrders` max 1000, `CancelWalletOrders` max 1000).
  - Switched `DeriveDepositWalletAddress` to ERC-1967 Beacon derivation by default (aligning with `ts-sdk` and new Polymarket Deposit Wallets); legacy UUPS derivation remains available via `DeriveUupsDepositWalletAddress` and on-chain auto-detection via `Client.ResolveDepositWalletAddress`.
  - Updated `SendHeartbeat(ctx, heartbeatID, out)` to `POST /v1/heartbeats` with rotating `heartbeat_id`.
  - Changed `ClobMarketInfo.NegRisk` and `FeeInfo` nullable fields to pointers (`*bool`, `*Float64`, `*Int`, `*Time`) so omitted/null fields are not folded into zero values.
  - Fixed `PostOrderResponse.TradeIDs` JSON tag to `tradeIDs`.
- **Rewrote `data/` for Data API v2**:
  - Deleted all retired Data API v1 endpoints (`GetHealth`, `GetClosedPositions`, `GetMarketPositions`, `GetTraded`, `DownloadAccountingSnapshot`, all `/v1/*` routes) and v1 `offset`/`market` parameters.
  - Implemented all 22 official `/v2/*` endpoints using `condition`, cursor pagination (`Page[T]` with `{data, pagination}`), and `snake_case` JSON fields.
- **Replaced `clob/ws/rtds/` with `clob/ws/polybolt/`**:
  - Deleted the retired `clob/ws/rtds` package.
  - Added `clob/ws/polybolt` targeting `wss://ws-live-v2.polymarket.com/ws` with CLOB/AccessToken auth, `chainlink_api_key`, mandatory price `provider` pins, canonical lowercase `usd` symbols, snapshot + live envelopes (`seq`, `dropped`, `source`, `market_status`, `is_carried_forward`), non-closing `4010`/`4011` error acks, and close-code-aware reconnect (`4003` jittered reconnect, `4008`/`4001`/`1008` stop).
- **Updated `combo/` REST responses**:
  - `SubmitQuote` and `CancelQuote` now decode full `*RFQSnapshot`; `RespondLastLook` decodes `*MakerConfirmationResult` (`Snapshot` + `Execution`). Removed truncated `QuoteResponse`, `CancelQuoteResponse`, and `LastLookResponse`.
- **Fixed `relayer/` Transaction JSON field**:
  - Renamed `Transaction.ProxyWallet` (`json:"proxyWallet"`) to `Transaction.ProxyAddress` (`json:"proxyAddress"`) to match `relayer-openapi.yaml`.
- **Fixed `gamma/` endpoint paths and parameter separation**:
  - Fixed `GetPublicProfile` to `GET /public-profile?address=...` and `GetCommentsByUserAddress` to `GET /comments/user_address/{user_address}`.
  - Split `EventFilterParams` from `MarketFilterParams`.

### Added

- **Protocol V2 support (`clob/`)**:
  - Added Polygon Protocol V2 contract addresses (`ExchangeV3`, `PositionManager`, `Router`, `BinaryModule`, `NegRiskModule`, `AutoRedeemer`, `OracleAggregator`, `OOReporterModule`, `ChainlinkReporterModule`, `EOAReporterModule`, `DepositWalletBeacon`, `UMAAdapterV3`) and updated `pUSD` implementation address.
  - Added Exchange V3 domain `"3"` order signing (`WithSignOrderProtocolV2`, `WithSignOrderDomainVersion`) across EOA/Proxy/Safe and `POLY_1271`, plus ERC-6492 session signer signature wrapping (`WithSignOrderSessionSigner`, `WrapSessionSignerOrderSignature`).
  - Added V2 position helpers (`NormalizeV2ConditionID`, approval builders, `BuildV2SplitPositionTx`/`BuildV2MergePositionsTx`/`BuildV2RedeemPositionTx` + direct RPC/Relayer/Deposit Wallet wrappers, `V2PositionBalance`, `V2PositionBalanceBatch`, `V2GetPayout`).
  - Added `AssetConditionalV2 = "CONDITIONAL-V2"` for V2 balance/allowance queries and refreshes.
- **Deposit Wallet Session Keys (`relayer/` & `clob/`)**:
  - Added `relayer` `/v1/account/transactions/params`, `/v1/account/transactions/{id}`, `/v1/session-signers/authorizations`, and `/v1/session-signers/revocations` (with `Idempotency-Key`).
  - Added `clob` `GetSessionSigners`, calldata encoders, and `AuthorizeSessionSigner`/`RevokeSessionSigner` helpers.
- **New CLOB endpoints & helpers**:
  - Added `GetWalletOpenOrders` (`GET /data/wallet-open-orders`), `CancelWalletOrders` (`DELETE /cancel-wallet-orders`), `WithReadonlyAPIKey`, `GetGeoblock`, `GetRateLimitTier`, GET batch market data endpoints (`GetOrderBooksByQuery`, `GetMidpointsByQuery`, `GetPricesByQuery`, `GetLastTradesPricesByQuery`), `GetNegRiskByTokenID`, `AreOrdersScoringByQuery`, `StagingHost`, and `OrderBookSummary.BestBid()`/`BestAsk()`.
  - Expanded `ClobMarketInfo` (`gst`, `r`, `itode`, `ibce`, `oas`, `v`, `ao`, `aot`) and `TotalUserEarning` (`native_earnings`, `sponsored_earnings`).
- **Gamma additions**:
  - Added Protocol V2 `Market` fields (`Version`, `PositionIDs`, `ResolutionStatus`, `UMAResolutionStatus`, `FeeSchedule`) and `Market.OutcomeAssetIDs()`.
  - Added `GetStatus`, `GetMarketTags`, `ListMarketClarifications`, `GetTakerTiers` (`POST /tiers`), `GetMakerTiers` (`POST /v1/maker-tier/tiers`), full `SearchParams`/`SearchResults` (`Profiles`, `Pagination`), and complete `SportsMetadata`/`Team` fields.
- **Relayer & Bridge additions**:
  - Added `relayer.Client.IsDeployed` (and optional `walletType ...NonceType` on `IsSafeDeployed`) for `GET /deployed?type=SAFE|WALLET`.
  - Added `X-Builder-Code` header support & bytes32 validation, `Tron` deposit/withdrawal addresses, and `/status/{address}` cursor pagination (`StatusParams`, `StatusResponse.NextCursor`) to `bridge/`.
- **CLOB WebSocket enhancements (`clob/ws/`)**:
  - Added `WithMarketLevel` (`level` 1/2/3), `WithBetaEndpoint` (`/beta/ws/market`, `/beta/ws/user`), and `WithMaxConnectionLifetime` (proactive make-before-break rotation before the 24h limit).
- **Rich HTTP `APIError` & Rate-Limit Telemetry (`internal/polyhttp/`, `clob/`)**:
  - Exposed structured `Code`, `Parameter`, `Retryable`, `TraceID`, `RetryAfter`, `RetryAfterSeconds`, and `ExpectedHeartbeatID` parsed from error responses (including Gateway `{"code","message"}` envelopes) and `Retry-After` headers, plus opt-in `clob.WithRateLimitHandler` for `Poly-RateLimit-*` response headers.

### Fixed (Official SDK Parity Remediation)

- **Signing & Relayer (`internal/polyauth/`, `relayer/`)**:
  - Removed single-quote substitution from `HMACSignatureBytes` so L2/Builder HMAC signs the exact serialized JSON body matching `ts-sdk` and `clob-client-v2`.
  - Fixed `SafeSubmitTransactionRequest` to sign `accounts.TextHash(digest)` (EIP-191 `personal_sign`) before `packSafeSignature`, matching `builder-relayer-client` golden vectors byte-for-byte.
  - Added `nil` request guards in `SafeSubmitTransactionRequest` and `ProxySubmitTransactionRequest`, added `SubmitTransactionResponse.TransactionHash`, stopped sending `POLY_BUILDER_*` headers on `GET /relayer/api/keys`, and trimmed whitespace in Relayer input validation.
- **CLOB Endpoints, Fees & V2 Auto-Routing (`clob/`)**:
  - Added `TickSizeHalfCent` (`"0.005"`) and `TickSizeQuarterCent` (`"0.0025"`), `IsV2PositionID` bitmask classification (auto-routing `OrderBuilder.GetMarketOptions` for Protocol V2 position IDs), `GetBuilderFees` (`GET /fees/builder-fees/{builderCode}`), and `ValidateFeeSlippage` / `AdjustBuyAmountForFees`.
  - Fixed `AreOrdersScoring` (bare JSON array body), `GetAPIKeys` / `GetReadonlyAPIKeys` (`[]string`), `Credentials` (`apiKey`/`key` decoding), `DropNotifications` (CSV `ids` + optional `signature_type`), `Notification` (`ID`/`Timestamp`), `BuilderAPIKey` (object or bare string), `BuilderTrade` (`builderCode`, `builderFee`, `err_msg`/`errMsg`), `GetBuilderTrades` (public + required non-zero `builder_code`), `GetPricesByQuery` (required matching `sides`), `ClobMarketInfo` (`sd`, `cbos`), and `SignOrder` (`"expiration":"0"` default + rejecting session-signer flag for non-`POLY_1271`).
- **Data API v2 (`data/`)**:
  - Updated `ComboPositionSort*` (`FIRST_ENTRY`, `ENTRY_COST`, `CURRENT_VALUE`, `UPDATED`), added `ComboPositionRedeemable`/`ComboPositionResolvedPartial` + `Statuses` CSV validation, changed `UpdatedAfter`/`UpdatedBefore` to `*int64`, added `GetLiveVolumes` (1..20 event IDs), allowed cursor-only `GetPositionsSnapshot` follow-ups and market-anchored `CLOSED + AVG_PRICE`, capped `GetResolutions` `EventIDs` at 20, and changed `Resolution.Payouts` to `[]pmtypes.Int64`.
- **Gamma (`gamma/`)**:
  - Added `ImageOptimization`, `Profile` (object `profileImageOptimized`), `ClobReward`, `FeeSchedule.RebateRate`, official `Comment` schema + `ListCommentsKeyset` (`GET /comments/keyset`), `MarketClarification.TxTimestamp` + `State`/`ShowInFrontend`, `AcceptingOrdersTimestamp` + V2 market/event fields, string `Event.CreatedBy`/`UpdatedBy`, `ClosedAny` (`closed=any`), V2 filter params, `Slug`/`Slugs` merge fix, and single-item GET options + `url.PathEscape` on `*BySlug` paths.
- **Combos & Bridge (`combo/`, `combo/ws/`, `bridge/`)**:
  - Allowed optional empty `Metadata`/`Builder` in `validateSubmitQuote`, enforced strict ASCII digits in `decimalToE6`, added `combo.Market.Pending`, fixed early-disconnect hang & duplicate-`"auth"` deadlock in `combo/ws`, hardened `bridge.ChainID` (`null`/`""`), trimmed `GetStatus` address, and exported `TransactionStatus*` constants.
- **CLOB WebSocket & PolyBolt (`clob/ws/`, `clob/ws/polybolt/`)**:
  - Added dual `match_time`/`matchtime` decoding + `MINED`/`CONFIRMED` trade statuses, updated `SportsResultUpdate` to match `ts-sdk` and disabled client text `PING` on `ConnectSports`, expanded array-wrapped `price_change` batches while ignoring empty batches, fixed Market/User dynamic subscription frames and make-before-break `WithMaxConnectionLifetime` rotation.
  - Hardened PolyBolt (`pmtypes.Float64` values, `CryptoPoint` carried-forward fields, equity symbol normalization, immediate frame-level error completion, `MaxSubscriptions` in-flight reservation, non-retryable auth error handling, HTTP `429`/`503` `Retry-After` parsing, `RenewAccessToken`, manual `Connect()` replay, automatic 60 KB control-frame splitting, and 110 ms outbound control-frame pacing).
- **Wave 3 Official SDK Parity (`clob/`, `relayer/`, `combo/`, `clob/ws/`)**:
  - Added ERC-1967 Beacon deposit wallet derivation (`DeriveBeaconDepositWalletAddress`, now the default for `DeriveDepositWalletAddress`), legacy `DeriveUupsDepositWalletAddress`, and RPC `beacon()` auto-detection (`Client.ResolveDepositWalletAddress`), matching `ts-sdk` and `builder-relayer-client` vectors byte-for-byte.
  - Added `SessionSigner` (ERC-6492 envelope wrapping) to `DepositWalletBatchArgs` / `DepositWalletCTFArgs` and upgraded `WALLET` batch nonce lookup to prefer `GET /v1/account/transactions/params`.
  - Added Protocol V2 NegRisk Router operations in `clob/v2_neg_risk.go` (`NormalizeV2NegRiskEventID`, `ParseV2NegRiskConditionID`, `Router.convert`, `horizontalSplit`, `horizontalMerge` across direct RPC, SAFE/PROXY relayer, and Deposit Wallet modes).
  - Added `relayer.NonceTypeSafeCreate`, `SignatureParams` payment fields, `SafeCreateSubmitTransactionRequest` (EIP-712 `CreateProxy`), and `Client.DeploySafe`, verified against the `builder-relayer-client` golden signature vector.
  - Added `combo.CollateralReturnClient` (`POST /v1/collateral-return/plan`, `POST /v1/collateral-return/submit`), `combo.BuilderRFQClient` (`POST /v1/builder/rfq/requests`, `GET /v1/builder/rfq/requests/{rfqId}`, `POST /v1/builder/rfq/requests/{rfqId}/accept`, `SignTakerOrder`), and forward-compatible ERC-6492 suffix acceptance in `combo.validateSubmitQuote`.
  - Hardened CLOB order validation & APIs: `WithOrderBuilderSessionSigner` for `*ForToken` helpers, 180s minimum GTD expiration, `MaxSafeOrderSalt` (`2^53-1`) & Deposit Wallet `Expiration` validation, tick-size `RoundingConfig` limit-order quantization & `[tickSize, 1-tickSize]` bounds, `MaxBatchCancelOrders = 1000` / `MaxWalletCancelOrders = 1000`, `GetMarketsLiveActivity` (`POST /markets/live-activity`), and `NotificationType` (1–11) + typed payload decoding (`Notification.DecodePayload`).
  - Added missing `ws.BookEvent` (`min_order_size`, `tick_size`, `neg_risk`, `last_trade_price`) and `ws.NewMarketEvent` (`taker_base_fee`, `fees_enabled`, `fee_schedule`) fields, `OrderStatusDelayed`/`Unmatched`/`Invalid` + `OrderStatus.IsCanceled()`, and lossless batch `price_change` decoding in `ws.DecodeEvent` / `ws.DecodeEvents`.
- **Wave 4 Deep Audit Remediation (Code + Docs & Examples)**:
  - Fixed `relayer.DeriveProxyWalletAddress` to use Polymarket's CloneFactory creation bytecode & Polygon implementation (`0x44e999d5c2F66Ef0861317f9A4805AC2e90aEB4f`, `PROXY_INIT_CODE_HASH = 0xd21df8dc...`), verified against official `ts-sdk` / `builder-relayer-client` vectors.
  - Replaced `clob.CollectionID` with exact Gnosis `CTHelpers.getCollectionId` BN254 (`alt_bn128`) arithmetic (verified against real Polygon mainnet CTF token IDs), added `NegRisk` routing on `SplitPositionRequest`/`MergePositionsRequest`, passed `cc.Collateral` in `BuildRedeemNegRiskTx`, guarded `sendCTFTxAndWait` (`out`, `head.BaseFee`, `receipt.BlockNumber`), added `uint256` overflow checks, and forwarded `SessionSigner` in `submitComboDepositWallet`.
  - Aliased `clob.APIError = polyhttp.APIError` so `errors.As(err, &apiErr)` matches non-2xx errors across all 6 HTTP packages; hardened `shared.Float64` (`NaN`/`Inf` rejection), whitespace/scientific/microsecond parsing, and `polyauth` nil-signer guards.
  - Switched Type 10/11 notification integer fields (`Legs`, `OutcomeIndex`, `PreviousTier`, `Tier`, `RebateBps`) to `clob.Int` (`shared.Int`) and fixed Type 3/4 snake_case wire tags (`condition_id`, `neg_risk`); validated `WithSignOrderSalt`, added `ErrOrderNotFound` on `GetOrder` HTTP 200 `null`, and added `GetTrades` readonly fallback & cursor-cycle guard.
- **Wave 6 Dec 2026 Official API/SDK Sync & Directional Markets (`clob/`, `clob/ws/`, `data/`, `gamma/`, `relayer/`, `combo/`, `internal/polyhttp/`)**:
  - Removed retired `POST /batch-prices-history` (`GetBatchPricesHistory`, `BatchPriceHistory*`, `PricePoint`, `MaxBatchPriceHistoryMarkets`) and deprecated `GET /fee-rate` / `GET /fee-rate/{token_id}` (`GetFeeRate`, `GetFeeRateByTokenID`, `FeeRateResponse`); marked legacy `FeeRateBps`/`MakerBaseFee`/`TakerBaseFee` struct fields `Deprecated:`.
  - Updated `RateLimitTierResponse` (`RateLimitMultiplier`, `EffectiveLimits`), `Trade` & `ws.TradeEvent` (`MatchTimeMicro`, `MatchedAt()`), `PostOrderResponse` (`OrderPostStatus*` constants, `IsAccepted()` rejecting placement-time `status: "canceled"`), `clob.MaxApprovalAmount()` (`MAX_UINT256` for the Dec 29, 2026 pUSD allowance rule), and `polyhttp.NewAPIError` (promoting non-400 pure lower/upper `snake_case` `error` identifiers to `APIError.Code`).
  - Added tolerant `Epoch`/`Seq` + `OrderBookSequence` (`Sequence()`) decoding and optional `Hash` (`omitempty`) on `ws.BookEvent` and `ws.PriceChangeEvent` (matching Dec 18, 2026 CLOB WS updates).
  - Added `data.Position.Metadata` (`MarketMetadata`, `Instrument`, `InstrumentKind`), `data.Activity.EventID`, exported all `data.ActivityType*` constants (incl. `DIRECTIONAL_SPLIT`, `DIRECTIONAL_MERGE`, `THRESHOLD_COMPOSE`, `THRESHOLD_DECOMPOSE`), and added `gamma.Event.ModuleType` + `gamma.Market.InstrumentKind`/`InstrumentIndex`/`Instrument()`.
  - Added full Protocol V2 Directional Markets support: `clob/v2_directional.go` (bit-exact `NormalizeV2DirectionalEventID`, `ParseV2DirectionalConditionID`, `IsV2DirectionalConditionID`, `Router.splitDirectional` & `mergeDirectional` builders and direct RPC / SAFE-PROXY Relayer / Deposit Wallet wrappers), `ContractAddressSafeMultisendCallOnly` + `relayer.SafeMultisendCallOnlyPolygon` / `SafeSubmitTransactionArgs.SafeMultisend`, and `combo.CollateralReturnClient` Directional Plan endpoints (`PlanDirectional`, `PlanDirectionalSplit`, `SubmitDirectional` via `/v1/positions/plan` & `/v1/positions/plan/submit`).
  - Set elevated `conn.SetReadLimit` across `clob/ws` (`16 MiB` + `WithReadLimit`), `clob/ws/polybolt` (`1 MiB` + `Config.ReadLimit`), and `combo/ws` (`1 MiB`); fixed `clob/ws` custom-feature retention, lifetime rotation retry & atomic swap, `"0"` expiration, and `TRADE_STATUS_*` normalization; fixed PolyBolt mixed-batch `sub_limit` ack preservation, replay-failure retry, `Unsubscribe` equity normalization, and `PingInterval` keepalive; prevented non-transport decode errors from killing `combo/ws` sessions.
  - Added `relayer` `State*` constants, `Client.WaitTransaction`, Amoy `80002` `relayerContractConfig`, empty-data / uint256 checks in `EncodeProxyTransactionData`, `WalletCreateSubmitTransactionArgs.Metadata`; allowed unauthenticated `combo.CollateralReturnClient.Plan`, canonical BigInt leg sorting/validation in `BuilderRFQClient.CreateRequest`, and relaxed `QuoteBuilder` explicit size check.
  - Preserved caller-populated fields (such as `out.Address` on `GetPublicProfile`) in `gamma` `UnmarshalJSON`, added missing `ts-sdk` Gamma query params/fields and guards, enforced Data API v2 parameter invariants (`EventIDs > 0`, single `question_id`, `GetPositions`/`GetHolders`/`GetPricesHistory`/`GetBuilderVolume`, lowercase `TimePeriod*` constants), added `bridge` local required-field validation, and fixed all 21 compile-failing documentation/example snippets.
- **Wave 4.1 & Wave 5 Final Hardening**:
  - Fixed `clob/ws.OrderEvent.Expiration` non-zero GTD decoding, `Close()` cancel-before-lock, atomic replay-before-swap in `connect()`, and whitespace-trimmed `PING`/`PONG` handling; fixed PolyBolt initial-connect reconnect/ping leak, pacing-sleep reconnect waiter binding, inflight overlap counting, mixed-batch error preservation, permanent replay eviction, and added `SetAccessToken` for post-`1008` recovery.
  - Added dual string/`SportsMetadata` object decoding for `gamma.Event.Sport`, `ChildCommentNotificationPayload` (Type 6), `AreOrdersScoringByQuery` repeated `order_ids` query encoding, `combo` ERC-6492 `SessionSigner` wrapping (`QuoteOptions` & `SignTakerOrderOptions`), unmatched `combo/ws` `RFQ_ERROR` forwarding, `relayer.ErrTransactionNotFound` polling retry, `PROXY` `/relay-payload` fallback & `ProxyWallet` auto-derivation, and `shared`/`data`/`gamma`/`bridge` validation & VitePress doc completeness.

## [v1.3.0 .. v1.3.7] - 2026-05 .. 2026-11

### Added

- Added `combo/` and `combo/ws/` packages for Combinatorial RFQ quoting, Exchange V3 signing, and combo position contract operations.
- Added neg-risk `ConvertPositions` helpers (direct RPC, SAFE/PROXY relayer, and deposit wallet).
- Added deposit wallet address derivation, `WALLET-CREATE`/`WALLET` relayer support, `POLY_1271` order signing, and CTF deposit-wallet convenience methods.
- Added Gamma keyset pagination (`ListEventsKeyset`, `ListMarketsKeyset`) and `GetEventTags`.
- Added opt-in WebSocket stale detection (`ws.WithStaleTimeout`, `ws.WithStaleCheckInterval`), `WithOrderBookInitialDump`, and typed `*ws.ConnectionError` disconnect reporting.
- Upgraded `go.mod` to Go 1.26.0 and `golang.org/x/crypto` to `v0.52.0`.

## [v1.0.1] - 2026-04-25

### Changed

- Refactor to pre-allocation API and update CTF helpers

## [v1.0.0] - 2026-04-25

### Added

- Initial Polymarket Go SDK with full API coverage
