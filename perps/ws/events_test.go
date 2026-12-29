package ws

import (
	"fmt"
	"strings"
	"testing"
)

func TestMarketFramesRequireInstrumentIdentity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, channel, data string
		wantError           string
	}{
		{name: "BBO instrument zero", channel: "bbo::0", data: `{"iid":0,"bp":"10"}`},
		{name: "BBO missing instrument", channel: "bbo::0", data: `{"bp":"10"}`, wantError: "requires instrument id"},
		{name: "BBO wrong instrument", channel: "bbo::0", data: `{"iid":1,"bp":"10"}`, wantError: "does not match channel"},
		{name: "all tickers with zero", channel: "tickers::all", data: `[{"iid":1,"idx":"10"},{"iid":0,"idx":"9"}]`},
		{name: "all tickers missing instrument", channel: "tickers::all", data: `[{"iid":1},{"idx":"9"}]`, wantError: "requires instrument id"},
		{name: "single ticker wrong instrument", channel: "tickers::0", data: `{"iid":1,"idx":"9"}`, wantError: "does not match channel"},
		{name: "all statistics empty array", channel: "statistics::all", data: `[]`},
		{name: "all statistics null instrument", channel: "statistics::all", data: `[{"iid":null}]`, wantError: "requires instrument id"},
		{name: "all statistics null row", channel: "statistics::all", data: `[null]`, wantError: "null array element"},
		{name: "all statistics empty row", channel: "statistics::all", data: `[{ }]`, wantError: "empty object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			socket := newConnection(t.Context(), nil, 1, false)
			defer socket.cancel(nil)
			err := socket.dispatch(fmt.Appendf(nil, `{"ch":%q,"ts":10,"sq":20,"data":%s}`, tc.channel, tc.data))
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) || len(socket.events) != 0 {
					t.Fatalf("invalid market frame: err = %v, queued events = %d", err, len(socket.events))
				}
				return
			}
			if err != nil || len(socket.events) != 1 {
				t.Fatalf("valid market frame: err = %v, queued events = %d", err, len(socket.events))
			}
		})
	}
}

