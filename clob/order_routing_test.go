package clob

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/bububa/polymarket-client/relayer"
	"github.com/ethereum/go-ethereum/common"
)

func TestBuilderAndApprovalRouteTogether(t *testing.T) {
	contracts, err := Contracts(PolygonChainID)
	if err != nil {
		t.Fatal(err)
	}
	const ctf = "47385423021081296128569123355176603528496648456646854409631907642753988214723"
	const v2 = "476365678671567871946025567050152128434160970397380535881421965158374178816"
	combo, ok := new(big.Int).SetString("032def24bfb0c5c57fb236fac08b94236a000000000000000000000000000001", 16)
	if !ok {
		t.Fatal("invalid fixture")
	}
	for _, tc := range []struct {
		id       string
		negRisk  bool
		version  string
		exchange common.Address
	}{
		{ctf, false, "2", contracts.Exchange},
		{ctf, true, "2", contracts.NegRiskExchange},
		{v2, false, "3", contracts.ExchangeV3},
		{combo.String(), true, "3", contracts.ExchangeV3},
	} {
		client := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/balance-allowance" {
				t.Error(r.URL)
			}
			_, _ = fmt.Fprintf(w, `{"allowances":{%q:%q}}`, tc.exchange.Hex(), MaxApprovalAmount().String())
		})
		b := NewOrderBuilder(client)
		opts := &CreateOrderOptions{TickSize: "0.01", NegRisk: tc.negRisk}
		var limit, market SignedOrder
		if err := b.BuildOrder(&OrderArgsV2{TokenID: tc.id, Price: "0.42", Size: "10", Side: Buy}, opts, &limit); err != nil {
			t.Fatal(err)
		}
		if err := b.BuildMarketOrder(&MarketOrderArgsV2{TokenID: tc.id, Price: "0.07", Amount: "1", Side: Buy}, opts, &market); err != nil {
			t.Fatal(err)
		}
		if market.MakerAmount != "1000000" || market.TakerAmount != "14285700" {
			t.Fatalf("%s/%s", market.MakerAmount, market.TakerAmount)
		}
		for _, order := range []SignedOrder{limit, market} {
			expected := order
			if err := client.SignOrder(&expected, WithSignOrderVerifyingContract(tc.exchange), WithSignOrderDomainVersion(tc.version)); err != nil {
				t.Fatal(err)
			}
			if order.Signature != expected.Signature {
				t.Fatalf("wrong domain: %+v", tc)
			}
			if err := client.CheckOrderApproval(t.Context(), &order, opts); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestApprovalRejectsConflictingSigningOptions(t *testing.T) {
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) { t.Errorf("unexpected %s", r.URL) })
	order := SignedOrder{TokenID: "476365678671567871946025567050152128434160970397380535881421965158374178816", MakerAmount: "100", TakerAmount: "200", Side: Buy}
	if err := c.SignOrder(&order, WithSignOrderProtocolV2(false)); err != nil {
		t.Fatal(err)
	}
	if err := c.CheckOrderApproval(t.Context(), &order, nil); err == nil {
		t.Fatal("accepted exchange mismatch")
	}
	raw, err := json.Marshal(order)
	if err != nil {
		t.Fatal(err)
	}
	var copy SignedOrder
	if err := json.Unmarshal(raw, &copy); err != nil || copy.signedDomain != (orderDomain{}) {
		t.Fatalf("domain leaked onto wire: %v", err)
	}
}

