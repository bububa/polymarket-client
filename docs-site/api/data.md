# data Package

Go client for the Polymarket Data API v2.

**Default Host:** `https://data-api.polymarket.com`  
**Auth:** None (all endpoints are public)

## Creating a Client

```go
client := data.New(data.Config{})
// or with custom host:
client := data.New(data.Config{Host: "https://data-api.polymarket.com"})
```

## Endpoints (All 22 Data API v2 Routes)

| Method | Endpoint | Description |
|---|---|---|
| `GetStatus` | `GET /v2/status` | Service health check |
| `GetPositions` | `GET /v2/positions` | Unified user positions (`status`: `OPEN`, `REDEEMABLE`, `REDEEMABLE_LOST`, `MERGEABLE`, `CLOSED`; includes `Position.Metadata` with `Module`, `ModuleID`, and directional `Instrument`) |
| `GetPositionsSnapshot` | `GET /v2/positions/snapshot` | End-of-day wallet position snapshot |
| `GetComboPositions` | `GET /v2/positions/combos` | Combinatorial positions |
| `GetActivity` | `GET /v2/activity` | User activity events (see exported `ActivityType*` constants incl. `DIRECTIONAL_SPLIT`, `DIRECTIONAL_MERGE`, `THRESHOLD_COMPOSE`, `THRESHOLD_DECOMPOSE`) |
| `GetComboActivity` | `GET /v2/activity/combos` | Combinatorial activity events |
| `GetTrades` | `GET /v2/trades` | User/market trade history |
| `GetValue` | `GET /v2/value` | Portfolio value |
| `GetHolders` | `GET /v2/holders` | Top token holders per market (`include_pnl`) |
| `GetOpenInterest` | `GET /v2/oi` | Market-level open interest |
| `GetLiveVolume` / `GetLiveVolumes` | `GET /v2/live-volume` | Live trading volume for 1..20 events |
| `GetApprovals` | `GET /v2/approvals` | On-chain approval state |
| `GetResolutions` | `GET /v2/resolutions` | UMA resolution states and settlement estimates |
| `GetTokens` | `GET /v2/tokens` | Token/condition lookup (`token_id` max 50 XOR `condition` max 10) |
| `GetPricesHistory` | `GET /v2/prices-history` | Historical price series (`bucket_seconds`, `as_of`, cursor pagination) |
| `GetUserPnL` | `GET /v2/user-pnl` | User PnL series |
| `GetUserStats` | `GET /v2/user-stats` | User lifetime stats (returns `data.ErrNotFound` on `data: null`) |
| `GetUserVolume` | `GET /v2/user-volume` | User volume totals |
| `GetLeaderboard` / `GetUserLeaderboardRank` | `GET /v2/leaderboard` | Paginated leaderboard / single-user rank (`GetUserLeaderboardRank` returns `data.ErrNotFound` on `data: null`) |
| `GetBiggestWinners` | `GET /v2/biggest-winners` | Top winning positions |
| `GetBuilderLeaderboard` | `GET /v2/builders/leaderboard` | Builder rankings |
| `GetBuilderVolume` | `GET /v2/builders/volume` | Builder volume time series |

## Query filters

Pass one condition per slice element, with a `0x` prefix and 62 or 64 hex digits. Split existing CSV strings before assigning them to `Conditions`. The client joins the values for transmission. Supply a 20-byte wallet address for `User` with a lowercase `0x` prefix. The hexadecimal digits may use either case. Normalize a leading `0X` before calling the client.

