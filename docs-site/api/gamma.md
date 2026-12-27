# gamma Package

Go client for the Polymarket Gamma market-data API.

**Default Host:** `https://gamma-api.polymarket.com`  
**Auth:** None (all endpoints are public)

## Creating a Client

```go
client := gamma.New(gamma.Config{})
```

## Endpoints

| Method | Description |
|---|---|
| `GetStatus` | Health status (`GET /status`) |
| `GetMarket` / `GetMarketBySlug` | Market by ID or slug (pre-allocation) |
| `ListMarketsKeyset` | Cursor-paginated markets. `GetMarkets` is deprecated. |
| `ListMarketNotifications` | Public announcements via `GET /market-notifications`. Omit the limit or specify 1–100. |
| `GetMarketTags` | Tags for a market (`GET /markets/{id}/tags`) |
| `ListMarketClarifications` | Market clarifications (`GET /market-clarifications`) |
| `GetEvent` / `GetEventBySlug` | Event by ID or slug (pre-allocation) |
| `ListEventsKeyset` | Cursor-paginated events. `GetEvents` is deprecated. |
| `GetEventTags` | Tags for an event (`GET /events/{id}/tags`) |
| `Search` / `PublicSearch` | Full-text search across markets, events, tags, and profiles (`SearchParams`) |
| `ListSeries` / `GetSeries` | Series listing and detail |
| `GetTags` / `GetTag` / `GetTagBySlug` / `GetRelatedTags` / `GetRelatedTagsBySlug` / `GetRelatedTagRelationships` / `GetRelatedTagRelationshipsBySlug` | Tag management & discovery |
| `GetSports` / `GetValidSportsMarketTypes` / `GetTeams` | Sports metadata & teams |
| `GetComments` / `ListCommentsKeyset` / `GetComment` / `GetCommentsByUserAddress` | Comments (`GET /comments/user_address/{user_address}`, keyset pagination) |
| `GetPublicProfile` | Public user profile (`GET /public-profile?address=...`) |
| `GetTakerTiers` / `GetMakerTiers` | Taker (`POST /tiers`) and Maker (`POST /v1/maker-tier/tiers`) rebate tiers |

## Protocol V2 & Directional Market IDs

Protocol V2 markets set `Market.Version == "v2"` and populate `PositionIDs` instead of `ClobTokenIDs`. Always use `market.OutcomeAssetIDs()` (which checks `Version` first) to select the correct asset IDs.

Directional range events set `Event.ModuleType == "directional"`, and each member market exposes `InstrumentKind` / `InstrumentIndex` via `market.Instrument()` (`threshold`, `bucket`, or `void`).

## Pre-Allocation & Usage Examples

```go
// Get by ID
market := gamma.Market{ID: 123}
err := client.GetMarket(ctx, &market)
assetIDs, err := market.OutcomeAssetIDs()

// Search with filters and pagination
searchProfiles := true
var results gamma.SearchResults
err = client.Search(ctx, &gamma.SearchParams{
    Q:              "election",
    LimitPerType:   10,
    SearchProfiles: &searchProfiles,
}, &results)

// Get public profile (GET /public-profile?address=...)
var profile gamma.PublicProfile
profile.Address = "0xYourAddress"
err = client.GetPublicProfile(ctx, &profile)
```

## Cursor pagination

Use the same filters on each page. Market `ClosedAny` requires at least one identifier, with up to 100 values per identifier family. Events allow `ClosedAny` on its own. Both versions accept `v1` and `v2`.

```go
params := gamma.MarketNotificationParams{Limit: 50}
var page gamma.MarketNotificationsPage
for {
    if err := client.ListMarketNotifications(ctx, &params, &page); err != nil {
        return err
    }
    for _, item := range page.Notifications {
        fmt.Println(item.PublishedAt, item.Message)
    }
    if page.NextCursor == "" {
        break
    }
    params.AfterCursor = page.NextCursor
}
```
