package combo

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bububa/polymarket-client/clob"
)

func TestGetMarketsNormalizesBinaryOutcomes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/rfq/combo-markets" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("exclude") != "a,b" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"markets":[{"id":1897034,"condition_id":"0xabc","position_ids":["1","2"],"slug":"s","title":"t","outcomes":["Yes","No"],"outcome_prices":["0.685",0.315],"image":"i","volume":"12.5","tags":["sports"]}],"next_cursor":"Mg"}`))
	}))
	defer server.Close()
	var out MarketPage
	if err := NewClient(server.URL).GetMarkets(context.Background(), &MarketParams{Limit: 50, Exclude: []string{"a", "b"}}, &out); err != nil {
		t.Fatal(err)
	}
	if out.Markets[0].Yes.Price != "0.685" || out.Markets[0].No.PositionID != "2" {
		t.Fatalf("market = %+v", out.Markets[0])
	}
}

func TestSubmitQuoteUsesComboHMACHeaders(t *testing.T) {
	identity := Identity{SignerAddress: "0x1111111111111111111111111111111111111111", MakerAddress: "0x1111111111111111111111111111111111111111", SignatureType: clob.SignatureTypeEOA}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, name := range []string{"POLY_ADDRESS", "POLY_API_KEY", "POLY_PASSPHRASE", "POLY_TIMESTAMP", "POLY_SIGNATURE"} {
			if r.Header.Get(name) == "" {
				t.Fatalf("missing %s", name)
			}
		}
		var body SubmitQuoteRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.QuoteID != "q" || body.ValidUntil != 1780575200000 {
			t.Fatalf("body = %+v", body)
		}
		_, _ = w.Write([]byte(`{"request":{"rfq_id":"r","leg_position_ids":["1","2"],"direction":"BUY","side":"YES"},"status":"COLLECTING_QUOTES","competition_started_at":1780575100000,"competition_ends_at":1780575190000,"quote_id":"q"}`))
	}))
	defer server.Close()
	client := NewClient(server.URL, WithCredentials(clob.Credentials{Key: "key", Secret: "c2VjcmV0", Passphrase: "pass"}), WithAuthAddress(identity.SignerAddress), WithIdentity(identity))
	req := validSubmitQuoteRequest(identity)
	req.ValidUntil = 1780575200000
	var out RFQSnapshot
	err := client.SubmitQuote(context.Background(), &req, &out)
	if err != nil {
		t.Fatal(err)
	}
	if out.Request.RFQID != "r" || out.Status != RFQStatusCollectingQuotes || out.QuoteID != "q" {
		t.Fatalf("snapshot = %+v", out)
	}
}

