package perps

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestGetTWAPsRequiresCompleteRuns(t *testing.T) {
	t.Parallel()
	const complete = `{"twid":7,"iid":0,"buy":false,"qty":"10","fill":"0","dur":300000,"ivl":30000,
		"rnd":false,"slip_bps":0,"min_px":"0","max_px":"0","ro":false,"st":"running","slices":0,"slice_count":10,
		"sts":0,"ets":300000,"cts":0,"avg_px":null}`
	for _, tc := range []struct {
		name, body string
		valid      bool
		count      int
	}{
		{name: "status only", body: `[{"st":"running"}]`},
		{name: "zero ID", body: `[` + strings.Replace(complete, `"twid":7`, `"twid":0`, 1) + `]`},
		{name: "null side", body: `[` + strings.Replace(complete, `"buy":false`, `"buy":null`, 1) + `]`},
		{name: "empty", body: `[]`, valid: true},
		{name: "explicit zero and false values", body: `[` + complete + `]`, valid: true, count: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/account/twaps", true, "")
				return jsonTestResponse(http.StatusOK, tc.body), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			rows, err := c.GetTWAPs(t.Context())
			if !tc.valid {
				if err == nil || rows != nil {
					t.Fatalf("invalid TWAPs = %+v, %v", rows, err)
				}
				return
			}
			if err != nil || rows == nil || len(rows) != tc.count {
				t.Fatalf("valid TWAPs = %+v, %v", rows, err)
			}
			if tc.count == 1 && (rows[0].ID != 7 || rows[0].InstrumentID != 0 || rows[0].Buy || rows[0].AveragePrice != nil) {
				t.Fatalf("decoded TWAP = %+v", rows[0])
			}
		})
	}
}

func TestTWAPControlsUseOfficialHTTPWire(t *testing.T) {
	signer, err := ParsePrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, method, operation string
		args                    map[string]any
		command                 TradeCommand
	}{
		{"pause", http.MethodPatch, "controlTwap", map[string]any{"twid": float64(7), "act": "pause"}, &ControlTWAP{ID: 7, Action: TWAPPause}},
		{"resume", http.MethodPatch, "controlTwap", map[string]any{"twid": float64(7), "act": "resume"}, &ControlTWAP{ID: 7, Action: TWAPResume}},
		{"cancel", http.MethodDelete, "cancelTwap", map[string]any{"twid": float64(7)}, &CancelTWAP{ID: 7}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkStage4Request(t, r, tt.method, "/v1/trade/twaps", false, "")
				var body signedTradeBody
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Operation.Type != tt.operation ||
					!reflect.DeepEqual(body.Operation.Args, tt.args) || body.Signature == "" {
					t.Errorf("unexpected signed request: %+v, %v", body, err)
				}
				_, _ = w.Write([]byte(`{"status":"ok","arts":4,"ref":"g-twap"}`))
			}))
			defer srv.Close()
			c := New(Config{Host: srv.URL})
			trade, err := PrepareTrade(t.Context(), tt.command, &TradeOptions{Signer: signer})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := trade.WebSocketPayload(); err == nil {
				t.Fatal("HTTP-only TWAP was accepted by the WebSocket transport")
			}
			var out TradeReceipt
			if err := c.SubmitTrade(t.Context(), trade, &out); err != nil ||
				len(out.Results) != 1 || out.Results[0].Ref != "g-twap" {
				t.Fatalf("TWAP receipt = %+v, %v", out, err)
			}
		})
	}
}
