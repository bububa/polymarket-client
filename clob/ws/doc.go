// Package ws provides WebSocket clients for live Polymarket CLOB order book and user updates.
//
// # Connecting
//
// Market and user streams use separate WebSocket endpoints and require separate Client instances.
//
// Basic market stream:
//
//	marketWS := ws.New()
//	err := marketWS.ConnectMarket(ctx)
//	err = marketWS.SubscribeOrderBook(ctx, []string{"token-id"})
//
// User stream with CLOB API credentials:
//
//	userWS := ws.New(ws.WithCredentials(&clob.Credentials{
//	    Key:        "...",
//	    Secret:     "...",
//	    Passphrase: "...",
//	}))
//	err := userWS.ConnectUser(ctx)
//	err = userWS.SubscribeOrders(ctx, []string{"condition-id"})
//
// Disable the order book initial snapshot if you only want live deltas:
//
//	wsClient := ws.New(ws.WithOrderBookInitialDump(false))
//
// Market subscriptions share one connection-level asset set. New market assets
// are sent with subscription update frames, and reconnect replay sends the
// current canonical asset set once.
//
// # Reading Updates
//
//	for event := range wsClient.Events() {
//	    _ = event
//	}
package ws
