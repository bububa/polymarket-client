# Perps 行情 API

`perps` 提供公开 HTTP 行情；`perps/ws` 提供公开 WebSocket 行情。两者均不需要凭证。私有查询见[账户与资金指南](perps-account.md)，交易命令见[交易指南](perps-trading.md)。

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
| `tickers` | `GetTickers`、`GetFilteredTickers` | 可选 `instrument_id`；`GetFilteredTickers` 也可按区分大小写的 `symbol` 筛选；保留份额版本和定价状态 |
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
| `capabilities` | `GetCapabilities` | 网关公布的路由、查询选项、WS 频道和请求功能 |
| `markets` | `GetMarkets` | 支持合约列表、精选列表及可选的 `sparkline`、`totals` |
| `curated-lists` | `GetCuratedLists` | 列出 `GetMarkets` 可用的精选列表及活跃合约 |
| `copy` | `GetCopy` | 按精确键或前缀及语言查询网关发布的文案 |
| `stock-splits` | `GetStockSplits` | 可选 `instrument_id`；返回拆股及相关维护事件 |
| `largest-positions` | `GetLargestPositions` | `limit` 默认 10、最多 100；`offset + limit` 不超过 1000 |
| `odds-references` | `GetOddsReferences` | 读取公开 Odds 引用及各市场容量；支持合约和方向过滤 |

价格、数量、资金费率等使用字符串保留十进制精度。空盘口的一侧可返回空数组，缺失的统计值用 `nil` 表示。必填时间是 Unix 毫秒；可选时间和合约 ID 用指针区分省略与显式 `0`。合约、REST/WS ticker 和指数保留网关返回的 `Sequence`、`ShareUnitVersion`、`SplitPhase`、`Frozen` 和 `PriceObservedAt`，可核对快照顺序、份额单位、维护阶段及价格新鲜度。`GetStockSplits` 也保留快照序号。ticker 和指数的 `PricingStatus` 描述当前定价模式及限制。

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
| `TopicCorporateActions` | `corporate-actions::<id>` | `CorporateActionEvent`；份额变更后同时更新持仓和行情 |

- `Subscribe` / `Unsubscribe` 的返回结果与实际发送的频道一一对应，顺序一致。重复操作跳过，混合成功和失败保留所有 ACK；可用 `errors.As` 提取 `*ws.SubscriptionError`。
- 默认每 25 秒发 JSON ping，65 秒无消息则重连。自动重连仅恢复最后确认的订阅；恢复后先发 `ResyncEvent` 再发新行情，包括在恢复确认前收到的更新。`ResyncEvent.RejectedSubscriptions` 列出恢复失败、可显式重新订阅的频道，其余频道继续工作。若恢复期间的缓存溢出，客户端会报告 `ErrEventBufferFull` 并用 `ResyncEvent` 标记缺口。盘口使用新快照；需要连续成交历史时，通过 HTTP 按需补读。关闭客户端会停止重连并释放挂起请求。
- `sq` 是服务器序号，用于随事件保留。公共频道之间没有连续递增的保证；`ets` 缺失或为 `0` 表示事件时间未知。可通过 `Pod()` 查看握手响应中的可选 `x-pmp-pod`。

## 规范与官方 SDK 差异

- `book-history` 和 `trades` 使用服务器返回的 `Cursor`；续页保留原查询条件。`book-depth` 和历史资金费率使用时间窗口续页，不发送 `cursor`。`GetRecentTrades` 会校验成交字段和合约 ID；`GetFundingHistory` 会校验费率和时间戳。校验失败时保留调用方已有的分页结果。
- [TypeScript](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/client/src/actions/perps.ts) 和 [Python](https://github.com/Polymarket/py-sdk/blob/8d7f6a75524375a5fcbf08cea9d137c0d262021a/src/polymarket/_internal/actions/perps/public.py) 的 ticker helper 会合并 ticker 和统计数据；Go 两个方法各对应一条路由。如果网关忽略 `/statistics` 的 `instrument_id`，Go 会在解码后筛选结果。按合约查询有效费率的 `instrument_id` 见[官方更新日志](https://docs.polymarket.com/changelog/perps#oct-29-2026)。
- [AsyncAPI](https://docs.polymarket.com/asyncapi-perps.json) 的部分 ACK 示例使用空数组；实际公开网关返回与频道一一对应的结果。Go 按请求 ID 匹配 ACK，也接受覆盖整个订阅请求的对象 ACK。结果缺失时恢复到最后确认的订阅集合。
- `::all` 订阅可收到逐合约单对象帧；解码器也接受 AsyncAPI 示例中的 `::all` 数组帧。盘口深度和 K 线周期以[盘口参考](https://docs.polymarket.com/api-reference/wss/perps-book)和[实时行情指南](https://docs.polymarket.com/perps/realtime-updates)的 API 契约为准。
