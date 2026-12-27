// Package clob provides a Go client for the Polymarket CLOB v2 API.
//
// # Overview
//
// The CLOB (Central Limit Order Book) v2 API is the primary trading interface
// for Polymarket. It supports market data queries, order management, position
// tracking, and Deposit Wallet / Protocol V2 workflows.
//
// # Authentication Levels
//
// Endpoints require one of three authentication levels:
//
//	AuthNone (0) — Public endpoints (market data, orderbook, prices)
//	AuthL1   (1) — EIP-712 wallet signature (CreateAPIKey, DeriveAPIKey)
//	AuthL2   (2) — API key + passphrase + HMAC-SHA256 + signer address (orders, trades, account)
//
// # Creating a Client
//
// Read-only (public data):
//
//	client := clob.NewClient("")
//	client := clob.NewClient(clob.MainnetHost)
//
// With full trading access:
//
//	signer, _ := clob.ParsePrivateKey("0x...")
//	client := clob.NewClient("",
//	    clob.WithCredentials(clob.Credentials{
//	        Key:        "your-api-key",
//	        Secret:     "your-api-secret",
//	        Passphrase: "your-passphrase",
//	    }),
//	    clob.WithSigner(signer),
//	    clob.WithChainID(clob.PolygonChainID),
//	)
//
// # Trading with OrderBuilder (Recommended)
//
// The OrderBuilder handles price/size conversion, tick-size validation,
// neg-risk detection, and EIP-712 signing automatically:
//
//	b := clob.NewOrderBuilder(client)
//
//	// Limit order — auto-fetches tickSize and negRisk
//	var resp clob.PostOrderResponse
//	err := b.CreateAndPostOrderForToken(ctx, &clob.OrderArgsV2{
//	    TokenID: "token-id", Price: "0.50", Size: "10.0", Side: clob.Buy,
//	}, clob.GTC, nil, &resp)
//
//	// Market order — Amount is USDC for BUY, shares for SELL
//	err = b.CreateAndPostMarketOrderForToken(ctx, &clob.MarketOrderArgsV2{
//	    TokenID: "token-id", Price: "0.50", Amount: "100", Side: clob.Buy,
//	}, clob.FOK, nil, &resp)
//
// The *ForToken methods automatically call GetMarketOptions to retrieve
// tickSize and negRisk from the CLOB API. For manual control, use:
//
//	var signed clob.SignedOrder
//	b.BuildOrder(&args, &clob.CreateOrderOptions{TickSize: "0.01", NegRisk: false}, &signed)
//
// OrderBuilder constructs, validates, signs, and optionally submits orders.
// It does not check balance, allowance, or reserved open order capacity.
//
// # Low-Level PostOrder
//
// PostOrder requires a pre-built SignedOrder and auth headers:
//
//	var resp clob.PostOrderResponse
//	err := client.PostOrder(ctx, &clob.PostOrderRequest{Order: signed, Owner: apiKey, OrderType: clob.GTC}, &resp)
//
// # Market Data (No Auth Required)
//
//	market := clob.ClobMarketInfo{ConditionID: "0xabc123"}
//	client.GetClobMarketInfo(ctx, &market)
//	book := clob.OrderBookSummary{AssetID: "token-id"}
//	client.GetOrderBook(ctx, &book)
//	var mid clob.MidpointResponse
//	client.GetMidpoint(ctx, "token-id", &mid)
//	var price clob.PriceResponse
//	client.GetPrice(ctx, "token-id", clob.Buy, &price)
//	var tick clob.TickSizeResponse
//	client.GetTickSize(ctx, "token-id", &tick)
//
// # Orders & Trading (AuthL2 Required)
//
//	client.PostOrder(ctx, &clob.PostOrderRequest{...}, &resp)
//	resps, err := client.PostOrders(ctx, []clob.PostOrderRequest{...}) // max 15 orders
//	client.CancelOrder(ctx, "order-id", &cancelResp)
//	client.GetOpenOrders(ctx, &clob.OpenOrderParams{Market: "0x..."})
//	client.GetWalletOpenOrders(ctx, &clob.WalletOpenOrderParams{Market: "0x..."}, &walletOrders)
//	client.GetTrades(ctx, &clob.TradeParams{...})
//
// # Combinatorial RFQ & Protocol V2
//
// Legacy single-market /rfq/* routes have been removed; use the combo and combo/ws
// packages for Combinatorial RFQs. Protocol V2 markets settle via ExchangeV3
// (domain version "3") and Router/PositionManager helpers (see v2_positions.go).
//
// # Combo Position Operations
//
// Combo inventory uses protocol-v2 position IDs and contracts. Amounts are pUSD
// or share base units (1_000_000 = 1 unit):
//
//	err := client.ComboSplitPositionWithDepositWallet(ctx,
//	    &clob.ComboSplitPositionRequest{
//	        LegPositionIDs: []string{"<leg-position-id-1>", "<leg-position-id-2>"},
//	        Amount: big.NewInt(10_000_000),
//	    },
//	    &clob.DepositWalletCTFArgs{DepositWallet: wallet, Deadline: deadline},
//	    &out,
//	)
//
// Set Amount to nil on high-level merge and redeem methods to resolve the
// maximum complementary balance or full position balance through Polygon RPC.
//
// # Rewards & Builder APIs
//
//	client.GetEarningsForUserForDay(ctx, date, sigType, "", &earnings)
//	client.GetCurrentRewards(ctx, "", &rewards)
//	client.GetCurrentRebates(ctx, &clob.RebateParams{Date: date, MakerAddress: maker})
//
// See README.md for the full endpoint reference.
package clob
