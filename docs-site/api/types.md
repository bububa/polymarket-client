# shared Package (types)

Shared JSON scalar helpers used across all Polymarket client packages.

## Custom Types

Polymarket's API returns numeric values as both raw JSON numbers **and** decimal strings (e.g. `"0.50"` vs `0.5`). The HTTP packages and WebSocket clients expose `Decimal` as an alias of `shared.Decimal`.

### Decimal

`shared.Decimal` embeds `github.com/shopspring/decimal.Decimal`. It parses JSON strings and numbers directly, including values beyond the exact range of `float64`. Output is always a decimal string. Trailing fractional zeros are normalized.

```go
var amount shared.Decimal
if err := json.Unmarshal([]byte(`9007199254740993.012345`), &amount); err != nil {
    return err
}
fmt.Println(amount.String()) // 9007199254740993.012345
fmt.Println(amount.Mul(decimal.NewFromInt(2))) // 18014398509481986.02469
```

An empty or whitespace-only string decodes to zero. A JSON null sets a value field to zero and a pointer field to nil. Use `*shared.Decimal` with `omitempty` for optional amounts. CLOB placement methods additionally reject null amounts.

### Float64

```go
// Accepts: "0.50" → 0.5, 0.5 → 0.5, null → 0
var f shared.Float64
json.Unmarshal([]byte(`"0.50"`), &f)
fmt.Println(float64(f)) // 0.5
```

### String

```go
var s shared.String
json.Unmarshal([]byte(`123`), &s)
fmt.Println(string(s)) // "123"
```

### Int / Int64 / Uint64

```go
var i shared.Int
json.Unmarshal([]byte(`"42"`), &i)
fmt.Println(int(i)) // 42
```

### Time / Date

```go
var t shared.Time
json.Unmarshal([]byte(`"2024-01-15T10:30:00Z"`), &t)
```

### StringSlice / Float64Slice

```go
// Accepts JSON arrays or JSON-encoded array strings
var fs shared.Float64Slice
json.Unmarshal([]byte(`["0.1", "0.2"]`), &fs)
```

## Pagination (`clob.Page[T]` and `data.Page[T]`)

- **CLOB**: `clob.Page[T]` holds `Data []T`, `NextCursor string`, `Limit Int`, `Count Int`.
- **Data API v2**: `data.Page[T]` holds `Data []T` and `Pagination data.Pagination` (`HasMore bool`, `NextCursor *string`).