func TestPrivateFramesRequireCompleteRecoveryRecords(t *testing.T) {
	t.Parallel()
	const receipt = `{"earning_id":"earning","trade_id":0,"order_id":0,"instrument_id":0,` +
		`"trader":"0x1111111111111111111111111111111111111111","buy":false,"price":"1","quantity":"1",` +
		`"side":"maker","timestamp":0,"sequence":0,"notional":"1","fee_asset":"pUSD","fee":"0",` +
		`"builder_fee":"0","total_fee":"0","fee_rate":"0"}`
	const snapshot = `{"positions":[],"margin":{"total_account_value":"0","available_order_margin":"0",
		"total_initial_margin":"0","total_maintenance_margin":"0","total_position_value":"0"},
		"withdrawable":"0","in_liquidation":false,"fee_tier":0,"timestamp":0}`
	const fill = `{"tid":0,"oid":0,"iid":0,"side":"long","p":"1","qty":"1","ts":0}`
	const deposit = `{"hash":"fixture","asset":"pUSD","amount":"0","status":"pending"}`
	const adjustment = `{"type":"stock_split","position_delta":"7","future_field":null}`
	for _, tc := range []struct {
		name, channel, data string
		valid               bool
	}{
		{name: "empty portfolio", channel: "portfolio", data: `{}`},
		{name: "flat portfolio", channel: "portfolio", data: snapshot, valid: true},
		{name: "empty balance", channel: "balances", data: `{}`},
		{name: "missing asset", channel: "balances", data: `{"balance":"0","value":"0"}`},
		{name: "zero balance", channel: "balances", data: `{"asset":"pUSD","balance":"0","value":"0"}`, valid: true},
		{name: "null trade history row", channel: "trade-history", data: `[` + adjustment + `,null]`},
		{name: "empty trade history object", channel: "trade-history", data: `{}`},
		{name: "scalar trade history payload", channel: "trade-history", data: `true`},
		{name: "trade history batch", channel: "trade-history", data: `[` + adjustment + `]`, valid: true},
		{name: "single trade history record", channel: "trade-history", data: adjustment, valid: true},
		{name: "empty trade history batch", channel: "trade-history", data: `[]`, valid: true},
		{name: "missing order identity", channel: "orders", data: `{"status":"open"}`},
		{name: "missing order state", channel: "orders", data: `{"oid":0}`},
		{name: "short order update", channel: "orders", data: `{"oid":0,"status":"open"}`, valid: true},
		{name: "null fill after valid row", channel: "fills", data: `[` + fill + `,null]`},
		{name: "empty fill after valid row", channel: "fills", data: `[` + fill + `,{}]`},
		{name: "missing fill identity", channel: "fills", data: `[` + strings.Replace(fill, `"tid":0,`, "", 1) + `]`},
		{name: "explicit zero fill IDs", channel: "fills", data: `[` + fill + `]`, valid: true},
		{name: "incomplete funding", channel: "funding", data: `{}`},
		{name: "zero funding payment", channel: "funding",
			data: `{"id":0,"iid":0,"sz":"1","fr":"0","fund":"0","fua":"pUSD","ts":0}`, valid: true},
		{name: "null deposit alongside valid deposit", channel: "deposits", data: `[` + deposit + `,null]`},
		{name: "single deposit object", channel: "deposits", data: deposit, valid: true},
		{name: "empty deposit batch", channel: "deposits", data: `[]`, valid: true},
		{name: "null withdrawal", channel: "withdrawals", data: `[null]`},
		{name: "withdrawal without identity", channel: "withdrawals", data: `{"asset":"pUSD","amount":"0","status":"pending"}`},
		{name: "withdrawal before broadcast", channel: "withdrawals",
			data: `{"withdraw_id":0,"asset":"pUSD","amount":"0","status":"pending","hash":null}`, valid: true},
		{name: "withdrawal with hash only", channel: "withdrawals",
			data: `[{"asset":"pUSD","amount":"0","status":"confirmed","hash":"fixture"}]`, valid: true},
		{name: "incomplete backstop", channel: "backstop", data: `{}`},
		{name: "incomplete backstop position", channel: "backstop", data: `{"lid":0,"cross":false,"mgn":"0","pos":[null]}`},
		{name: "backstop with zero ID", channel: "backstop",
			data: `{"lid":0,"cross":false,"mgn":"0","pos":[{"tid":0,"iid":0,"side":"long","qty":"1","p":"1"}]}`, valid: true},
		{name: "incomplete TP/SL", channel: "tpsl::7", data: `{"oid":0}`},
		{name: "TP/SL with zero ID", channel: "tpsl::7", data: `{"oid":0,"st":"armed"}`, valid: true},
		{name: "null receipt", channel: "builderFills", data: `[` + receipt + `,null]`},
		{name: "missing receipt direction", channel: "builderFills", data: `[` + strings.Replace(receipt, `"buy":false,`, "", 1) + `]`},
		{name: "explicit zero and false", channel: "builderFills", data: `[` + receipt + `]`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			socket := newConnection(t.Context(), nil, 1, false)
			socket.secret = "test"
			defer socket.cancel(nil)
			err := socket.dispatch(fmt.Appendf(nil, `{"ch":%q,"ts":0,"sq":44,"data":%s}`, tc.channel, tc.data))
			if !tc.valid {
				if err == nil || len(socket.events) != 0 || len(socket.sequences) != 0 {
					t.Fatalf("incomplete frame: err = %v, queued events = %d, sequences = %v", err, len(socket.events), socket.sequences)
				}
				return
			}
			if err != nil || len(socket.events) != 1 {
				t.Fatalf("valid frame: err = %v, queued events = %d", err, len(socket.events))
			}
			switch event := (<-socket.events).(type) {
			case BalanceEvent:
				if event.Balance.Asset != "pUSD" || event.Balance.Balance != "0" || event.Balance.Value != "0" ||
					socket.sequences[tc.channel] != 44 {
					t.Fatalf("balance = %+v, sequence = %v", event, socket.sequences)
				}
			case TradeHistoryEvent:
				if string(event.Data) != tc.data || socket.sequences[tc.channel] != 44 {
					t.Fatalf("trade history = %s, sequence = %v", event.Data, socket.sequences)
				}
			case PortfolioEvent:
				if event.Portfolio.Positions == nil || event.Portfolio.InLiquidation || event.Portfolio.Withdrawable != "0" {
					t.Fatalf("flat portfolio = %+v", event)
				}
			case BuilderFillsEvent:
				if len(event.Earnings) != 1 || event.Earnings[0].EarningID != "earning" || event.Earnings[0].Buy ||
					event.Earnings[0].InstrumentID != 0 || event.Earnings[0].Sequence != 0 {
					t.Fatalf("builder fills = %+v", event)
				}
			case OrderEvent:
				if event.Order.OrderID != 0 || event.Order.Status != "open" {
					t.Fatalf("order = %+v", event)
				}
			case FillsEvent:
				if len(event.Fills) != 1 || event.Fills[0].TradeID != 0 || event.Fills[0].Quantity != "1" {
					t.Fatalf("fills = %+v", event)
				}
			case FundingEvent:
				if event.Payment.ID != 0 || event.Payment.Funding != "0" {
					t.Fatalf("funding = %+v", event)
				}
			case DepositsEvent:
				if event.Deposits == nil || (tc.data == deposit && (len(event.Deposits) != 1 || event.Deposits[0].Hash != "fixture")) {
					t.Fatalf("deposits = %+v", event)
				}
			case WithdrawalsEvent:
				if len(event.Withdrawals) != 1 || event.Withdrawals[0].Amount != "0" {
					t.Fatalf("withdrawals = %+v", event)
				}
			case BackstopEvent:
				if event.Backstop.Cross || len(event.Backstop.Positions) != 1 || event.Backstop.Positions[0].Quantity != "1" {
					t.Fatalf("backstop = %+v", event)
				}
			case TPSLEvent:
				if event.OrderID != 0 || event.Status != "armed" {
					t.Fatalf("TP/SL = %+v", event)
				}
			default:
				t.Fatalf("unexpected event %T", event)
			}
		})
	}
}

func TestTPSLSequenceMaySkip(t *testing.T) {
	t.Parallel()
	socket := newConnection(t.Context(), nil, 2, false)
	socket.secret = "test"
	defer socket.cancel(nil)
	for i, payload := range []string{
		`{"ch":"tpsl::12345","ts":1767225600002,"ets":1767225600000,"sq":1234567890,"data":{"oid":1234567890,"st":"armed"}}`,
		`{"ch":"tpsl::12345","ts":1767225660002,"ets":1767225660000,"sq":1234568012,"data":{"oid":1234567890,"st":"expired","reason":"triggered"}}`,
	} {
		if err := socket.dispatch([]byte(payload)); err != nil {
			t.Fatal(err)
		}
		if len(socket.events) != 1 {
			t.Fatalf("frame %d queued %d events", i, len(socket.events))
		}
		event := <-socket.events
		if _, ok := event.(TPSLEvent); !ok {
			t.Fatalf("frame %d produced %T instead of TPSLEvent", i, event)
		}
	}
}
