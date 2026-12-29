// Package wire validates response fields shared by the Perps transports.
package wire

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/bububa/polymarket-client/shared"
)

// DecodePortfolio checks that the venue sent a snapshot before decoding it.
func DecodePortfolio(data json.RawMessage, out any) error {
	var fields struct {
		Positions    shared.Slice[json.RawMessage] `json:"positions,omitempty"`
		Margin       json.RawMessage               `json:"margin,omitempty"`
		Withdrawable string                        `json:"withdrawable,omitempty"`
		Liquidation  *bool                         `json:"in_liquidation,omitempty"`
		FeeTier      *uint32                       `json:"fee_tier,omitempty"`
		Timestamp    *int64                        `json:"timestamp,omitempty"`
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields.Positions == nil || fields.Withdrawable == "" || fields.Liquidation == nil ||
		fields.FeeTier == nil || fields.Timestamp == nil {
		return errors.New("perps: incomplete portfolio snapshot")
	}
	if err := RequireFields(fields.Margin, "total_account_value", "available_order_margin", "total_initial_margin",
		"total_maintenance_margin", "total_position_value"); err != nil {
		return fmt.Errorf("perps: incomplete portfolio margin: %w", err)
	}
	for i, position := range fields.Positions {
		// Use only the fields needed to identify a position and its size.
		// Other fields may be unavailable on snapshots with partial coverage.
		if err := RequireFields(position, "instrument_id", "size"); err != nil {
			return fmt.Errorf("perps: incomplete portfolio position at index %d: %w", i, err)
		}
	}
	return json.Unmarshal(data, out)
}

// DecodeBuilderEarnings decodes a batch only if every receipt is complete.
func DecodeBuilderEarnings[T any](rows []json.RawMessage) ([]T, error) {
	return DecodeRows[T](rows, "builder earning", "earning_id", "trade_id", "order_id", "instrument_id", "trader",
		"buy", "price", "quantity", "side", "timestamp", "sequence", "notional",
		"fee_asset", "fee", "builder_fee", "total_fee", "fee_rate")
}

// DecodeRows validates each record before making any of the batch available.
func DecodeRows[T any](rows []json.RawMessage, kind string, required ...string) ([]T, error) {
	values := make([]T, len(rows))
	for i, row := range rows {
		if err := RequireFields(row, required...); err != nil {
			return nil, fmt.Errorf("perps: incomplete %s at index %d: %w", kind, i, err)
		}
		if err := json.Unmarshal(row, &values[i]); err != nil {
			return nil, fmt.Errorf("perps: decode %s at index %d: %w", kind, i, err)
		}
	}
	return values, nil
}

// ValidateTradeHistoryRows checks the record shape without interpreting fields
// that vary between fills, corporate actions and other adjustments.
func ValidateTradeHistoryRows(rows []json.RawMessage) error {
	for i, row := range rows {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(row, &fields); err != nil {
			return fmt.Errorf("perps: decode trade history record at index %d: %w", i, err)
		}
		if len(fields) == 0 {
			return fmt.Errorf("perps: missing trade history record at index %d", i)
		}
	}
	return nil
}

// RequireFields checks presence without treating numeric zero or false as missing.
func RequireFields(data json.RawMessage, names ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for _, name := range names {
		value := bytes.TrimSpace(fields[name])
		if len(value) == 0 || bytes.Equal(value, []byte("null")) || bytes.Equal(value, []byte(`""`)) {
			return fmt.Errorf("missing %s", name)
		}
	}
	return nil
}
