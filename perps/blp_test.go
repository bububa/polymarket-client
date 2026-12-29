package perps

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBLPRoutes(t *testing.T) {
	testStage4Routes(t, []stage4Route{
		{
			name: "get enrollment", method: "GET", path: "/v1/blp/enrollment", private: true,
			response: `{"blp":true,"instruments":[{"instrument_id":0,"symbol":"BTC"}]}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *BLPEnrollment) error {
				return c.GetBLPEnrollment(ctx, out)
			}, func(out BLPEnrollment) bool {
				return out.BLP && len(out.Instruments) == 1 && out.Instruments[0].Symbol == "BTC"
			}),
		},
		{
			name: "unsubscribe instrument zero", method: "POST", path: "/v1/blp/enroll", private: true,
			body: `{"instrument_id":0,"active":false}`, response: `{"status":"ok"}`,
			call: func(t *testing.T, c *Client) {
				if err := c.SetBLPSubscription(t.Context(), &BLPSubscription{}); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "read liquidations", method: "GET", path: "/v1/blp/liquidations", private: true,
			query:    "cursor=9007199254740992&sort=asc&start_timestamp=5",
			response: `{"data":[{"liquidation_id":9007199254740993,"timestamp":6,"cross":false,"margin":"-5.01","trades":[{"trade_id":18,"instrument_id":0,"side":"long","quantity":"0.25","price":"85"}]}],"more":true}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *BLPLiquidationsPage) error {
				start, cursor := int64(5), uint64(9007199254740992)
				params := &BLPLiquidationsParams{
					AccountHistoryParams: AccountHistoryParams{StartTimestamp: &start},
					Cursor:               &cursor, Sort: SortAscending,
				}
				return c.GetBLPLiquidations(ctx, params, out)
			}, func(out BLPLiquidationsPage) bool {
				return out.More && out.Cursor != nil && *out.Cursor == 9007199254740993 &&
					len(out.Data) == 1 && out.Data[0].Margin == "-5.01" &&
					len(out.Data[0].Trades) == 1 && out.Data[0].Trades[0].Side == "long"
			}),
		},
	})
}

func TestBLPNotEnrolledPreservesHTTP404(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"status":"err","error":"not_found"}`)
	}))
	defer server.Close()
	client := New(Config{Host: server.URL, Credentials: stage4Credentials()})
	out := BLPEnrollment{BLP: true}
	err := client.GetBLPEnrollment(t.Context(), &out)
	api, ok := errors.AsType[*APIError](err)
	if !ok || api.StatusCode != http.StatusNotFound || !out.BLP {
		t.Fatalf("enrollment = %+v, %v", out, err)
	}
}

func TestBLPEnrollmentRequiresCompleteResponse(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{name: "empty object", body: `{}`},
		{name: "null instruments", body: `{"blp":true,"instruments":null}`},
		{name: "null instrument", body: `{"blp":true,"instruments":[null]}`},
		{name: "missing instrument identity", body: `{"blp":true,"instruments":[{"symbol":"BTC"}]}`},
		{name: "explicit false and empty", body: `{"blp":false,"instruments":[]}`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/blp/enrollment", true, "")
				return jsonTestResponse(http.StatusOK, tc.body), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			out := BLPEnrollment{BLP: true, Instruments: []BLPInstrument{{InstrumentID: 9, Symbol: "PRIOR"}}}
			err := c.GetBLPEnrollment(t.Context(), &out)
			if tc.valid {
				if err != nil || out.BLP || out.Instruments == nil || len(out.Instruments) != 0 {
					t.Fatalf("valid enrollment = %+v, %v", out, err)
				}
			} else if err == nil || !out.BLP || len(out.Instruments) != 1 || out.Instruments[0].InstrumentID != 9 {
				t.Fatalf("invalid enrollment changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestBLPLiquidationsRequireCompleteTradesBeforeAdvancing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, trades string }{
		{name: "null array", trades: `null`},
		{name: "null after valid trade", trades: `[{"trade_id":0,"instrument_id":0,"side":"long","quantity":"1","price":"1"},null]`},
		{name: "empty trade", trades: `[{}]`},
		{name: "missing trade price", trades: `[{"trade_id":0,"instrument_id":0,"side":"long","quantity":"1"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/blp/liquidations", true, "cursor=9")
				body := `{"data":[{"liquidation_id":10,"timestamp":0,"cross":false,"margin":"-1","trades":` + tc.trades + `}],"more":true}`
				return jsonTestResponse(http.StatusOK, body), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			prior := uint64(9)
			out := BLPLiquidationsPage{Data: []BLPLiquidation{{LiquidationID: prior}}, More: true, Cursor: &prior}
			err := c.GetBLPLiquidations(t.Context(), &BLPLiquidationsParams{Cursor: &prior}, &out)
			if err == nil || out.Cursor != &prior || !out.More || len(out.Data) != 1 || out.Data[0].LiquidationID != prior {
				t.Fatalf("invalid liquidation changed output: %+v, %v", out, err)
			}
		})
	}
}
