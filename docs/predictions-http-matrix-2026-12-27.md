# Predictions HTTP 接口对照表

当前六份 HTTP 规范共 151 项，129 项直接调用，4 项行情 GET 改用对应 POST，15 项仅见于规范，3 项已移除。以下保留迁移前字段差集，迁移后已补齐市场公告和 Gamma 78 个字段位置及 SportsMetadata.updatedAt。废弃字段、调用限制和 SDK 例外以主报告的实施结果为准。

基线为 2026-12-27 的 Go 00799be，详见[审计与迁移计划](predictions-migration-2026-12-27.md)。按服务、HTTP 方法、路径计数。每行列出一个 Go 主入口，点击方法可定位源码。方法存在只说明能发起对应调用。表内请求、返回是规范字段索引，实际约束和 SDK 例外以主报告为准。

2026-12-28 复核时，以下四项行情 GET 的查询形式返回 400，未见官方废弃公告。保留 `ByQuery` 入口并直接发送只读 POST 数组。表内 GET 行仍列规范参数，实际请求见对应 POST 行和[调用示例](../docs-site/api/clob.md#batch-market-data)。

路径参数见路径。请求列列出 query 字段及 JSON body，省略通用认证头。感叹号表示规范中 required，未标记的字段仍可能有条件必填或在正文中规定必填。方括号表示数组，斜线分隔候选结构。响应列为成功响应，较大对象只列类型。旧接口展示历史定义供排查，禁止依此恢复。Data 的 data 外层由 Go 按方法解包。

## [bridge](https://docs.polymarket.com/api-spec/bridge-openapi.yaml)

| 方法与路径 | Go 入口或处理 | 请求字段 | 成功响应 |
|---|---|---|---|
| `GET /supported-assets` | [`GetSupportedAssets`](../bridge/client.go#L59) | — | `SupportedAssetsResponse:{supportedAssets}` |
| `POST /quote` | [`GetQuote`](../bridge/client.go#L121) | `body QuoteRequest:{fromAmountBaseUnit!,fromChainId!,fromTokenAddress!,recipientAddress!,toChainId!,toTokenAddress!}` | `QuoteResponse:{estCheckoutTimeMs,estFeeBreakdown,estInputUsd,estOutputUsd,estToTokenBaseUnit,quoteId}` |
| `POST /deposit` | [`CreateDepositAddress`](../bridge/client.go#L69) | `body DepositRequest:{address!}` | `DepositResponse:{address,note}` |
| `POST /withdraw` | [`Withdraw`](../bridge/client.go#L150) | `body WithdrawalRequest:{address!,toChainId!,toTokenAddress!,recipientAddr!}` | `DepositResponse:{address,note}` |
| `GET /status/{address}` | [`GetStatus`](../bridge/client.go#L86) | `limit, cursor, paginate` | `TransactionStatusResponse:{transactions!,nextCursor!}` |

## [clob](https://docs.polymarket.com/api-spec/clob-openapi.yaml)

| 方法与路径 | Go 入口或处理 | 请求字段 | 成功响应 |
|---|---|---|---|
| `POST /order` | [`PostOrder`](../clob/client.go#L929) | `body SendOrder:{order!=Order,owner!,orderType,deferExec,postOnly}` | `SendOrderResponse:{success!,orderID!,status!,makingAmount,takingAmount,transactionsHashes,tradeIDs,errorMsg}` |
| `DELETE /order` | [`CancelOrder`](../clob/client.go#L1042) | `body CancelOrderPayload:{orderID!}` | `CancelOrdersResponse:{canceled!,not_canceled!}` |
| `POST /orders` | [`PostOrders`](../clob/client.go#L1005) | `body [SendOrder:{order!=Order,owner!,orderType,deferExec,postOnly}]` | `[SendOrderResponse:{success!,orderID!,status!,makingAmount,takingAmount,transactionsHashes,tradeIDs,errorMsg}]` |
| `DELETE /orders` | [`CancelOrders`](../clob/client.go#L1053) | `body [string]` | `CancelOrdersResponse:{canceled!,not_canceled!}` |
| `GET /data/wallet-open-orders` | [`GetWalletOpenOrders`](../clob/client.go#L783) | `market, asset_id, session_keys, cursor` | `WalletOpenOrdersResponse:{data!=[WalletOpenOrder],next_cursor!}` |
| `DELETE /cancel-wallet-orders` | [`CancelWalletOrders`](../clob/client.go#L1079) | `body CancelWalletOrdersPayload:{order_ids!}/{all!}` | `CancelOrdersResponse:{canceled!,not_canceled!}` |
| `GET /data/orders` | [`GetOpenOrdersPage`](../clob/client.go#L744) | `id, market, asset_id, next_cursor` | `OrdersResponse:{limit!,next_cursor!,count!,data!=[OpenOrder]}` |
| `GET /data/order/{orderID}` | [`GetOrder`](../clob/client.go#L700) | — | `OpenOrder:{id!,status!,owner!,maker_address!,market!,asset_id!,side!,original_size!,size_matched!,price!,outcome!,expiration!,order_type!,associate_trades,created_at!}` |
| `DELETE /cancel-all` | [`CancelAll`](../clob/client.go#L1068) | — | `CancelOrdersResponse:{canceled!,not_canceled!}` |
| `DELETE /cancel-market-orders` | [`CancelMarketOrders`](../clob/client.go#L1109) | `body OrderMarketCancelParams:{market!,asset_id!}` | `CancelOrdersResponse:{canceled!,not_canceled!}` |
| `GET /time` | [`GetServerTime`](../clob/client.go#L349) | — | `integer` |
| `GET /midpoint` | [`GetMidpoint`](../clob/client.go#L496) | `token_id!` | `{mid_price!}` |
| `GET /midpoints` | 改用 POST [`GetMidpointsByQuery`](../clob/client.go#L514) | `token_ids!` | `map` |
| `POST /midpoints` | [`GetMidpoints`](../clob/client.go#L504) | `body [BookRequest:{token_id!,side}]` | `map` |
| `GET /spread` | [`GetSpread`](../clob/client.go#L552) | `token_id!` | `{spread!}` |
| `POST /spreads` | [`GetSpreads`](../clob/client.go#L560) | `body [BookRequest:{token_id!,side}]` | `map` |
| `GET /last-trade-price` | [`GetLastTradePrice`](../clob/client.go#L566) | `token_id!` | `{price!,side!}` |
| `GET /last-trades-prices` | 改用 POST [`GetLastTradesPricesByQuery`](../clob/client.go#L587) | `token_ids!` | `[{token_id!,price!,side!}]` |
| `POST /last-trades-prices` | [`GetLastTradesPrices`](../clob/client.go#L574) | `body [BookRequest:{token_id!,side}]` | `[{token_id!,price!,side!}]` |
| `GET /fee-rate` | 已废弃，不恢复 | `token_id` | `FeeRate:{base_fee!}` |
| `GET /fee-rate/{token_id}` | 已废弃，不恢复 | — | `FeeRate:{base_fee!}` |
| `GET /tick-size` | [`GetTickSize`](../clob/client.go#L592) | `token_id` | `TickSize:{minimum_tick_size!}` |
| `GET /tick-size/{token_id}` | [`GetTickSizeByTokenID`](../clob/client.go#L597) | — | `TickSize:{minimum_tick_size!}` |
| `GET /neg-risk` | [`GetNegRisk`](../clob/client.go#L602) | `token_id` | `NegRisk:{neg_risk!}` |
| `GET /neg-risk/{token_id}` | [`GetNegRiskByTokenID`](../clob/client.go#L607) | — | `NegRisk:{neg_risk!}` |
| `GET /price` | [`GetPrice`](../clob/client.go#L519) | `token_id!, side!` | `{price!}` |
| `GET /prices` | 改用 POST [`GetPricesByQuery`](../clob/client.go#L540) | `token_ids!, sides!` | `map` |
| `POST /prices` | [`GetPrices`](../clob/client.go#L530) | `body [BookRequest:{token_id!,side!}]` | `map` |
| `GET /book` | [`GetOrderBook`](../clob/client.go#L434) | `token_id!` | `OrderBookSummary:{market!,asset_id!,timestamp!,hash!,bids!,asks!,min_order_size!,tick_size!,neg_risk!,last_trade_price!}` |
| `GET /books` | 改用 POST [`GetOrderBooksByQuery`](../clob/client.go#L491) | `token_ids!` | `[OrderBookSummary:{market!,asset_id!,timestamp!,hash!,bids!,asks!,min_order_size!,tick_size!,neg_risk!,last_trade_price!}]` |
| `POST /books` | [`GetOrderBooks`](../clob/client.go#L481) | `body [BookRequest:{token_id!,side}]` | `[OrderBookSummary:{market!,asset_id!,timestamp!,hash!,bids!,asks!,min_order_size!,tick_size!,neg_risk!,last_trade_price!}]` |
| `GET /simplified-markets` | [`GetSimplifiedMarkets`](../clob/client.go#L391) | `next_cursor` | `PaginatedSimplifiedMarkets:{limit,next_cursor,count,data=[SimplifiedMarket]}` |
| `GET /sampling-markets` | [`GetSamplingMarkets`](../clob/client.go#L383) | `next_cursor` | `PaginatedMarkets:{limit,next_cursor,count,data=[Market]}` |
| `GET /sampling-simplified-markets` | [`GetSamplingSimplifiedMarkets`](../clob/client.go#L375) | `next_cursor` | `PaginatedSimplifiedMarkets:{limit,next_cursor,count,data=[SimplifiedMarket]}` |
| `GET /clob-markets/{condition_id}` | [`GetClobMarketInfo`](../clob/client.go#L418) | — | `ClobMarketDetails:{gst,r,t,mos,mts,mbf,tbf,rfqe,itode,ibce,fd,oas}` |
| `GET /markets-by-token/{token_id}` | [`GetMarketByToken`](../clob/client.go#L400) | — | `MarketByTokenResponse:{condition_id!,primary_token_id!,secondary_token_id!}` |
| `POST /markets/live-activity` | [`GetMarketsLiveActivity`](../clob/client.go#L1518) | `body [string]` | `[LiveActivityMarket:{condition_id,id,question,market_slug,event_slug,series_slug,icon,image,tags}]` |
| `GET /markets/live-activity/{condition_id}` | [`GetMarketTradesEvents`](../clob/client.go#L1509) | — | `LiveActivityMarket:{condition_id,id,question,market_slug,event_slug,series_slug,icon,image,tags}` |
| `POST /auth/api-key` | [`CreateAPIKey`](../clob/client.go#L657) | — | `ApiKeyResponse:{apiKey!,secret!,passphrase!}` |
| `DELETE /auth/api-key` | [`DeleteAPIKey`](../clob/client.go#L682) | — | `string` |
| `GET /auth/api-keys` | [`GetAPIKeys`](../clob/client.go#L675) | — | `ApiKeysResponse:{apiKeys!}` |
| `GET /auth/derive-api-key` | [`DeriveAPIKey`](../clob/client.go#L666) | — | `ApiKeyResponse:{apiKey!,secret!,passphrase!}` |
| `GET /balance-allowance` | [`GetBalanceAllowance`](../clob/client.go#L1170) | `asset_type!, token_id, signature_type` | `BalanceAllowanceResponse:{balance!,allowances!}` |
| `PUT /balance-allowance` | 仅规范，待核 | `asset_type!, token_id, signature_type` | `object` |
| `GET /balance-allowance/update` | [`UpdateBalanceAllowance`](../clob/client.go#L1187) | `asset_type!, token_id, signature_type` | `BalanceAllowanceResponse:{balance!,allowances!}` |
| `GET /auth/ban-status/closed-only` | [`GetClosedOnlyMode`](../clob/client.go#L688) | — | `ClosedOnlyResponse:{closed_only!}` |
| `GET /auth/builder-api-key` | [`GetBuilderAPIKeys`](../clob/client.go#L1411) | — | `[string]` |
| `POST /auth/builder-api-key` | [`CreateBuilderAPIKey`](../clob/client.go#L1402) | — | `BuilderApiKeyResponse:{key!,secret!,passphrase!}` |
| `DELETE /auth/builder-api-key` | [`RevokeBuilderAPIKey`](../clob/client.go#L1418) | — | `string` |
| `GET /notifications` | [`GetNotifications`](../clob/client.go#L1124) | `signature_type!` | `[Notification:{id!,owner,type!,payload!,timestamp!}]` |
| `DELETE /notifications` | [`DropNotifications`](../clob/client.go#L1132) | `ids!` | `string` |
| `GET /rewards/user` | [`GetEarningsForUserForDayWithParams`](../clob/client.go#L1266) | `date!, signature_type, maker_address, sponsored, next_cursor` | `PaginatedUserEarnings:{limit!,count!,next_cursor!,data!=[UserEarning]}` |
| `GET /rewards/user/total` | [`GetTotalEarningsForUserForDayWithParams`](../clob/client.go#L1310) | `date!, signature_type, maker_address, sponsored` | `[TotalUserEarning:{date!,asset_address!,maker_address!,earnings!,native_earnings,sponsored_earnings,asset_rate!}]` |
| `GET /rewards/user/percentages` | [`GetRewardPercentagesWithParams`](../clob/client.go#L1327) | `signature_type, maker_address` | `map` |
| `GET /rewards/user/markets` | [`GetUserEarningsAndMarketsConfig`](../clob/client.go#L1339) | `date, signature_type, maker_address, sponsored, next_cursor, page_size, q, tag_slug, favorite_markets, no_competition, only_mergeable, only_open_orders, only_open_positions, order_by, position` | `PaginatedUserRewardsMarkets:{limit!,count!,total_count,next_cursor!,data!=[UserRewardsMarket]}` |
| `GET /rewards/markets/current` | [`GetCurrentRewardsWithParams`](../clob/client.go#L1363) | `sponsored, next_cursor` | `PaginatedCurrentReward:{limit!,count!,next_cursor!,data!=[CurrentReward]}` |
| `GET /rewards/markets/{condition_id}` | [`GetRewardsForMarketWithParams`](../clob/client.go#L1393) | `sponsored, next_cursor` | `PaginatedMarketReward:{limit!,count!,next_cursor!,data!=[MarketReward]}` |
| `GET /rewards/markets/multi` | [`GetRewardsMarketsMulti`](../clob/client.go#L1372) | `q, tag_slug, event_id, event_title, order_by, position, min_volume_24hr, max_volume_24hr, min_spread, max_spread, min_price, max_price, next_cursor, page_size` | `PaginatedMultiMarketInfo:{limit!,count!,next_cursor!,data!=[MultiMarketInfo]}` |
| `GET /rebates/current` | [`GetCurrentRebates`](../clob/client.go#L644) | `date!, maker_address!` | `[RebatedFees:{date!,condition_id!,asset_address!,maker_address!,rebated_fees_usdc!}]` |
| `POST /heartbeats` | 旧版，不恢复 | — | `HeartbeatResponse:{status!}` |
| `POST /v1/heartbeats` | [`SendHeartbeat`](../clob/client.go#L1239) | `body HeartbeatRequest:{heartbeat_id!}` | `HeartbeatV1Response:{heartbeat_id!}` |
| `GET /order-scoring` | [`IsOrderScoring`](../clob/client.go#L1202) | `order_id!` | `OrderScoringResponse:{scoring!}` |
| `GET /orders-scoring` | [`AreOrdersScoringByQuery`](../clob/client.go#L1219) | `order_ids!` | `OrdersScoringResponse:map` |
| `POST /orders-scoring` | [`AreOrdersScoring`](../clob/client.go#L1211) | `body [string]` | `OrdersScoringResponse:map` |
| `GET /data/trades` | [`GetTradesPage`](../clob/client.go#L892) | `id, maker_address!, market, asset_id, before, after, next_cursor` | `TradesResponse:{limit!,next_cursor!,count!,data!=[Trade]}` |
| `GET /builder/trades` | [`GetBuilderTrades`](../clob/client.go#L1441) | `builder_code!, id, market, asset_id, before, after, next_cursor` | `BuilderTradesResponse:{limit!,next_cursor!,count!,data!=[BuilderTrade]}` |
| `GET /v1/user/rate-limit-tier` | [`GetRateLimitTier`](../clob/client.go#L367) | — | `RateLimitTierResponse:{tier!,usdc_volume,next_tier_threshold,period!,tier_details!,rate_limit_multiplier,effective_limits}` |

## [combo](https://docs.polymarket.com/api-spec/combos-rfq-openapi.yaml)

| 方法与路径 | Go 入口或处理 | 请求字段 | 成功响应 |
|---|---|---|---|
| `GET /v1/rfq/combo-markets` | [`GetMarkets`](../combo/client.go#L114) | `limit, cursor, exclude` | `ComboMarketsResponse:{markets!=[ComboMarket],next_cursor!}` |
| `POST /v1/maker/quotes` | [`SubmitQuote`](../combo/client.go#L137) | `body Quote:{quote_id!,rfq_id!,auth_address,signer_address!,maker_address!,signature_type!,price_e6!,size_e6!,valid_until,signed_order!,received_at}` | `RFQSnapshot:{request!,status!,competition_started_at,competition_ends_at,confirmation_started_at,confirmation_ends_at,quote_id,bundle,maker_confirmations}` |
| `POST /v1/maker/quotes/cancel` | [`CancelQuote`](../combo/client.go#L265) | `body CancelQuoteRequest:{rfq_id!,quote_id!,signer_address!,maker_address!,signature_type!}` | `RFQSnapshot:{request!,status!,competition_started_at,competition_ends_at,confirmation_started_at,confirmation_ends_at,quote_id,bundle,maker_confirmations}` |
| `POST /v1/maker/confirmations` | [`RespondLastLook`](../combo/client.go#L281) | `body MakerConfirmationRequest:{rfq_id!,quote_id!,signer_address!,maker_address!,signature_type!,decision!}` | `MakerConfirmationResult:{snapshot,execution}` |

## [gamma](https://docs.polymarket.com/api-spec/gamma-openapi.yaml)

| 方法与路径 | Go 入口或处理 | 请求字段 | 成功响应 |
|---|---|---|---|
| `GET /status` | [`GetStatus`](../gamma/client.go#L64) | — | `string` |
| `GET /teams` | [`GetTeams`](../gamma/client.go#L426) | `limit, offset, order, ascending, league, name, abbreviation` | `[Team:{id,name,league,record,logo,abbreviation,alias,createdAt,updatedAt}]` |
| `GET /teams/{id}` | 仅规范，待核 | — | `Team:{id,name,league,record,logo,abbreviation,alias,createdAt,updatedAt}` |
| `GET /tags` | [`GetTags`](../gamma/client.go#L302) | `limit, offset, order, ascending, include_template, is_carousel` | `[Tag:{id,label,slug,forceShow,publishedAt,createdBy,updatedBy,createdAt,updatedAt,forceHide,isCarousel}]` |
| `GET /tags/{id}` | [`GetTag`](../gamma/client.go#L321) | `include_template` | `Tag:{id,label,slug,forceShow,publishedAt,createdBy,updatedBy,createdAt,updatedAt,forceHide,isCarousel}` |
| `GET /tags/slug/{slug}` | [`GetTagBySlug`](../gamma/client.go#L342) | `include_template` | `Tag:{id,label,slug,forceShow,publishedAt,createdBy,updatedBy,createdAt,updatedAt,forceHide,isCarousel}` |
| `GET /tags/{id}/related-tags` | [`GetRelatedTagRelationships`](../gamma/client.go#L358) | `omit_empty, status` | `[RelatedTag:{id,tagID,relatedTagID,rank}]` |
| `GET /tags/slug/{slug}/related-tags` | [`GetRelatedTagRelationshipsBySlug`](../gamma/client.go#L371) | `omit_empty, status` | `[RelatedTag:{id,tagID,relatedTagID,rank}]` |
| `GET /tags/{id}/related-tags/tags` | [`GetRelatedTags`](../gamma/client.go#L385) | `omit_empty, status` | `[Tag:{id,label,slug,forceShow,publishedAt,createdBy,updatedBy,createdAt,updatedAt,forceHide,isCarousel}]` |
| `GET /tags/slug/{slug}/related-tags/tags` | [`GetRelatedTagsBySlug`](../gamma/client.go#L398) | `omit_empty, status` | `[Tag:{id,label,slug,forceShow,publishedAt,createdBy,updatedBy,createdAt,updatedAt,forceHide,isCarousel}]` |
| `GET /events`（未来废弃） | [`GetEvents`](../gamma/client.go#L182) | `limit, offset, order, ascending, id, tag_id, exclude_tag_id, slug, tag_slug, related_tags, active, archived, featured, cyom, include_chat, include_template, recurrence, closed, liquidity_min, liquidity_max, volume_min, volume_max, start_date_min, start_date_max, end_date_min, end_date_max` | `[Event]` |
| `GET /events/pagination` | 仅规范，待核 | `limit, offset, order, ascending, include_chat, include_template, recurrence` | `EventsPagination:{data=[Event],pagination=Pagination}` |
| `GET /events/results` | 仅规范，待核 | `limit, offset, order, ascending` | `[Event]` |
| `GET /events/{id}` | [`GetEvent`](../gamma/client.go#L143) | `include_chat, include_template` | `Event` |
| `GET /events/{id}/tweet-count` | 仅规范，待核 | — | `EventTweetCount:{tweetCount}` |
| `GET /events/{id}/comments/count` | 仅规范，待核 | — | `Count:{count}` |
| `GET /events/{id}/tags` | [`GetEventTags`](../gamma/client.go#L312) | — | `[Tag:{id,label,slug,forceShow,publishedAt,createdBy,updatedBy,createdAt,updatedAt,forceHide,isCarousel}]` |
| `GET /events/slug/{slug}` | [`GetEventBySlug`](../gamma/client.go#L164) | `include_chat, include_template` | `Event` |
| `GET /events/creators` | 仅规范，待核 | `limit, offset, order, ascending, creator_name, creator_handle` | `[EventCreator:{id,creatorName,creatorHandle,creatorUrl,creatorImage,createdAt,updatedAt}]` |
| `GET /events/creators/{id}` | 仅规范，待核 | — | `EventCreator:{id,creatorName,creatorHandle,creatorUrl,creatorImage,createdAt,updatedAt}` |
| `GET /markets`（未来废弃） | [`GetMarkets`](../gamma/client.go#L109) | `limit, offset, order, ascending, id, slug, clob_token_ids, condition_ids, liquidity_num_min, liquidity_num_max, volume_num_min, volume_num_max, start_date_min, start_date_max, end_date_min, end_date_max, tag_id, related_tags, cyom, uma_resolution_status, game_id, sports_market_types, rewards_min_size, question_ids, include_tag, closed` | `[Market]` |
| `GET /markets/{id}` | [`GetMarket`](../gamma/client.go#L70) | `include_tag` | `Market` |
| `GET /markets/{id}/description` | 仅规范，待核 | — | `MarketDescription:{description}` |
| `GET /market-clarifications` | [`ListMarketClarifications`](../gamma/client.go#L219) | `limit, offset, order, ascending, market_id, event_id, question_id, tx_hash` | `[MarketClarification:{id,marketId,eventId,questionId,content,state,clearBook,notifyDiscord,showInFrontend,adapterAddress,negRiskRequestId,txHash,createdAt,queuedAt,scheduledFor,txTimestamp}]` |
| `GET /market-notifications` | [ListMarketNotifications](../gamma/client.go#L550)（已补） | `limit, after_cursor` | `PublishedMarketNotificationsResponse:{notifications!=[PublishedMarketNotification],next_cursor}` |
| `GET /markets/{id}/tags` | [`GetMarketTags`](../gamma/client.go#L210) | — | `[Tag:{id,label,slug,forceShow,publishedAt,createdBy,updatedBy,createdAt,updatedAt,forceHide,isCarousel}]` |
| `GET /markets/slug/{slug}` | [`GetMarketBySlug`](../gamma/client.go#L91) | `include_tag` | `Market` |
| `POST /markets/information` | 仅规范，待核 | `body MarketsInformationBody:{id,slug,closed,clobTokenIds,conditionIds,liquidityNumMin,liquidityNumMax,volumeNumMin,volumeNumMax,startDateMin,startDateMax,endDateMin,endDateMax,relatedTags,tagId,cyom,umaResolutionStatus,gameId,sportsMarketTypes,rewardsMinSize,questionIds,includeTags}` | `[Market]` |
| `POST /markets/abridged` | 仅规范，待核 | `body MarketsInformationBody:{id,slug,closed,clobTokenIds,conditionIds,liquidityNumMin,liquidityNumMax,volumeNumMin,volumeNumMax,startDateMin,startDateMax,endDateMin,endDateMax,relatedTags,tagId,cyom,umaResolutionStatus,gameId,sportsMarketTypes,rewardsMinSize,questionIds,includeTags}` | `[Market]` |
| `GET /markets/keyset` | [`ListMarketsKeyset`](../gamma/client.go#L125) | `limit, order, ascending, after_cursor, offset（禁止传入）, id, slug, closed, decimalized, clob_token_ids, condition_ids, question_ids, liquidity_num_min, liquidity_num_max, volume_num_min, volume_num_max, start_date_min, start_date_max, end_date_min, end_date_max, tag_id, related_tags, tag_match, cyom, rfq_enabled, uma_resolution_status, game_id, sports_market_types, include_tag, locale` | `KeysetMarketsResponse:{markets=[Market],next_cursor}` |
| `GET /events/keyset` | [`ListEventsKeyset`](../gamma/client.go#L195) | `limit, order, ascending, after_cursor, offset（禁止传入）, id, slug, closed, live, featured, cyom, title_search, liquidity_min, liquidity_max, volume_min, volume_max, start_date_min, start_date_max, end_date_min, end_date_max, start_time_min, start_time_max, tag_id, tag_slug, exclude_tag_id, related_tags, tag_match, series_id, game_id, event_date, event_week, featured_order, recurrence, created_by, parent_event_id, include_children, partner_slug, include_chat, include_template, include_best_lines, locale` | `KeysetEventsResponse:{events=[Event],next_cursor}` |
| `GET /series` | [`ListSeries`](../gamma/client.go#L277) | `limit, offset, order, ascending, slug, categories_ids, categories_labels, closed, include_chat, recurrence, exclude_events` | `[Series]` |
| `GET /series/{id}` | [`GetSeries`](../gamma/client.go#L287) | `include_chat` | `Series` |
| `GET /series/{id}/comments/count` | 仅规范，待核 | — | `Count:{count}` |
| `GET /series-summary/{id}` | 仅规范，待核 | — | `SeriesSummary:{id,title,slug,eventDates,eventWeeks,earliest_open_week,earliest_open_date}` |
| `GET /series-summary/slug/{slug}` | 仅规范，待核 | — | `SeriesSummary:{id,title,slug,eventDates,eventWeeks,earliest_open_week,earliest_open_date}` |
| `GET /comments` | [`GetComments`](../gamma/client.go#L436) | `limit, offset, order, ascending, parent_entity_type, parent_entity_id, get_positions, holders_only` | `[Comment:{id,body,parentEntityType,parentEntityID,parentCommentID,userAddress,replyAddress,createdAt,updatedAt,profile,reactions,reportCount,reactionCount}]` |
| `GET /comments/{id}` | [`GetComment`](../gamma/client.go#L458) | `get_positions` | `[Comment:{id,body,parentEntityType,parentEntityID,parentCommentID,userAddress,replyAddress,createdAt,updatedAt,profile,reactions,reportCount,reactionCount}]` |
| `GET /comments/user_address/{user_address}` | [`GetCommentsByUserAddress`](../gamma/client.go#L472) | `limit, offset, order, ascending` | `[Comment:{id,body,parentEntityType,parentEntityID,parentCommentID,userAddress,replyAddress,createdAt,updatedAt,profile,reactions,reportCount,reactionCount}]` |
| `GET /public-profile` | [`GetPublicProfile`](../gamma/client.go#L487) | `address!` | `PublicProfileResponse:{createdAt,proxyWallet,profileImage,displayUsernamePublic,bio,pseudonym,name,users,xUsername,verifiedBadge}` |
| `GET /profiles/user_address/{user_address}` | 仅规范，待核 | — | `Profile:{id,name,user,referral,createdBy,updatedBy,createdAt,updatedAt,utmSource,utmMedium,utmCampaign,utmContent,utmTerm,walletActivated,pseudonym,displayUsernamePublic,profileImage,bio,proxyWallet,profileImageOptimized,isCloseOnly,isCertReq,certReqDate}` |
| `GET /sports` | [`GetSports`](../gamma/client.go#L412) | — | `[SportsMetadata:{sport,image,resolution,ordering,tags,series}]` |
| `GET /sports/market-types` | [`GetValidSportsMarketTypes`](../gamma/client.go#L418) | — | `SportsMarketTypesResponse:{marketTypes}` |
| `GET /public-search` | [`Search`](../gamma/client.go#L258) | `q!, cache, events_status, limit_per_type, page, events_tag, keep_closed_markets, sort, ascending, search_tags, search_profiles, recurrence, exclude_tag_id, optimized` | `Search:{events=[Event],tags,profiles,pagination=Pagination}` |
| `POST /tiers` | [`GetTakerTiers`](../gamma/client.go#L229) | `body {addresses!}` | `{tiers!=[{address!,tier!,tier_name!,wv_30d!}]}` |
| `POST /v1/maker-tier/tiers` | [`GetMakerTiers`](../gamma/client.go#L244) | `body {addresses!}` | `{tiers!=[{address!,snapshot_date,tier!,rebate_bps!,wv_30d!,own_wv_30d!}]}` |

## [relayer](https://docs.polymarket.com/api-spec/relayer-openapi.yaml)

| 方法与路径 | Go 入口或处理 | 请求字段 | 成功响应 |
|---|---|---|---|
| `POST /submit` | [`SubmitTransaction`](../relayer/client.go#L99) | `body SubmitRequest:{from!,to!,proxyWallet!,data!=string,nonce!,signature!,signatureParams!,type!}` | `SubmitResponse:{transactionID,state}` |
| `GET /transaction` | [`GetTransaction`](../relayer/client.go#L131) | `id!` | `[RelayerTransaction:{transactionID,transactionHash,from,to,proxyAddress,data=string,nonce,value,signature,state,type,owner,metadata,createdAt,updatedAt}]` |
| `GET /transactions` | [`GetRecentTransactions`](../relayer/client.go#L178) | — | `[RelayerTransaction:{transactionID,transactionHash,from,to,proxyAddress,data=string,nonce,value,signature,state,type,owner,metadata,createdAt,updatedAt}]` |
| `GET /nonce` | [`GetNonce`](../relayer/client.go#L184) | `address!, type!` | `NonceResponse:{nonce}` |
| `GET /relay-payload` | [`GetRelayPayload`](../relayer/client.go#L205) | `address!, type!` | `RelayPayloadResponse:{address,nonce}` |
| `GET /deployed` | [`IsDeployed`](../relayer/client.go#L264) | `address!, type` | `DeployedResponse:{deployed}` |
| `GET /relayer/api/keys` | [`GetAPIKeys`](../relayer/client.go#L291) | — | `[RelayerApiKey:{apiKey,address,createdAt,updatedAt}]` |

## [data](https://data-api.polymarket.com/v2/openapi.json)

| 方法与路径 | Go 入口或处理 | 请求字段 | 成功响应 |
|---|---|---|---|
| `GET /v2/activity` | [`GetActivity`](../data/client.go#L212) | `user, limit, cursor, type, condition, event_id, side, start, end, sort_by, sort_direction, exclude_deposits_withdrawals` | `ActivityPage:{data!=[Activity],pagination!=Pagination}` |
| `GET /v2/activity/combos` | [`GetComboActivity`](../data/combo.go#L297) | `user, limit, cursor, condition` | `ComboActivityPage:{data!=[ComboActivity],pagination!=Pagination}` |
| `GET /v2/approvals` | [`GetApprovals`](../data/client.go#L317) | `user` | `Envelope_Approvals:{data!={address!,chain_id!,checked_at!,contracts!}}` |
| `GET /v2/biggest-winners` | [`GetBiggestWinners`](../data/client.go#L637) | `time_period, category, limit, cursor` | `BiggestWinnersPage:{data!=[BiggestWinner],pagination!=Pagination}` |
| `GET /v2/builders/leaderboard` | [`GetBuilderLeaderboard`](../data/client.go#L652) | `time_period, limit, cursor` | `BuildersLeaderboardPage:{data!=[BuilderStanding],pagination!=Pagination}` |
| `GET /v2/builders/volume` | [`GetBuilderVolume`](../data/client.go#L667) | `interval, limit` | `Envelope_Vec_BuilderVolumePoint:{data!=[{active_users!,builder_code!,builder_name!,date!,profile_image!,rank!,verified!,volume!}]}` |
| `GET /v2/holders` | [`GetHolders`](../data/client.go#L244) | `condition, limit, cursor, min_balance, include_pnl` | `HoldersPage:{data!=[MetaHolder],pagination!=Pagination}` |
| `GET /v2/leaderboard` | [`GetLeaderboard`](../data/client.go#L598) 或 GetUserLeaderboardRank | `time_period, category, sort_by, user, limit, cursor` | `LeaderboardResponse:LeaderboardPage/Envelope_Option_LeaderboardUserEntry` |
| `GET /v2/live-volume` | [`GetLiveVolumes`](../data/client.go#L295) | `event_id` | `Envelope_LiveVolume:{data!={conditions!,taker_volume_total!}}` |
| `GET /v2/oi` | [`GetOpenInterest`](../data/client.go#L272) | `condition` | `Envelope_Vec_OpenInterest:{data!=[{condition_id!,value!}]}` |
| `GET /v2/positions` | [`GetPositions`](../data/client.go#L74) | `user, condition, limit, cursor, status, event_id, title, filter_type, filter_amount, include_archived, sort_by, start, end, sort_direction` | `PositionsPage:{data!=[Position],pagination!=Pagination}` |
| `GET /v2/positions/combos` | [`GetComboPositions`](../data/combo.go#L240) | `user, limit, cursor, condition, status, sort_by, sort_direction, updated_after, updated_before` | `ComboPositionsPage:{data!=[ComboPosition],pagination!=Pagination}` |
| `GET /v2/positions/snapshot` | [`GetPositionsSnapshot`](../data/client.go#L127) | `user, date, limit, cursor` | `PositionsSnapshotPage:{data!=[SnapshotPosition],pagination!=Pagination,summary}` |
| `GET /v2/prices-history` | [`GetPricesHistory`](../data/client.go#L413) | `token_id, start, end, interval, bucket_seconds, as_of, limit, cursor` | `PricesHistoryPage:{data!=[PricePoint],pagination!=Pagination}` |
| `GET /v2/resolutions` | [`GetResolutions`](../data/client.go#L334) | `question_id, condition, event_id` | `Envelope_Vec_Resolution:{data!=[{condition_id,expected_settlement_time,extended_review!,last_update_timestamp!,log_index!,market_type,new_version_q!,payouts,price,proposed_price,question_id,reporter,reproposed_price,resolution_source,resolved_at,resolved_block,settlement_time_basis,status!,transaction_hash!,uma,was_arbitrated,was_disputed!}]}` |
| `GET /v2/status` | [`GetStatus`](../data/client.go#L60) | — | `Envelope_ServiceStatus:{data!={age_seconds!,computed_at!,ingestion!,serving!}}` |
| `GET /v2/tokens` | [`GetTokens`](../data/client.go#L379) | `token_id, condition` | `Envelope_Vec_TokenRef:{data!=[{clob_index,closed,condition_id!,event_id,event_slug,final_price,market_slug,module!,neg_risk,neg_risk_market_id,opposite_token_id,outcome,outcome_index!,question_index,resolved!,structural_condition_id,title,token_id!}]}` |
| `GET /v2/trades` | [`GetTrades`](../data/client.go#L183) | `user, limit, cursor, taker_only, filter_type, filter_amount, start, end, condition, event_id, side` | `TradesPage:{data!=[Trade],pagination!=Pagination}` |
| `GET /v2/user-pnl` | [`GetUserPnL`](../data/client.go#L500) | `user, interval, fidelity` | `Envelope_UserPnlSeries:{data!={fidelity!,interval!,points!,proxy_wallet!,source_fidelity!}}` |
| `GET /v2/user-stats` | [`GetUserStats`](../data/client.go#L547) | `user` | `Envelope_Option_UserStats:{data!=null/{all_time_pnl,biggest_win!,join_date,proxy_wallet!,trades!,views!}}` |
| `GET /v2/user-volume` | [`GetUserVolume`](../data/client.go#L571) | `user, start, end` | `Envelope_UserVolume:{data!={trade_count!,volume!,volume_usdc!}}` |
| `GET /v2/value` | [`GetValue`](../data/client.go#L160) | `user, condition` | `Envelope_PortfolioValue:{data!={proxy_wallet!,value!}}` |

## Gamma 返回字段逐项差集

对照 [TS 的 Gamma 原始输入结构](https://github.com/Polymarket/ts-sdk/tree/4e6c363532876956054865efe5648f4b5e4e2f93/packages/bindings/src/gamma) 和 [Gamma 规范](https://docs.polymarket.com/api-spec/gamma-openapi.yaml)。以顶层 JSON 键为单位，排除了定制解码处理的 sport。TS 的规范化输出可能只选其中一部分。Go 的 Market、Event、Series 有 Raw，表示字段可从原始 JSON 提取，尚无专门的 Go 字段。SportsMetadata 没有同样的 Raw 保底。单方出现的键需以真实样本或公开测试固定类型再升级。


### [Market](../gamma/types.go#L120)

- 两份上游都声明，Go 缺专门字段（44） `automaticallyActive`、`categories`、`chartColor`、`clearBookOnStart`、`commentsEnabled`、`creator`、`curationOrder`、`denominationToken`、`deploying`、`deployingTimestamp`、`disqusThread`、`fee`、`formatType`、`fundedTimestamp`、`groupItemRange`、`hasReviewedDates`、`lowerBound`、`lowerBoundDate`、`mailchimpTag`、`manualActivation`、`marketGroup`、`negRiskOther`、`pastSlugs`、`pendingDeployment`、`readyForCron`、`readyTimestamp`、`scheduledDeploymentTimestamp`、`score`、`seriesColor`、`shortOutcomes`、`showGmpOutcome`、`showGmpSeries`、`sponsorImage`、`sponsorName`、`teamAID`、`teamBID`、`twitterCardImage`、`umaEndDateIso`、`umaResolutionStatuses`、`upperBound`、`upperBoundDate`、`wideFormat`、`xAxisValue`、`yAxisValue`
- 只有 TS 输入声明，Go 缺专门字段（9） `approved`、`categoryMailchimpTag`、`internalUsers`、`markets`、`sentDiscord`、`submitted_by`、`twitterCardLastRefreshed`、`twitterCardLastValidated`、`twitterCardLocation`
- Go 与 TS 均支持，规范未列出（16） `clobRewards`、`comboStatus`、`cyom`、`feeType`、`holdingRewardsEnabled`、`instrumentIndex`、`instrumentKind`、`makerRebatesFeeShareBps`、`negRisk`、`negRiskMarketID`、`negRiskRequestID`、`onchainEventId`、`requestId`、`resolutionStatus`、`subcategory`、`takerDelayMs`
- 仅 Go 声明，保留并核验样本（11） `creationDate`、`fpmm`、`isTemplate`、`minimumOrderSize`、`minimumTickSize`、`openInterest`、`published_at`、`resolved`、`rewards`、`sortBy`、`templateVariables`

### [Event](../gamma/types.go#L371)

- 两份上游都声明，Go 缺专门字段（21） `automaticallyActive`、`automaticallyResolved`、`cantEstimate`、`carouselMap`、`commentsEnabled`、`deploying`、`deployingTimestamp`、`disqusThread`、`estimateValue`、`estimatedValue`、`featuredOrder`、`gmpChartMode`、`pendingDeployment`、`scheduledDeploymentTimestamp`、`seriesSlug`、`showAllOutcomes`、`showMarketImages`、`spreadsMainLine`、`subEvents`、`totalsMainLine`、`tweetCount`
- 只有规范声明，Go 缺专门字段（1） `parentEvent`
- 只有 TS 输入声明，Go 缺专门字段（16） `awayTeamName`、`color`、`countryName`、`cumulativeMarkets`、`electionType`、`homeTeamName`、`internalUsers`、`lastHighlight`、`lastHighlightAt`、`lastHighlightType`、`negRiskAugmented`、`rescheduledFromGameId`、`sportsradarMatchId`、`tag_labels`、`tag_slugs`、`turnProviderId`
- Go 与 TS 均支持，规范未列出（9） `bestLines`、`eventMetadata`、`externalPartners`、`gameId`、`moduleType`、`parentEventId`、`sport`、`teams`、`version`

### [Series](../gamma/types.go#L496)

- 两份上游都声明，Go 缺专门字段（13） `cgAssetName`、`commentsEnabled`、`competitive`、`createdBy`、`featured`、`isTemplate`、`layout`、`new`、`publishedAt`、`pythTokenID`、`restricted`、`score`、`updatedBy`
- 仅 Go 声明，保留并核验样本（1） `endDate`

### [SportsMetadata](../gamma/types.go#L614)

- 只有 TS 输入声明，Go 缺专门字段（1） `updatedAt`
- Go 与 TS 均支持，规范未列出（3） `createdAt`、`id`、`name`
- 仅 Go 声明，保留并核验样本（3） `label`、`slug`、`tagId`

## Gamma 查询字段逐项差集

按 appendQuery 中实际写入的键比较。单项请求的 locale、include_best_lines 等属于额外能力。keyset 的 offset 虽出现在规范参数表，正文明确拒绝，已从应实现集合排除。多出的键不等于废弃。

- [`/markets`](../gamma/types.go#L1120)  Go 还可发送 `accepting_orders`、`active`、`archived`、`event_id`、`locale`、`negative_risk`、`onchain_event_ids`、`position_ids`、`request_ids`、`resolution_status`、`resolved`、`version`。

- [`/events`](../gamma/types.go#L1203)  Go 还可发送 `ended`、`locale`、`version`。

- [`/markets/keyset`](../gamma/types.go#L1324)  Go 还可发送 `onchain_event_ids`、`position_ids`、`request_ids`、`resolution_status`、`rewards_min_size`、`version`。

- [`/events/keyset`](../gamma/types.go#L1462)  Go 还可发送 `ended`、`version`。

- [`/series`](../gamma/types.go#L1531)  Go 还可发送 `active`、`archived`、`locale`、`tag_id`。

- [`/tags`](../gamma/types.go#L1563)  Go 还可发送 `locale`。

- [`/teams`](../gamma/types.go#L1585)  Go 还可发送 `provider_id`。

- [`/public-search`](../gamma/types.go#L1615)  Go 还可发送 `presets`。

- [`/market-clarifications`](../gamma/types.go#L1650)  Go 还可发送 `show_in_frontend`、`state`。

- [`/tags/{id}/related-tags`](../gamma/types.go#L1676)  Go 还可发送 `locale`。

- [`/markets/{id}`](../gamma/types.go#L1034)  Go 还可发送 `locale`。

- [`/events/{id}`](../gamma/types.go#L1047)  Go 还可发送 `include_best_lines`、`locale`。

- [`/tags/{id}`](../gamma/types.go#L1060)  Go 还可发送 `locale`。

- [`/series/{id}`](../gamma/types.go#L1071)  Go 还可发送 `locale`。
