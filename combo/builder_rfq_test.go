package combo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bububa/polymarket-client/clob"
	"github.com/bububa/polymarket-client/internal/polyauth"
	"github.com/bububa/polymarket-client/relayer"
	pmtypes "github.com/bububa/polymarket-client/shared"
)

// Public Data v2 Combo positions. Keep the outcomes independent of the Go derivation.
const (
	rfqLegA      = "619171127907588819639212140891854326897872068315802167834968661942662594561"
	rfqLegB      = "1345299788385536955608092442136282791693273252172143320543613707670161195264"
	rfqCondition = "0x037dc0e9a34d3dad6e80599a031632a02f0000000000000000000000000000"
	rfqYes       = "1579125863010933057236184607271271168233956684903727183102256917949741793280"
	rfqNo        = "1579125863010933057236184607271271168233956684903727183102256917949741793281"
	rfqLegsJSON  = `["` + rfqLegA + `","` + rfqLegB + `"]`
)

func TestBuilderRFQClientCreateSignAcceptAndStatus(t *testing.T) {
	signer, err := polyauth.ParsePrivateKey("0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80")
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
	depositWallet := "0x2222222222222222222222222222222222222222"
	builderCode := "0x0000000000000000000000000000000000000000000000000000000000000042"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if r.Header.Get("POLY_BUILDER_API_KEY") != "" || r.Header.Get("POLY_BUILDER_SIGNATURE") != "" {
				t.Fatalf("GET %s must not send builder headers", r.URL.Path)
			}
		} else {
			if r.Header.Get("POLY_BUILDER_API_KEY") != "bk" || r.Header.Get("POLY_BUILDER_SIGNATURE") == "" {
				t.Fatalf("missing builder auth headers on %s", r.URL.Path)
			}
		}
		if r.Header.Get("POLY_API_KEY") != "ck" || r.Header.Get("POLY_SIGNATURE") == "" || !strings.EqualFold(r.Header.Get("POLY_ADDRESS"), signer.Address().Hex()) {
			t.Fatalf("missing CLOB L2 auth headers on %s", r.URL.Path)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/builder/rfq/requests":
			var req BuilderRFQCreateRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode create req: %v", err)
			}
			if len(req.LegPositionIDs) != 2 || req.LegPositionIDs[0] != rfqLegA || req.LegPositionIDs[1] != rfqLegB || req.Direction != DirectionBuy {
				t.Fatalf("unexpected create req (expected BigInt-sorted legs): %+v", req)
			}
			_, _ = w.Write([]byte(`{
				"rfq_id":"rfq-100",
				"status":"AWAITING_REQUESTER_ACCEPTANCE",
				"expires_at":1760000030000,
				"builder_code":"` + builderCode + `",
				"request":{
					"rfq_id":"rfq-100",
					"leg_position_ids":` + rfqLegsJSON + `,
					"condition_id":"` + rfqCondition + `",
					"created_at":1760000000000,
     "maker_address":"` + depositWallet + `","requestor_public_id":"requester",
					"yes_position_id":"` + rfqYes + `",
					"no_position_id":"` + rfqNo + `",
					"direction":"BUY",
					"side":"YES",
					"requested_size":{"unit":"notional","value_e6":"10000000"}
				},
				"quote":{
					"quote_id":"quote-7",
					"blended_price_e6":"250000",
					"maker_amount_e6":"10000000",
					"taker_amount_e6":"40000000",
					"total_required_e6":"10000000"
				}
			}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/builder/rfq/requests/rfq-100/accept":
			var req BuilderRFQAcceptRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode accept req: %v", err)
			}
			if req.QuoteID != "quote-7" || req.SignedOrder.Builder != builderCode || req.SignedOrder.TokenID != rfqYes {
				t.Fatalf("unexpected accept req: %+v", req)
			}
			_, _ = w.Write([]byte(`{"rfq_id":"rfq-100","status":"EXECUTING","taker_order_hash":"0xorderhash"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/builder/rfq/requests/rfq-100":
			_, _ = w.Write([]byte(`{"rfq_id":"rfq-100","status":"FILLED","taker_order_hash":"0xorderhash","tx_hash":"0xabababababababababababababababababababababababababababababababab"}`))
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()

	client := NewBuilderRFQClient(BuilderRFQConfig{
		Host:               srv.URL,
		Credentials:        &clob.Credentials{Key: "ck", Secret: "c2VjcmV0", Passphrase: "cp"},
		BuilderCredentials: &relayer.BuilderCredentials{APIKey: "bk", Secret: "c2VjcmV0", Passphrase: "bp"},
		Signer:             signer,
		Identity: Identity{
			SignerAddress: depositWallet,
			MakerAddress:  depositWallet,
			SignatureType: clob.SignatureTypePoly1271,
		},
		ChainID: clob.PolygonChainID,
	})

	var createResp BuilderRFQCreateResponse
	err = client.CreateRequest(context.Background(), &BuilderRFQCreateRequest{
		// Pass unsorted legs to verify canonical BigInt ascending sorting on wire.
		LegPositionIDs: []pmtypes.String{rfqLegB, rfqLegA},
		Direction:      DirectionBuy,
		Side:           SideYes,
		RequestedSize:  RequestedSize{Unit: RequestedSizeNotional, ValueE6: "10000000"},
	}, &createResp)
	if err != nil {
		t.Fatalf("CreateRequest: %v", err)
	}
	if createResp.Status != RFQStatusAwaitingRequesterAcceptance || createResp.Quote == nil || createResp.Quote.QuoteID != "quote-7" || createResp.Request.CreatedAt != 1760000000000 {
		t.Fatalf("unexpected createResp: %+v", createResp)
	}

	if createResp.Request.RequestorPublicID != "requester" || createResp.Request.MakerAddress != depositWallet {
		t.Fatal("missing identity fields")
	}
	var signedOrder SignedOrder
	if err := client.SignTakerOrder(&createResp, &SignTakerOrderOptions{MinReceiveE6: "40000001", Now: func() time.Time { return time.Unix(1760000000, 0) }}, &signedOrder); err == nil || !strings.Contains(err.Error(), "minimum") {
		t.Fatal(err)
	}
	if err := client.SignTakerOrder(&createResp, &SignTakerOrderOptions{
		MinReceiveE6: "40000000", Now: func() time.Time { return time.Unix(1760000000, 0) },
	}, &signedOrder); err != nil {
		t.Fatalf("SignTakerOrder: %v", err)
	}
	// A supplied clock can access the caller's response. Only sign the verified copy.
	if err := client.SignTakerOrder(&createResp, &SignTakerOrderOptions{MinReceiveE6: "40000000", Now: func() time.Time {
		createResp.Quote.TakerAmountE6 = "1"
		return time.Unix(1760000000, 0)
	}}, &signedOrder); err != nil {
		t.Fatal(err)
	}
	createResp.Quote.TakerAmountE6 = "40000000"
	if signedOrder.Side != 0 || signedOrder.MakerAmount != "10000000" || signedOrder.TakerAmount != "40000000" || signedOrder.Timestamp != "1760000000" {
		t.Fatalf("unexpected signedOrder: %+v", signedOrder)
	}

	for _, mutate := range []func(*BuilderRFQCreateResponse){
		func(r *BuilderRFQCreateResponse) { r.Request.RFQID = "other" },
		func(r *BuilderRFQCreateResponse) { r.Request.MakerAddress = "" },
		func(r *BuilderRFQCreateResponse) { r.Request.RequestorPublicID = "other" },
		func(r *BuilderRFQCreateResponse) {
			r.Quote.MakerAmountE6 = "50000000"
			r.Quote.TotalRequiredE6 = "50000000"
		},
		func(r *BuilderRFQCreateResponse) { r.Quote.TakerAmountE6 = "10" },
		func(r *BuilderRFQCreateResponse) { r.Request.RequestedSize.ValueE6 = "50000000" },
		func(r *BuilderRFQCreateResponse) { r.Request.YesPositionID = "123" },
		func(r *BuilderRFQCreateResponse) { r.Request.LegPositionIDs = []pmtypes.String{"101", "203"} },
		func(r *BuilderRFQCreateResponse) { r.ExpiresAt++ },
		func(r *BuilderRFQCreateResponse) { r.binding = nil },
		func(r *BuilderRFQCreateResponse) { r.Request.Side = "" },
		func(r *BuilderRFQCreateResponse) { r.Request.Side = SideNo },
		func(r *BuilderRFQCreateResponse) { r.Status = RFQStatusCanceled },
		func(r *BuilderRFQCreateResponse) { r.ExpiresAt = 1760000000000 },
		func(r *BuilderRFQCreateResponse) { r.Quote.MakerAmountE6 = "0" },
		func(r *BuilderRFQCreateResponse) {
			r.Request.Direction = DirectionSell
			r.Request.RequestedSize.Unit = RequestedSizeShares
		},
	} {
		bad := createResp
		req, q := *bad.Request, *bad.Quote
		bad.Request, bad.Quote = &req, &q
		mutate(&bad)
		var order SignedOrder
		if err := client.SignTakerOrder(&bad, &SignTakerOrderOptions{Now: func() time.Time { return time.Unix(1760000000, 0) }}, &order); err == nil || order.Signature != "" {
			t.Fatal("signed invalid quote")
		}
	}
	var acceptResp BuilderRFQStatusResponse
	if err := client.AcceptQuote(context.Background(), createResp.RFQID, &BuilderRFQAcceptRequest{
		QuoteID:     createResp.Quote.QuoteID,
		SignedOrder: signedOrder,
	}, &acceptResp); err != nil {
		t.Fatalf("AcceptQuote: %v", err)
	}
	if acceptResp.Status != string(RFQStatusExecuting) || acceptResp.TakerOrderHash != "0xorderhash" {
		t.Fatalf("unexpected acceptResp: %+v", acceptResp)
	}

	var statusResp BuilderRFQStatusResponse
	if err := client.GetStatus(context.Background(), createResp.RFQID, &statusResp); err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if statusResp.Status != string(RFQStatusFilled) || statusResp.TxHash != "0xabababababababababababababababababababababababababababababababab" {
		t.Fatalf("unexpected statusResp: %+v", statusResp)
	}

	// Verify GetStatus succeeds with CLOB L2 credentials only (no BuilderCredentials).
	l2OnlyClient := NewBuilderRFQClient(BuilderRFQConfig{
		Host:        srv.URL,
		Credentials: &clob.Credentials{Key: "ck", Secret: "c2VjcmV0", Passphrase: "cp"},
		AuthAddress: signer.Address().Hex(),
	})
	var l2Status BuilderRFQStatusResponse
	if err := l2OnlyClient.GetStatus(context.Background(), createResp.RFQID, &l2Status); err != nil {
		t.Fatalf("L2-only GetStatus failed: %v", err)
	}
	if l2Status.Status != string(RFQStatusFilled) {
		t.Fatalf("unexpected l2Status: %+v", l2Status)
	}

	// Verify CreateRequest validates leg uniqueness, direction/unit pairing, and side.
	if err := client.CreateRequest(context.Background(), &BuilderRFQCreateRequest{
		LegPositionIDs: []pmtypes.String{"101", "101"},
		Direction:      DirectionBuy,
		RequestedSize:  RequestedSize{Unit: RequestedSizeNotional, ValueE6: "1000000"},
	}, &createResp); err == nil {
		t.Fatal("expected duplicate leg_position_id error")
	}
	if err := client.CreateRequest(context.Background(), &BuilderRFQCreateRequest{
		LegPositionIDs: []pmtypes.String{rfqLegB, rfqLegA},
		Direction:      DirectionBuy,
		RequestedSize:  RequestedSize{Unit: RequestedSizeShares, ValueE6: "1000000"},
	}, &createResp); err == nil {
		t.Fatal("expected BUY + shares unit mismatch error")
	}
	// Verify errors.As matches *clob.APIError across combo (via polyhttp.APIError alias).
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"bad request","code":"INVALID_RFQ"}`))
	}))
	defer errSrv.Close()
	errClient := NewBuilderRFQClient(BuilderRFQConfig{
		Host:        errSrv.URL,
		Credentials: &clob.Credentials{Key: "ck", Secret: "c2VjcmV0", Passphrase: "cp"},
		AuthAddress: signer.Address().Hex(),
	})
	apiErrVal := errClient.GetStatus(context.Background(), "rfq-bad", &l2Status)
	var clobAPIErr *clob.APIError
	if !errors.As(apiErrVal, &clobAPIErr) || clobAPIErr.StatusCode != http.StatusBadRequest || clobAPIErr.Code != "INVALID_RFQ" {
		t.Fatalf("expected *clob.APIError alias match from combo, got %v", apiErrVal)
	}

	// Verify SignTakerOrder SessionSigner ERC-6492 wrapping and non-POLY_1271 guard.
	eoaClient := NewBuilderRFQClient(BuilderRFQConfig{
		Host:        srv.URL,
		Credentials: &clob.Credentials{Key: "ck", Secret: "c2VjcmV0", Passphrase: "cp"},
		Signer:      signer,
		Identity:    Identity{SignerAddress: signer.Address().Hex(), MakerAddress: signer.Address().Hex(), SignatureType: clob.SignatureTypeEOA},
	})
	var sessOrder SignedOrder
	if err := eoaClient.SignTakerOrder(&createResp, &SignTakerOrderOptions{SessionSigner: true}, &sessOrder); err == nil {
		t.Fatal("expected error when SessionSigner=true on EOA BuilderRFQClient")
	}
	if err := client.SignTakerOrder(&createResp, &SignTakerOrderOptions{
		Now:           func() time.Time { return time.Unix(1760000000, 0) },
		SessionSigner: true,
	}, &sessOrder); err != nil {
		t.Fatalf("SignTakerOrder(SessionSigner): %v", err)
	}
	const erc6492Magic = "6492649264926492649264926492649264926492649264926492649264926492"
	if !strings.HasSuffix(strings.ToLower(sessOrder.Signature), erc6492Magic) {
		t.Fatalf("expected ERC-6492 suffix on taker order, got %q", sessOrder.Signature)
	}
}

func TestRFQEchoAndSubmissionResults(t *testing.T) {
	addr := "0x" + strings.Repeat("1", 40)
	req := BuilderRFQCreateRequest{Direction: DirectionBuy, LegPositionIDs: []pmtypes.String{rfqLegB, "0" + rfqLegA}, RequestedSize: RequestedSize{ValueE6: "0010"}}
	ready := `{"rfq_id":"id","status":"AWAITING_REQUESTER_ACCEPTANCE","expires_at":1999999999999,"builder_code":"` + ZeroBytes32 + `",
        "request":{"rfq_id":"id","leg_position_ids":` + rfqLegsJSON + `,"condition_id":"` + rfqCondition + `","yes_position_id":"` + rfqYes + `","no_position_id":"` + rfqNo + `","direction":"BUY","side":"YES","requested_size":{"unit":"notional","value_e6":"10"}},
        "quote":{"quote_id":"q","maker_amount_e6":"10","taker_amount_e6":"20","blended_price_e6":"500000","total_required_e6":"10","net_receive_e6":"20"}}`
	for _, body := range []string{ready, `{"rfq_id":"id","status":"EXPIRED"}`,
		strings.Replace(ready, "AWAITING_REQUESTER_ACCEPTANCE", "FAILED", 1),
		strings.Replace(ready, `"total_required_e6":"10"`, `"total_required_e6":"11"`, 1),
		strings.Replace(ready, `"maker_amount_e6":"10"`, `"maker_amount_e6":"11"`, 1),
		strings.Replace(ready, `"net_receive_e6":"20"`, `"net_receive_e6":"5"`, 1),
		strings.Replace(ready, `"taker_amount_e6":"20"`, `"taker_amount_e6":"1"`, 1),
		strings.Replace(ready, `"500000"`, `"850000"`, 1),
		strings.Replace(ready, `"quote":{`, `"error":{"code":"NO_QUOTES"},"quote":{`, 1),
		strings.Replace(ready, `"maker_amount_e6":"10"`, `"maker_amount_e6":{}`, 1),
		`{"status":"FAILED"}`,
		strings.Replace(ready, `"request":{`, `"request":{"maker_address":"0x2222222222222222222222222222222222222222",`, 1),
		strings.Replace(ready, rfqLegsJSON, `["3","4"]`, 1),
		strings.NewReplacer(rfqYes, rfqNo, rfqNo, rfqYes).Replace(ready),
		strings.Replace(ready, rfqNo, rfqYes, 1),
		strings.Replace(ready, rfqCondition, "0x03"+strings.Repeat("0", 60), 1),
		strings.Replace(ready, `"10"`, `"11"`, 1),
		strings.NewReplacer("BUY", "SELL", "notional", "shares").Replace(ready),
		"", `{"rfq_id":"other","status":"FILLED"}`, `{"rfq_id":"id","status":"bogus"}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if body == "" {
				w.WriteHeader(204)
				return
			}
			_, _ = w.Write([]byte(body))
		}))
		c := NewBuilderRFQClient(BuilderRFQConfig{Host: srv.URL, AuthAddress: addr, Identity: Identity{SignerAddress: addr, MakerAddress: addr}, Credentials: &clob.Credentials{Key: "k", Secret: "c2VjcmV0", Passphrase: "p"}, BuilderCredentials: &relayer.BuilderCredentials{APIKey: "b", Secret: "c2VjcmV0", Passphrase: "p"}})
		out := BuilderRFQCreateResponse{RFQID: "old"}
		err := c.CreateRequest(t.Context(), &req, &out)
		if body == ready || strings.Contains(body, "EXPIRED") {
			if err != nil || out.RFQID != "id" {
				t.Error(err, out)
			}
		} else if body == "" || !strings.Contains(body, `"rfq_id"`) {
			if !errors.Is(err, ErrRFQResultUnknown) || out.RFQID != "old" {
				t.Error(err, out)
			}
		} else {
			var invalid *RFQValidationError
			if !errors.As(err, &invalid) || invalid.Field == "" || invalid.RFQID == "" || errors.Is(err, ErrRFQResultUnknown) || out.RFQID != "old" {
				t.Errorf("expected invalid RFQ diagnostic %v %+v", err, out)
			}
			if strings.Contains(body, "850000") && (invalid == nil || invalid.Field != "quote.blended_price_e6" || invalid.RFQID != "id") {
				t.Error(err)
			}
		}
		if !strings.Contains(body, `"rfq_id":"id"`) || strings.Contains(body, "bogus") {
			status := BuilderRFQStatusResponse{RFQID: "old"}
			err = c.AcceptQuote(t.Context(), "id", &BuilderRFQAcceptRequest{QuoteID: "q", SignedOrder: SignedOrder{Signature: "s"}}, &status)
			if !errors.Is(err, ErrRFQResultUnknown) || status.RFQID != "old" {
				t.Error(err, status)
			}
			if err := c.GetStatus(t.Context(), "id", &status); err == nil || status.RFQID != "old" {
				t.Error("invalid status", status)
			}
		}
		srv.Close()
	}
}

func TestComboRequestTimeouts(t *testing.T) {
	for client, timeout := range map[*http.Client]time.Duration{
		NewBuilderRFQClient(BuilderRFQConfig{}).http.HTTPClient:             35 * time.Second,
		NewCollateralReturnClient(CollateralReturnConfig{}).http.HTTPClient: 2 * time.Minute,
	} {
		if client.Timeout != timeout || client.Transport.(*http.Transport).ResponseHeaderTimeout != timeout {
			t.Fatal("incorrect timeout", timeout)
		}
	}
}

func TestQuoteBudgetAndTerminalState(t *testing.T) {
	for _, direction := range []Direction{DirectionBuy, DirectionSell} {
		unit := RequestedSizeNotional
		if direction == DirectionSell {
			unit = RequestedSizeShares
		}
		req := BuilderRFQResponseRequest{RFQID: "r", LegPositionIDs: []pmtypes.String{"1", "2"},
			ConditionID: ComboConditionID("0x03" + strings.Repeat("0", 60)), YesPositionID: "42", NoPositionID: "43",
			Direction: direction, Side: SideYes, RequestedSize: RequestedSize{Unit: unit, ValueE6: "1000000"}}
		q := BuilderRFQQuote{QuoteID: "q", MakerAmountE6: "966191", TotalRequiredE6: "1000000", TakerAmountE6: "1932381", NetReceiveE6: "1932381", BlendedPriceE6: "500000"}
		if direction == DirectionSell {
			q.TakerAmountE6 = "483095"
			q.NetReceiveE6 = "480000"
		}
		r := BuilderRFQCreateResponse{RFQID: "r", BuilderCode: ZeroBytes32, Request: &req, Quote: &q, Status: RFQStatusAwaitingRequesterAcceptance, ExpiresAt: 1999999999999}
		if err := r.validateReady(); err != nil {
			t.Fatal(err)
		}
		q.BlendedPriceE6 = "450000"
		var invalid *RFQValidationError
		if err := r.validateReady(); !errors.As(err, &invalid) || invalid.Field != "quote.blended_price_e6" || invalid.RFQID != "r" {
			t.Fatal("inconsistent SDK example", direction, err)
		}
		original := q
		q = BuilderRFQQuote{QuoteID: "q", MakerAmountE6: "1", TakerAmountE6: "1", NetReceiveE6: "1", BlendedPriceE6: "1"}
		for _, total := range []pmtypes.String{"1", "1000000"} {
			q.TotalRequiredE6 = total
			if err := r.validateReady(); !errors.As(err, &invalid) || invalid.Field != "quote.blended_price_e6" {
				t.Fatal("micro quote", direction, total, err)
			}
		}
		q.BlendedPriceE6 = "1000000"
		if err := r.validateReady(); err != nil {
			t.Fatal("exact micro quote", err)
		}
		for _, test := range []struct{ collateral, shares, price pmtypes.String }{
			{"2", "2", "500001"}, {"2", "4", "250001"}, {"10", "20", "450000"},
		} {
			q.MakerAmountE6, q.TakerAmountE6 = test.collateral, test.shares
			if direction == DirectionSell {
				q.MakerAmountE6, q.TakerAmountE6 = test.shares, test.collateral
			}
			q.TotalRequiredE6, q.NetReceiveE6 = q.MakerAmountE6, q.TakerAmountE6
			q.BlendedPriceE6 = test.price
			if err := r.validateReady(); !errors.As(err, &invalid) || invalid.Field != "quote.blended_price_e6" {
				t.Fatal("unsafe relative error", direction, test, err)
			}
		}
		q = original
		q.BlendedPriceE6 = "500000"
		q.TotalRequiredE6 = "966191"
		if err := r.validateReady(); err != nil {
			t.Fatal(err)
		}
		for _, total := range []pmtypes.String{"966190", "1000001", "5000000"} {
			q.TotalRequiredE6 = total
			if err := r.validateReady(); err == nil {
				t.Fatal(direction, total)
			}
		}
		q.MakerAmountE6 = "5000000"
		if err := r.validateReady(); err == nil {
			t.Fatal("accepted 5x debit")
		}
		for _, status := range []RFQStatus{RFQStatusFailed, RFQStatusExpired, RFQStatusCanceled} {
			r.Status = status
			if err := r.validateEcho(&BuilderRFQCreateRequest{}); err == nil {
				t.Fatal(status)
			}
		}
	}
	for _, hash := range []string{"", "bad", "0x01", "0x" + strings.Repeat("g", 64)} {
		s := BuilderRFQStatusResponse{RFQID: "id", Status: "CONFIRMED", TxHash: hash}
		if err := s.validate("id"); err == nil {
			t.Fatal(hash)
		}
	}
}

func TestRFQConflictAndTruncatedReceipt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/accept") {
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte(`{"rfq_id":"id"`))
			return
		}
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"code":"CONTRADICTORY_LEGS","conflict":{"legs":["1"],"conflicts_with":["2"]}}`))
	}))
	defer srv.Close()
	addr := "0x" + strings.Repeat("a", 40)
	c := NewBuilderRFQClient(BuilderRFQConfig{Host: srv.URL, AuthAddress: addr, Identity: Identity{MakerAddress: addr, SignerAddress: addr}, Credentials: &clob.Credentials{Key: "k", Secret: "c2VjcmV0", Passphrase: "p"}, BuilderCredentials: &relayer.BuilderCredentials{APIKey: "b", Secret: "c2VjcmV0", Passphrase: "p"}})
	req := BuilderRFQCreateRequest{Direction: DirectionBuy, LegPositionIDs: []pmtypes.String{"1", "2"}, RequestedSize: RequestedSize{ValueE6: "10"}}
	err := c.CreateRequest(t.Context(), &req, &BuilderRFQCreateResponse{})
	conflict, ok := RFQConflict(err)
	if !ok || conflict.Legs[0] != "1" || conflict.ConflictsWith[0] != "2" || errors.Is(err, ErrRFQResultUnknown) {
		t.Fatal(err)
	}
	other := "0x" + strings.Repeat("b", 40)
	req.Identity = Identity{MakerAddress: other, SignerAddress: other}
	if err := c.CreateRequest(t.Context(), &req, &BuilderRFQCreateResponse{}); err == nil || !strings.Contains(err.Error(), "identity") {
		t.Fatal(err)
	}
	out := BuilderRFQStatusResponse{RFQID: "old"}
	err = c.AcceptQuote(t.Context(), "id", &BuilderRFQAcceptRequest{QuoteID: "q", SignedOrder: SignedOrder{Signature: "sig"}}, &out)
	if !errors.Is(err, ErrRFQResultUnknown) || !errors.Is(err, io.ErrUnexpectedEOF) || out.RFQID != "old" {
		t.Fatal(err, out)
	}
}

func TestRemoteBuilderSigningAndSellMinimum(t *testing.T) {
	signer, err := clob.ParsePrivateKey("0x" + strings.Repeat("01", 32))
	if err != nil {
		t.Fatal(err)
	}
	addr := signer.Address().Hex()
	signedRequests := make(chan BuilderSigningRequest, 2)
	sign := func(ctx context.Context, req *BuilderSigningRequest, headers *BuilderSigningHeaders) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		signedRequests <- *req
		*headers = BuilderSigningHeaders{APIKey: "builder", Signature: "sig", Passphrase: "pass", Timestamp: "123"}
		return nil
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("POLY_API_KEY") != "key" || r.Header.Get("POLY_SIGNATURE") == "" {
			t.Error("missing L2")
		}
		if r.Method == http.MethodGet {
			if r.Header.Get("POLY_BUILDER_API_KEY") != "" {
				t.Error("unexpected builder header")
			}
		} else {
			payload, _ := io.ReadAll(r.Body)
			select {
			case req := <-signedRequests:
				if req.Body != string(payload) || req.Path != r.URL.EscapedPath() || req.Method != r.Method {
					t.Errorf("signing inputs differ: %+v", req)
				}
			default:
				t.Error("missing remote signature")
			}
			if r.Header.Get("POLY_BUILDER_SIGNATURE") != "sig" || r.Header.Get("POLY_BUILDER_TIMESTAMP") != "123" ||
				r.Header.Get("POLY_BUILDER_API_KEY") != "builder" || r.Header.Get("POLY_BUILDER_PASSPHRASE") != "pass" {
				t.Error("incomplete builder headers")
			}
		}
		if r.URL.Path != "/v1/builder/rfq/requests" {
			_, _ = io.WriteString(w, `{"rfq_id":"sell","status":"EXECUTING"}`)
			return
		}
		_, _ = io.WriteString(w, `{"rfq_id":"sell","status":"AWAITING_REQUESTER_ACCEPTANCE","expires_at":1999999999999,"builder_code":"`+ZeroBytes32+`",
    "request":{"rfq_id":"sell","leg_position_ids":`+rfqLegsJSON+`,"condition_id":"`+rfqCondition+`","yes_position_id":"`+rfqYes+`","no_position_id":"`+rfqNo+`","direction":"SELL","side":"YES","requested_size":{"unit":"shares","value_e6":"2000000"}},
    "quote":{"quote_id":"q","maker_amount_e6":"2000000","taker_amount_e6":"1000000","blended_price_e6":"500000","total_required_e6":"2000000","net_receive_e6":"950000"}}`)
	}))
	defer srv.Close()
	cfg := BuilderRFQConfig{Host: srv.URL, Signer: signer, Identity: Identity{SignerAddress: addr, MakerAddress: addr}, Credentials: &clob.Credentials{Key: "key", Secret: "c2VjcmV0", Passphrase: "p"}, RemoteBuilderSigner: sign}
	c := NewBuilderRFQClient(cfg)
	req := BuilderRFQCreateRequest{Direction: DirectionSell, RequestedSize: RequestedSize{ValueE6: "2000000"}, LegPositionIDs: []pmtypes.String{rfqLegA, rfqLegB}}
	var resp BuilderRFQCreateResponse
	if err := c.CreateRequest(t.Context(), &req, &resp); err != nil {
		t.Fatal(err)
	}
	var order SignedOrder
	options := SignTakerOrderOptions{Now: func() time.Time { return time.Unix(1760000000, 0) }}
	for _, minimum := range []pmtypes.String{"950001", "-1", "invalid"} {
		options.MinReceiveE6 = minimum
		if err := c.SignTakerOrder(&resp, &options, &order); err == nil || order.Signature != "" {
			t.Fatal(minimum, err)
		}
	}
	options.MinReceiveE6 = "950000"
	if err := c.SignTakerOrder(&resp, &options, &order); err != nil || order.Side != 1 || order.TakerAmount != "1000000" {
		t.Fatal(err, order)
	}
	var status BuilderRFQStatusResponse
	if err := c.AcceptQuote(t.Context(), resp.RFQID, &BuilderRFQAcceptRequest{QuoteID: resp.Quote.QuoteID, SignedOrder: order}, &status); err != nil {
		t.Fatal(err)
	}
	if err := c.GetStatus(t.Context(), resp.RFQID, &status); err != nil || len(signedRequests) != 0 {
		t.Fatal(err)
	}
	for _, net := range []pmtypes.String{"1000001", "0", ""} {
		resp.Quote.NetReceiveE6 = net
		if err := resp.validateReady(); err == nil {
			t.Fatal("invalid net", net)
		}
	}
	cfg.BuilderCredentials = &relayer.BuilderCredentials{}
	if err := NewBuilderRFQClient(cfg).CreateRequest(t.Context(), &req, &resp); err == nil {
		t.Fatal("ambiguous credentials")
	}
	cfg.BuilderCredentials = nil
	cfg.RemoteBuilderSigner = func(context.Context, *BuilderSigningRequest, *BuilderSigningHeaders) error { return nil }
	if err := NewBuilderRFQClient(cfg).CreateRequest(t.Context(), &req, &resp); !errors.Is(err, ErrRemoteBuilderSigning) || errors.Is(err, ErrRFQResultUnknown) {
		t.Fatal("missing headers", err)
	}
	cfg.RemoteBuilderSigner = func(context.Context, *BuilderSigningRequest, *BuilderSigningHeaders) error { return context.Canceled }
	if err := NewBuilderRFQClient(cfg).CreateRequest(t.Context(), &req, &resp); !errors.Is(err, context.Canceled) || !errors.Is(err, ErrRemoteBuilderSigning) || errors.Is(err, ErrRFQResultUnknown) {
		t.Fatal(err)
	}
}

func TestRFQFailureReasons(t *testing.T) {
	for _, tc := range []struct {
		status, code string
		want         RFQFailureReason
	}{
		{"FAILED", "NO_QUOTES", RFQNoQuotes}, {"CANCELED", "SIZE_TOO_LARGE", RFQSizeTooLarge},
		{"REJECTED", "MAKER_DECLINED", RFQMakerDeclined}, {"EXPIRED", "", RFQAcceptanceWindowExpired},
		{"FAILED", "EXPIRED_RFQ", RFQAcceptanceWindowExpired}, {"FAILED", "OTHER", RFQExecutionFailed},
		{"AWAITING_MAKER_CONFIRMATION", "MAKER_DECLINED", ""}, {"CONFIRMED", "", ""},
	} {
		detail := BuilderRFQError{Code: tc.code, Message: "raw"}
		status := BuilderRFQStatusResponse{Status: tc.status, Error: &detail}
		if status.FailureReason() != tc.want || status.Status != tc.status || detail.Code != tc.code || detail.Message != "raw" {
			t.Fatal(tc, status)
		}
		if tc.want == RFQNoQuotes || tc.want == RFQSizeTooLarge {
			create := BuilderRFQCreateResponse{Status: RFQStatus(tc.status), Error: &detail}
			if create.FailureReason() != tc.want {
				t.Fatal(tc, create)
			}
		}
	}
	for _, body := range []string{`{"code":"EXPIRED_RFQ","message":"expired"}`, `{"error":{"code":"EXPIRED_RFQ","message":"expired"}}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(body))
		}))
		c := NewBuilderRFQClient(BuilderRFQConfig{Host: srv.URL, AuthAddress: "0x" + strings.Repeat("1", 40), Credentials: &clob.Credentials{Key: "k", Secret: "c2VjcmV0", Passphrase: "p"}, BuilderCredentials: &relayer.BuilderCredentials{APIKey: "b", Secret: "c2VjcmV0", Passphrase: "p"}})
		err := c.AcceptQuote(t.Context(), "id", &BuilderRFQAcceptRequest{QuoteID: "q", SignedOrder: SignedOrder{Signature: "s"}}, &BuilderRFQStatusResponse{})
		srv.Close()
		var api *clob.APIError
		if RFQFailureReasonFromError(err) != RFQAcceptanceWindowExpired || !errors.As(err, &api) || string(api.Body) != body {
			t.Fatal(err)
		}
		if RFQFailureReasonFromError(errors.Join(err, ErrRFQResultUnknown)) != "" || RFQFailureReasonFromError(errors.Join(err, ErrRemoteBuilderSigning)) != "" {
			t.Fatal("ambiguous error classified as rejection")
		}
	}
}