func TestApprovalBindsMakerBeforeIO(t *testing.T) {
	var calls atomic.Int32
	contracts, _ := Contracts(PolygonChainID)
	handler := func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprintf(w, `{"allowances":{%q:%q}}`, contracts.ExchangeV3.Hex(), MaxApprovalAmount().String())
	}
	c := migrationClient(t, handler)
	owner := c.Signer().Address()
	safe, err := relayer.DeriveSafeAddress(owner, PolygonChainID)
	if err != nil {
		t.Fatal(err)
	}
	beacon, err := c.DeriveBeaconDepositWalletAddress()
	if err != nil {
		t.Fatal(err)
	}
	uups, err := c.DeriveUupsDepositWalletAddress()
	if err != nil {
		t.Fatal(err)
	}
	sessionWallet := common.HexToAddress("0x2222222222222222222222222222222222222222")
	for _, tc := range []struct {
		client *Client
		typ    SignatureType
		maker  common.Address
	}{
		{c, SignatureTypeEOA, owner},
		{c, SignatureTypeProxy, relayer.DeriveProxyWalletAddress(owner)},
		{c, SignatureTypeGnosisSafe, safe},
		{c, SignatureTypePoly1271, beacon},
		{c, SignatureTypePoly1271, uups},
		{migrationClient(t, handler, WithSessionWallet(sessionWallet)), SignatureTypePoly1271, sessionWallet},
	} {
		order := SignedOrder{Side: Buy, TokenID: "42", Maker: tc.maker.Hex(), SignatureType: tc.typ}
		if err := tc.client.CheckOrderApproval(t.Context(), &order, nil); err != nil {
			t.Fatal(err)
		}
		order.Maker = "0x3333333333333333333333333333333333333333"
		if err := tc.client.CheckOrderApproval(t.Context(), &order, nil); err == nil {
			t.Fatal("wrong maker passed")
		}
	}
	unbound := migrationClient(t, handler, WithSessionSigner(true))
	if err := unbound.CheckOrderApproval(t.Context(), &SignedOrder{Side: Buy, TokenID: "42", Maker: sessionWallet.Hex(), SignatureType: SignatureTypePoly1271}, nil); err == nil || calls.Load() != 6 {
		t.Fatalf("unbound session %v, calls %d", err, calls.Load())
	}
}

func TestOrderHelpersFailBeforeIO(t *testing.T) {
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) { t.Errorf("unexpected %s", r.URL) })
	b := NewOrderBuilder(c)
	ctx := t.Context()
	args := &OrderArgsV2{TokenID: "42"}
	market := &MarketOrderArgsV2{TokenID: "42", Price: "0.7", Amount: "1", Side: Buy}
	for _, err := range []error{
		b.BuildOrderForToken(ctx, args, nil), b.BuildMarketOrderForToken(ctx, market, nil),
		b.CreateAndPostOrderForToken(ctx, args, GTC, nil, nil), b.CreateAndPostMarketOrderForToken(ctx, market, FAK, nil, nil),
	} {
		if !errors.Is(err, ErrNilOutput) {
			t.Fatal(err)
		}
	}
	if err := b.BuildMarketOrder(market, &CreateOrderOptions{TickSize: "0.1"}, &SignedOrder{}); err == nil {
		t.Fatal("coarse precision could cross next price")
	}
}

func TestSamplingMarketProtocol(t *testing.T) {
	var market Market
	if err := json.Unmarshal([]byte(`{"version":"v2"}`), &market); err != nil || market.Version != "v2" {
		t.Fatalf("%+v %v", market, err)
	}
}

func TestDepositWalletSigningDomainAndOverride(t *testing.T) {
	client := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected approval request %s", r.URL)
	})
	wallet, err := client.DeriveBeaconDepositWalletAddress()
	if err != nil {
		t.Fatal(err)
	}
	order := SignedOrder{
		TokenID:     "704410849170262960263533414877609054073867554691850800328556757188419256320",
		MakerAmount: "1000000", TakerAmount: "2000000", SignatureType: SignatureTypePoly1271,
		Side: Buy, Salt: 42, Timestamp: "1760000000000",
	}
	if err := client.SignDepositWalletOrder(&order, wallet); err != nil {
		t.Fatal(err)
	}
	want := order
	if err := client.SignOrder(&want, WithSignOrderProtocolV2(true)); err != nil {
		t.Fatal(err)
	}
	if order.Signature != want.Signature || order.signedDomain != want.signedDomain || order.signedDomain.version != "3" {
		t.Fatal("dedicated signer did not select and record the V2 domain")
	}
	if err := SignDepositWalletOrder(client.Signer(), PolygonChainID, &order, wallet, WithSignOrderProtocolV2(false)); err != nil {
		t.Fatal(err)
	}
	if order.Signature == want.Signature || order.signedDomain.version != "2" {
		t.Fatal("explicit domain override ignored")
	}
	if err := client.CheckOrderApproval(t.Context(), &order, nil); err == nil {
		t.Fatal("approval ignored signed domain")
	}
}

