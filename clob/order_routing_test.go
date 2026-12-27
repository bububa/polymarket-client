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
			fmt.Fprintf(w, `{"allowances":{%q:%q}}`, tc.exchange.Hex(), MaxApprovalAmount().String())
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
		fmt.Fprintf(w, `{"allowances":{%q:%q}}`, contracts.ExchangeV3.Hex(), MaxApprovalAmount().String())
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
