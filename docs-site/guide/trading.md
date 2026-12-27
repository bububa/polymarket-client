# Trading Orders

The recommended way to place orders is using `OrderBuilder`, which handles
price/size conversion, tick-size validation, neg-risk detection, Protocol V2
Exchange V3 domain selection, and EIP-712 / `POLY_1271` signing automatically.

## OrderBuilder — Limit Orders

```go
b := clob.NewOrderBuilder(client)

// Auto-fetches tickSize and negRisk from the CLOB API
var resp clob.PostOrderResponse
err := b.CreateAndPostOrderForToken(ctx, &clob.OrderArgsV2{
    TokenID: "12345678901234567890", // base-10 outcome token / position ID
    Price:   "0.65",
    Size:    "50.0",
    Side:    clob.Buy, // or clob.Sell
}, clob.GTC, nil, &resp)
```

Order types: `clob.GTC` (Good Till Cancel), `clob.GTD` (Good Till Date).

For GTD orders, the expiration must be at least 180 seconds in the future (60s threshold + 120s security buffer). Non-GTD orders (`GTC`, `FOK`, `FAK`) reject non-zero `Expiration` before signing:

```go
postOnly := true
expiration := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
var resp clob.PostOrderResponse
err := b.CreateAndPostOrderForToken(ctx, &clob.OrderArgsV2{
    TokenID:    "12345678901234567890",
    Price:      "0.65",
    Size:       "50.0",
    Side:       clob.Buy,
    Expiration: expiration, // Unix timestamp >= now + 180s
}, clob.GTD, &clob.PostOrderOptions{PostOnly: &postOnly}, &resp)
```

## OrderBuilder — Market Orders

```go
var resp clob.PostOrderResponse
err := b.CreateAndPostMarketOrderForToken(ctx, &clob.MarketOrderArgsV2{
    TokenID: "12345678901234567890",
    Price:   "0.50", // worst-price limit (slippage protection)
    Amount:  "100",  // BUY: USDC to spend / SELL: shares to sell
    Side:    clob.Buy,
}, clob.FOK, nil, &resp)
```

Market order types: `clob.FOK` (Fill Or Kill), `clob.FAK` (Fill And Kill).

> `PostOnly` is only valid with `GTC`/`GTD`. Using `PostOnly: true` with
> `FOK`/`FAK` returns an error. `DeferExec` is independent and may be set on
> market orders as well.

## Manual Signing (Advanced & Protocol V2)

```go
opts := &clob.CreateOrderOptions{
    TickSize:   "0.01",
    NegRisk:    false,
    ProtocolV2: true, // uses Exchange V3 domain "3"
}

var order clob.SignedOrder
err := b.BuildOrder(&clob.OrderArgsV2{
    TokenID: "12345678901234567890",
    Price:   "0.65",
    Size:    "50.0",
    Side:    clob.Buy,
}, opts, &order)

var resp clob.PostOrderResponse
err = b.CreateAndPostOrder(ctx, &clob.OrderArgsV2{...}, opts, clob.GTC, nil, &resp)
```

## Cancelling Orders

```go
var cancelResp clob.CancelOrdersResponse

// Single order
err := client.CancelOrder(ctx, "order-id", &cancelResp)

// Multiple orders (1..1000 IDs)
err = client.CancelOrders(ctx, []string{"id1", "id2"}, &cancelResp)

// All orders for the current API key
err = client.CancelAll(ctx, &cancelResp)

// Cancel orders for a specific market
err = client.CancelMarketOrders(ctx, &clob.OrderMarketCancelParams{
    Market: "0xconditionID",
}, &cancelResp)

// Deposit wallet: cancel across API keys and session keys (1..1000 IDs)
err = client.CancelWalletOrders(ctx, &clob.CancelWalletOrdersRequest{
    OrderIDs: []string{"id1", "id2"},
}, &cancelResp)
```

## Querying Orders

```go
// Specific order
order := clob.OpenOrder{ID: "order-id"}
err := client.GetOrder(ctx, &order)

// Open orders (current page; asset_id requires market)
orders, err := client.GetOpenOrders(ctx, &clob.OpenOrderParams{
    Market:  "0xconditionID",
    AssetID: "12345678901234567890",
})

// Paginated open orders
var page clob.Page[clob.OpenOrder]
err = client.GetOpenOrdersPage(ctx, &clob.OpenOrderParams{
    Market: "0xconditionID",
}, &page)

// Deposit wallet open orders across API keys / session keys
var walletOrders clob.WalletOpenOrdersPage
err = client.GetWalletOpenOrders(ctx, &clob.WalletOpenOrderParams{
    Market: "0xconditionID",
}, &walletOrders)

// User's trade history
trades, err := client.GetTrades(ctx, &clob.TradeParams{
    Market: "0xconditionID",
})
```

## Checking Order Scoring

```go
var scoring clob.OrderScoring
err := client.IsOrderScoring(ctx, "order-id", &scoring)

scores, err := client.AreOrdersScoring(ctx, []string{"id1", "id2"})
```
