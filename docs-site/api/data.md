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
| `GetUserStats` | `GET /v2/user-stats` | User lifetime stats |
| `GetUserVolume` | `GET /v2/user-volume` | User volume series |
| `GetLeaderboard` / `GetUserLeaderboardRank` | `GET /v2/leaderboard` | Paginated leaderboard / single-user rank |
| `GetBiggestWinners` | `GET /v2/biggest-winners` | Top winning positions |
| `GetBuilderLeaderboard` | `GET /v2/builders/leaderboard` | Builder rankings |
| `GetBuilderVolume` | `GET /v2/builders/volume` | Builder volume time series |

## Usage Example

```go
// Cursor-paginated user positions (v2 uses condition and cursor)
page, err := client.GetPositions(ctx, data.PositionParams{
    User:   "0xYourWalletAddress",
    Status: data.PositionStatusOpen,
    Limit:  50,
})
for _, pos := range page.Data {
    fmt.Printf("%s (%s): size=%v\n", pos.EventTitle, pos.Outcome, pos.CurrentSize)
}

// Historical prices with an explicit time window (interval, start/end, as_of, or cursor is required)
history, err := client.GetPricesHistory(ctx, data.PriceHistoryParams{
    TokenID:       "1234567890",
    Interval:      "1w",
    BucketSeconds: 3600,
    Limit:         100,
})

// Trader leaderboard
leaders, err := client.GetLeaderboard(ctx, data.LeaderboardParams{
    Limit:      50,
    TimePeriod: data.TimePeriodAll,
    SortBy:     "VOL",
})
```
