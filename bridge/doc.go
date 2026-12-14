// Package bridge provides a client for the Polymarket Bridge API.
//
// # Overview
//
// The Bridge API creates cross-chain deposit and withdrawal addresses (EVM, SVM,
// BTC, and Tron), provides bridge checkout quotes, and tracks cursor-paginated
// transaction status. All endpoints are public, with optional X-Builder-Code
// attribution on POST /deposit and POST /withdraw.
//
// # Usage
//
//	client := bridge.New(bridge.Config{}) // defaults to https://bridge.polymarket.com
//
//	var assets bridge.SupportedAssetsResponse
//	_ = client.GetSupportedAssets(ctx, &assets)
//
//	var deposit bridge.DepositResponse
//	_ = client.CreateDepositAddress(ctx, "0x...", &deposit)
//
//	var status bridge.StatusResponse
//	_ = client.GetStatus(ctx, deposit.Address.EVM, &status, bridge.StatusParams{Limit: 50})
//
// Default host: https://bridge.polymarket.com
package bridge
