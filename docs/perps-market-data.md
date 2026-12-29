# Perps 行情 API

`perps` 提供公开 HTTP 行情；`perps/ws` 提供公开 WebSocket 行情。两者均不需要凭证。开发范围和后续阶段见 [Perps API 开发文档](perps-development.md)。

## 快速开始

从合约列表中取 `InstrumentID`，用它读取 HTTP 盘口，再订阅同一合约。REST 和 WS 的盘口深度取值不同。WS 的 `BookEvent` 每次都提供完整快照，直接替换旧快照。

```go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/bububa/polymarket-client/perps"
	perpsws "github.com/bububa/polymarket-client/perps/ws"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client := perps.New(perps.Config{})
	instruments, err := client.GetInstruments(ctx, nil)
	if err != nil {
		log.Fatal(err)
	}
	if len(instruments) == 0 {
		log.Fatal("no Perps instruments available")
	}
	instrument := instruments[0]

	var book perps.Book
	if err := client.GetBook(ctx, &perps.BookParams{InstrumentID: instrument.InstrumentID, Depth: 10}, &book); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s: HTTP snapshot %d (%d bids)\n", instrument.Symbol, book.Sequence, len(book.Bids))

	stream := perpsws.New()
	defer stream.Close()
	if err := stream.Connect(ctx); err != nil {
		log.Fatal(err)
	}
	sub := perpsws.Subscription{Topic: perpsws.TopicBook, InstrumentID: &instrument.InstrumentID}
	if _, err := stream.Subscribe(ctx, sub); err != nil {
		log.Fatal(err)
	}
	for {
		select {
		case event := <-stream.Events():
			if update, ok := event.(perpsws.BookEvent); ok {
				fmt.Printf("WS snapshot %d (%d bids)\n", update.Sequence, len(update.Bids))
				if _, err := stream.Unsubscribe(ctx, sub); err != nil {
					log.Fatal(err)
				}
				return
			}
		case err := <-stream.Errors():
			log.Print(err)
		case <-ctx.Done():
			log.Fatal(ctx.Err())
		}
	}
}
```

仓库里的 [Go example](../perps/ws/client_test.go) 使用本地模拟服务执行相同流程：

```sh
go test ./perps/ws -run '^ExampleClient_Subscribe$'
```

## HTTP 对照

默认地址 `https://api.perpetuals.polymarket.com`。以下操作均为 `GET /v1/info/<path>`，每次调用发送一个请求。`Config.OnResponse` 可以读取可选的 `x-pmp-pod`，`perps.APIError` 提供 HTTP 状态和 `RetryAfter`。

| Path | Go 入口 | 查询与响应 |
| --- | --- | --- |
| `ping` | `Ping` | 校验 `status: "ok"` |
| `time` | `GetServerTime` | 从 `time` 读取 Unix 毫秒 |
| `exchange` | `GetExchange` | 交易所和撮合引擎信息 |
| `assets` | `GetAssets` | 抵押资产列表 |
| `instruments` | `GetInstruments` | 可按 `instrument_id`、`instrument_type`、`category` 筛选；显式 ID 可查询已结算合约 |
| `tickers` | `GetTickers` | 可选 `instrument_id`；保留网关返回的份额版本和定价状态 |
| `statistics` | `GetStatistics` | 可选 `instrument_id`；返回匹配合约的 24 小时统计和内嵌 K 线 |
| `bbo` | `GetBBO` | 可选 `instrument_id`；返回最优买卖价 |
| `book` | `GetBook` | 必填 `instrument_id`；深度 `10/100/500/1000`，省略时由服务器决定 |
| `index` | `GetIndex` | 必填 `asset`；返回指数及其来源 |
| `fees` | `GetFees`、`GetInstrumentFees` | 读取全局费率表，或指定 `instrument_id` 获取该合约的有效档位与费率覆盖 |
| `limit-tiers` | `GetLimitTiers` | 返回账户限额档位 |
| `exchange-stats` | `GetExchangeStatistics` | 起止时间必填，半开区间，最长 31 天 |
| `klines` | `GetKlines` | 合约、周期、开始时间必填；返回 `data`、`more` |
| `mark-history` | `GetMarkPriceHistory` | 合约、周期、开始时间必填；返回 `data`、`more` |
| `book-history` | `GetBookHistory` | 合约、开始时间必填；可指定 `depth`、`sort`；续页原样传回 `cursor` 并保留原查询条件 |
| `book-depth` | `GetBookDepthHistory` | 合约、周期、开始时间必填；时间窗口分页，不接受 `cursor` |
| `trades` | `GetRecentTrades` | 合约必填，时间窗口可选；支持 `asc` 和 `desc`（默认），续页保留时间窗口、排序及原始 `cursor` |
| `funding` | `GetFundingHistory` | 合约必填，时间窗口可选；返回 `data`、`more` |

