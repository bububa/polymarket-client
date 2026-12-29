# API Reference

Quick reference for all packages.

## clob

**Host:** `https://clob.polymarket.com` | **Auth:** None / L1 / L2 / Readonly

See [clob Package](/api/clob) for the full method list covering market data, Protocol V2 Exchange V3 signing, orders, wallet-wide order management, session keys, rewards, and CTF/V2 position helpers.

## clob/ws & clob/ws/polybolt

**Hosts:** `wss://ws-subscriptions-clob.polymarket.com` (`clob/ws`) | `wss://ws-live-v2.polymarket.com/ws` (`clob/ws/polybolt`)

See [clob/ws & polybolt Packages](/api/ws) for order book/user streams, beta v2 endpoints, 24h proactive rotation, and PolyBolt crypto/equity/TWAP & esports feeds.

## combo & combo/ws

**Hosts:** `https://combos-rfq-api.polymarket.com` | `wss://combos-rfq-gateway-quoter.polymarket.com/ws/rfq` | `https://combos-rfq-gateway-builder.polymarket.com` | `https://combos-rfq-collateral-return.polymarket.com`

See [combo & combo/ws Packages](/api/combo) for combinatorial RFQ quoting, quoter WebSocket sessions, Builder Gateway requests, and collateral return.

## perps & perps/ws

**Hosts:** `https://api.perpetuals.polymarket.com` | `wss://ws.perpetuals.polymarket.com/v1/ws`

See [Perps packages](/api/perps) for market data, proxy credentials, signed trading, WebSocket recovery, funding, and account programs.

## relayer

**Host:** `https://relayer-v2.polymarket.com` | **Auth:** Relayer API key or Builder HMAC

| Method | Description |
|---|---|
| `SubmitTransaction` | Submit signed `SAFE`/`SAFE-CREATE`/`PROXY`/`WALLET`/`WALLET-CREATE` transaction |
| `DeploySafe` / `SafeCreateSubmitTransactionRequest` | Build and submit EIP-712 `CreateProxy` (`SAFE-CREATE`) Safe deployment |
| `GetTransaction` / `WaitTransaction` | Get transaction by ID or poll until terminal state |
| `GetRecentTransactions` | Recent transactions |
| `GetNonce` | Get relayer nonce |
| `GetRelayPayload` | Get relay payload |
| `IsDeployed` / `IsSafeDeployed` | Check `SAFE` or `WALLET` deployment status |
| `GetAPIKeys` | List relayer API keys |
| `GetAccountTransactionParams` / `GetAccountTransaction` | Deposit wallet session-key tx params & status |
| `AuthorizeSessionSigner` / `RevokeSessionSigner` | Manage deposit-wallet session signers |

## data (v2)

**Host:** `https://data-api.polymarket.com` | **Auth:** None

All 22 official `/v2/*` endpoints returning `{data, pagination}` (`Page[T]`) or `{data}` (`Envelope[T]`):

| Method | Endpoint | Description |
|---|---|---|
| `GetStatus` | `GET /v2/status` | Service health status |
| `GetPositions` | `GET /v2/positions` | Unified user positions (`status=OPEN\|REDEEMABLE\|REDEEMABLE_LOST\|MERGEABLE\|CLOSED`) |
| `GetPositionsSnapshot` | `GET /v2/positions/snapshot` | End-of-day wallet position snapshot |
| `GetComboPositions` | `GET /v2/positions/combos` | Combinatorial positions |
| `GetActivity` | `GET /v2/activity` | User activity events |
| `GetComboActivity` | `GET /v2/activity/combos` | Combinatorial activity |
| `GetTrades` | `GET /v2/trades` | User/market trades |
| `GetValue` | `GET /v2/value` | Portfolio value |
| `GetHolders` | `GET /v2/holders` | Top token holders (with `include_pnl`) |
| `GetOpenInterest` | `GET /v2/oi` | Market open interest |
| `GetLiveVolume` / `GetLiveVolumes` | `GET /v2/live-volume` | Live event volume (1..20 event IDs) |
| `GetApprovals` | `GET /v2/approvals` | On-chain approval state |
| `GetResolutions` | `GET /v2/resolutions` | UMA resolution states & estimates |
| `GetTokens` | `GET /v2/tokens` | Token/condition lookup |
| `GetPricesHistory` | `GET /v2/prices-history` | Historical price series (`bucket_seconds`, `as_of`) |
| `GetUserPnL` / `GetUserStats` / `GetUserVolume` | `/v2/user-*` | User PnL, stats, and volume |
| `GetLeaderboard` / `GetUserLeaderboardRank` | `GET /v2/leaderboard` | Trader rankings & single-user rank |
| `GetBiggestWinners` | `GET /v2/biggest-winners` | Top winning positions |
| `GetBuilderLeaderboard` / `GetBuilderVolume` | `/v2/builders/*` | Builder rankings & volume |

## gamma

**Host:** `https://gamma-api.polymarket.com` | **Auth:** None

| Method | Description |
|---|---|
| `GetStatus` | Health status (`GET /status`) |
| `ListMarketNotifications` | Public market announcements |
| `GetMarket` / `GetMarketBySlug` / `ListMarketsKeyset` | Markets (incl. Protocol V2 `Version`, `PositionIDs`, `OutcomeAssetIDs()`) |
| `GetMarketTags` / `ListMarketClarifications` | Market tags & clarifications |
| `GetEvent` / `GetEventBySlug` / `ListEventsKeyset` / `GetEventTags` | Events |
| `Search` | Full-text search across markets, events, tags, and profiles |
| `ListSeries` / `GetSeries` | Series data |
| `GetTags` / `GetTag` / `GetTagBySlug` / `GetRelatedTags` / `GetRelatedTagRelationships` | Tags |
| `GetSports` / `GetValidSportsMarketTypes` / `GetTeams` | Sports metadata & teams |
| `GetComments` / `ListCommentsKeyset` / `GetComment` / `GetCommentsByUserAddress` | Comments |
| `GetPublicProfile` | Public profile (`GET /public-profile?address=...`) |
| `GetTakerTiers` / `GetMakerTiers` | Taker & Maker rebate tier lookup |

## bridge

**Host:** `https://bridge.polymarket.com` | **Auth:** None (optional `X-Builder-Code` header)

| Method | Description |
|---|---|
| `GetSupportedAssets` | List supported bridgeable assets (`GET /supported-assets`) |
| `CreateDepositAddress` | Create EVM/SVM/BTC/Tron deposit addresses (`POST /deposit`) |
| `GetQuote` | Estimate bridge checkout quote (`POST /quote`) |
| `Withdraw` | Create EVM/SVM/BTC/Tron withdrawal addresses (`POST /withdraw`) |
| `GetStatus` | Cursor-paginated bridge transaction status (`GET /status/{address}`) |

## shared

| Type | Purpose |
|---|---|
| `Float64` | Defined type (`type Float64 float64`) accepting JSON strings, numbers, and null |
| `String` | Defined type (`type String string`) normalizing strings, numbers, and booleans |
| `Int` / `Int64` / `Uint64` | Defined integer types accepting JSON numbers and quoted strings |
| `Time` / `Date` | Accept common Polymarket timestamp and date encodings |
| `StringSlice` / `Float64Slice` | Accept arrays and string-encoded arrays |
| `Slice[T]` | Decodes JSON arrays atomically, rejecting `null` and `{}` elements while preserving an empty array |
