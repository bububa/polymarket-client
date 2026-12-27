# Combinatorial RFQ (`combo` & `combo/ws`)

Legacy single-market CLOB `/rfq/*` endpoints have been removed. Combinatorial RFQs are served by the dedicated `combo` (REST) and `combo/ws` (authenticated quoter WebSocket) packages, settling via Exchange V3.

## Discovering Combo Markets

```go
import "github.com/bububa/polymarket-client/combo"

rest := combo.NewClient("",
    combo.WithCredentials(creds),
    combo.WithSigner(signer),
    combo.WithIdentity(combo.Identity{
        SignerAddress: signer.Address().Hex(),
        MakerAddress:  signer.Address().Hex(),
        SignatureType: clob.SignatureTypeEOA,
    }),
)

var markets combo.MarketPage
err := rest.GetMarkets(ctx, &combo.MarketParams{Limit: 50}, &markets)
```

## Submitting, Cancelling, and Confirming Maker Quotes

```go
var snapshot combo.RFQSnapshot
err := rest.SubmitQuote(ctx, &req, &snapshot)
fmt.Println(snapshot.Status, snapshot.Request.RFQID)

err = rest.CancelQuote(ctx, &combo.CancelQuoteRequest{
    RFQID:    snapshot.Request.RFQID,
    QuoteID:  req.QuoteID,
    Identity: rest.Identity(),
}, &snapshot)

var confirmation combo.MakerConfirmationResult
err = rest.RespondLastLook(ctx, &combo.LastLookRequest{
    RFQID:    snapshot.Request.RFQID,
    QuoteID:  req.QuoteID,
    Identity: rest.Identity(),
    Decision: combo.ConfirmationConfirm,
}, &confirmation)
```

## Quoter WebSocket Session (`combo/ws`)

```go
import combows "github.com/bububa/polymarket-client/combo/ws"

rfq := combows.New(
    combows.WithCredentials(creds),
    combows.WithSigner(signer),
    combows.WithIdentity(identity),
)
session, err := rfq.Open(ctx)
if err != nil {
    panic(err)
}
defer session.Close()
```

## Builder Gateway RFQ Requester (`BuilderRFQClient`)

Create, inspect, and accept combinatorial RFQs through the Builder Gateway:

```go
builderRFQ := combo.NewBuilderRFQClient(combo.BuilderRFQConfig{
    Credentials:        &creds,
    BuilderCredentials: &builderCreds,
    Signer:             signer,
})

// POST endpoints send both CLOB L2 and POLY_BUILDER_* headers.
var created combo.BuilderRFQCreateResponse
err := builderRFQ.CreateRequest(ctx, &req, &created)

// GET /v1/builder/rfq/requests/{rfqId} authenticates with CLOB L2 headers only.
var status combo.BuilderRFQStatusResponse
err = builderRFQ.GetStatus(ctx, created.RFQID, &status)
```

## Combos Collateral Return (`CollateralReturnClient`)

Plan and submit gasless collateral returns for completed combinatorial positions:

```go
cr := combo.NewCollateralReturnClient(combo.CollateralReturnConfig{
    RelayerCredentials: &relayerCreds, // optional for Plan, required for Submit (or use BuilderCredentials)
})

var plan combo.CollateralReturnPlanResponse
err := cr.Plan(ctx, userAddr, &plan)
```
