# clob/ws & clob/ws/polybolt Packages

## `clob/ws` — Order Book & User Streams

WebSocket client for live order book and order notification streams with automatic reconnection.

**Default Host:** `wss://ws-subscriptions-clob.polymarket.com`  
**Auth:** None (market channel) / L2 (user channel)

### Options

| Option | Description |
|---|---|
| `WithHost(host)` | Set the WebSocket host (default: `wss://ws-subscriptions-clob.polymarket.com`) |
| `WithSportsHost(host)` | Set the Sports WebSocket host (default: `wss://sports-api.polymarket.com`) |
| `WithReadLimit(limit)` | Set max message read limit in bytes (default: `16 MiB`) |
| `WithBetaEndpoint(bool)` | Select CLOB WS v2 beta paths (`/beta/ws/market` and `/beta/ws/user`) |
| `WithMarketLevel(level)` | Set market subscription `level` (`1`, `2`, or `3`; defaults to `2` on server) |
| `WithMaxConnectionLifetime(d)` | Proactively rotate the connection (make-before-break) before server lifetime limits (e.g. `23*time.Hour` ahead of the 24h CLOB WS v2 limit) |
| `WithOrderBookInitialDump(bool)` | Control `initial_dump` on order book subscriptions (default: `true`) |
| `WithDialOptions(opts)` | Pass custom `*websocket.DialOptions` |
| `WithCredentials(creds)` | Set L2 API credentials for user-channel subscriptions |
| `WithAutoReconnect(bool)` | Enable/disable automatic reconnect on read error (default: `true`) |
| `WithHeartbeatInterval(interval)` | Set client text `PING` interval (default: `10s`; `<=0` disables it) |
| `WithStaleTimeout(timeout)` | Force reconnect when no message arrives for `timeout` (default: disabled) |
| `WithStaleCheckInterval(interval)` | Set how often stale detection checks the active connection |
| `WithOnConnected(fn)` / `WithOnReconnected(fn)` / `WithOnDisconnected(fn)` | Lifecycle callbacks |

### Connecting & Subscribing

```go
client := ws.New(
    ws.WithBetaEndpoint(true),
    ws.WithMarketLevel(2),
    ws.WithMaxConnectionLifetime(23 * time.Hour),
)
defer client.Close()

_ = client.ConnectMarket(ctx)
_ = client.SubscribeOrderBook(ctx, []string{"asset-id"})
```

### Event Decoding & Subscription Sync

- User `OrderEvent.Price`, `OriginalSize` and `SizeMatched` use `clob.Decimal`. Replace float comparisons with `event.SizeMatched.Cmp(event.OriginalSize.Decimal)`. JSON output uses decimal strings.
- User trades use `clob.Decimal` for `TradeEvent.Price`, `TradeEvent.Size` and the nested `MakerOrder.Price` and `MakerOrder.MatchedAmount`. Use `event.Size.String()` to display the exact value. User events normalize the optional `TRADE_STATUS_` prefix. REST `clob.Trade.Status` preserves the wire text.
- **`DecodeEvent` / `DecodeEvents`**: standard batch `price_change` payloads decode losslessly into `*ws.PriceChangeBatchEvent` (or expand to per-asset `*ws.PriceChangeEvent` entries via `DecodeEvents`).
- Price and book subscriptions for one asset share a server subscription. If the initial snapshot arrived before your book consumer started, call `RefreshOrderBook(ctx, assetID)` after `SubscribeOrderBook`.
- **Rich event metadata & book sequencing**: `BookEvent` and `PriceChangeEvent` expose `Epoch`, `Seq`, and `Sequence() (OrderBookSequence, bool)` (tolerant to malformed `seq` values) to detect missed order book updates across epochs. Call `RefreshOrderBook(ctx, assetID)` on a gap, epoch change or missing sequence after tracking has begun. Ignore intervening changes until the fresh snapshot. After a snapshot without sequence, apply in arrival order until the first numbered change. `BookEvent` also exposes `MinOrderSize`, `TickSize`, `NegRisk`, and `LastTradePrice`; `TradeEvent` exposes `MatchTimeMicro` and `MatchedAt()`; `NewMarketEvent` exposes `FeesEnabled` and `FeeSchedule`; `OrderStatus` includes `OrderStatusDelayed`, `OrderStatusUnmatched`, `OrderStatusInvalid`, and `IsCanceled()`.
- **User & market sync**: market custom features emit explicit `custom_feature_enabled: false` when toggling off while assets remain subscribed, and user-channel all-markets vs. market-scoped transitions stay in sync without narrowing active all-markets streams.

## `clob/ws/polybolt` — Live Reference Prices & Esports

Replaces the retired `clob/ws/rtds` package. Connects to `wss://ws-live-v2.polymarket.com/ws`.

- **Channels**: `price.crypto`, `price.equity`, `price.crypto.twap`, `price.equity.twap`, `price.polymarket`, `esports.series`.
- **Auth**: CLOB API credentials (or Identity Provider Access Token) + `ChainlinkAPIKey` for Chainlink/TWAP feeds.
- **Provider pin required**: every price subscription must specify `provider` (`chainlink`, `pyth`, or `binance` — with `binance` restricted to `price.crypto` spot) and canonical lowercase `usd` symbols for crypto (e.g. `btcusd`).
- **Framing & pacing**: large control payloads are automatically split under the 60 KB frame limit and paced at ~110 ms intervals to stay within the 10 msg/s control-frame limit.
- **No client text PING loop**: server sends standard WebSocket pings every 25s; optional `client.Ping(ctx)` sends `{"op":"ping"}`.
- **Pointerized zero-copy event stream**: `Events()` yields `<-chan *Envelope` with `(*Envelope).Decode*(out *T) error` decoders; `DecodeBestBidAsk` and `DecodeEsportsSeries` return `polybolt.ErrEmptyPayload` on cold-token `[]` or `null` snapshots.
- **Close codes**: `4003` (draining) reconnects after uniform random 0–10s delay; `4001`, `4008`, `1008` stop auto-reconnect and emit `*polybolt.CloseError` (after `1008`, call `SetAccessToken` then `Connect` to resume with tracked subscriptions intact). Non-closing errors `4010` (`chainlink_key_required`), `4011` (`provider_required`) and `4012` (`chainlink_not_entitled`) return `*polybolt.ErrorAck` with the server message in `Message`. Reconnect replay removes only permanently denied feeds.
- `DecodeEsportsSeries` exposes typed `Games` and `RecentPlays` with teams, players, clocks, rounds and objectives.
