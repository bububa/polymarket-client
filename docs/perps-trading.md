# Perps Stage 3：交易

`perps.PrepareTrade` 使用交易代理 signer 校验并签名。将返回的 `SignedTrade` 交给 HTTP 或 WebSocket 客户端的 `SubmitTrade`。准备阶段不发送请求；同一次提交应选择一个传输。HTTP 交易请求使用签名授权，私有 HTTP 查询和 WS 私有频道仍使用[代理凭证](perps-account.md)。

## HTTP 与 WebSocket 对照

| Go 命令 | HTTP | WS `op.type` |
| --- | --- | --- |
| `*CreateOrders` | `POST /v1/trade/orders` | `createOrders` |
| `CancelOrders` | `DELETE /v1/trade/orders` | `cancelOrders` |
| `CancelOrdersByClientID` | `DELETE /v1/trade/orders-coid` | `cancelOrdersCOID` |
| `ModifyOrders` | `PATCH /v1/trade/orders` | `modifyOrders` |
| `ModifyOrdersByClientID` | `PATCH /v1/trade/orders-coid` | `modifyOrdersCOID` |
| `*CancelAllOrders` | `DELETE /v1/trade/orders/all` | `cancelAll` |
| `*SetAutoCancel` | `PATCH /v1/trade/auto-cancel` | `autoCancel` |
| `*UpdateLeverage` | `PATCH /v1/trade/leverage` | `updateLeverage` |
| `UpdateLeverages` | `PATCH /v1/trade/leverage/batch` | `updateLeverages` |
| `*UpdateMargin` | `PATCH /v1/trade/margin` | `updateMargin` |

`CreateOrders` 支持批量、GTC/GTD/IOC/FOK 和 `TPSLOrder`（首项为入场单）或 `TPSLPosition`（仅退出腿）。固定触发单可指定限价，不指定时按市价退出；`OrderTrigger.TrailingBPS` 用于移动止损。持仓级退出用 `"0"` 表示全仓，正数表示部分退出。改单的数量是新**总量**，包含已成交部分。`CancelAllOrders.InstrumentID` 为空表示全账户；`SetAutoCancel.Deadline` 为 `0` 表示解除。`UpdateMargin.Amount` 是带符号的金额变化量，`"-25.00"` 表示减少保证金。

## 使用与对账

```go
trade, err := perps.PrepareTrade(ctx, &perps.CreateOrders{
    Orders: []perps.CreateOrder{{
        InstrumentID:  instrumentID,
        Buy:           true,
        Price:         "65000",
        Quantity:      "0.01",
        TimeInForce:   perps.GTC,
        ClientOrderID: clientOrderID, // 32 位小写十六进制字符
    }},
}, &perps.TradeOptions{Signer: proxySigner})
if err != nil {
    return err
}

var receipt perps.TradeReceipt
if err := client.SubmitTrade(ctx, trade, &receipt); err != nil {
    return err
}
var resultErr error
for i, result := range receipt.Results {
    switch {
    case result.OutcomeUnknown:
        resultErr = errors.Join(resultErr, fmt.Errorf("order %d: %w (%s)", i, perps.ErrTradeResultUnknown, result.Error))
    case result.Status != "ok":
        resultErr = errors.Join(resultErr, fmt.Errorf("order %d: %w", i, &perps.TradeRejection{Code: result.Error}))
    }
}
return resultErr
```

WS 使用同样的 `SubmitTrade`；先 `Connect`，需要订单事件时先订阅 `ws.TopicOrders`。已配置 WS 凭证时，签名代理必须与该凭证的代理地址一致。交易 ACK 与订单／成交事件独立，后者可能先于 ACK 到达。`CreateOrders` 的 `ok` 意味着入队；用订单 ID 或 client order ID 查 `GetOrders` 或匹配 `OrderEvent`，确认最终状态。

- 批量响应按输入顺序返回。逐项检查 `Status`、`Error` 和 `OutcomeUnknown`；杠杆批量更新不是原子操作。
- 对 `ErrTradeResultUnknown` 先核对状态。SDK 不会在超时、断线或重连时重发。逐仓保证金是差额操作；只有在官方规则允许时才重发原签名请求，不要为结果未知的操作重新签名。
- `TradeOptions.ExpiresAt` 是交易命令处理截止时间；`CreateOrder.GTDExpiry` 是订单的有效期。均为 Unix 毫秒。

请求和签名以[官方 Perps 交易指南](https://docs.polymarket.com/perps/trading)、[OpenAPI](https://docs.polymarket.com/api-spec/perps-openapi.json)、[AsyncAPI](https://docs.polymarket.com/asyncapi-perps.json)和[固定版本 TypeScript、Python SDK](perps-development.md#5-官方-sdk-对照基线)为基准。官方 SDK 快照尚未封装的两种改单，以交易指南的紧凑签名元组和请求示例为准。
