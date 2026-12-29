# Perps API 开发文档

## 1. 目标与范围

在现有 `github.com/bububa/polymarket-client` module 中增加 Perps，保留 Predictions 的 import path、构造方式和现有行为。新增两个公开包：`perps` 提供 HTTP API，`perps/ws` 提供 WebSocket API。两者可独立使用。

本次核对的 [OpenAPI](https://docs.polymarket.com/api-spec/perps-openapi.json) 有 **77 个 HTTP 操作、71 条路径**；[AsyncAPI](https://docs.polymarket.com/asyncapi-perps.json) 有 **29 个 channel 定义**，包括 12 个控制或交易入口、6 类公共订阅和 11 类私有订阅。链上入金属于另一个调用流程，单独验收。

“完整支持”指每个已核实的公开操作都有 Go 入口、请求与响应测试及使用说明。规范、参考页和 SDK 有差异时，沿用仓库的 [Predictions 接口对照表](predictions-http-matrix-2026-12-27.md) 做法：逐项记录来源、计划中的 Go 入口、实现状态和差异原因。规范有但 SDK 未封装的操作仍需核验；SDK 标记实验性、但当前规范未列出的 Chase/TWAP 单列，待确认公开契约后再决定是否发布。

## 2. 包结构与归属

```text
perps/
  doc.go
  client.go           HTTP 配置、传输、响应处理
  market.go           合约、行情、历史、交易所信息
  account.go          账户快照、订单和成交读取、历史
  auth.go             代理凭证、授权、撤销
  trading.go          下单、改单、撤单、杠杆、保证金
  collateral.go       充值记录、提现、划转、入金调用构建
  builders.go         Builder 资料、授权、归因、收益
  notifications.go    通知读取和标记
  programs.go         榜单、竞赛、邀请、推荐、奖励、BLP
  errors.go
  internal/signing/   HTTP 和 WS 共用的签名逻辑
  ws/
    doc.go
    client.go         连接、认证、心跳、关闭、重连
    subscriptions.go  订阅、取消订阅、恢复订阅
    events.go         分发、事件模型、序列和 resync
    trading.go        命令、ACK、请求关联
```

文件随功能加入。HTTP 沿用 `data.New(Config{})` 的配置模式，WS 沿用 `combo/ws.New(opts...)`。`perps/ws` 可引用 `perps` 的凭证和业务类型；HTTP 包不引入 WS。HTTP 和 WS 的 JSON 字段或封装不同时，由各自的 wire 类型解码，只有语义一致的部分才共用业务类型。

## 3. 接口覆盖

| 范围 | 应覆盖的接口 |
| --- | --- |
| 公共 HTTP 行情 | Ping、服务器时间、交易所信息、抵押资产、合约、Ticker、统计、K 线、标记价历史、盘口及历史深度、BBO、指数、最近成交、历史资金费率、费用及限额档位 |
| 公共 HTTP 账户与活动 | 注册状态、邀请码检查、公开组合、公开成交、当前持仓周期成交、分享卡快照、榜单、竞赛列表／详情／排名／账户／组件 |
| 私有 HTTP 查询 | 凭证、历史订单、当前挂单、余额、组合、成交、权益、PnL、资金费、backstop 记录、账户统计和限额、合约配置、自动撤单状态 |
| HTTP 交易写入 | 批量下单；按交易所 ID 或 client order ID 改单和撤单；按合约全撤；自动撤单；单个和批量杠杆更新；逐仓保证金调整；官方下单接口支持的 TP/SL 请求 |
| 凭证与资金 | 创建／撤销代理；充值、提现、内部划转历史；提现和内部划转；链上入金与确认流程 |
| Builder 与账户计划 | 公开 Builder 资料、名称更新、授权读取与批准／撤销、收益明细与汇总；账户奖励、邀请创建、推荐码查看与使用、通知读取和标记、BLP enrollment／enroll／liquidations |
| WS 控制与交易 | `ping`、`auth`；下单、两种改单、两种撤单、全撤、自动撤单、单个和批量杠杆更新、逐仓保证金调整 |
| WS 公共订阅 | `trades`、`bbo`、`book`、`klines`、`tickers`、`statistics` |
| WS 私有订阅 | `fills`、`backstop`、`orders`、`funding`、`balances`、`portfolio`、`deposits`、`withdrawals`、`notifications`、`builderFills`、`tpsl` |

按[官方 API 概览](https://docs.polymarket.com/api-reference/perps/overview)，HTTP 默认地址为 `https://api.perpetuals.polymarket.com`，WS 为 `wss://ws.perpetuals.polymarket.com/v1/ws`。两者均支持覆盖地址，以便测试和部署。

## 4. 实现约定

### HTTP、类型与分页

- 沿用仓库当前惯例：`context.Context` 作首参；复杂请求和过滤器用 `*T`；结构体和分页响应用调用方提供的 `out *T`，在网络 I/O 前检查 `ErrNilOutput`；纯集合按已有惯例返回 `([]T, error)`。
- 复用 `internal/polyhttp` 的响应大小限制、`Retry-After` 和响应 hook；用 `polyhttp.Fresh` 保证预分配响应中的旧数据不会串到下一次调用。查询参数用显式的类型化编码，区分省略与显式 `false`、`0`。可通过响应 hook 读取可选的 `x-pmp-pod`。
- 精确金额复用 `shared.Decimal` 或字符串，按字段处理缺失和空值。参与签名的十进制字符串以该操作规定的编码为准；要求保持原样的字段不能经 Decimal 重新格式化。ID 和序号用匹配协议位宽的整数，禁止经 `float64` 中转。提现、链上入金用 pUSD 基础单位；内部划转用十进制 pUSD。时间单位按字段确认，提现签名时间戳是秒，多数其他操作是毫秒。
- 分页逐接口实现。例如私有成交支持服务端 `cursor`，内部划转历史使用时间窗口和 `more`。因此不套用 Predictions 的 `shared.Page`，也不把官方 SDK 的本地游标直接传给服务器。时间窗口分页必须测试边界重叠、同毫秒多条记录、去重和无法继续推进的情况。

### 鉴权、签名与资金

- 公共调用不附带凭证。私有 HTTP 读按接口使用 `polymarket-proxy` / `polymarket-secret`；WS 使用 `auth` 帧并等待成功 ACK。按照[官方认证指南](https://docs.polymarket.com/perps/authenticated-sessions)，按操作分别校验只读凭证、交易代理 signer 和 owner signer；不要沿用 CLOB 的 L1/L2 业务模型。
- 复用 `internal/polyauth` 的底层 EIP-712 签名能力。Perps 自己负责代理授权、交易操作和提现的 typed data；同一交易操作的请求字段与签名输入由同一份校验后的数据生成，HTTP 和 WS 各自包装。凭证过期时报告明确错误；连接关闭和撤销代理是两个不同操作。
- 入金按[官方资金流程](https://docs.polymarket.com/perps/fund-your-account)构建 pUSD 授权与 deposit 调用，需要代发时复用 `relayer`。调用方可分别确认链上交易和 Perps 账户入账；前者成功不代表后者已可用。提现及内部划转保留各自的签名权限和金额单位。

### 错误、提交和 WS 恢复

- 区分 **HTTP/连接失败、整批拒绝、单项拒绝、提交结果未知**。批量结果保留请求顺序和单项错误；下单 ACK 和后续订单／成交状态分别建模。连接断开、超时、部分 `5xx` 或缺失 ACK 时，不能把未知结果当成拒绝。
- 签名写入按操作处理重试。订单结果未知时按交易所 ID 或用户提供的 client order ID 对账；保证金差额、提现和划转仅在[官方错误文档](https://docs.polymarket.com/perps/errors)允许时重发原签名请求，不能自动重新签名。`polyhttp` 当前的提交丢失识别主要覆盖 `POST`，Perps 实现时应显式检查签名 `PATCH`、`DELETE` 和 WS 命令的处理。
- WS 使用 Perps JSON 心跳，按请求 ID 匹配 ACK，按频道语义处理序列号。重连后先恢复认证再恢复私有订阅；断线或检测到缺口时通知调用方执行 resync，按频道重新获取快照或使用官方支持的补读位置。关闭连接、取消 context 和等待 ACK 超时都要清理挂起请求。重连只恢复连接和订阅，不自动重放交易命令。

## 5. 官方 SDK 对照基线

实现时以 API 规范和参考页为公开契约，以官方 SDK **实际发送的请求、响应解码、测试和恢复行为**交叉核验。两个发布包查阅时均为 `0.24.0`；下列链接固定到源码快照，便于后续复查。

| 来源 | 重点 |
| --- | --- |
| TypeScript [`bindings/src/perps`](https://github.com/Polymarket/ts-sdk/tree/4e6c363532876956054865efe5648f4b5e4e2f93/packages/bindings/src/perps) 和 [`actions/perps.ts`](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/perps.ts) | 请求路径、字段约束、价格和数量、ACK 与订单结果、公开及私有查询 |
| TypeScript [`websockets/perps`](https://github.com/Polymarket/ts-sdk/tree/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/websockets/perps) | 交易操作、签名、订阅、ACK 与事件的关联 |
| Python [`actions/perps`](https://github.com/Polymarket/py-sdk/tree/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/perps) 和 [`perps_session.py`](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/perps_session.py) | 分页、账户和资金操作、重连、序列缺口和 resync |
| Python [`test_perps_signing_golden.py`](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/tests/unit/test_perps_signing_golden.py) | 已对齐 TypeScript 的操作编码、签名、创建代理和提现测试向量 |

已发现两处需要在实现时特别对照：AsyncAPI 的 `createOrders.args` 字段描述写成对象，而示例和 TypeScript 调用构造的是**数组**；Python 会对部分具有服务端 resync 语义的频道单独处理，不能把同一个序列连续性规则应用到所有私有频道。

## 6. 开发顺序与验收

| 阶段 | 交付与验收 |
| --- | --- |
| 1. 行情 | 已实现 19 个 HTTP 公开行情操作和 6 类 WS 公共订阅；见[接口对照和行情示例](perps-market-data.md)。 |
| 2. 账户与凭证 | 已实现代理创建、撤销与复用，账户读取、分页及私有 WS；见[账户 API 和恢复说明](perps-account.md)。 |
| 3. 交易 | 已实现 HTTP 和 WS 的 10 个交易命令，见[交易 API 和结果对账说明](perps-trading.md)。离线测试覆盖官方签名向量、批量混合结果、ACK 与状态事件先后到达及未知结果。 |
| 4. 资金及其余接口 | 实现其余 22 个 HTTP 操作和 Polygon pUSD 入金调用构建；见[资金与账户计划对照、恢复流程及示例](perps-stage4.md)。 |

沿用 Go 1.26 和[仓库开发约定](../AGENTS.md)：格式化改动的 Go 文件，运行 `go build -v ./...`、`go test -v ./...`，并对 Perps 包运行 `go test -race ./perps/...`。正常 CI 使用 `httptest` 和本地 WS 测试服务，不需要真实凭证或线上交易。最后更新 README 包清单、架构图和文档站入口，并通过全仓测试确认 Predictions 行为未回归。
