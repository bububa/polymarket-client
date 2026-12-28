# Polymarket Predictions 差异审计与迁移计划

2026-12-27 · Go `develop` / `00799be0a8e518dc4d0ee1b9fdc56ead45179169`（v1.4.0 合并点）

**P0、P1、P2 已实施，尚未发布。** 第 1 节统计迁移后覆盖率，第 2–6 节保留迁移时的对照与计划。以下实施结果优先，已废弃的 API 和字段没有兼容入口。

## 2026-12-28 行情与交易复审

- **P1 行情**　四个行情 `ByQuery` 入口保留参数，直接使用只读 POST。官方仍列出 GET，两个市场上的纯查询请求均返回 400。GET 携带正文虽能返回数据，但代理可能丢弃正文。`GetPrice` 和 `GetPrices` 要求显式方向，双向报价传同一代币两项。批量接口可能省略无订单簿的资产，按 ID 匹配结果。
- **P1 成交**　[成交响应校验](../docs-site/api/clob.md#response-handling)覆盖必填属性、时间、状态、价格、数量和 maker 明细。两套 SDK 均要求 `maker_orders`，接受空数组。明确的 `data: null` 和空页正计数报错。成交计数可高于非空列表长度，以兼容官方示例。
- **P1 订单簿与 PnL**　单簿查询检查返回资产。预览和自动构单必须取得正的 `min_order_size`。`GetUserPnL` 和 `GetUserStats` 在客户端内部校验，匿名嵌入 `UserPnlPoint` 可照常解码其他字段。
- **P2 估价**　先检查 `CanBuildExplicit` 再复用预览，原始量参考价不可用时 `RequestedPrice` 留空。平台费用汇总后按五位小数估算，低于最小费用的值按零计。舍入超出预算时本金减一分并重新查找档位。可选 `ConservativeBudget` 根据价格网格为 BUY 预留费用，仍无法保证实际结算支出。默认不自动估价，保留买入上限和卖出下限。
- **P2 RFQ**　签名检查新增本地 1 个基点相对偏差上限。`RFQRejectionCodeFromError` 区分请求拒绝和业务终态，未知 HTTP 拒绝归到 `REQUEST_FAILED`，保留原始错误。
- **P2 提交与用户流**　无法确认结果的网关错误保留 `APIError` 和结果未知标记。异常回执中的 `OrderReceiptError.OrderID` 只用于核查。`ErrorMsg` 仍为 `string`。`ws.OrderEvent` 价格和两项数量改用 `Decimal`。
- **P2 成交查询**　拒绝空白标识、错误地址、错误条件 ID 和负时间。`BeforeSet`、`AfterSet` 可显式发送 Unix 零秒。仅传成交 ID 仍可查询。

## 成交、估价和 RFQ 复审修复

| 优先级 | 修复与调用变化 |
|---|---|
| P1 | 结算识别 `TRADE_STATUS_CONFIRMED` 和 `TRADE_STATUS_FAILED` 及其短写，保留原始 `Trade.Status`，两条路径均按首次出现顺序去重哈希。`PostOrderResponse.ErrorMsg` 仍是 `string`。 |
| P1 | [成交和普通挂单](../docs-site/api/clob.md#response-handling)标准分页要求 `data`、`limit`、`count`、`next_cursor`。裸数组及命名列表继续支持。成交校验 ID、市场和资产，保留服务端计数。 |
| P1 | [Data](../docs-site/api/data.md) 逐点校验九个必填数值，允许负损益和可空指标。成交量和笔数必须非负，拒绝空字符串。 |
| P1 | [PreviewMarketOrder](../docs-site/api/clob.md#market-orders) 返回按深度计算的 `Order`、签名前金额以及 BUY 预算下的费用和总额。确认 `CanBuildExplicit` 后复用 `&preview.Order`，避免仅传价格触发单价重算。显式最高买价和最低卖价继续生效。 |
| P1 | GTC 缺失、null、空字符串、数字或字符串零统一为 `Expiration.IsZero()`。GTD 拒绝无有效期限的记录。 |
| P1 | [RFQ](../docs-site/api/combo.md) 已收到且可识别 ID 的异常报价返回 `*combo.RFQValidationError`，含 ID 和错误字段。极小额报价不能用整个付款额作为舍入容差。钱包、链、标的、最低应收和不可变报价绑定仍在签名前检查。 |
| P2 | `RequestedPrice` 反映原始量，`Order.Price` 反映可执行量。自动估价和预览按盘口最小份额校验最终 BUY taker 或 SELL maker。 |
| P2 | `clob.Trade`、`ws.TradeEvent` 的价格和数量以及 `MakerOrder` 的价格和匹配数量改用 `Decimal`。owner 为 UUID，主次代币不代表输赢。 |
| P2 | RFQ 业务失败用 `FailureReason()` 和 `RFQFailureReasonFromError` 分类，保留原始回包。`ErrRemoteBuilderSigning` 表示发送前远程签名失败。等待做市商确认时继续轮询。 |

**外部契约差异**

- [成交参考](https://docs.polymarket.com/api-reference/trade/get-trades)标记 `maker_address` 必填，SDK 结算仍按 ID 单独查，Go 保留此行为。示例计数为 2 但只展示 1 条成交，因此成交页不要求两者相等。
- [钱包挂单参考](https://docs.polymarket.com/api-reference/trade/get-wallet-open-orders)把到期时间列为必填，Go 接受 Python SDK 的 GTC 空值。标准分页遵循 [TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/bindings/src/clob/account.ts) 的完整字段约束，Python 对缺失游标更宽松。
- [官方估价](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/orders/estimate.py)按原始量走深度，Go 构单先截到两位并按档估算费用。
- [Builder 文档](https://docs.polymarket.com/trading/combos/builders)中 966191 / 1932381 与展示价 500000 相符。两份 SDK 测试夹具将展示价写为 450000，Go 拒绝签名。

## 复审修复（基于 `a9e1342`）

- **RFQ**　报价中的钱包地址有值时必须与请求一致。保留 `RequestorPublicID`。BUY 份额与所报净收一致，SELL 净收不超过毛收，按百万分之一的价格和金额精度检查舍入。签名时可传 [MinReceiveE6](../docs-site/api/combo.md) 保护最低应收量。可用 `RemoteBuilderSigner` 回调替代本地 Builder 凭据。
- **订单**　`OpenOrder` 和 `WalletOpenOrder` 的 `Price`、`OriginalSize`、`SizeMatched` 从 `Float64` 改成 `Decimal`。用 `order.Price.String()` 保留十进制数值，用 `order.SizeMatched.Cmp(order.OriginalSize.Decimal)` 比较数量。校验方向、金额、列表筛选和明确返回的本页计数。普通和钱包订单的 GTC 到期时间均可省略，GTD 必须有正时间戳。
- **下单与估价**　[独立估价](../docs-site/api/clob.md#market-orders)无需签名。自动估价的 BUY 按每档成交量累计费用，保留显式买卖价格保护。构单签名失败保留原输出。`ErrInvalidOrderDetails` 会连同已受理的订单一起返回，保留订单 ID 用于查单。截断的 5xx 提交响应保留 APIError 并标记结果未知。
- **数据**　PnL 窗口和粒度以小写发送，保留调用者输入。PnL 及成交量缺少核心字段时返回错误，合法零值和空点集仍可使用。`clob.Market` 的 `AcceptingOrderTimestamp`、`EndDateISO`、`GameStartTime` 改成 `*Time`，`gamma.Market.FeeType` 改成 `*string`，使用前先判空。
- **范围**　迁移前有 132 条 HTTP 入口，补齐市场公告后为 133 条。本轮四个行情 GET 改用对应 POST，当前直接调用 129 条路由，另有 15 条仅规范候选和 3 条旧路由。详见[逐接口对照表](predictions-http-matrix-2026-12-27.md)。下文历次实施记录只描述当次变更。

## 复审修复（基于 `db96316`）

- P0 · 首次报价和签名时均按提交的腿推导组合条件、YES 与 NO 资产。市价单自动估价按两位小数的实际挂单量选档，BUY 逐档计算含费预算对应的本金。显式限价优先，保留买入最高价和卖出最低价。
- P1 · 下单回执拒绝纯空白金额。请求写出后丢失响应或 2xx 正文中断时，先核对结果再重试。查单逐行检查核心字段和金额是否存在，钱包订单允许省略 owner，普通订单的 expiration 可选。结算返回前校验交易哈希。成交量查询拒绝负数和倒置时间范围。
- P2 · `ErrorMsg` 保留 `string`，原样判断错误文本，状态按小写精确匹配。JSON 始终导出 `errorMsg`，省略 nil 列表并保留显式空数组。Data 地址前缀固定为 `0x`，PnL 参数按[查询规则](../docs-site/api/data.md#query-filters)校验，支持 HTTP 的 `all`。

## 复审补充（基于 `2c31dad`）

- 单笔和批量下单先检查 Go 返回的错误。收到有效回执后，通过 [ErrorCode()](../docs-site/api/clob.md#order-rejection-codes) 读取本地推导的拒绝原因。已接受返回空码。`unmatched` 优先于具体消息，具体消息优先于 `canceled`。余额和授权不足沿用 Python 的 `not_enough_balance`，TypeScript 对应 `insufficient_balance_or_allowance`。保留服务端原始文本，不新增 JSON 字段。

- Data API 对重复 condition 的两次拒绝来自本地计数。用同一个合法 ID 重复 21 次查成交、2 次查持仓，服务端均返回 200。修复后 Go 先规范化并去重，按不同 ID 检查上限与持仓锚点。非法 condition 在服务端返回 400，现在提前报错。显式空筛选项不能退化为全局请求。仅指定用户时成交时间范围才有效，详见[查询规则](../docs-site/api/data.md#query-filters)。
- Gamma 的 `cryptoMarketConfigId` 在公开样本中是字符串。`Market.CryptoMarketConfigID.Value` 保留原值，`Market.CryptoMarketConfig` 单独描述币种、周期和 TWAP。体育元数据增加球员与球队 ID。空价格和 null 均保留位置，数字 0 仍表示已知价格。
- RFQ 创建核对原请求，签名前检查状态、到期时间及金额。接受报价与会话操作遇到无效成功回执时保留旧输出并报告结果未知。默认响应头等待时间与长请求总超时一致。见 [Combo](../docs-site/api/combo.md)。
- 授权和撤销校验钱包归属，显式空 scopes 拒绝，省略仍默认 ALL。可选 `WaitForReady` 核验登记结果。Relayer 按 ID 唯一匹配，新增 `WaitAccountTransaction` 等待确认并验证哈希，`WaitTransaction` 保留原有 MINED 终态。见 [Relayer](../docs-site/api/relayer.md)。
- [市价单](../docs-site/api/clob.md#market-orders)支持 BUY `MaxSpend`。仅在 `AutoPrice: true` 且省略 `Price` 时使用盘口测价。显式 BUY 最高价和 SELL 最低价始终优先。标准 JSON 可直接往返保存可选字段及匿名嵌入的同级字段。
- Data 持仓、持有人、未平仓量、账户价值和结算查询按官方 SDK 转换可识别的短市场 ID，再去重计数。Combo、成交、活动和 token 查询各自保留其规则。用户地址必须是 20 字节十六进制。Gamma 两个市场查询移除了旧 AMM 过滤参数。
- RFQ 签名要求保留创建时的内存回执，校验身份、网络、原请求、报价和含费预算。账户交易、RFQ 确认校验交易哈希。订单查询拒绝错单和缺失列表。成功响应正文中断时，提交方法同时保留读取错误和结果未知标记。

## 复审修复

以下内容更新 `38b24d6` 之后的行为。原始清单和迁移前矩阵保留用于追溯。

- `SignOrder`、`SignDepositWalletOrder` 和两个订单构建器按资产 ID 自动识别 V2。授权预检校验 maker 和本地签名域。`WithSessionWallet(wallet)` 绑定订单签名、提交、授权预检和钱包批量签名。`GetSessionSigners` 仅限所有者，并校验 Beacon 或 UUPS 地址。JSON 不携带签名域，跨进程预检仍须提供原始市场参数。订单的四个 `*ForToken` 方法在联网前检查输出指针。
- `SendHeartbeat` 缺有效 ID 时保留旧输出并返回错误。单笔和批量订单返回 `ErrOrderResultUnknown` 时先查单，批次等长时有效回执保留原下标。数量不符时结果仅按响应顺序排列，须逐笔核对。Relayer 和 Combo 计划提交缺少交易 ID 或状态时返回 `ErrSubmissionUnknown`。成交分页重复游标报 `ErrTradeCursorRepeated`。
- `MakingAmount`、`TakingAmount` 使用 [decimal.Decimal](https://pkg.go.dev/github.com/shopspring/decimal)，保留原单位，空字符串按零解析。金额使用 `*clob.Decimal`，对应共享类型 `*shared.Decimal`，读取前判空。`ErrorMsg` 使用普通 `string`，缺失、null 和空字符串统一读为空串，重新编码时保留 `errorMsg`。沿用 OpenAPI 的三项必填规则，官方 SDK 还要求上述三个键。支持的 tick 下市价 BUY 按[官方金额逻辑](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/orders/amounts.ts)向下取整，显式指定最高价时校验不能跨越最细报价档。SELL 按实际份额和 tick 对应精度向上取整，能精确表达时不抬高底价。手动省略 tick 时保留四位小数向上取整。自动查询必须返回有效 tick，V1 还必须明确提供 neg_risk。`WaitForOrderFillSettlement` 仅等待下单时产生的成交。
- Gamma 市场支持英文月份日期和带秒的时区偏移。`Market` 和 `RelatedMarket` 的 `OutcomePrices` 改为 `shared.MarketPrices`，读取前检查元素是否为 nil。补齐简化市场 version、球队 resolvedColor、事件 usId 和 maxMarketCount、市场 marketMetadata。补齐市场交易资格和结算方式、增强型 NegRisk、体育主标签、嵌套关系和 CLOB 采样市场版本。`OutcomeAssets()` 按版本校验并配对数组。已删除 `gamma.Market.SecondsDelay`，仅提供旧字段的响应没有 `TakerDelayMs`。保留 REST 的 `positionIds` 解码。
- 默认 session 有效期沿用两套统一 SDK 的 4315 小时，显式值须在未来 180 天内。服务端是否接受所有更短时间未知。取回 nonce 后在签名前再次检查 deadline。
- 第一轮 21 组公开样本离线解码通过，价格历史样本为空页。第二轮 16 组响应全部通过，包含 10 条价格历史和嵌套 2,500 条市场的事件页。交易、授权和心跳异常均用本地模拟验证。没有向线上发送写入请求。

## 初次实施结果

| 范围 | 改动和使用方式 |
|---|---|
| P0 · HTTP 响应 | 六个服务在成功解码后替换 `out`，保留实际查找键。订单空体和 null 报错，批量校验结果数，单笔业务拒绝仍按 `IsAccepted()` 判断。奖励空数组、余额刷新空体、末页游标和快照 summary 不再残留。解码失败和非 2xx 不覆盖旧结果，调用者务必先检查 err。 |
| P0 · 交易 | 拒绝空撤单和通知范围、错误钱包哈希和非法 session_keys。`WithSessionSigner(true)` 默认 POLY_1271，启用订单与 WALLET 批次包装，禁止 owner 专属操作。未声明身份时不能仅凭凭据推断角色。授权、撤销签名前要求 deadline 至少剩 10 秒。 |
| P0 · 授权 | [CheckOrderApproval](../clob/order_approval.go) 按签名类型和交易所读取 CLOB 缓存。BUY 提前采用 12 月 29 日公告的 MAX 规则，SELL 查对应资产的 operator。`OrderApprovalError` 提供 Spender、AssetType 和 Amount，空值表示缺键。调用方应使用与凭据对应的钱包。检查独立于下单，不自动改额度，不验证链上余额或托管钱包归属。 |
| P1 · HTTP | 新增 [ListMarketNotifications](../gamma/client.go)，六份规范中 Go 入口从 132 增至 133，正式缺口从 1 降至 0。修复 Gamma 市场标识和版本筛选，Data v2 时间、枚举、快照、ID、分桶及分页校验。Builder 兼收 asset_id/token_id，优先 assetId。修复返佣日期与地址、奖励显式 false/0 和分路由查询。 |
| P1 · 推送 | PolyBolt 4012 与 message 逐项返回。重连时在原超时内等待认证、重放完成，拒绝项不影响其他订阅。1008 仍停止重试。市场流使用 [RefreshOrderBook](../clob/ws/client.go) 先退订再订阅，不改变其他调用方持有的订阅计数。见[本地簿示例](../clob/ws/book_example_test.go)。 |
| P2 · 模型 | Gamma 的 Market、Event、Series 分别补 44、21、13 处字段，另补 SportsMetadata.updatedAt 和嵌套 Category。保留 Raw 存放未建模键。电竞 games/recent_plays 改为 EsportsGame、EsportsPlay 切片，含队伍、选手、比赛时钟等。 |
| P2 · 工作流 | [WaitForComboFill](../combo/builder_rfq.go) 只查状态，使用上下文取消。返回原始终态，FILLED/CONFIRMED 缺 tx_hash 报错，FAILED 等需检查 Status。[ExecutePlan](../combo/execute_plan.go) 检查钱包、网络、scope、目标与 calldata 格式，按顺序签名，仅提交一次。用户须在调用前审阅金额和操作，不会自动重签和重发。支持 WALLET、SAFE、PROXY。见 [Combo](../docs-site/api/combo.md)、[Gamma 翻页](../docs-site/api/gamma.md)、[Data 翻页](../docs-site/api/data.md)。 |

### 调用方必须修改

| 移除或变更 | 替代 |
|---|---|
| 第 2 节列出的 14 个费率字段 | `gamma.Market.FeeSchedule`、`gamma.Market.FeesEnabled` 或 `clob.ClobMarketInfo.FeeDetails`。Builder 费率仍独立。 |
| `ws.BookEvent.Hash`、`ws.PriceChangeEvent.Hash` | [实时数据指南](https://docs.polymarket.com/market-data/realtime-data#keep-a-local-order-book-in-sync) 明示废弃。按资产调用 `Sequence()`，缺序和更换 epoch 时重建。保留 [REST 订单簿 Hash](https://docs.polymarket.com/api-reference/market-data/get-order-book)。 |
| `relayer.SubmitTransactionResponse.TransactionHash` | [提交接口](https://docs.polymarket.com/api-reference/relayer/submit-a-transaction) 已去掉该字段。用 `TransactionID` 调 `WaitTransaction` 或 `GetTransaction`，从 `Transaction.TransactionHash` 取值。以上三处覆盖旧计划中保留可选字段的建议。 |
| 奖励 `Sponsored` 和多市场 6 个价格、成交量、价差上下界 | 省略传 nil，显式值用 `new(false)`、`new(clob.Float64(0))`。`GetCurrentRebates` 必传日期及非零 maker_address。 |
| 未来废弃 | 仅 Gamma `GetEvents` 和 `GetMarkets` 标记 Go `Deprecated:`。切换至 `ListEventsKeyset` 和 `ListMarketsKeyset`，将 next_cursor 原样作为 after_cursor。 |

### 仍存在的上游差异与边界

- 两套统一 SDK 未封装公开市场公告，按参考页补齐。第 5 节的 15 个仅规范候选仍无公开方法。Gamma 仅见于 TS、样本不足的键见附表。保留 SDK 支持的 keyset 过滤键，offset 仅在旧列表中可用。closed=any 的 request_ids 与 onchain_event_ids 参考 Python。Data 的 AVG_PRICE 沿用 Go 和正文，保留严格 end > start 和 cursor 单独续页。
- 保留单选择器撤单、成交 maker_address 可选、CONDITIONAL-V2、GET 刷新以及 Go 的 ErrOrderNotFound。Builder 订单读取的页面提到 Builder 身份，两套 SDK 仍走用户订单读路径。Go 默认 L2，可用 `WithBuilderOrderCredentials` 单独启用 Builder HMAC。此组合仅用模拟服务验证。Builder 成交的 maker_address 仍不能作为过滤保证。签名数量计算、Bridge 两种 recipient 拼写、Relayer WALLET 分支、低层可选 nonce type、PolyBolt provider 规则沿用 Go。统一 SDK 会保留部分旧 fee/hash 输入，本次按官方明确的退役说明删除。
- [Session Keys 指南](https://docs.polymarket.com/trading/session-keys) 写 180 天，[TS 实现](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/session-keys.ts#L138) 和 Go 默认 4315 小时。保留默认值，显式 validUntil 只在本地确认未来时间，服务端容差未实测。Combo 不复刻官方 SDK 自动重试，SAFE 和 PROXY 按确定性地址匹配，方向拆分只允许 owner。
- 验证使用 Go 1.27.5、httptest 与本地模拟 WebSocket。`go test -v -count=1 ./...` 共 12 包、325 个顶层测试和示例通过，无跳过。全仓 `-race`、`go build ./...`、`go vet ./...`、`git diff --check` 通过。首次全仓竞态运行发现订阅与重连交错时会提前返回，修复后对应测试在竞态模式连续通过 20 次。小型订单 JSON 基准在 Apple M2 Max 上测得原地解码 0 B/op，替换解码 64 B/op、2 allocs/op，仅反映该样本。
- 用[生成脚本](../scripts/generate_golden_vectors/generate_unified_sdk.py)和官方 Python 发行包 0.24.0 独立生成[七组签名](../testdata/golden/polymarket-client/protocol_v2.json)。Exchange V3 四种签名、session 订单、owner/session WALLET 批次逐字节通过。不涉及生产下单、链上授权、真实收费订阅或发布。Go 模块路径未变更。

[逐接口请求、成功返回、源码及 Gamma 字段差集](predictions-http-matrix-2026-12-27.md)

## 1. 基线与结论

查阅[开发者首页](https://docs.polymarket.com/)、[Predictions 参考目录](https://docs.polymarket.com/api-reference/predictions/overview)、[业务变更日志](https://docs.polymarket.com/changelog/predictions)、[SDK 变更日志](https://docs.polymarket.com/changelog/sdks)和[统一 SDK 迁移指南](https://docs.polymarket.com/migrate/clob-sdk-to-unified-sdk)。本次可见的最新 Predictions 条目为 12 月 15 日的持仓 metadata。已核对 [npm](https://www.npmjs.com/package/@polymarket/client) 和 [PyPI](https://pypi.org/project/polymarket-client/) 最新发布均为 0.24.0。源码取官方默认分支快照 [TS 4e6c363](https://github.com/Polymarket/ts-sdk/tree/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions) 与 [Python 8d7f6a7](https://github.com/Polymarket/py-sdk/tree/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions)。未假定 main 与发布包逐字节相同。旧 py-clob-client-v2 只用于历史向量。

| 服务 | 规范操作数 | 直接调用 | 改用 POST | 仅见规范，待核 | 已移除或旧版 |
|---|---:|---:|---:|---:|---:|
| CLOB | 67 | 59 | 4 | 1 | 3 |
| Gamma | 46 | 32 | 0 | 14 | 0 |
| Data v2 | 22 | 22 | 0 | 0 | 0 |
| Bridge | 5 | 5 | 0 | 0 | 0 |
| Relayer | 7 | 7 | 0 | 0 | 0 |
| Combos RFQ | 4 | 4 | 0 | 0 | 0 |
| **合计** | **151** | **129** | **4** | **15** | **3** |

计数只覆盖附表列出的六份 HTTP 规范。一个操作按服务、方法、路径计一次，直接调用按实际发送的 HTTP 方法统计。独立页面、规范外 SDK 路由和 WS 另列。范围限全球 Predictions，独立的 [Institutional RFQ](https://docs.polymarket.com/api-reference/rfq-trades/overview)、Perps 和 US 不计缺口。静态查验请求构造、返回结构、特殊解码和部分调用链，重点冲突用两套 SDK 复核。未对全部嵌套枚举、错误码、合约及签名做逐字节认证。正文与代码冲突时保留当前 Go 行为作为基线，以下明确写出切换条件。

## 2. 直接删除清单

| 官方决定 | Go 现状与迁移动作 |
|---|---|
| [12 月 11 日移除 CLOB 历史价格，12 月 9 日废弃费率接口](https://docs.polymarket.com/changelog/predictions) | `GET /prices-history`、`POST /batch-prices-history`、`GET /fee-rate`、`GET /fee-rate/{token_id}` 均已无 Go 入口。禁止恢复。迁至 [data.GetPricesHistory](../data/client.go#L413)，批量按 token 拆分。费率读 [fd](../clob/types.go#L500) 或 [feeSchedule](../gamma/types.go#L196)。 |
| [Data v1 退役](https://docs.polymarket.com/migrate/data-api-v1-to-v2) 与 [RTDS 迁移](https://docs.polymarket.com/migrate/rtds-to-polybolt) | 已删除。ZIP/CSV accounting snapshot 没有等价替代，日末持仓仅覆盖一部分用途。旧评论流和 30 秒 TWAP 不模拟。保留 [Combo 的 /v1](../combo/client.go#L114)、[Relayer 的 /v1](../relayer/session_keys.go#L39) 和 [CLOB 心跳 /v1](../clob/client.go#L1190)。 |
| 12 月 14 日 `associate_trades` 废弃及资产筛选收紧 | [OpenOrder](../clob/types.go#L763)、[OrderEvent](../clob/ws/types.go#L303) 已去掉字段，尽管 [TS 原始模型](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/bindings/src/clob/account.ts) 仍兼容它。按 `size_matched`、成交明细和用户流追踪。[/data/orders](../clob/client.go#L723) 已要求 asset_id 搭配 market。禁止把旧 GET /orders 的过滤规则套用到 POST、DELETE /orders。 |
| **已删除的废弃返回字段** | 已删除下表 14 个字段及对应的示例、断言与对外映射。服务端继续发送时由 JSON 解码器忽略，不留别名。 |
| 历史清理 | [仓库变更记录](../CHANGELOG.md)已去掉旧 /heartbeats、单市场 /rfq/*、pre-migration-orders 等，维持现状。仅 /heartbeats 仍出现在六份规范，标为 legacy。旧 NegRisk Adapter 的 relayer 写入已转至[当前适配器](../clob/ctf.go#L174)，保留[底层只读查询](../clob/neg_risk_adapter.go#L23)。 |

| JSON 字段 | 删除前的公开位置 | 数量 |
|---|---|---:|
| maker_base_fee、taker_base_fee | [clob.Market](../clob/types.go#L383)、[MarketNotificationPayload](../clob/types.go#L1220)、[WS NewMarketEvent 仅 taker](../clob/ws/types.go#L472) | 5 |
| mbf、tbf | [ClobMarketInfo](../clob/types.go#L492) | 2 |
| makerBaseFee、takerBaseFee | [gamma.Market](../gamma/types.go#L120) | 2 |
| fee_rate_bps | [MakerOrder](../clob/types.go#L868)、[Trade](../clob/types.go#L934)、[MarketTradeEvent](../clob/types.go#L1009)、[WS LastTradePriceEvent](../clob/ws/types.go#L284)、[WS TradeEvent](../clob/ws/types.go#L366) | 5 |

[12 月 9 日说明](https://docs.polymarket.com/changelog/predictions)明确这些值可能是 0、空或开关标识。查是否收费看 feesEnabled 或 fd 是否存在。保留 [builder_maker_fee_rate_bps、builder_taker_fee_rate_bps](../clob/types.go#L1501)、rebate_bps、实际成交费用、独立的 NegRisk feeBips。保留可为空的 hash，旧值不再作为同步依据。

**暂不删除** [Gamma /markets 和 /events](../gamma/client.go#L109)。[官方记录](https://docs.polymarket.com/changelog/predictions)写的是未来将废弃，当前仍在[目录](https://docs.polymarket.com/api-reference/predictions/overview)。新示例转 keyset，收到正式废弃通知直接删除旧方法。官方淘汰的是旧 SDK 和 CLOB v1 签名，仍需按[协议迁移指南](https://docs.polymarket.com/migrate/polymarket-v2/api-integrations)支持 v1 CTF 市场、现有钱包与 V2 并存。Python 废弃的 Market.position_ids 便利属性不影响 Gamma 原始 positionIds 的读取。

## 3. 最高优先级 P0

### 3.1 复用 out 会误判订单和旧数据

[polyhttp 解码](../internal/polyhttp/client.go#L131)对空成功体直接返回，对普通结构直接 Unmarshal 到原对象。Go 对缺失键保留旧值。v1.4.0 鼓励复用 out，以下为内存模拟实测。

| 调用 | 输入和响应 | 实测 | 迁移验收 |
|---|---|---|---|
| [PostOrder](../clob/client.go#L929) | 预置 ErrorMsg=old、TradeIDs=[first]，新响应仅 success=true、orderID=second、status=live | 新 ID 配旧错误和旧成交，[IsAccepted](../clob/types.go#L750) 返回 false | 只保留本次字段，判为已接收。对照 [TS 订单解析](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/bindings/src/clob/order-response.ts#L139) |
| [GetTotalEarningsForUserForDay](../clob/client.go#L1279) | 预置 Earnings=99，响应 [] | nil 错误，仍为 99 | 成功空结果清零，逐资产接口保持空集合 |
| [持仓快照](../data/types.go#L318)、[提交交易](../relayer/types.go#L144) | 首页有 summary，续页省略。前一交易有 transactionHash，后一笔仅 transactionID/state | 静态检查存在同类风险 | 连续两次复用，第二次缺失字段归空。追加余额 allowances map、嵌套 slice 的残留键用例 |

优先在各响应边界解码至零值临时对象，成功后赋回。保留 [GetOrder 的输入 ID](../clob/client.go#L679)、[Gamma 预填 ID/Slug](../gamma/types.go#L1034)、允许空体的命令和 null 的既有错误语义。禁止全局提前清空所有 out。验证 4xx、畸形 JSON 不污染上次成功值，基准测试记录分配变化。

### 3.2 约束撤单、通知与钱包查询范围

| 操作及证据 | Go 实测或现状 | 迁移要求 |
|---|---|---|
| [DELETE /cancel-market-orders](../clob/client.go#L1060) | nil 会发 `{}`。规范 required 同时列 market 和 asset_id，[TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/orders/cancel.ts#L33) 和 [Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/orders/cancel.py#L57) 均允许单一选择器 | 保留任一或两者。nil、全空、纯空白须在签名前报错。没有证据证明空请求会触发全撤 |
| [DELETE /cancel-wallet-orders](../clob/client.go#L1030) | 有 1–1000 和 all 互斥检查，但可发 `{"order_ids":["bad"]}`，没有 owner 角色检查 | [官方仅允许钱包 owner](https://docs.polymarket.com/api-reference/trade/cancel-wallet-orders)。按 [Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/orders/cancel.py#L36) 校验 0x 加 64 位十六进制。在已知 session 身份时拒绝，Go 低层只有签名凭据时不可推断角色，向上传递 403。保留 all=true 独立语义 |
| [GET /data/wallet-open-orders](../clob/client.go#L762) | 非 nil 空切片省略 session_keys，与查所有 signer 相同。仅检查上限 | [TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/account.ts#L246) 和 [Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/account.py#L117) 限 1–50 个 EVM 地址。nil 才省略，显式空或非法地址报错。用 CSV 和 cursor，保留 readonly 分支 |
| [DELETE /notifications](../clob/client.go#L1083) | nil 发无查询 DELETE，允许空 ID | 拒绝空列表和空白项。[Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/account.py#L218) 和 [TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/account.ts#L618) 传 ids CSV 与 signature_type，规范仅列 ids。保留显式 0，高层用已配置身份补默认值，避免猜成 EOA |

### 3.3 12 月 29 日前的 pUSD 准备

[公告](https://docs.polymarket.com/changelog/predictions)预告 2026-12-29 15:00–16:00 UTC 起部分额度可能导致订单被拒。审计日在窗口前，未验证服务端切换。当前 [MaxApprovalAmount 与 Router、ExchangeV3 构造器](../clob/v2_positions.go#L95)已有，仍允许任意 uint256。[迁移示例](https://docs.polymarket.com/migrate/polymarket-v2/api-integrations)仍描述覆盖支出即可，[TS 默认审批](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/approvals.ts#L551)使用 MAX。

新增显式下单前检查，按钱包与交易所 spender 查询 allowances，区分缺键、零、部分、最大值。部分额度给出可识别错误与需操作的 spender。保留低层设置和撤销入口，禁止把用户给定数额静默升级为无限授权。SELL 单独检查 PositionManager operator。不可把下单规则推断为所有 Router、Combo 调用的链上限制。刷新独立调用仍传递错误，只有明确实现 [SDK 自动审批流程](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/orders/place.py#L147)时才考虑特定刷新 404 的容错。

## 4. 正式缺口与参数修复 P1

### 4.1 Gamma

[全局市场公告](https://docs.polymarket.com/api-reference/markets/list-market-notifications)已在参考导航和 [Gamma 规范](https://docs.polymarket.com/api-spec/gamma-openapi.yaml)发布。两套 0.24.0 SDK 未找到该路径。Go [ListMarketClarifications](../gamma/client.go#L219)返回特定市场的澄清数组，[GetNotifications](../clob/client.go#L1124)需要账户认证，均不能替代。

- 新增 `gamma.Client.ListMarketNotifications(ctx context.Context, params *MarketNotificationParams, out *MarketNotificationsPage) error`。复用现有 HTTP 客户端，AuthNone，GET /market-notifications，out=nil 在 I/O 前报 ErrNilOutput。
- query 仅 limit（省略默认 20，传值 1–100，Go 0 表示不传）、after_cursor（上页 next_cursor 原样编码）。不发 offset、market_id、signature_type。
- 返回 notifications 可为 null 或数组，元素 id 为 int64、message 为字符串、publishedAt 为 date-time。next_cursor 末页可省略。Go 用共享 Int64 和 Time，保留服务端倒序。复用 out 时末页不得沿用旧游标。测试初页、转义后续游标、null、空数组、非法 limit、坏时间与 4xx。
- [市场列表](../gamma/types.go#L1120)和 [keyset](../gamma/types.go#L1324) 的 closed=any 在无标识时仍会发出，模拟已确认。按[官方正文](https://docs.polymarket.com/api-reference/markets/list-markets-keyset-pagination)校验 id、slug、clob_token_ids、position_ids、condition_ids、request_ids、onchain_event_ids、question_ids 至少一类非空，每类最多 100。[TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/markets.ts#L105) 的 any 检查漏列 request_ids/onchain_event_ids，[Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/gamma.py#L597)支持这两个键。保留 Go 已有能力。[事件](../gamma/types.go#L1462)允许独立 closed=any，不共享市场限制。
- version 限 v1/v2、1–2 项，resolution_status 限 inactive/active/resolved。两个 keyset 继续拒绝 offset，回传 next_cursor → after_cursor。keyset 的 position_ids、version 等在参数表不全，已有 SDK 证据，保留。详见[查询差集](predictions-http-matrix-2026-12-27.md#gamma-查询字段逐项差集)。
- [返回字段差集](predictions-http-matrix-2026-12-27.md#gamma-返回字段逐项差集)中，规范和 TS 输入均有、Go 缺专门字段的 Market 44、Event 21、Series 13，共 78 个字段位置。已有 Raw，可先补 clearBookOnStart、manualActivation、automaticallyActive、automaticallyResolved、umaResolutionStatuses、subEvents、seriesSlug 和比赛主线字段。追加 TS 的 SportsMetadata.updatedAt。用可空字段区分未提供与 false/0，按实际数组或字符串编码建模，保留 Raw。TS 输入专有字段先用样本验证。当前 [OutcomeAssetIDs](../gamma/types.go#L319)已按 version 分流，[Instrument](../gamma/types.go#L300)已经组合 instrumentKind 与 instrumentIndex。

### 4.2 Data API v2

[22 条路由](https://data-api.polymarket.com/v2/openapi.json)均有对应方法。[持仓 metadata](../data/types.go#L206)、[日末快照](../data/client.go#L127)、[UMA 状态](../data/types.go#L597)、[Combo 持仓](../data/combo.go#L240)均已存在。区分带 pagination 的 Page 和只含 data 的 Envelope。下表区分服务器文档和客户端的额外限制。

| 调用 | 差异及处置 |
|---|---|
| [GetPricesHistory](../data/client.go#L413) | 已检查部分互斥与全局 60–86400 秒。实测 1w+60、超过 15 天的显式窗口、as_of+limit 都能发出。按[价格历史正文](https://docs.polymarket.com/api-reference/markets/get-a-tokens-price-history)、[TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/markets.ts#L614)、[Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/data.py#L485)校验首请求三选一。interval 区分大小写，max/all/1m 最小桶 600，1w 为 300，1d/6h/1h 为 60。显式窗口最大 15 天，省略 end 按当前时间校验。as_of 按 SDK 排除 bucket_seconds、limit、cursor。Go 拒绝 end=start，两 SDK 仅拒绝 end<start，保留 Go 限制并标明。Go 允许 token_id+cursor 单独续页，SDK 保留原过滤器，建议后续请求重放原查询，避免推断服务端行为 |
| [GetPositions](../data/client.go#L74) | condition 单独搭配 MERGEABLE 会发出，文档说明可能按 OPEN 返回。[Python 保护](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/data.py#L196)要求 user。补此检查、title 最长 200 字符、非负有限 filter_amount 和枚举校验。保留已有 REDEEMABLE_LOST、AVG_PRICE 限制。下一页重发 title、condition、start/end |
| [GetTokens](../data/client.go#L379) | [cleanStringSlice](../data/client.go#L689)只去空白，按原长度限 50/10。[Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/data.py#L399)按规范化后不同值计数。token_id 限十进制，去前导零后至多 78 位。condition 限 0x 加 62/64 十六进制，小写化。按首次出现顺序去重，再应用 50 个 token 或 10 个 condition 上限。未知 ID 允许响应中缺席 |
| [GetActivity](../data/client.go#L212)、[GetTrades](../data/client.go#L183) | activity 的 sort_by 仅 TIMESTAMP，Go 为字符串透传，拒绝 CASH/TOKENS 排序。side、filter_type、方向和时间区间需按各自路由验证。缺省起点有时间范围，完整历史示例用 start=1，[Python full_history](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/data.py#L704)是便利参数，禁止新增 full_history 查询键 |
| [GetPositionsSnapshot](../data/client.go#L127) | 当前只检查日期或游标存在。校验 YYYY-MM-DD、已结束 UTC 日和[可服务区间](https://docs.polymarket.com/api-reference/wallet/snapshot-a-wallets-positions-at-the-end-of-a-day)。summary 仅首页，续页允许省略。limit=0 目前等价于省略，若需要显式 0 才引入三态表示 |
| [GetResolutions](../data/client.go#L334)、[GetComboPositions](../data/combo.go#L240) | 已限制单 selector 和单 question_id，补 32 字节问题 ID 格式。Combo 已检查时间顺序和 REDEEMABLE 互斥，[Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/data.py#L260)还拒绝显式空 status 和超范围 Unix 秒。保留指针时间戳的零值 |

### 4.3 CLOB 交易、奖励和认证

| 位置 | 差异与迁移决策 |
|---|---|
| [账户成交](../clob/client.go#L871) | [规范](https://docs.polymarket.com/api-reference/trade/get-trades)把 maker_address 列为必填。[TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/account.ts#L490)和 [Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/account.py#L158)允许省略。保留 Go 可选、readonly/L2 与 next_cursor。Go GetTrades 遍历全部页，GetOpenOrders 仅当前页。GetOrder 返回 null 对应 ErrOrderNotFound，官方 SDK 归为 404，保留哨兵并记录区别 |
| [订单](../clob/client.go#L902) | 低层只校验部分 nil 和批量大小，空订单也可发出。补 owner、签名订单必填项、postOnly 与 FOK/FAK 冲突，复用 [OrderBuilder 验证](../clob/order_builder.go#L424)，不可把 deferExec 当 postOnly。批量最多 15，撤单 1000。逐笔读 success/errorMsg/orderID/status。异步成交不依赖哈希，使用 tradeIDs。官方 wire 用 transactionsHashes，保留原拼写。单笔 null、空体、批中部分拒绝单独测试 |
| [Builder 查询](../clob/requests.go#L237) 与 [响应](../clob/types.go#L1509) | Go 额外发送 maker_address，规范与 [TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/builders.ts#L125)未列该过滤器，不能依赖。builder_code 校验非空非零后还应检查 bytes32，并发送清理后的值。规范与 [TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/bindings/src/clob/builder.ts#L54)返回 assetId，[Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/models/clob/builder.py#L43)兼容 asset_id/token_id。Go 只解 assetId，补别名并以主键优先。仓库 [CHANGELOG](../CHANGELOG.md#L92)说支持 builder_code/builder_fee，实际[测试](../clob/sdk_parity_test.go#L86)和代码读 builderCode/builderFee。模拟下划线两键均丢失。先修正文档，没证据把两键列为必返 |
| [奖励参数](../clob/requests.go#L84) | [Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/rewards.py#L323)支持规范未列的 market_id，但要求正整数。Go 允许任意字符串。sponsored=false 和 min/max 过滤器的 0 会被省略。仅在有语义差异处用指针。为 /user、/total、/percentages 分开输出查询键，避免 total 带 next_cursor 或 percentages 带 date、sponsored、next_cursor。保留 event_id 和 tag_slug 重复键。明细按资产读取，避免误把合计值当原始金额 |
| [GetCurrentRebates](../clob/client.go#L644) | 注释称需登录，实际 AuthNone。Go 可省略 date/maker_address，[Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/rewards.py#L397)要求真实日期、非零 EVM 地址。补校验，保留公开读和无数据 null |
| [余额查询和刷新](../clob/client.go#L1121) | Get 允许空 asset_type，Update 已校验条件资产 token_id。按资产类型统一校验，保留 signature_type=0 和 CONDITIONAL-V2。PUT /balance-allowance 仅见规范，官方 [TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/account.ts#L768)、[Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/account.py#L263)使用 GET /balance-allowance/update 且不依赖返回体。保留 Go 的 BalanceAllowanceResponse，空体不得沿用前值，余额事实由独立 GET 获取 |
| [认证头](../clob/client.go#L1572) | [订单查询](https://docs.polymarket.com/api-reference/trade/get-user-orders)也描述 builder 身份，Go 的 GetOrder 和 GetOpenOrdersPage 固定 L2。应单独核实 builder 订单读取所需凭据和可见范围，禁止直接复用 Relayer 的 Builder 头。readonly 仅用于已支持的读取端点 |

**签名与资产路由的回归边界。** [V2 迁移指南](https://docs.polymarket.com/migrate/polymarket-v2/api-integrations)要求先按 Gamma version 选资产。v1 取 clobTokenIds，v2 取 positionIds，两组同时存在时也按版本选。传入[单资产构建器](../clob/order_builder.go#L322)后按 ID 判断是否走 V2。[签名域](../clob/sign_order.go#L198)分别为 "2" 和 ExchangeV3 的 "3"。CLOB 下单仍传 tokenId，行情查询传 token_id，Market 订阅传 assets_ids，User 订阅传条件 ID 列表 markets。POLY_1271 的 maker、signer 同为 Deposit Wallet，实际签名者是 owner 或 session signer。回归用例覆盖 0/1/2/3、session 包装、两种版本同时有 ID、未知版本和错误钱包，不改 Go 已有买卖数量口径。

余额规范仅列 COLLATERAL 和 CONDITIONAL，[TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/bindings/src/clob/account.ts#L372) 与 [Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/models/clob/account.py#L19)都明确接受 CONDITIONAL-V2。保持 [Go 刷新逻辑](../clob/client.go#L1138)，避免把 V2 头寸送到旧条件资产分支。

### 4.4 WebSocket 与 PolyBolt

- [Market](https://docs.polymarket.com/api-reference/wss/market)、[User](https://docs.polymarket.com/api-reference/wss/user)、[Sports](https://docs.polymarket.com/api-reference/wss/sports) 都有实现。[Market 首帧和更新](../clob/ws/client.go#L760)分别使用 type 与 operation。保留动态订阅升级时 initial_dump、level、custom_feature_enabled 和[按当前订阅重放](../clob/ws/client.go#L410)。[beta 轮换](../clob/ws/option.go#L80)为可选，公告 24 小时限制限定 beta 两条路径，不能推广到其他连接。
- 12 月 18 日哈希调整已部分覆盖。[book](../clob/ws/types.go#L154) 和[每一条 price_changes](../clob/ws/types.go#L218)支持可选 epoch、seq，[用户成交](../clob/ws/types.go#L366)和 [REST 成交](../clob/types.go#L888)支持微秒。SDK 暴露 sequence，线上的键仍是 epoch/seq。补可选的本地簿示例，按资产处理换 epoch、缺序、重复、无序号快照，缺口重新取快照，禁止把空 hash 当作校验成功。Sports 已兼容 [finished_timestamp](../clob/ws/types.go#L642)。
- [PolyBolt 消息定义](https://ws-live-v2.polymarket.com/asyncapi.json)的 ErrorAck 包含 message 和 4012/chainlink_not_entitled。[Go 入站帧](../clob/ws/polybolt/client.go#L162)和 [Ack、ErrorAck](../clob/ws/polybolt/types.go#L337)丢弃 message。[重放](../clob/ws/polybolt/client.go#L730)的[单项错误分类](../clob/ws/polybolt/client.go#L992)仅含 4010/4011 等，4012 会走聚合错误分支。补完整传递和单项隔离。测试同批一项拒绝、一项成功，保留正常订阅，禁止因单个 feed 重连整条连接。订阅时 4012 与后续连接关闭 1008 分开处理。该规则来自渠道规范，未验证服务端强制执行日期。
- [官方 TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/bindings/src/subscriptions/polybolt.ts#L70)区分 provider 和 source。保留 Go 对四种参考价订阅要求 provider、TWAP 60 秒、Binance 仅 crypto spot 的较严格策略。规范允许部分不支持的 pin 回退，实际来源看 ACK/provider、payload/source。Massive 仅作来源。Go 另支持 price.polymarket 和 esports.series，[games、recent_plays](../clob/ws/polybolt/types.go#L550)为 RawMessage，按需求追加嵌套类型。项目说明只提 CLOB 凭据，[Config](../clob/ws/polybolt/client.go#L39)另支持 AccessToken，二者互斥。Web 专用 ticket/challenge 不纳入服务端 Go SDK。

## 5. 规范之外的覆盖与 SDK 差异

| 服务 | 实际请求和返回 | 处置 |
|---|---|---|
| [Relayer](../relayer/types.go#L116) | [规范](https://docs.polymarket.com/api-spec/relayer-openapi.yaml)把 proxyWallet、data、nonce、signature、signatureParams 统一标必填。按 [TS 交易分支](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/bindings/src/relayer/transaction.ts#L110)保留 Go 的 WALLET、WALLET-CREATE，省略 signatureParams，WALLET 带 depositWalletParams。提交返回 transactionID、state，transactionHash 可缺，查询交易用 proxyAddress | 公告称提交不再保证哈希，TS 仍允许空或缺失，保留可选读取。按 ID [轮询](../relayer/client.go#L300)，FAILED/INVALID 必须报错。[nonce 和 relay-payload](../relayer/client.go#L184)规范要求 type，Go 允许空，调用方显式传类型。保留新的 account/transactions/params 优先路径及已存在的受限回退 |
| [Session Keys](../clob/session_keys.go#L127) | GET /v1/user/session-signers。Relayer GET /v1/account/transactions/params 和 /{id}，后一条读 transaction_id、transaction_hash、error_msg、state。[授权和撤销](../relayer/session_keys.go#L123)用 Idempotency-Key、walletAddress、sessionSignerAddress、nonce、deadline、signature，授权另有 scopes、validUntil。响应 operationId、status、transactionId、可选 transactionHash/fenced | [TS](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/session-keys.ts#L138)与 Go 默认 4315 小时。Go 注释写 deadline 至少提前 10 秒，实际[授权](../clob/session_keys.go#L173)和[撤销](../clob/session_keys.go#L247)仅校验数值。按[官方说明](https://docs.polymarket.com/trading/session-keys)核实时间容差，再统一注释和高层校验，不把本地注释当远端限制 |
| [Combos REST](../combo/client.go#L114) 与 [Quoter WS](https://docs.polymarket.com/api-reference/wss/rfq) | [市场解码](../combo/types.go#L124)将 outcomes、outcome_prices、position_ids 组合成 Yes/No。报价、撤价嵌入 Identity，均返回 RFQSnapshot，最后确认返回 snapshot/execution。报价规范复用了存储结构，auth_address、received_at 未作为必填写入 | 保持二元数组长度校验。WS 与 REST 分开编码。TS 的 RFQ_ERROR 原始输入可含 request，转换后丢弃，[Go](../combo/ws/types.go#L23)同样不暴露，避免记录完整签名请求 |
| [Combo Builder](../combo/builder_rfq.go#L241) | POST /v1/builder/rfq/requests，传身份、leg_position_ids、direction、side、requested_size。响应含 rfq_id、status、可选 quote/request/error。POST /{rfqId}/accept 传 quote_id、signed_order，与 GET /{rfqId} 均读 status、taker_order_hash、tx_hash、error | 现有 CreateRequest、SignTakerOrder、AcceptQuote、GetStatus 可串联。与[官方流程](https://docs.polymarket.com/trading/combos/builders)相比可加可取消的等待终态方法。超时仅查状态，不重复接受报价 |
| [Collateral Return](../combo/collateral_return.go#L242) | POST /v1/collateral-return/plan 传 wallet，/submit 传 plan_hash、envelope。/v1/positions/plan 另传 operation、scope，反向拆分可带 max_pusd_input、event_id，/plan/submit 另传 scope | [TS executePlan](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/collateral-return.ts#L369)统一了高层执行。Go 已有两组底层方法，缺少统一校验钱包、按顺序签名提交的便利层。旧 TS 方法被废弃不代表旧 REST 路径被废弃 |
| [Bridge](../bridge/client.go#L69) | 五条路径均有。deposit/withdraw 支持 X-Builder-Code，quote 的 recipientAddress 与 withdraw 的 recipientAddr 不同。status 用 limit、cursor、paginate=true，返回 transactions 和 nextCursor | 保留现有拼写和 bytes32 检查。规范用 DepositResponse 表示提现响应，Go 分开定义。检查 Tron 地址、nextCursor=null 和重用 out 的末页。未发现两套统一 SDK 中有可逐项替代此规范的完整 Bridge 客户端 |
| 规范外入口 | [Gamma comments/keyset](../gamma/client.go#L446)、[CLOB /fees/builder-fees/{code}](../clob/client.go#L1375)、[地理检查](../clob/client.go#L358)有 SDK 或独立页面依据。[只读密钥管理](../clob/client.go#L1413)、[根路径与 /version](../clob/client.go#L334)证据较弱 | 没有明确退役依据，保留但标出来源。只读密钥的创建能力与用密钥读取成交是两件事。不可仅因 SDK 没有包装就删除 |
| Go 调用约定 | [项目约定](../AGENTS.md)要求 out=nil 返回 ErrNilOutput，实际 [GetMarketByToken](../clob/client.go#L400)、[GetOrderBook](../clob/client.go#L434)、[GetOrder](../clob/client.go#L700)把 nil 与缺少 ID 合并处理。[GetSessionSigners](../clob/session_keys.go#L127)使用独立的普通错误。总收益逐资产版本仍用 *[]TotalUserEarning | 记录实际错误和签名，统一行为时作为单独破坏性变更，保留调用方预填 ID 的习惯。[README](../README.md#L15)中“完整覆盖”应限定范围。[v1.4.0](../CHANGELOG.md#L92)的 Builder 字段名需勘误 |

### 仅规范中的 15 个入口

未在此次 Predictions 导航或统一 SDK 对应调用中确认。按[附表](predictions-http-matrix-2026-12-27.md)保留请求与响应作为候选。不以可访问性判定有效性。没有明确公开支持之前，不生成公共方法。

- CLOB 一项为 PUT /balance-allowance，处理见 4.3。
- Gamma 事件六项为 GET /events/pagination、/events/results、/events/{id}/tweet-count、/events/{id}/comments/count、/events/creators、/events/creators/{id}。
- Gamma 市场三项为 GET /markets/{id}/description、POST /markets/information、POST /markets/abridged。两个 POST 的请求为 camelCase，不能直接重用列表 query。
- Gamma 其他五项为 GET /teams/{id}、/series/{id}/comments/count、/series-summary/{id}、/series-summary/slug/{slug}、/profiles/user_address/{user_address}。

## 6. 分批实施与验收

| 顺序 | 建议独立变更 | 准出条件 |
|---|---|---|
| 1 · P0 | 先加 3.1、3.2 的最小失败用例，再改交易、奖励、钱包查询和通知。同步订单和余额文档 | 旧错误不影响新订单，空结果无旧值，非法请求在 RoundTripper 的计数为零，合法请求的 body 与已签名字节一致 |
| 2 · P0，12 月 29 日窗口前 | pUSD 检查与示例单独发布，不附带自动转账或授权 | 覆盖缺失、0、部分、MAX、撤销、错误 spender、SELL operator。模拟刷新 404 与其他失败，禁止以余额足够推断额度正常 |
| 3 · 破坏性变更 | 直接删除第 2 节字段和相关示例、旧断言。给调用方字段映射表，同步 README、docs-site、CHANGELOG。禁止恢复废弃路由 | 对公开结构和已注册路径做负向检查，旧 JSON 仍可解码其他字段，真实 builder 费率未删除。按仓库发行策略单独处理 Go 主版本与模块路径，避免在普通补丁中混入导入路径变化 |
| 4 · P1 | 补 Gamma 公告和标识校验，修 Data v2 参数及分页。单独处理 Builder 返回别名、奖励三态与日期 | 0/1/100/101、空列表、未知字段、null、重复 ID、15 天边界、大小写、游标与多页复用均有覆盖。SDK 与规范分歧以表中策略固定 |
| 5 · P1 | PolyBolt 增加 4012 和 message，补 WS 断流恢复用例，验证 Relayer 分支和错误 | 重连后保留正确订阅，拒绝项不影响其他 feed，1008 停止重试。覆盖首帧、增量、订单簿升级、换 epoch 和空 hash。WALLET 不含 signatureParams |
| 6 · P2 | 按使用价值补 Gamma 强类型、电竞嵌套结构、等待成交、统一执行计划、分页示例 | 每个新增字段有公开样本或两套 SDK 依据，保持现有调用约定。15 条候选单列，不计作发布阻塞 |

**验证方法。** 使用 httptest 或内存 RoundTripper，不用生产密钥、真实交易、链上授权或收费数据。逐包运行 `go test -v ./clob ./data ./gamma ./bridge ./relayer ./combo`、`go test -race ./clob/ws/... ./combo/ws`，最后运行 `go test -v ./...`、`go build ./...` 和 `git diff --check`。签名相关变动保留现有黄金向量，再固定统一 SDK 的 V2、session、WALLET 样本。无官方向量时只声称本地一致性。回滚以独立变更为单位，保留废弃接口删除，不回退到旧端点。

**迁移前的基线验证。** Go 1.27.5，12 个包离线测试通过。临时 RoundTripper 使用虚构凭据和合成响应，记录了空撤单、通知无 ID、空 session_keys、非法订单哈希、无筛选 closed=any、无 user 的 MERGEABLE、三类价格历史参数、Builder 别名和输出复用。仅证明本地请求与解码行为，不能据此断言线上返回码。未改 Go 源码或测试，未执行上述迁移、上线或提交。
