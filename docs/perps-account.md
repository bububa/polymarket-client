# Perps 账户、凭证与资金

私有 HTTP 使用 `polymarket-proxy` 和 `polymarket-secret`，私有 WebSocket 通过 `auth` 帧认证。交易、代理管理、Builder 授权及资金操作各有独立的签名权限，详见[官方认证指南](https://docs.polymarket.com/perps/authenticated-sessions)和 [Perps 交易指南](perps-trading.md)。私有 HTTP 与 WS 的离线示例见 [`perps/ws/account_test.go`](../perps/ws/account_test.go)。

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
| `GET /v1/account/{trade-history,recently-traded,favorites}` | `GetTradeHistory`、`GetRecentlyTraded`、`GetFavoritesPage` / `GetFavorites` |
| `GET /v1/info/{equity,pnl}`、`GET /v2/info/pnl` | `GetPublicEquity`、`GetPublicPnL`、`GetPublicTotalPnL` |

- 成交优先使用响应的 opaque cursor，后续请求保留过滤条件。旧网关未返回 cursor 时，私有成交和未按合约筛选的公开成交可用末条成交 ID。按合约筛选的公开成交和当前持仓周期成交需要服务端游标；还有数据但缺少游标时返回 `ErrMissingFillsCursor`。若持仓周期变化并返回 400，从第一页重查。
- `GetOrders` 读取一页历史订单。使用 `GetOrdersPage` 获取响应头中的 `NextCursor`，续页将其原样传给 `OrdersParams.Cursor` 并保留原过滤条件。游标为空即为最后一页。
- Backstop 续页用末条记录 ID，`Coverage` 标明服务端无法提供历史。权益、PnL 和其他仅支持时间范围的历史接口每次返回一页，`More` 表示还有数据。
- 持仓快照默认匿名。设置 `PositionSnapshotsParams.Authenticated` 可请求 owner 字段；匿名或数据不可用时，`Leverage`、`PnLPercent` 保留 `nil`。`HistoryAsOfAt` 是该网关的可见时间边界。
- 拆股或合约维护后，用 `GetStockSplits`、`GetTradeHistory` 和 `GetPortfolio` 对账。将持仓的 `ShareUnitVersion` 与行情版本核对后再使用价格和数量；`nil` 表示网关未提供版本。总 PnL 历史的空值也保留为 `nil`。

SDK 构造请求时会写入协议要求的零值，例如历史持仓快照中的 `instrument_id: 0`。读取分页数据时，SDK 在校验必填记录和续页信息后才更新输出；允许的空列表、`null` 字段和显式 `0`、`false` 按接口语义保留。

## 私有 WebSocket

用 `ws.New(ws.WithCredentials(credentials))` 创建客户端。`Connect` 等到认证 ACK 再返回；之后显式 `Subscribe` 到需要的私有频道。支持 `balances`、`portfolio`、`orders`、`fills`、`funding`、`deposits`、`withdrawals`、`backstop`、`tpsl`、`notifications`、`builderFills` 和 `trade-history`。同一个客户端也可订阅公开频道。私有主题不接受 instrument ID。

断线后 SDK 重新认证并恢复已确认的订阅。`Events()` 上的 `ResyncEvent` 在缓存更新之前送达；其中 `RejectedSubscriptions` 列出恢复失败的频道，可显式重新订阅。已成功恢复的频道仍可用。明确的凭证拒绝和已知过期会终止自动重连。`Channel` 为空时重读所依赖的账户快照及历史。按快照和事件时间或业务 ID 合并，避免用较旧的缓冲更新覆盖较新的状态。普通私有频道的序号跳变也会先发出对应的 `ResyncEvent`。`tpsl::<account_id>` 的序号可以跳跃，订阅时使用 `tpsl`，重连后按订单状态对账。

- `notifications` 可能多条共享同一个序号，且不保证连续。收到 resync 后，把最后一条**已处理通知**的序号传给 `GetNotifications` 的 `SinceSequence`；续页保留该值，用通知 ID 去重。若 `DurableSourceSequence` 尚未覆盖目标序号，用相同起点重试补读。
- `builderFills` 同样不按 `sq + 1` 判断缺口。用重叠的时间窗口查 `GetBuilderEarnings`，按 `EarningID` 去重。后续页沿用响应中的时间窗、`AsOfSequence` 和 `Cursor`；传入的时间边界和截止序号必须与续页响应一致。REST 索引可能落后，需确认截止序号覆盖目标事件。

## 资金操作

按[官方资金指南](https://docs.polymarket.com/perps/fund-your-account)区分金额单位和签名权限：

- **提现**：`perps.WithdrawalParams{Owner: owner, Amount: big.NewInt(10_000_000), To: wallet}` 表示 10 pUSD。`To` 是收款 Polymarket 钱包，账户地址取自 owner signer。签名时间戳是 Unix 秒。收到 `WithdrawalID` 后，用 `GetWithdrawals` 或 WS `withdrawals` 跟踪结算。
- **内部划转**：`perps.InternalTransferParams{Signer: owner, To: recipient, Amount: "10.00", Label: "rebalance-001"}` 同样表示 10 pUSD。签名保留请求中的十进制字符串和地址，时间戳是 Unix 毫秒。交易代理签名时必须指定源账户 owner 地址 `Account`，并满足网关的同组划转权限。`GetInternalTransfers` 读取一页；`ListInternalTransfers` 用重叠时间窗补读，按 `TransferID` 去重。同一毫秒的数据读不全时返回 `ErrInternalTransfersCannotContinue`。

`PrepareWithdrawal` 和 `PrepareInternalTransfer` 只构建已签名请求；`SubmitCollateral` 提交一次。收到 `ErrCollateralResultUnknown` 时先对账，只有在[官方错误指南](https://docs.polymarket.com/perps/errors)允许时才按 `APIError.RetryAfter` 重发原 `SignedCollateral` 对象。`signature_already_used` 只说明网关已接收过原签名。`address_book_unavailable` 是提交前失败；`503 service_unavailable` 仍可能对应已执行的请求。缺少回执 ID 时，可按方向、金额、对端及时间窗核对；`Label` 可辅助查询，但不是幂等键。

### 链上入金

1. 读取资金钱包对 Perps 入金合约的 pUSD allowance。用 `BuildDepositCalls` 构建调用，传入 Perps owner 地址和基础单位金额。最低 10 pUSD。额度不足时，返回列表会在 `deposit` 前加上 `approve`。
2. Deposit Wallet 用 `clob.Client.DepositWalletBatch` 提交调用；Safe 或 Poly Proxy 使用各自的钱包交易流程。`DepositParams.Account` 是入账的 Perps owner 地址。
3. 通过 `relayer.WaitAccountTransaction` 等待链上确认，再按交易哈希查询 `GetDeposits` 或核对 WS `deposits`。链上确认后仍需确认 Perps 入账。

离线示例：`go test ./perps -run '^ExampleBuildDepositCalls$'`。

## Builder

`GetBuilder` 查询准入状态和可为空的显示名，`GetBuilderStats` 查询公开成交和收益汇总。`RegisterBuilder` 和 `UpdateBuilder` 分别注册名称和改名，均使用 owner signer。

`ApproveBuilderFee` 用 owner 签名批准最高费率，`MaxFeeRate` 是费率小数，上限 `"0.001"`，设为 `"0"` 撤销。从 `GetBuilderApprovals` 读取最新版本，首次批准用 `1`，此后用上一版加一（含已撤销记录）。遇到版本冲突或 `ErrBuilderResultUnknown` 先重读远端状态。用 `GetBuilderEarnings` 与 `GetBuilderEarningsSummary` 对账时，沿用同一时间窗口和 `AsOfSequence`。参见[官方 Builder 指南](https://docs.polymarket.com/perps/builder-codes)。

## 邀请、奖励与账户计划

| 用途 | Go 入口 |
| --- | --- |
| 邀请和推荐 | `CheckInviteCode` 为公开查询；`CreateAccountInvite`、`GetAccountReferral`、`ApplyReferralCode`、`GetReferralChildren`、`GetReferralHistory`、`GetReferralProgress` 使用代理凭证 |
| 奖励 | `GetRewardPrograms`、`GetTakerRewards`、`GetTakerRewardsAccount` 为公开查询；`GetAccountRewardPrograms`、`GetAccountRewards` 使用代理凭证 |
| 榜单和竞赛 | `GetLeaderboard`、`GetLeaderboardWins`、`GetCompetitions`、`GetCompetition`、`GetCompetitionLeaderboard`、`GetCompetitionAccount`、`GetCompetitionWidget` 为公开查询 |
| 收藏 | `GetFavoritesPage` 返回类型化分页；`AddFavorite`、`RemoveFavorite` 接受单个合约 ID；原始 JSON 入口为 `GetFavorites`、`AddFavorites`、`RemoveFavorites` |
| 交易授信 | `GetTradingCreditOffers` 按地址公开查询；`GetTradingCreditCampaigns`、`GetTradingCreditVouchers`、`ClaimTradingCredit` 使用代理凭证并保留网关 JSON |

收藏可使用代理凭证，或通过 `Config.HTTPClient.Jar` 提供会话 Cookie；写入允许 `204 No Content`。邀请、推荐、通知、BLP、收藏和授信写入返回 `ErrAccountWriteResultUnknown` 时，先查询相应状态再决定是否重试。连接建立前的明确失败不会产生该错误。

`MarkNotificationsRead` 可按通知 `IDs` 或历史游标 `Before` 标记已读，两者互斥。奖励日期使用结算周期结束时的 UTC 日期（`YYYY-MM-DD`），周期在 12:00 UTC 切换。榜单使用 `Limit` 和 `Offset` 逐页读取；抽签榜单设置 `CompetitionLeaderboardParams.Cohort` 为 `"raffle"`。

## BLP

`GetBLPEnrollment` 为未加入计划的账户返回 HTTP 404；已加入但尚未订阅时可返回空 `Instruments`。`SetBLPSubscription` 接受合约 ID `0` 和 `Active: false`。订阅会将该合约的杠杆设为并锁定在 3×；取消订阅后解除锁定，杠杆值仍为 3×。

收到 `backstop` 的 `ResyncEvent` 后，调用 `GetBLPLiquidations` 补读断线时间段。续页保持时间范围和排序不变，把 `page.Cursor` 传给 `BLPLiquidationsParams.Cursor`，直到 `page.More == false`。用 REST `LiquidationID` 和 WS `Backstop.LiquidationID` 去重。普通账户自己的 backstop 资金记录使用 `GetBackstops`。离线示例：`go test ./perps -run '^ExampleClient_GetBLPLiquidations$'`。
