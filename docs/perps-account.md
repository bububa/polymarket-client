# Perps Stage 2：账户与凭证

本阶段采用[官方认证指南](https://docs.polymarket.com/perps/authenticated-sessions)、[HTTP OpenAPI](https://docs.polymarket.com/api-spec/perps-openapi.json)、[WebSocket AsyncAPI](https://docs.polymarket.com/asyncapi-perps.json)和[固定版本的官方 TypeScript、Python SDK](perps-development.md#5-官方-sdk-对照基线)。签名测试复用官方 SDK 固定向量；私有 HTTP 与 WS 的完整离线示例见 `perps/ws/account_test.go`。

## 代理生命周期

`GetRegistration` 可匿名检查钱包是否已注册。已有代理可直接构造 `perps.Credentials{Proxy: proxy, Secret: secret}`，并用 `ValidateCredentials` 核对预期 owner、代理地址和服务端有效期。HTTP 和 WS 客户端在构建时复制凭证；换证时用新凭证构建新客户端。

新建代理时，用账户 owner 的 `perps.Signer` 调用 `CreateProxy`，传入待授权的代理地址。可以用 `perps.ParsePrivateKey` 构建本地 signer。未指定 `Expiry` 时默认七天；只读代理的 `Label` 使用官方 `read-only:` 前缀。创建成功时返回的 secret 只能从这次响应获得，`GetCredentials` 只返回元数据。若创建或撤销返回 `ErrProxyResultUnknown`，先核对账户和代理状态，再决定是否重新发起操作。关闭客户端不会撤销代理；撤销须显式调用 `RevokeProxy`。

## HTTP 对照

| 路由 | Go 方法 |
| --- | --- |
| `GET /v1/info/registered` | `GetRegistration` |
| `POST` / `DELETE /v1/account/proxy`、`GET /v1/account/credentials` | `CreateProxy`、`RevokeProxy`、`GetCredentials`、`ValidateCredentials` |
| `GET /v1/account/{balances,portfolio,open-orders,orders}` | `GetBalances`、`GetPortfolio`、`GetOpenOrders`、`GetOrders` / `GetOrdersPage` |
| `GET /v1/account/{stats,limits,config,auto-cancel}` | `GetAccountStats`、`GetAccountLimits`、`GetAccountConfig`、`GetAutoCancelStatus` |
| `GET /v1/account/{fills,equity,pnl,funding,backstops}` | `GetFills`、`GetAccountEquity`、`GetAccountPnL`、`GetAccountFunding`、`GetBackstops` |
| `GET /v1/account/{deposits,withdrawals,internal-transfers}` | `GetDeposits`、`GetWithdrawals`、`GetInternalTransfers` |
| `GET /v1/account/{notifications,builder-earnings}` | `GetNotifications`、`GetBuilderEarnings` |
| `GET /v1/info/{portfolio,fills,position-fills}` | `GetPublicPortfolio`、`GetPublicFills`、`GetPositionFills` |
| `POST /v1/info/position-snapshots` | `GetPositionSnapshots` |

- 成交优先使用响应的 opaque cursor，后续请求保留过滤条件。旧网关未返回 cursor 时，私有成交和未按合约筛选的公开成交可用末条成交 ID。按合约筛选的公开成交和当前持仓周期成交需要服务端游标；还有数据但缺少游标时返回 `ErrMissingFillsCursor`。若持仓周期变化并返回 400，从第一页重查。
- `GetOrders` 读取一页历史订单。使用 `GetOrdersPage` 获取响应头中的 `NextCursor`，续页将其原样传给 `OrdersParams.Cursor` 并保留原过滤条件。游标为空即为最后一页。
- Backstop 续页用末条记录 ID，`Coverage` 标明服务端无法提供历史。权益、PnL 和其他仅支持时间范围的历史接口每次返回一页，`More` 表示还有数据。
- 持仓快照默认匿名。设置 `PositionSnapshotsParams.Authenticated` 可请求 owner 字段；匿名或数据不可用时，`Leverage`、`PnLPercent` 保留 `nil`。`HistoryAsOfAt` 是该网关的可见时间边界。

Stage 1 和 Stage 2 的 JSON 模型在编码时省略空值或零值。SDK 构造请求时仍会写入协议必需的零值，例如历史持仓快照中的 `instrument_id: 0`。

## 私有 WebSocket

用 `ws.New(ws.WithCredentials(credentials))` 创建客户端。`Connect` 等到认证 ACK 再返回；之后显式 `Subscribe` 到需要的私有频道。支持 `balances`、`portfolio`、`orders`、`fills`、`funding`、`deposits`、`withdrawals`、`backstop`、`tpsl`、`notifications`、`builderFills`。同一个客户端也可订阅公开频道。私有主题不接受 instrument ID。

断线后 SDK 重新认证并恢复已确认的订阅。`Events()` 上的 `ResyncEvent` 在缓存更新之前送达；其中 `RejectedSubscriptions` 列出恢复失败的频道，可显式重新订阅。已成功恢复的频道仍可用。明确的凭证拒绝和已知过期会终止自动重连。`Channel` 为空时重读所依赖的账户快照及历史。按快照和事件时间或业务 ID 合并，避免用较旧的缓冲更新覆盖较新的状态。普通私有频道的序号跳变也会先发出对应的 `ResyncEvent`。

- `notifications` 可能多条共享同一个序号，且不保证连续。收到 resync 后，把最后一条**已处理通知**的序号传给 `GetNotifications` 的 `SinceSequence`；续页保留该值，用通知 ID 去重。若 `DurableSourceSequence` 尚未覆盖目标序号，用相同起点重试补读。
- `builderFills` 同样不按 `sq + 1` 判断缺口。用重叠的时间窗口查 `GetBuilderEarnings`，按 `EarningID` 去重。后续页沿用响应中的时间窗、`AsOfSequence` 和 `Cursor`。REST 索引可能落后，需确认截止序号覆盖目标事件。
