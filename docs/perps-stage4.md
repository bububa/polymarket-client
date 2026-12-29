# Perps Stage 4：资金、Builder 与账户计划

Stage 4 补齐当前 [OpenAPI](https://docs.polymarket.com/api-spec/perps-openapi.json) 的其余 22 个 HTTP 操作。前 55 项见[行情](perps-market-data.md)、[账户与凭证](perps-account.md)和[交易](perps-trading.md)。链上入金另走钱包交易流程。

## HTTP 对照

| 方法与路径 | Go 入口 | 鉴权 |
| --- | --- | --- |
| `POST /v1/account/withdraw` | `PrepareWithdrawal` → `SubmitCollateral` | owner 签名 |
| `POST /v1/account/internal-transfer` | `PrepareInternalTransfer` → `SubmitCollateral` | owner 签名，或已启用同组划转的源账户交易代理签名 |
| `GET /v1/info/builder` | `GetBuilder` | 公开 |
| `PATCH /v1/account/builder` | `UpdateBuilder` | owner 签名 |
| `GET /v1/account/builder-approvals` | `GetBuilderApprovals` | 代理凭证 |
| `POST /v1/account/builder-approvals` | `ApproveBuilderFee` | owner 签名 |
| `GET /v1/account/builder-earnings-summary` | `GetBuilderEarningsSummary` | 代理凭证 |
| `GET /v1/info/leaderboard` | `GetLeaderboard` | 公开 |
| `GET /v1/info/competitions` | `GetCompetitions` | 公开 |
| `GET /v1/info/competition` | `GetCompetition` | 公开 |
| `GET /v1/info/competition/leaderboard` | `GetCompetitionLeaderboard` | 公开 |
| `GET /v1/info/competition/account` | `GetCompetitionAccount` | 公开 |
| `GET /v1/info/competition/widget` | `GetCompetitionWidget` | 公开 |
| `GET /v1/info/invite` | `CheckInviteCode` | 公开 |
| `POST /v1/account/invite` | `CreateAccountInvite` | 代理凭证 |
| `GET /v1/account/referral` | `GetAccountReferral` | 代理凭证 |
| `POST /v1/account/referral` | `ApplyReferralCode` | 代理凭证 |
| `GET /v1/account/rewards` | `GetAccountRewards` | 代理凭证 |
| `POST /v1/account/notifications/read` | `MarkNotificationsRead` | 代理凭证 |
| `GET /v1/blp/enrollment` | `GetBLPEnrollment` | 代理凭证 |
| `POST /v1/blp/enroll` | `SetBLPSubscription` | 代理凭证 |
| `GET /v1/blp/liquidations` | `GetBLPLiquidations` | 代理凭证 |

公开请求和仅需签名的请求不会附带配置中的 `polymarket-proxy` / `polymarket-secret`。榜单按 `Limit` 和 `Offset` 读取单页；无排名用 `nil` 表示。抽签竞赛的详情包含 `Award` 和 `TotalTickets`，设置 `CompetitionLeaderboardParams.Cohort` 为 `"raffle"` 可读取带 `Tickets` 的抽签榜单。奖励日期是 UTC 结算周期的结束日期（`YYYY-MM-DD`），每天 12:00 UTC 切换。通知可按 `IDs` 或服务端历史游标 `Before` 标记已读，两者互斥。

## 资金操作

按[官方资金指南](https://docs.polymarket.com/perps/fund-your-account)区分金额单位和权限：

- **提现**：`perps.WithdrawalParams{Owner: owner, Amount: big.NewInt(10_000_000), To: wallet}` 表示 10 pUSD；签名里的 `ts` 是 Unix 秒。`To` 是收款 Polymarket 钱包，账户地址取自 owner signer。收到 `WithdrawalID` 后，用 `GetWithdrawals` 或 WS `withdrawals` 跟踪状态。
- **内部划转**：`perps.InternalTransferParams{Signer: owner, To: recipient, Amount: "10.00", Label: "rebalance-001"}` 同样表示 10 pUSD；签名保留原始十进制字符串和地址大小写，`ts` 是 Unix 毫秒。代理签名须显式指定源账户的 owner 地址 `Account`，且网关已为该组启用此能力。`GetInternalTransfers` 读取一页；`ListInternalTransfers` 用重叠时间窗补齐并按 `TransferID` 去重。如果同一毫秒的数据无法读全，返回 `ErrInternalTransfersCannotContinue`。

`PrepareWithdrawal` 和 `PrepareInternalTransfer` 只签名。将同一个 `*perps.SignedCollateral` 传给 `SubmitCollateral`，以便明确区分校验失败、拒绝与 `ErrCollateralResultUnknown`。未知结果先对账，再按[官方错误指南](https://docs.polymarket.com/perps/errors)决定是否提交同一个对象并遵守 `APIError.RetryAfter`。`signature_already_used` 表示原签名已被接收过，不能据此判断是否成功结算。明确的 `address_book_unavailable` 是提交前失败；泛化的 `503 service_unavailable` 仍可能已执行。缺少回执 ID 时，可用出入方向、金额、对端、时间窗及可选 `Label` 缩小检索范围；`Label` 不是幂等键，暂时没查到记录也不证明失败。

### 链上入金

1. 读取资金钱包对 Perps 入金合约的 pUSD allowance。将其与 owner 地址、基础单位金额传给 `BuildDepositCalls`。最低 10 pUSD；allowance 不足时，返回的调用列表会把官方的最大额度 `approve` 放在 `deposit` 之前。
2. Deposit Wallet 使用 `clob.Client.DepositWalletBatch` 提交调用。Safe 或 Poly Proxy 使用各自的钱包交易流程。不要把资金钱包地址误填进 `DepositParams.Account`：该参数是入金要记到的 Perps **owner** 地址。
3. 用 `relayer.WaitAccountTransaction` 等待 `STATE_CONFIRMED`，再使用交易哈希过滤 `GetDeposits` 或核对 WS `deposits`。链上确认和 Perps 入账是两个独立状态。

可运行的[离线示例](../perps/deposit_test.go)覆盖 nonce、提交、链上确认和延迟入账：

```sh
go test ./perps -run '^ExampleBuildDepositCalls$'
```

## Builder

`GetBuilder` 返回可为空的显示名与准入状态。`UpdateBuilder` 使用 owner 签名，提交去除首尾空白后的名称。`ApproveBuilderFee` 使用 owner 签名；`MaxFeeRate` 是费率小数，`"0"` 撤销，范围上限为 `"0.001"`。从 `GetBuilderApprovals` 读取该 Builder 的最新版本，首次用 `1`，之后用上一版加一（已撤销记录也算）。版本冲突或 `ErrBuilderResultUnknown` 时，先重读状态。详情 `GetBuilderEarnings` 与汇总 `GetBuilderEarningsSummary` 对账时沿用同一窗口和 `AsOfSequence`。

Builder 审批按[官方 Builder 指南](https://docs.polymarket.com/perps/builder-codes)与固定版本的 TS SDK 核对。改名按[官方参考页](https://docs.polymarket.com/api-reference/update-your-builder-display-name)的标准签名操作和单一 `name` 参数编码；固定版本 SDK 未提供该操作的签名向量，也未执行线上写入验证。仅出现在 SDK、尚无公开契约的 Chase/TWAP 未纳入这份对照表。

## BLP 补读

非 BLP 参与者会收到 HTTP 404；本接口不能修改计划成员资格。`SetBLPSubscription` 接受合约 ID `0` 和 `Active: false`。订阅前网关将该合约杠杆设为并锁定在 3×；取消订阅会解除锁定，杠杆仍为 3×。

收到 `backstop` 的 `ResyncEvent` 后，使用 `GetBLPLiquidations` 补读断线时间段。续页将 `page.Cursor` 传给 `BLPLiquidationsParams.Cursor`，保持原时间范围和排序不变，直至 `page.More == false`。用 REST `LiquidationID` 和 WS `Backstop.LiquidationID` 去重，见[可运行示例](../perps/blp_example_test.go)。对于普通账户自身的 backstop 资金记录，继续使用 `GetBackstops`。
