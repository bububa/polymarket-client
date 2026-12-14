# shared Package (types)

Shared JSON scalar helpers used across all Polymarket client packages.

## Custom Types

Polymarket's API returns numeric values as both raw JSON numbers **and** decimal strings (e.g. `"0.50"` vs `0.5`). All scalar helpers are defined primitive types (no `.Value` wrapper field):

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
