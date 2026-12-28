# combo & combo/ws Packages

Go clients for Polymarket Combinatorial RFQ (multi-leg parlays), Builder Gateway RFQ Requester, and Combos Collateral Return.

**Default Hosts:**
- Maker RFQ REST (`combo.Client`): `https://combos-rfq-api.polymarket.com`
- Quoter WebSocket (`combo/ws.Client`): `wss://combos-rfq-gateway-quoter.polymarket.com/ws/rfq`
- Builder Gateway RFQ Requester (`combo.BuilderRFQClient`): `https://combos-rfq-gateway-builder.polymarket.com`
- Collateral Return (`combo.CollateralReturnClient`): `https://combos-rfq-collateral-return.polymarket.com`

## `combo.Client` & `combo.QuoteBuilder`

| Method | Auth | Description |
|---|---|---|
| `GetMarkets` | None | Cursor-paginated combo-eligible markets (`GET /v1/rfq/combo-markets`) |
| `SubmitQuote` | L2 | Submit a signed Exchange V3 quote (`POST /v1/maker/quotes`, decodes `*RFQSnapshot`) |
| `CancelQuote` | L2 | Cancel a maker quote (`POST /v1/maker/quotes/cancel`, decodes `*RFQSnapshot`) |
| `RespondLastLook` | L2 | Confirm or decline a last-look fill (`POST /v1/maker/confirmations`, decodes `*MakerConfirmationResult`) |
| `QuoteBuilder.BuildAndSign` | Local | Price, size, and sign an Exchange V3 quote order (set `QuoteOptions{SessionSigner: true}` for ERC-6492 `POLY_1271` session signers) |

## `combo/ws` — Authenticated Quoter WebSocket

| Method / Symbol | Description |
|---|---|
| `ws.New(opts...)` | Configure quoter WS client (`WithHost`, `WithCredentials`, `WithSigner`, `WithIdentity`, `WithChainID`, `WithDialOptions`, `WithAuthTimeout`, `WithAckTimeout`, `WithEventBuffer`, `WithMaxPending`) |
| `client.Open(ctx)` | Dial and authenticate an active `*ws.Session` |
| `session.Events()` / `session.Errors()` | Receive pointerized RFQ events (`*QuoteRequestEvent`, `*ConfirmationRequestEvent`, `*ExecutionUpdateEvent`, `*TradeEvent`, `*UnknownEvent`) and async errors |
| `session.Quote` / `CancelQuote` / `RespondConfirmation` | Send correlated quote actions with pointer inputs and caller-provided `out *T` acknowledgement structs |

## `combo.BuilderRFQClient` (Builder Gateway)

| Method | Auth | Description |
|---|---|---|
| `CreateRequest` | L2 + Builder | Create a combinatorial RFQ (`POST /v1/builder/rfq/requests`, canonically sorts 2..50 leg position IDs) |
| `WaitForComboFill` | L2 | Poll an accepted RFQ until terminal. Inspect `Status` for success or failure. Default timeout 30 seconds, default interval 1 second. No second acceptance. |
| `GetStatus` | L2 | Poll RFQ status (`GET /v1/builder/rfq/requests/{rfqId}`) |
| `SignTakerOrder` | Local | Sign an Exchange V3 taker acceptance order (supports `SignTakerOrderOptions{SessionSigner: true}` for ERC-6492) |
| `AcceptQuote` | L2 + Builder | Submit signed taker acceptance (`POST /v1/builder/rfq/requests/{rfqId}/accept`) |

`CreateRequest` uses the configured trading identity. If supplied, the request identity must match it. The response must echo the direction, YES side, sorted legs, size unit and amount. The client derives the expected condition and both YES and NO position IDs from the submitted legs with `clob.DeriveComboPositionContext`. A swapped outcome, an unrelated condition or legs that cannot be verified prevent signing. `Request.CreatedAt` is Unix milliseconds. Use `conflict, ok := combo.RFQConflict(err)` to inspect `Legs` and `ConflictsWith` on CONTRADICTORY_LEGS. The original API error remains available.

The optional `Request.MakerAddress` must match the configured maker when supplied. `Request.RequestorPublicID` preserves the gateway's public requester ID. BUY net shares, when present, must equal the taker amount. SELL net collateral must be positive and cannot exceed gross proceeds. The client checks the gross collateral/share ratio against the blended price, allowing one unit of rounding in both e6 price and e6 collateral. A local additional limit caps the discrepancy at one basis point of signed collateral on BUY and SELL. For example, paying 2 units for 2 shares in e6 implies 1000000, so a displayed 500001 is rejected. When the payment or its implied value is at most one collateral unit, only price rounding is allowed. For example, the [Builder guide](https://docs.polymarket.com/trading/combos/builders) amounts 966191 and 1932381 are consistent with 500000. An SDK test fixture with the same amounts and price 450000 fails validation.

Set `SignTakerOrderOptions.MinReceiveE6` to require a minimum of shares on BUY or net collateral on SELL. This local check uses millionths and applies even to a partial quote. An empty floor leaves the amount checks in place. For example, a floor of 1.5 shares on BUY uses the following call.

```go
var order combo.SignedOrder
err := requester.SignTakerOrder(&offer, &combo.SignTakerOrderOptions{
    MinReceiveE6: "1500000",
}, &order)
```