- [User volume](https://docs.polymarket.com/api-reference/wallet/get-a-users-trading-volume) uses inclusive epoch seconds. A zero `Start` or `End` omits that bound. Negative bounds and reversed windows are rejected locally.
- [User PnL](https://docs.polymarket.com/api-reference/wallet/get-a-users-pnl-series) accepts `max`, `all`, `1m`, `1w`, `1d`, `12h` and `6h` for `Interval`. Valid `Fidelity` values are `1d`, `18h`, `12h`, `3h` and `1h`. Leave either empty for server defaults. Both filters accept mixed case and are sent in lowercase without changing the caller's parameters. Whitespace is invalid. Responses must include the wallet, interval, fidelity, source fidelity and a points array. An empty array is valid. The returned grid must match explicit filters. The source fidelity can differ. Each point requires `timestamp`, `source_block`, `trade_count`, `volume`, `volume_usdc`, `realized_pnl`, `realized_market_pnl`, `realized_combo_pnl` and `realized_lp_pnl`. Missing, null and blank required numbers fail decoding. Negative realized PnL is valid. Optional metrics retain null as nil. The same checks apply to a supplied `UserStats.AllTimePnL`. The HTTP API accepts `all` even though the TypeScript 0.24.0 enum omits it.
- Strict validation runs inside `GetUserPnL` and `GetUserStats`. Embedding `UserPnlPoint` in an application struct keeps sibling fields during JSON decoding. HTTP volume, realized PnL and `fees` accept numbers and decimal strings including `".42"`. An empty `fees` string is invalid, null stays nil and zero remains present.
- `GetUserVolume` requires the three totals `trade_count`, `volume` and `volume_usdc`. These totals must be nonnegative even in a PnL point. Blank strings are invalid. Explicit zero is valid. Both volume and PnL queries reject missing or null data and preserve the previous output on error.

| Routes | Condition handling before deduplication |
|---|---|
| positions, holders, oi, value, resolutions | Keep 32-byte IDs. Append the zero outcome byte only to 31-byte binary (01), NegRisk (02) and validated directional (04) market IDs. Reject unsupported short IDs, including Combo. |
| trades, activity, tokens | Keep the supplied 31- or 32-byte form. |
| positions/combos, activity/combos | Use a 31-byte Combo ID (03). A 32-byte Combo ID with outcome byte 00 or 01 maps to its 31-byte condition. |

This matches the [official market ID conversion](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/bindings/src/data/common.ts#L88). Leave optional selectors nil to omit them. An explicit empty selector or an all-blank condition list fails locally. The client trims conditions, normalizes hex case and removes duplicates in input order before counting. Event IDs must be positive and also count once. The usual maximum is 20 distinct IDs. Token lookup has its own smaller condition limit.

[Market-anchored positions](https://docs.polymarket.com/api-reference/wallet/list-positions-for-a-user-or-market) require one distinct condition. With `User`, select conditions or events. Only [user trades](https://docs.polymarket.com/api-reference/feeds/list-trades) honor `Start` and `End`. To avoid an unintended wider feed, `GetTrades` rejects a nonzero window without `User` before sending the request. Use nil parameters for the global feed.

## Usage Example

```go
// Cursor-paginated user positions (v2 uses condition and cursor)
var page data.Page[data.Position]
err := client.GetPositions(ctx, &data.PositionParams{
    User:   "0xYourWalletAddress",
    Status: data.PositionStatusOpen,
    Limit:  50,
}, &page)
for _, pos := range page.Data {
    fmt.Printf("%s (%s): size=%v\n", pos.EventTitle, pos.Outcome, pos.CurrentSize)
}

// Historical prices with an explicit time window (interval, start/end, as_of, or cursor is required)
var history data.Page[data.PricePoint]
err = client.GetPricesHistory(ctx, &data.PriceHistoryParams{
    TokenID:       "1234567890",
    Interval:      "1w",
    BucketSeconds: 3600,
    Limit:         100,
}, &history)

// Trader leaderboard
var leaders data.Page[data.LeaderboardEntry]
err = client.GetLeaderboard(ctx, &data.LeaderboardParams{
    Limit:      50,
    TimePeriod: data.TimePeriodAll,
    SortBy:     "VOL",
}, &leaders)
```

## Replaying filters

Keep the original filters and copy `pagination.next_cursor` to `cursor`. Set `Start: 1` for full activity history. The only activity sort key is `TIMESTAMP`. The snapshot summary appears on the first page only.

```go
params := data.ActivityParams{User: wallet, Start: 1, Limit: 100}
var page data.Page[data.Activity]
for {
    if err := client.GetActivity(ctx, &params, &page); err != nil {
        return err
    }
    for _, row := range page.Data {
        fmt.Println(row.Type)
    }
    next := page.Pagination.NextCursor
    if !page.Pagination.HasMore || next == nil || *next == "" {
        break
    }
    params.Cursor = *next
}
```

Price history accepts one first-page mode. Use an explicit window of at most 15 days, an interval, or `AsOf` alone. Minimum bucket sizes are 600 seconds for `max`, `all` and `1m`, 300 for `1w`, and 60 otherwise. The upper bound is 86400 seconds.