func TestAuthenticatedAddressIsSeparateFromOrderIdentity(t *testing.T) {
	signer, err := clob.ParsePrivateKey("4f3edf983ac636a65a842ce7c78d9aa706d3b113bce036f06f60d7fd4d0d0d01")
	if err != nil {
		t.Fatal(err)
	}
	wallet := "0x2222222222222222222222222222222222222222"
	tests := []struct {
		name     string
		sigType  clob.SignatureType
		identity Identity
	}{
		{name: "eoa", sigType: clob.SignatureTypeEOA, identity: Identity{SignerAddress: signer.Address().Hex(), MakerAddress: signer.Address().Hex(), SignatureType: clob.SignatureTypeEOA}},
		{name: "proxy", sigType: clob.SignatureTypeProxy, identity: Identity{SignerAddress: signer.Address().Hex(), MakerAddress: wallet, SignatureType: clob.SignatureTypeProxy}},
		{name: "safe", sigType: clob.SignatureTypeGnosisSafe, identity: Identity{SignerAddress: signer.Address().Hex(), MakerAddress: wallet, SignatureType: clob.SignatureTypeGnosisSafe}},
		{name: "poly1271", sigType: clob.SignatureTypePoly1271, identity: Identity{SignerAddress: wallet, MakerAddress: wallet, SignatureType: clob.SignatureTypePoly1271}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("POLY_ADDRESS"); !strings.EqualFold(got, signer.Address().Hex()) {
					t.Errorf("POLY_ADDRESS = %q, want %q", got, signer.Address().Hex())
				}
				var body SubmitQuoteRequest
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body.Identity != tt.identity {
					t.Errorf("identity = %+v, want %+v", body.Identity, tt.identity)
				}
				_, _ = w.Write([]byte(`{"request":{"rfq_id":"r","leg_position_ids":["1","2"],"direction":"BUY","side":"YES"},"status":"COLLECTING_QUOTES","quote_id":"q"}`))
			}))
			defer server.Close()
			client := NewClient(server.URL, WithCredentials(clob.Credentials{Key: "key", Secret: "c2VjcmV0", Passphrase: "pass"}), WithSigner(signer), WithIdentity(tt.identity))
			if !strings.EqualFold(client.AuthAddress(), signer.Address().Hex()) {
				t.Fatalf("AuthAddress = %q", client.AuthAddress())
			}
			var out RFQSnapshot
			req := validSubmitQuoteRequest(tt.identity)
			err := client.SubmitQuote(context.Background(), &req, &out)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAuthenticatedAddressMustMatchSigner(t *testing.T) {
	signer, _ := clob.ParsePrivateKey("4f3edf983ac636a65a842ce7c78d9aa706d3b113bce036f06f60d7fd4d0d0d01")
	identity := Identity{SignerAddress: signer.Address().Hex(), MakerAddress: signer.Address().Hex(), SignatureType: clob.SignatureTypeEOA}
	transportCalled := false
	client := NewClient("https://example.invalid",
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { transportCalled = true; return nil, nil })}),
		WithCredentials(clob.Credentials{Key: "key", Secret: "c2VjcmV0", Passphrase: "pass"}),
		WithSigner(signer), WithAuthAddress("0x2222222222222222222222222222222222222222"), WithIdentity(identity),
	)
	var out RFQSnapshot
	req := validSubmitQuoteRequest(identity)
	err := client.SubmitQuote(context.Background(), &req, &out)
	if err == nil || !strings.Contains(err.Error(), "does not match signer") {
		t.Fatalf("error = %v", err)
	}
	if transportCalled {
		t.Fatal("request was sent")
	}
}

