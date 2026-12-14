# What is Polymarket Go Client?

`polymarket-client` is a pure-Go SDK for interacting with the Polymarket prediction market platform. It wraps Polymarket's CLOB v2 / Protocol V2, Data API v2, Gamma, Combos RFQ, Relayer, Bridge, CLOB WebSocket, and PolyBolt live-data WebSocket APIs.

## Key Features

- Complete [CLOB v2 & Protocol V2](/api/clob) coverage (Exchange V3 domain `"3"`, session keys, wallet-wide order management, V2 positions & CTF helpers)
- Complete [Data API v2](/api/data) coverage (all 22 `/v2/*` endpoints)
- [WebSocket & PolyBolt](/api/ws) live order book, user events, and reference price / TWAP streams
- Three-tier authentication (public → L1 wallet → L2 HMAC) + readonly API keys
- Zero live dependencies — all tests run offline

## Which Package Should I Use?

| I want to... | Package | Auth |
|---|---|---|
| Query market data, order books, prices | `clob` | None |
| Place or cancel orders, manage session keys | `clob` | L2 |
| Stream live order book & order updates | `clob/ws` | L2 (user channel only) |
| Stream crypto/equity/TWAP prices & esports series | `clob/ws/polybolt` | CLOB creds (+ Chainlink key) |
| Trade Combinatorial RFQs | `combo` / `combo/ws` | L2 (maker writes) |
| Look up positions, snapshots, trades, PnL, leaderboard | `data` | None |
| Search markets, events, tags, clarifications, tiers | `gamma` | None |
| Submit signed on-chain transactions & session-key txs | `relayer` | Relayer API key / Builder |
| Create bridge deposit/withdraw addresses & track status | `bridge` | None (`X-Builder-Code` opt.) |

## Next Steps

- [Installation](/guide/installation) — Add to your Go module
- [Quick Start](/guide/quick-start) — 5 minutes to your first market query
- [Auth Levels](/guide/auth-levels) — Understand the 3-tier auth system
