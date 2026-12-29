# perps & perps/ws

| Package | Default endpoint | Purpose |
|---|---|---|
| `github.com/bububa/polymarket-client/perps` | `https://api.perpetuals.polymarket.com` | Market data, account reads, trading, funding, and account programs |
| `github.com/bububa/polymarket-client/perps/ws` | `wss://ws.perpetuals.polymarket.com/v1/ws` | Market and account streams, and signed trading commands |

## Market data

Public REST and WebSocket market data require no credentials. Start with `GetInstruments`, then use the returned `InstrumentID` in `GetBook`, `GetRecentTrades`, or a WebSocket subscription. `GetCapabilities` reports the current gateway's routes, query options, and advertised request features.

```go
package example

import (
    "context"
    "fmt"

    "github.com/bububa/polymarket-client/perps"
    perpsws "github.com/bububa/polymarket-client/perps/ws"
)

func readBook(ctx context.Context, instrumentID perps.InstrumentID) error {
    client := perps.New(perps.Config{})
    var book perps.Book
    if err := client.GetBook(ctx, &perps.BookParams{InstrumentID: instrumentID, Depth: 10}, &book); err != nil {
        return err
    }

    stream := perpsws.New()
    defer stream.Close()
    if err := stream.Connect(ctx); err != nil {
        return err
    }
    if _, err := stream.Subscribe(ctx, perpsws.Subscription{
        Topic: perpsws.TopicBook, InstrumentID: &instrumentID,
    }); err != nil {
        return err
    }
    for {
        select {
        case event := <-stream.Events():
            if update, ok := event.(perpsws.BookEvent); ok {
                fmt.Printf("HTTP bids: %d; live bids: %d\n", len(book.Bids), len(update.Bids))
                return nil
            }
        case err := <-stream.Errors():
            return err
        case <-ctx.Done():
            return ctx.Err()
        }
    }
}
```

REST book depths are `10`, `100`, `500`, and `1000`. WebSocket books use the default 20 levels or `Depth: 50`; each `BookEvent` is a full snapshot. For `GetRecentTrades` and `GetBookHistory`, pass the returned cursor unchanged with the original filters. Klines, funding rates, and book-depth history use time windows instead of server cursors.

## Credentials, trading, and recovery

- Set `perps.Config.Credentials` for private HTTP reads and `perpsws.WithCredentials` for private streams. These use Perps proxy credentials. `CreateProxy` uses the account owner's signer; save the secret returned on creation. `GetCredentials` only returns metadata.
- Call `perps.PrepareTrade` with a trading proxy signer. Submit the resulting `SignedTrade` using either client's `SubmitTrade`. A successful create acknowledgement confirms queue entry. Check `TradeReceipt.Results` for mixed batch outcomes and use `GetOrdersPage` or `OrderEvent` to confirm the final order state.
- If an acknowledgement is lost after submission, reconcile `ErrTradeResultUnknown` before sending another command. `CancelOrdersWithRetry` submits fresh signatures only for identified `order_in_flight` cancellations. `GetTWAPs`, `ControlTWAP`, and `CancelTWAP` support existing TWAP runs over HTTP.
- WebSocket reconnect restores confirmed subscriptions and emits `ResyncEvent`; it does not replay trades. Refresh the affected snapshot or backfill the history using order, trade, notification, or earning IDs to deduplicate. Read asynchronous diagnostics from `Errors()`.

## Funding and account programs

| Task | Entry points |
|---|---|
| Fund an account | `BuildDepositCalls` constructs Polygon calls; confirm the wallet transaction, then check `GetDeposits` |
| Withdraw or transfer | `PrepareWithdrawal` / `PrepareInternalTransfer` → `SubmitCollateral`. Withdrawals use pUSD base units; internal transfers use decimal pUSD strings. |
| Work with Builder fees | `GetBuilderApprovals`, `ApproveBuilderFee`, `GetBuilderEarnings`, `GetBuilderEarningsSummary` |
| Save market favorites | `GetFavoritesPage`, `AddFavorite`, `RemoveFavorite`. Use proxy credentials or a configured session cookie jar. |
| Read or claim trading credit | `GetTradingCreditOffers`, `GetTradingCreditCampaigns`, `GetTradingCreditVouchers`, `ClaimTradingCredit` |
| Reconcile backstop activity | `GetBackstops` for an account's cash transfers; `GetBLPLiquidations` for liquidations received by a BLP participant |

On `ErrCollateralResultUnknown` or `ErrAccountWriteResultUnknown`, read the corresponding remote state before retrying. Refer to the [Perps API overview](https://docs.polymarket.com/api-reference/perps/overview) and [error guide](https://docs.polymarket.com/perps/errors) for venue behavior.