价格、数量、资金费率等使用字符串保留十进制精度。空盘口的一侧可返回空数组，缺失的统计值用 `nil` 表示。必填时间是 Unix 毫秒；可选时间和合约 ID 用指针区分省略与显式 `0`。当网关提供 `ShareUnitVersion` 时，合并拆股前后的 REST 或 WS 行情前先核对版本。ticker 和指数的 `PricingStatus` 描述当前定价模式及限制。

## WebSocket 对照

默认地址 `wss://ws.perpetuals.polymarket.com/v1/ws`。所有频道均支持订阅与取消订阅。

| Topic | 线上频道名 | 事件 |
| --- | --- | --- |
| `TopicBook` | `book::<id>`、`book::<id>::50`；`::20` 归一到默认形式 | `BookEvent` |
| `TopicBBO` | `bbo::<id>` | `BBOEvent` |
| `TopicTrades` | `trades::<id>` | `TradesEvent`，保留每帧的成交批次 |
| `TopicKlines` | `klines::<id>::<interval>` | `KlinesEvent`；支持 `1s`、`1m`、`5m`、`15m`、`30m`、`1h`、`4h`、`6h`、`12h`、`1d`、`1w` |
| `TopicTickers` | `tickers::<id>`、`tickers::all` | `TickersEvent`；`InstrumentID: nil` 订阅全部 |
| `TopicStatistics` | `statistics::<id>`、`statistics::all` | `StatisticsEvent`；`InstrumentID: nil` 订阅全部 |

- `Subscribe` / `Unsubscribe` 的返回结果与实际发送的频道一一对应，顺序一致。重复操作跳过，混合成功和失败保留所有 ACK；可用 `errors.As` 提取 `*ws.SubscriptionError`。
- 默认每 25 秒发 JSON ping，65 秒无消息则重连。自动重连仅恢复最后确认的订阅；恢复后先发 `ResyncEvent` 再发新行情，包括在恢复确认前收到的更新。`ResyncEvent.RejectedSubscriptions` 列出恢复失败、可显式重新订阅的频道，其余频道继续工作。若恢复期间的缓存溢出，客户端会报告 `ErrEventBufferFull` 并用 `ResyncEvent` 标记缺口。盘口使用新快照；需要连续成交历史时，通过 HTTP 按需补读。关闭客户端会停止重连并释放挂起请求。
- `sq` 是服务器序号，用于随事件保留。公共频道之间没有连续递增的保证；`ets` 缺失或为 `0` 表示事件时间未知。可通过 `Pod()` 查看握手响应中的可选 `x-pmp-pod`。

## 规范与官方 SDK 差异

- [OpenAPI](https://docs.polymarket.com/api-spec/perps-openapi.json) 的 `book-depth` 虽列出 `cursor`，但说明任何值都会被拒绝；Go 不暴露这个参数。官方 SDK 为部分时间窗口查询合成自己的续页游标；Go 返回服务端的 `more`，并为 `book-history` 和 `trades` 透传服务端签发的 `cursor`。`trades` 的游标支持已通过公开 API 验证，当前 OpenAPI 尚未列出。
- [TypeScript](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/perps.ts) 和 [Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/perps/public.py) 的 ticker helper 会合并 ticker 和统计数据；Go 两个方法各对应一条路由。如果网关忽略 `/statistics` 的 `instrument_id`，Go 会在解码后筛选结果。按合约查询有效费率的 `instrument_id` 见[官方更新日志](https://docs.polymarket.com/changelog/perps#oct-29-2026)。
- [AsyncAPI](https://docs.polymarket.com/asyncapi-perps.json) 的部分 ACK 示例使用空数组；实际公开网关返回与频道一一对应的结果。Go 按请求 ID 匹配 ACK，也接受覆盖整个订阅请求的对象 ACK。结果缺失时恢复到最后确认的订阅集合。
- `::all` 订阅可收到逐合约单对象帧；解码器也接受 AsyncAPI 示例中的 `::all` 数组帧。盘口深度和 K 线周期以[盘口参考](https://docs.polymarket.com/api-reference/wss/perps-book)和[实时行情指南](https://docs.polymarket.com/perps/realtime-updates)的 API 契约为准。
