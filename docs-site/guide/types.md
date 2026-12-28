# Working with Types

## Numeric values and strings

Polymarket's API returns decimal prices as strings (`"0.50"`) in some endpoints and raw numbers (`0.5`) in others. Choose a type based on how you use the value.

### Decimal

Use [shared.Decimal](../api/types.md#decimal) for exact amounts. It embeds `decimal.Decimal` and supports methods such as `Equal`, `Mul` and `Shift`. The API packages export aliases, so `clob.Decimal` and `shared.Decimal` are interchangeable.

```go
if resp.MakingAmount != nil {
    fmt.Println(resp.MakingAmount.Shift(-6))
}
```

For rejection details, check [the placement error code](../api/clob.md#order-rejection-codes) and read `resp.ErrorMsg` directly.

### Float64

```go
// Accepts: "0.50" → 0.5, 0.5 → 0.5, null → 0
var p shared.Float64
json.Unmarshal([]byte(`"0.50"`), &p)
fmt.Println(float64(p)) // 0.5
```

### String

```go
var id shared.String
json.Unmarshal([]byte(`12345`), &id)
fmt.Println(string(id)) // "12345"
```

Use `String` for IDs, nonces, or fields that are documented as strings but sometimes arrive as JSON numbers.

## Pagination

- **CLOB**: `clob.Page[T]` (`Data []T`, `NextCursor string`, `Limit shared.Int`, `Count shared.Int`)
- **Data API v2**: `data.Page[T]` (`Data []T`, `Pagination data.Pagination{HasMore bool, NextCursor *string}`)

```go
cursor := ""
for {
    var page clob.Page[clob.SimplifiedMarket]
    if err := client.GetSimplifiedMarkets(ctx, cursor, &page); err != nil {
        break
    }
    for _, market := range page.Data {
        fmt.Println(market.ConditionID)
    }
    if page.NextCursor == "" || page.NextCursor == "LTE=" {
        break
    }
    cursor = page.NextCursor
}
```

## URL Query Parameters

Filter and request parameter structs are passed by pointer (`*TradeParams`, `*PositionParams`, `*MarketFilterParams`, etc.) and encoded with typed `toQuery()` / `appendQuery()` / `values()` helpers (no runtime reflection):

```go
trades, err := client.GetTrades(ctx, &clob.TradeParams{
    Market: "0xconditionID",
    Before: 1760000000,
})
```