func TestRFQRejectionCodes(t *testing.T) {
	for _, code := range []RFQRejectionCode{
		RFQRejectionInvalidJSON,
		RFQRejectionInvalidMessage,
		RFQRejectionInvalidRole,
		RFQRejectionUnauthorizedRole,
		RFQRejectionUnauthenticated,
		RFQRejectionAddressMismatch,
		RFQRejectionInvalidRFQ,
		RFQRejectionContradictoryLegs,
		RFQRejectionLegMetadataUnavailable,
		RFQRejectionInvalidAcceptance,
		RFQRejectionInvalidQuote,
		RFQRejectionInvalidSignature,
		RFQRejectionInvalidIdentity,
		RFQRejectionUnknownRFQ,
		RFQRejectionExpiredRFQ,
		RFQRejectionInvalidRFQState,
		RFQRejectionQuoteMismatch,
		RFQRejectionSubmissionWindowClosed,
		RFQRejectionServiceUnavailable,
		RFQRejectionPreExecutionBalanceReservationFailed,
		RFQRejectionBalanceValidationFailed,
		RFQRejectionAllowanceValidationFailed,
		RFQRejectionTradeSubmissionFailed,
		RFQRejectionRequestFailed,
	} {
		api := &clob.APIError{StatusCode: 400, Code: string(code)}
		if got := RFQRejectionCodeFromError(api); got != code {
			t.Errorf("%s classified as %s", code, got)
		}
	}
	nested := &clob.APIError{StatusCode: 400, Body: []byte(`{"error":{"code":"QUOTE_MISMATCH"}}`)}
	if RFQRejectionCodeFromError(nested) != RFQRejectionQuoteMismatch || RFQFailureReasonFromError(nested) != "" {
		t.Fatal("rejection mixed with execution outcome")
	}
	unknown := &clob.APIError{StatusCode: 400, Code: "FUTURE_CODE"}
	if RFQRejectionCodeFromError(unknown) != RFQRejectionRequestFailed || unknown.Code != "FUTURE_CODE" {
		t.Fatal("lost original code")
	}
	for _, err := range []error{nil, errors.New("local"), errors.Join(nested, ErrRemoteBuilderSigning), errors.Join(nested, ErrRFQResultUnknown)} {
		if RFQRejectionCodeFromError(err) != "" {
			t.Fatal("inferred rejection", err)
		}
	}
}
