# Quick Start

## 1. Query Public Market Data

No authentication needed.

```go
package main

import (
    "context"
    "fmt"
    "github.com/bububa/polymarket-client/clob"
)

func main() {
    client := clob.NewClient("") // uses CLOB v2 host by default

    // Get a specific market
    info := clob.ClobMarketInfo{ConditionID: "0x1a2b3c"}
    if err := client.GetClobMarketInfo(context.Background(), &info); err != nil {
        panic(err)
    }
    negRisk := info.NegRisk != nil && *info.NegRisk
    fmt.Printf("Market: %s (version=%s, negRisk=%v)\n", info.ConditionID, info.Version, negRisk)

    // Get order book (use BestBid()/BestAsk() instead of Bids[0]/Asks[0])
    book := clob.OrderBookSummary{AssetID: clob.String("token-id")}
    if err := client.GetOrderBook(context.Background(), &book); err != nil {
        panic(err)
    }
    if bestBid, ok := book.BestBid(); ok {
        fmt.Printf("Best bid: %v\n", bestBid.Price)
    }
    if bestAsk, ok := book.BestAsk(); ok {
        fmt.Printf("Best ask: %v\n", bestAsk.Price)
    }
}
```

## 2. Look Up Positions (Data API v2)

```go
import "github.com/bububa/polymarket-client/data"

dataClient := data.New(data.Config{})
var page data.Page[data.Position]
err := dataClient.GetPositions(ctx, &data.PositionParams{
    User:   "0xYourWalletAddress",
    Status: data.PositionStatusOpen,
    Limit:  50,
}, &page)
```

## 3. Search Markets (Gamma API)

```go
import "github.com/bububa/polymarket-client/gamma"

gammaClient := gamma.New(gamma.Config{})
var results gamma.SearchResults
err := gammaClient.Search(ctx, &gamma.SearchParams{Q: "election"}, &results)

// Get a specific market by ID (pre-allocation)
market := gamma.Market{ID: 123}
err = gammaClient.GetMarket(ctx, &market)
assetIDs, err := market.OutcomeAssetIDs() // handles both v1 clobTokenIds and v2 positionIds
```

## 4. Place an Order (Auth Required)

See [L2 Auth](/guide/auth-l2) for full setup. Use `OrderBuilder`:

```go
b := clob.NewOrderBuilder(client)
var resp clob.PostOrderResponse
err := b.CreateAndPostOrderForToken(ctx, &clob.OrderArgsV2{
    TokenID: "12345678901234567890", // base-10 outcome token / position ID
    Price:   "0.65",
    Size:    "50.0",
    Side:    clob.Buy,
}, clob.GTC, nil, &resp)
```

## Next Steps

- Understand the [Authentication system](/guide/auth-levels)
- Learn about [custom types](/guide/types) (String, Int, Float64, Time)
- Set up [WebSocket & PolyBolt streams](/guide/websocket)
