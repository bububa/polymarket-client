# Perps HTTP 与 WebSocket 交易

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
| `*SetCancelOnDisconnect` | — | `cancelOnDisconnect` |
| `*UpdateLeverage` | `PATCH /v1/trade/leverage` | `updateLeverage` |
| `UpdateLeverages` | `PATCH /v1/trade/leverage/batch` | `updateLeverages` |
| `*UpdateMargin` | `PATCH /v1/trade/margin` | `updateMargin` |
| `*ControlTWAP` / `*CancelTWAP` | `PATCH` / `DELETE /v1/trade/twaps` | — |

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
- 单条 WS 连接最多有 16 个尚未确认的交易请求，其中一个名额留给 `CancelAllOrders`。已发送的命令即使取消等待或超时，也继续占用名额，直到收到 ACK 或连接结束。调用方停止等待后，若再经过一个 `WithAckTimeout` 周期仍没有 ACK，SDK 会关闭旧连接；启用自动重连时恢复订阅。跨请求的 ACK 可以乱序；SDK 按请求 ID 关联。需要严格的先后顺序时，先确认前一条命令的结果。
- `ws.WithCancelOnDisconnect(perps.CancelOnDisconnectSession, proxySigner)` 在已认证的连接上启用断线撤单，并在每次重连时重新签名启用。`session` 只覆盖启用后在该连接创建的符合条件的订单；`account` 范围覆盖整个账户。手动提交 `SetCancelOnDisconnect` 只改变当前连接，`off` 关闭。此命令的编码已通过离线测试，未用生产账户验证。
- `GetTWAPs` 读取活动的 TWAP。可通过 HTTP 暂停、恢复或撤销现有运行；正在执行的分片可能完成。`GetOddsOrders` 和 `GetOddsOrderHistory` 提供 Odds 只读查询。SDK 未提供 TWAP 创建、Chase 或 Odds 写入入口。用 `GetCapabilities` 查看网关公布的功能。
- 对 `ErrTradeResultUnknown` 先核对状态，HTTP `408` 也属于结果未知。SDK 不会在超时、断线或重连时重发。逐仓保证金是差额操作；只有在官方规则允许时才重发原签名请求，不要为结果未知的操作重新签名。
- 如需撤单重试，调用 `perps.CancelOrdersWithRetry(ctx, client.SubmitTrade, perps.CancelOrders{orderID}, options, &receipt)`；HTTP 和 WS 客户端均可使用，也可传入 `perps.CancelOrdersByClientID`。`options` 是含代理 signer 的 `*perps.CancelRetryOptions`。仅对已确认且有订单标识的 `order_in_flight` 重新签名，默认总共最多尝试四次，后续请求须在两秒内提交（含签名、HTTP 连接池等待和 WS 排队）。预算耗尽时返回最后已确认的结果，已发送请求继续等待 ACK。后续提交出错时，`CancelRetryError` 保留上次收到的结果和待确认项的输入索引。
- `TradeOptions.ExpiresAt` 是交易命令处理截止时间；`CreateOrder.GTDExpiry` 是订单的有效期。均为 Unix 毫秒。

协议参考：[官方 Perps 交易指南](https://docs.polymarket.com/perps/trading)、[HTTP OpenAPI](https://docs.polymarket.com/api-spec/perps-openapi.json)、[WebSocket AsyncAPI](https://docs.polymarket.com/asyncapi-perps.json)。