func TestSessionWalletBinding(t *testing.T) {
	wallet := common.HexToAddress("0x1111111111111111111111111111111111111111")
	other := common.HexToAddress("0x2222222222222222222222222222222222222222")
	client := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL)
	}, WithSessionWallet(wallet))
	args := OrderArgsV2{TokenID: "42", Side: Buy, Maker: other.Hex(), Size: "10", Price: "0.42"}
	builder := NewOrderBuilder(client)
	if err := builder.CreateAndPostOrder(t.Context(), &args, nil, GTC, nil, &PostOrderResponse{}); err == nil {
		t.Fatal("signed an order for a different wallet")
	}
	zero := NewClient("", WithSigner(testKey()), WithSessionWallet(common.Address{}))
	if err := NewOrderBuilder(zero).BuildOrder(&args, nil, &SignedOrder{}); err == nil {
		t.Fatal("zero wallet silently disabled binding")
	}
	args.Maker = wallet.Hex()
	var order SignedOrder
	if err := builder.BuildOrder(&args, nil, &order); err != nil {
		t.Fatal(err)
	}
	if err := client.SignDepositWalletOrder(&order, other); err == nil {
		t.Fatal("signed for a different explicit wallet")
	}
	valid := PostOrderRequest{Order: order, Owner: "k", OrderType: GTC}
	invalid := valid
	invalid.Order.Maker, invalid.Order.Signer = other.Hex(), other.Hex()
	if err := client.PostOrder(t.Context(), &invalid, &PostOrderResponse{}); err == nil {
		t.Fatal("submitted order with wrong wallet")
	}
	if _, err := client.PostOrders(t.Context(), []PostOrderRequest{valid, invalid}); err == nil {
		t.Fatal("submitted batch with wrong wallet")
	}
	batch := DepositWalletBatchArgs{DepositWallet: other.Hex(), Deadline: "1800000000", Nonce: "1",
		Calls: []relayer.DepositWalletCall{{Target: wallet.Hex(), Value: "0", Data: "0x1234"}}}
	if err := client.DepositWalletBatchRelayerRequest(t.Context(), &batch, &relayer.SubmitTransactionRequest{}); err == nil {
		t.Fatal("signed a batch for a different wallet")
	}
	if err := client.GetSessionSigners(t.Context(), &SessionSignersResponse{}); err == nil {
		t.Fatal("listed session keys without owner")
	}
}

func TestAutomaticMarketOptionsRequireValidResponses(t *testing.T) {
	const tick = `{"minimum_tick_size":0.01}`
	const token = "47385423021081296128569123355176603528496648456646854409631907642753988214723"
	for _, tc := range []struct{ tick, neg string }{
		{"", "{}"}, {"{}", "{}"}, {`{"minimum_tick_size":0.03}`, "{}"},
		{tick, ""}, {tick, "{}"}, {tick, `{"neg_risk":null}`},
	} {
		client := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/tick-size/" + token:
				_, _ = fmt.Fprint(w, tc.tick)
			case "/neg-risk":
				_, _ = fmt.Fprint(w, tc.neg)
			default:
				t.Errorf("unexpected order request %s", r.URL)
			}
		})
		args := OrderArgsV2{TokenID: token, Price: "0.42", Size: "10", Side: Buy}
		if err := NewOrderBuilder(client).CreateAndPostOrderForToken(t.Context(), &args, GTC, nil, &PostOrderResponse{}); err == nil {
			t.Fatalf("accepted incomplete metadata %+v", tc)
		}
	}
	client := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"neg_risk":false,"minimum_tick_size":"0.01"}`)
	})
	var options GetMarketOptionsResponse
	if err := NewOrderBuilder(client).GetMarketOptions(t.Context(), token, &options); err != nil || options.TickSize != "0.01" || options.NegRisk {
		t.Fatalf("valid false flag: %+v %v", options, err)
	}
	if err := validatePriceTicks("0.42", "0.03"); err == nil {
		t.Fatal("accepted an unsupported tick")
	}
}

func TestSimplifiedMarketVersion(t *testing.T) {
	var page Page[SimplifiedMarket]
	if err := json.Unmarshal([]byte(`{"data":[{"version":"v1"},{"version":"v2"}]}`), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 2 || page.Data[0].Version != "v1" || page.Data[1].Version != "v2" {
		t.Fatal("simplified market version was lost")
	}
}
