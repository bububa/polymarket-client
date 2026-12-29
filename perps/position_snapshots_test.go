package perps

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const positionCardValues = `"position_cycle_id":"6:1","side":"long","started_at":0,"as_of_at":100,"is_closed":false,` +
	`"size_after":"2","entry_price":"10","as_of_price":"10","pnl":"0","chart":{"candles":[],"markers":[]}`

func TestPositionSnapshotsRejectInvalidResults(t *testing.T) {
	t.Parallel()
	const card = `{` + positionCardValues + `,"pnl_percent":null,"leverage":null}`
	const active = `[{"instrument_id":0,"status":"not_found"},{"instrument_id":6,"status":"ok","snapshot":` + card + `}]`
	const history = `[{"instrument_id":0,"trade_id":"1","status":"not_found"}]`
	for _, tc := range []struct {
		name    string
		active  string
		history string
		horizon string
	}{
		{name: "missing active results", active: `[]`, history: history, horizon: `100`},
		{name: "missing history results", active: active, history: `[]`, horizon: `100`},
		{name: "missing horizon", active: active, history: history, horizon: `null`},
		{name: "negative horizon", active: active, history: history, horizon: `-1`},
		{
			name: "mismatched instrument", history: history, horizon: `100`,
			active: `[{"instrument_id":0,"status":"not_found"},{"instrument_id":7,"status":"ok","snapshot":` + card + `}]`,
		},
		{
			name: "out of order", history: history, horizon: `100`,
			active: `[{"instrument_id":6,"status":"not_found"},{"instrument_id":0,"status":"ok","snapshot":` + card + `}]`,
		},
		{
			name: "missing zero instrument ID", history: history, horizon: `100`,
			active: `[{"status":"not_found"},{"instrument_id":6,"status":"ok","snapshot":` + card + `}]`,
		},
		{
			name: "missing success snapshot", history: history, horizon: `100`,
			active: `[{"instrument_id":0,"status":"not_found"},{"instrument_id":6,"status":"ok"}]`,
		},
		{
			name: "unexpected snapshot on failure", history: history, horizon: `100`,
			active: `[{"instrument_id":0,"status":"not_found","snapshot":` + card + `},{"instrument_id":6,"status":"not_found"}]`,
		},
		{
			name: "wrong historical trade", active: active, horizon: `100`,
			history: `[{"instrument_id":0,"trade_id":"2","status":"not_found"}]`,
		},
		{
			name: "wrong historical instrument", active: active, horizon: `100`,
			history: `[{"instrument_id":6,"trade_id":"1","status":"not_found"}]`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkStage4Request(t, r, http.MethodPost, "/v1/info/position-snapshots", false, "")
				_, _ = fmt.Fprintf(w, `{"active":%s,"history":%s,"history_as_of_at":%s}`, tc.active, tc.history, tc.horizon)
			}))
			defer srv.Close()
			client := New(Config{Host: srv.URL})
			params := PositionSnapshotsParams{
				Address: testOwner, ActiveInstrumentIDs: []InstrumentID{0, 6},
				HistoryFills: []PositionSnapshotFill{{TradeID: "0001"}},
			}
			out := PositionSnapshots{HistoryAsOfAt: 99}
			if err := client.GetPositionSnapshots(t.Context(), &params, &out); err == nil ||
				out.HistoryAsOfAt != 99 || out.Active != nil || out.History != nil {
				t.Fatalf("invalid snapshots response changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestPositionSnapshotsRequireCompleteCard(t *testing.T) {
	t.Parallel()
	const card = `{` + positionCardValues + `,"pnl_percent":null,"leverage":null}`
	const candle = `{"position":0,"open":10,"high":10,"low":10,"close":10}`
	const marker = `{"position":0,"kind":"increase"}`
	for _, tc := range []struct {
		name, card string
		valid      bool
		points     int
	}{
		{name: "empty card", card: `{}`},
		{name: "missing close flag", card: strings.Replace(card, `"is_closed":false,`, "", 1)},
		{name: "null close flag", card: strings.Replace(card, `"is_closed":false`, `"is_closed":null`, 1)},
		{name: "missing PnL", card: strings.Replace(card, `"pnl":"0",`, "", 1)},
		{name: "missing nullable leverage", card: strings.Replace(card, `,"leverage":null`, "", 1)},
		{name: "missing nullable percentage", card: strings.Replace(card, `,"pnl_percent":null`, "", 1)},
		{name: "missing chart", card: strings.Replace(card, `"chart":{"candles":[],"markers":[]},`, "", 1)},
		{name: "null candles", card: strings.Replace(card, `"candles":[]`, `"candles":null`, 1)},
		{name: "missing markers", card: strings.Replace(card, `,"markers":[]`, "", 1)},
		{name: "missing candle coordinate", card: strings.Replace(card, `"candles":[]`, `"candles":[{"open":10,"high":10,"low":10,"close":10}]`, 1)},
		{name: "null marker", card: strings.Replace(card, `"markers":[]`, `"markers":[null]`, 1)},
		{name: "required zeroes, nullable values and empty arrays", card: card, valid: true},
		{
			name:   "nonempty chart with zero coordinates",
			card:   strings.Replace(card, `"candles":[],"markers":[]`, `"candles":[`+candle+`],"markers":[`+marker+`]`, 1),
			valid:  true,
			points: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodPost, "/v1/info/position-snapshots", false, "")
				body := `{"active":[{"instrument_id":6,"status":"ok","snapshot":` + tc.card + `}],"history":[],"history_as_of_at":100}`
				return jsonTestResponse(http.StatusOK, body), nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: transport}})
			params := PositionSnapshotsParams{Address: testOwner, ActiveInstrumentIDs: []InstrumentID{6}}
			out := PositionSnapshots{HistoryAsOfAt: 99}
			err := client.GetPositionSnapshots(t.Context(), &params, &out)
			if !tc.valid {
				if err == nil || out.HistoryAsOfAt != 99 || out.Active != nil || out.History != nil {
					t.Fatalf("incomplete card changed output: %+v, %v", out, err)
				}
				return
			}
			if err != nil || out.HistoryAsOfAt != 100 || len(out.Active) != 1 || out.Active[0].Snapshot == nil {
				t.Fatalf("valid card = %+v, %v", out, err)
			}
			got := out.Active[0].Snapshot
			if got.PositionCycleID != "6:1" || got.StartedAt != 0 || got.AsOfAt != 100 || got.IsClosed || got.PnL != "0" ||
				got.Leverage != nil || got.PnLPercent != nil || got.Chart.Candles == nil || got.Chart.Markers == nil {
				t.Fatalf("valid card lost its values: %+v", got)
			}
			if len(got.Chart.Candles) != tc.points || len(got.Chart.Markers) != tc.points {
				t.Fatalf("card chart point counts = %+v; want %d per series", got.Chart, tc.points)
			}
			if tc.points > 0 && (got.Chart.Candles[0] != (PositionSnapshotCandle{Open: 10, High: 10, Low: 10, Close: 10}) ||
				got.Chart.Markers[0] != (PositionSnapshotMarker{Kind: "increase"})) {
				t.Fatalf("valid chart points = %+v", got.Chart)
			}
		})
	}
}