func TestRespondLastLookRejectsMissingIDsBeforeSending(t *testing.T) {
	identity := Identity{SignerAddress: "0x1111111111111111111111111111111111111111", MakerAddress: "0x1111111111111111111111111111111111111111", SignatureType: clob.SignatureTypeEOA}
	tests := []struct {
		name string
		req  LastLookRequest
	}{
		{name: "missing rfq id", req: LastLookRequest{QuoteID: "q1", Identity: identity, Decision: ConfirmationConfirm}},
		{name: "missing quote id", req: LastLookRequest{RFQID: "r1", Identity: identity, Decision: ConfirmationConfirm}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transportCalled := false
			client := NewClient("https://example.invalid",
				WithHTTPClient(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					transportCalled = true
					return nil, nil
				})}),
				WithIdentity(identity),
			)
			var out MakerConfirmationResult
			req := tt.req
			err := client.RespondLastLook(context.Background(), &req, &out)
			if err == nil || !strings.Contains(err.Error(), "quote id and rfq id are required") {
				t.Fatalf("error = %v", err)
			}
			if transportCalled {
				t.Fatal("request was sent")
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestSubmitQuoteRejectsInvalidPayload(t *testing.T) {
	identity := Identity{SignerAddress: "0x1111111111111111111111111111111111111111", MakerAddress: "0x1111111111111111111111111111111111111111", SignatureType: clob.SignatureTypeEOA}
	tests := []struct {
		name   string
		mutate func(*SubmitQuoteRequest)
		want   string
	}{
		{name: "missing price", mutate: func(req *SubmitQuoteRequest) { req.PriceE6 = "" }, want: "price_e6"},
		{name: "zero size", mutate: func(req *SubmitQuoteRequest) { req.SizeE6 = "0" }, want: "size_e6"},
		{name: "identity mismatch", mutate: func(req *SubmitQuoteRequest) { req.SignedOrder.Maker = "0x2222222222222222222222222222222222222222" }, want: "identity does not match"},
		{name: "missing token", mutate: func(req *SubmitQuoteRequest) { req.SignedOrder.TokenID = "" }, want: "tokenId"},
		{name: "invalid side", mutate: func(req *SubmitQuoteRequest) { req.SignedOrder.Side = 2 }, want: "side must be 0 or 1"},
		{name: "invalid metadata", mutate: func(req *SubmitQuoteRequest) { req.SignedOrder.Metadata = "0x01" }, want: "metadata must be bytes32"},
		{name: "missing signature", mutate: func(req *SubmitQuoteRequest) { req.SignedOrder.Signature = "" }, want: "signature must be hex"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validSubmitQuoteRequest(identity)
			tt.mutate(&req)
			client := NewClient("https://example.invalid", WithIdentity(identity), WithAuthAddress(identity.SignerAddress), WithCredentials(clob.Credentials{Key: "key", Secret: "c2VjcmV0", Passphrase: "pass"}))
			var out RFQSnapshot
			err := client.SubmitQuote(context.Background(), &req, &out)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestCancelQuoteAndRespondLastLookDecodeFullSchemas(t *testing.T) {
	identity := Identity{SignerAddress: "0x1111111111111111111111111111111111111111", MakerAddress: "0x1111111111111111111111111111111111111111", SignatureType: clob.SignatureTypeEOA}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/maker/quotes/cancel":
			_, _ = w.Write([]byte(`{"request":{"rfq_id":"r1","leg_position_ids":["10","20"],"direction":"BUY","side":"YES"},"status":"CANCELED","quote_id":"q1"}`))
		case "/v1/maker/confirmations":
			_, _ = w.Write([]byte(`{
				"snapshot": {
					"request": {"rfq_id":"r1","leg_position_ids":["10","20"],"direction":"BUY","side":"YES"},
					"status": "EXECUTING",
					"quote_id": "q1",
					"bundle": {
						"requested_shares_e6": "1000000",
						"blended_price_e6": "450000",
						"allocations": [{"maker_quote_id":"q1","signer_address":"0x1111111111111111111111111111111111111111","maker_address":"0x1111111111111111111111111111111111111111","size_e6":"1000000","price_e6":"450000"}]
					},
					"maker_confirmations": [{"quote_id":"q1","signer_address":"0x1111111111111111111111111111111111111111","maker_address":"0x1111111111111111111111111111111111111111","decision":"CONFIRM","responded_at":1780575200000}]
				},
				"execution": {
					"execution_id": "exec-1",
					"request": {"rfq_id":"r1","leg_position_ids":["10","20"],"direction":"BUY","side":"YES"},
					"quote_id": "q1",
					"bundle": {"requested_shares_e6":"1000000","blended_price_e6":"450000","allocations":[]},
					"requester_acceptance": {"rfq_id":"r1","quote_id":"q1","signed_order":{"salt":"1","maker":"0x2222222222222222222222222222222222222222","signer":"0x2222222222222222222222222222222222222222","tokenId":"11","makerAmount":"450000","takerAmount":"1000000","side":0,"signatureType":0,"timestamp":"1780575184","signature":"0x11"}},
					"maker_quotes": [{"quote_id":"q1","rfq_id":"r1","signer_address":"0x1111111111111111111111111111111111111111","maker_address":"0x1111111111111111111111111111111111111111","signature_type":0,"price_e6":"450000","size_e6":"1000000","signed_order":{"salt":"1","maker":"0x1111111111111111111111111111111111111111","signer":"0x1111111111111111111111111111111111111111","tokenId":"11","makerAmount":"450000","takerAmount":"1000000","side":0,"signatureType":0,"timestamp":"1780575184","signature":"0x11"}}],
					"reservations": [{"action_id":"act-1","user":"0x1111111111111111111111111111111111111111","wallet_nonce":3,"deltas":[{"asset":"pUSD","asset_id":"0","amount":"450000"}]}],
					"ready_at": 1780575200001
				}
			}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client := NewClient(server.URL, WithCredentials(clob.Credentials{Key: "key", Secret: "c2VjcmV0", Passphrase: "pass"}), WithAuthAddress(identity.SignerAddress), WithIdentity(identity))

	var cancelOut RFQSnapshot
	if err := client.CancelQuote(context.Background(), &CancelQuoteRequest{RFQID: "r1", QuoteID: "q1", Identity: identity}, &cancelOut); err != nil {
		t.Fatal(err)
	}
	if cancelOut.Status != RFQStatusCanceled || cancelOut.Request.RFQID != "r1" {
		t.Fatalf("cancel snapshot = %+v", cancelOut)
	}

	var confirmOut MakerConfirmationResult
	if err := client.RespondLastLook(context.Background(), &LastLookRequest{RFQID: "r1", QuoteID: "q1", Identity: identity, Decision: ConfirmationConfirm}, &confirmOut); err != nil {
		t.Fatal(err)
	}
	if confirmOut.Snapshot == nil || confirmOut.Snapshot.Status != RFQStatusExecuting || confirmOut.Snapshot.Bundle == nil || len(confirmOut.Snapshot.Bundle.Allocations) != 1 {
		t.Fatalf("confirm snapshot = %+v", confirmOut.Snapshot)
	}
	if confirmOut.Execution == nil || confirmOut.Execution.ExecutionID != "exec-1" || len(confirmOut.Execution.Reservations) != 1 || confirmOut.Execution.Reservations[0].WalletNonce != 3 {
		t.Fatalf("confirm execution = %+v", confirmOut.Execution)
	}
}

func validSubmitQuoteRequest(identity Identity) SubmitQuoteRequest {
	signature := "0x" + strings.Repeat("11", 65)
	if identity.SignatureType == clob.SignatureTypePoly1271 {
		signature = "0x" + strings.Repeat("11", 65+32+32+len(orderType)+2)
	}
	return SubmitQuoteRequest{
		QuoteID: "q", RFQID: "r", Identity: identity, PriceE6: "450000", SizeE6: "1000000",
		SignedOrder: SignedOrder{
			Salt: "1", Maker: identity.MakerAddress, Signer: identity.SignerAddress, TokenID: "11",
			MakerAmount: "450000", TakerAmount: "1000000", Side: 0, SignatureType: identity.SignatureType,
			Timestamp: "1780575184", Metadata: ZeroBytes32, Builder: ZeroBytes32, Signature: signature,
		},
	}
}

func TestComboRemediationRobustness(t *testing.T) {
	// Optional metadata/builder are allowed when omitted.
	identity := Identity{SignerAddress: "0x1111111111111111111111111111111111111111", MakerAddress: "0x1111111111111111111111111111111111111111", SignatureType: clob.SignatureTypeEOA}
	req := validSubmitQuoteRequest(identity)
	req.SignedOrder.Metadata = ""
	req.SignedOrder.Builder = ""
	if err := validateSubmitQuote(&req); err != nil {
		t.Fatalf("empty metadata/builder should be allowed, got %v", err)
	}

	// decimalToE6 rejects malformed fractional parts.
	for _, bad := range []string{"1.abc", "1.-5", "1.+5", "+1.2", "-0.5", "1.1234567"} {
		if _, err := decimalToE6(bad); err == nil {
			t.Fatalf("decimalToE6(%q) succeeded, expected error", bad)
		}
	}
	v, err := decimalToE6("0.45")
	if err != nil || v.String() != "450000" {
		t.Fatalf("decimalToE6(0.45) = %v, err=%v", v, err)
	}

	// Market.Pending unmarshals cleanly.
	var m Market
	if err := json.Unmarshal([]byte(`{"id":"1","condition_id":"0x03aa","position_ids":["10","20"],"slug":"s","title":"t","outcomes":["Yes","No"],"outcome_prices":["0.5","0.5"],"pending":true}`), &m); err != nil {
		t.Fatal(err)
	}
	if !m.Pending {
		t.Fatal("expected Market.Pending to be true")
	}

	// Nil output guards fail before HTTP I/O.
	c := NewClient("http://127.0.0.1:1")
	if err := c.GetMarkets(context.Background(), nil, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("GetMarkets(nil out) = %v, want ErrNilOutput", err)
	}
	if err := c.SubmitQuote(context.Background(), &req, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("SubmitQuote(nil out) = %v, want ErrNilOutput", err)
	}
}
