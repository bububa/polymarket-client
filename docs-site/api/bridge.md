# bridge Package

Go client for the Polymarket Bridge API.

**Default Host:** `https://bridge.polymarket.com`  
**Auth:** None (all endpoints are public; optional `X-Builder-Code` header on `/deposit` and `/withdraw`)

## Creating a Client

```go
client := bridge.New(bridge.Config{
    // Optional bytes32 hex builder code sent as X-Builder-Code on /deposit and /withdraw
    BuilderCode: "0x00000000000000000000000000000000000000000000000000000000abcd1234",
})
```

## Endpoints

| Method | Endpoint | Description |
|---|---|---|
| `GetSupportedAssets` | `GET /supported-assets` | List all supported chains and tokens |
| `CreateDepositAddress` | `POST /deposit` | Create EVM, SVM, BTC, and Tron deposit addresses |
| `GetQuote` | `POST /quote` | Get an estimated bridge checkout quote |
| `Withdraw` | `POST /withdraw` | Create EVM, SVM, BTC, and Tron withdrawal addresses |
| `GetStatus` | `GET /status/{address}` | Cursor-paginated deposit/withdrawal status (`limit`, `cursor`, `nextCursor`) |

## Usage Example

```go
var assets bridge.SupportedAssetsResponse
err := client.GetSupportedAssets(ctx, &assets)

var deposit bridge.DepositResponse
err = client.CreateDepositAddress(ctx, "0xYourPolymarketWallet", &deposit)
fmt.Println(deposit.Address.EVM, deposit.Address.Tron)

cursor := ""
for {
    var status bridge.StatusResponse
    err = client.GetStatus(ctx, deposit.Address.EVM, &status, bridge.StatusParams{
        Limit:  50,
        Cursor: cursor,
    })
    if err != nil {
        panic(err)
    }
    // process status.Transactions ...
    if status.NextCursor == nil || *status.NextCursor == "" {
        break
    }
    cursor = *status.NextCursor
}
```
