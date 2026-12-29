package perps

import (
	"encoding/json"
	"testing"
)

func TestJSONOmission(t *testing.T) {
	zero := int64(0)
	tests := []struct {
		name    string
		value   any
		absent  []string
		present map[string]string
	}{
		{
			name:    "instrument omits null and zero fields",
			value:   Instrument{RiskTiers: []RiskTier{}, OpensAt: &zero},
			absent:  []string{"display_symbol", "post_only", "settlement", "ui_live_time", "instrument_id", "isolated_only", "risk_tiers"},
			present: map[string]string{"opens_at": "0"},
		},
		{
			name:   "ticker missing timestamp",
			value:  Ticker{},
			absent: []string{"timestamp", "long_count", "short_count"},
		},
		{
			name:    "ticker nonzero timestamp",
			value:   Ticker{Timestamp: 100},
			present: map[string]string{"timestamp": "100"},
		},
		{
			name:   "optional credentials expiry",
			value:  Credentials{},
			absent: []string{"expiry"},
		},
		{
			name:    "order omits false booleans",
			value:   Order{ReduceOnly: true},
			absent:  []string{"client_order_id", "tpsl", "builder", "instrument_id", "buy", "post_only"},
			present: map[string]string{"ro": "true"},
		},
		{
			name:    "snapshot selection preserves instrument zero",
			value:   PositionSnapshotsParams{ActiveInstrumentIDs: []InstrumentID{0}, Authenticated: true},
			absent:  []string{"history_fills", "Authenticated"},
			present: map[string]string{"active_instrument_ids": "[0]"},
		},
		{
			name:   "snapshot response omits private nulls and zero chart",
			value:  PositionCardSnapshot{},
			absent: []string{"pnl_percent", "leverage", "chart"},
		},
		{
			name:   "empty page omits array and flags",
			value:  FillsPage{Data: []AccountFill{}},
			absent: []string{"cursor", "data", "more"},
		},
		{
			name:    "signed request sends explicit zero salt",
			value:   proxyRequest{Salt: new(uint32)},
			present: map[string]string{"salt": "0"},
		},
		{
			name:   "transfer label is optional",
			value:  InternalTransfer{},
			absent: []string{"label"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoded, err := json.Marshal(tt.value)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatal(err)
			}
			for _, key := range tt.absent {
				if _, exists := fields[key]; exists {
					t.Errorf("%s should be omitted: %s", key, encoded)
				}
			}
			for key, want := range tt.present {
				if got := string(fields[key]); got != want {
					t.Errorf("%s = %q, want %q", key, got, want)
				}
			}
		})
	}
}