For remote Builder signing, set `BuilderRFQConfig.RemoteBuilderSigner` instead of `BuilderCredentials`. Implement the callback with the signature `func(context.Context, *combo.BuilderSigningRequest, *combo.BuilderSigningHeaders) error`. Send the supplied method, path and exact body string to your trusted signing service. Decode its JSON into the provided output with all four `POLY_BUILDER_*` fields. The client adds CLOB credentials locally. Only create and accept use the callback. Callback failures and invalid returned headers wrap `combo.ErrRemoteBuilderSigning` before submission. Callback errors remain available through `errors.Is`.

For BUY the requested notional caps the offer and the fee-inclusive `total_required_e6`. For SELL it caps shares. Smaller fills are allowed. `SignTakerOrder` requires the unexpired, unchanged in-memory result from `CreateRequest` for the same identity and chain. JSON serialization discards this local binding. Request a fresh quote after restoring persisted data. Failed, expired and canceled responses cannot carry a quote. See [Combos for Builders](https://docs.polymarket.com/trading/combos/builders).

`GetStatus` and `AcceptQuote` require the requested RFQ ID and a recognized status. A supplied transaction hash must be 32 bytes of hex. FILLED and CONFIRMED require it. A connection loss after writing the request or a truncated 2xx or 5xx submission receipt retains the transport error and wraps `ErrRFQResultUnknown`. A missing create ID or an invalid acceptance receipt also has an unknown outcome. If a create receipt identifies an invalid quote, use `errors.As(err, &invalid)` with `var invalid *combo.RFQValidationError`. Inspect `invalid.RFQID` and `invalid.Field`, for example `quote.blended_price_e6`. No new signing binding is created. The prior output remains intact. Check the RFQ before retrying. Default response-header and total timeouts are 35 seconds for Builder RFQ and two minutes for collateral return.

For request rejections, `combo.RFQRejectionCodeFromError(err)` classifies the [unified SDK codes](https://github.com/Polymarket/ts-sdk/blob/4e6c363532876956054865efe5648f4b5e4e2f93/packages/bindings/src/combos/builder-rfq.ts#L54), including `RFQRejectionQuoteMismatch` and `RFQRejectionInvalidSignature`. Unknown HTTP codes map to `RFQRejectionRequestFailed`. Keep the original API error for details. Local signing errors and ambiguous submissions have no rejection code. An uncoded 502 or 504 may indicate a lost receipt. Check `ErrRFQResultUnknown` before resubmission.

Use `FailureReason()` on create and status responses or `combo.RFQFailureReasonFromError(err)` for HTTP errors. These helpers preserve raw status, code, message and API error details.

| Gateway result | Derived category |
|---|---|
| `NO_QUOTES` / `SIZE_TOO_LARGE` | `RFQNoQuotes` / `RFQSizeTooLarge` |
| `MAKER_DECLINED` | `RFQMakerDeclined` |
| `EXPIRED_RFQ` or expired acceptance status | `RFQAcceptanceWindowExpired` |
| Other terminal execution failure | `RFQExecutionFailed` |
| `AWAITING_MAKER_CONFIRMATION` or other pending state | Empty. `WaitForComboFill` continues polling. |
| Local signing failure, unknown submission or unrecognized HTTP code | Empty. Inspect the original error. |

## `combo.CollateralReturnClient`

| Method | Auth | Description |
|---|---|---|
| `ExecutePlan` | Relayer or Builder | Sign one reviewed plan and submit it once using WALLET, SAFE or PROXY. Supply the chain and wallet from trusted account settings. |
| `Plan` | Optional | Plan gasless combo collateral return (`POST /v1/collateral-return/plan`, works unauthenticated or with Relayer/Builder auth) |
| `Submit` | Relayer or Builder | Submit signed combo collateral-return bundle (`POST /v1/collateral-return/submit`) |
| `PlanDirectional` | Optional | Plan directional collateral return (`POST /v1/positions/plan`, `scope: "directional"`) |
| `PlanDirectionalSplit` | Optional | Plan directional split (`POST /v1/positions/plan`, `operation: "split"`, `MaxSpend` `0.000001..1000000000` with `<= 6` decimals) |
| `SubmitDirectional` | Relayer or Builder | Submit signed directional plan bundle (`POST /v1/positions/plan/submit`, `scope: "directional" \| "directional_split"`) |

Review the returned calls and projected amounts before signing. Supply exactly one of `Plan` and `Directional`. The client checks the account, chain, Router destinations and calldata syntax. It signs the calls in their original order. Directional splits require the owner. `Submit`, `SubmitDirectional` and `ExecutePlan` return an error matching `relayer.ErrSubmissionUnknown` for a successful HTTP response without a usable `transactionID` and `state`. The prior output is preserved. A timeout after submission may also leave the result unknown. Check transaction status before retrying.

```go
var result relayer.SubmitTransactionResponse
err := returns.ExecutePlan(ctx, &combo.ExecutePlanArgs{
    Directional: &reviewedPlan,
    Wallet:      configuredWallet,
    ChainID:     clob.PolygonChainID,
    WalletType:  relayer.NonceTypeWallet,
    Signer:      owner,
    Relayer:     relayerClient,
}, &result)
if err != nil {
    return err
}
var tx relayer.Transaction
return relayerClient.WaitTransaction(ctx, result.TransactionID, 0, &tx)
```