func TestPositionSnapshotsHistoricalFillIdentity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		fill      PositionSnapshotFill
		duplicate bool
	}{
		{name: "same timestamp", fill: PositionSnapshotFill{TradeID: "1", Timestamp: 100}, duplicate: true},
		{name: "different timestamp", fill: PositionSnapshotFill{TradeID: "1", Timestamp: 101}, duplicate: true},
		{name: "padded trade ID", fill: PositionSnapshotFill{TradeID: "0001", Timestamp: 101}, duplicate: true},
		{name: "different instrument", fill: PositionSnapshotFill{InstrumentID: 6, TradeID: "0001", Timestamp: 101}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				if tc.duplicate {
					t.Error("duplicate historical fill reached the transport")
				}
				checkStage4Request(t, r, http.MethodPost, "/v1/info/position-snapshots", false, "")
				const body = `{"active":[],"history_as_of_at":200,"history":[` +
					`{"instrument_id":0,"trade_id":"1","status":"not_found"},` +
					`{"instrument_id":6,"trade_id":"1","status":"not_found"}]}`
				return jsonTestResponse(http.StatusOK, body), nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: transport}})
			params := PositionSnapshotsParams{Address: testOwner, HistoryFills: []PositionSnapshotFill{
				{TradeID: "1", Timestamp: 100}, tc.fill,
			}}
			out := PositionSnapshots{HistoryAsOfAt: 99}
			err := client.GetPositionSnapshots(t.Context(), &params, &out)
			if tc.duplicate {
				if err == nil || !strings.Contains(err.Error(), "duplicate historical fill") || out.HistoryAsOfAt != 99 {
					t.Fatalf("duplicate selection = %+v, %v", out, err)
				}
				return
			}
			if err != nil || len(out.History) != 2 || out.History[1].TradeID != "1" || out.History[1].InstrumentID != 6 {
				t.Fatalf("distinct historical fills = %+v, %v", out, err)
			}
		})
	}
}
