package perps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/bububa/polymarket-client/shared"
)

// PositionSnapshotsParams selects active instruments and historical fill keys.
type PositionSnapshotsParams struct {
	Address             string                 `json:"address,omitempty"`
	ActiveInstrumentIDs []InstrumentID         `json:"active_instrument_ids,omitempty"`
	HistoryFills        []PositionSnapshotFill `json:"history_fills,omitempty"`
	// Authenticated allows owner-only fields when the credentials belong to Address.
	Authenticated bool `json:"-"`
}

// PositionSnapshotFill identifies a historical fill from the public fills API.
type PositionSnapshotFill struct {
	InstrumentID InstrumentID `json:"instrument_id,omitempty"`
	TradeID      string       `json:"trade_id,omitempty"`
	Timestamp    int64        `json:"timestamp,omitempty"`
}

// PositionSnapshots contains results in the order of the supplied selections.
type PositionSnapshots struct {
	HistoryAsOfAt int64                    `json:"history_as_of_at,omitempty"`
	Active        []PositionSnapshotResult `json:"active,omitempty"`
	History       []PositionSnapshotResult `json:"history,omitempty"`
}

// PositionSnapshotResult has a snapshot only when Status is "ok".
type PositionSnapshotResult struct {
	InstrumentID InstrumentID          `json:"instrument_id,omitempty"`
	TradeID      string                `json:"trade_id,omitempty"`
	Status       string                `json:"status,omitempty"`
	Snapshot     *PositionCardSnapshot `json:"snapshot,omitempty"`
}

// PositionCardSnapshot contains position valuation and chart data for sharing.
type PositionCardSnapshot struct {
	PositionCycleID string                `json:"position_cycle_id,omitempty"`
	Side            TradeSide             `json:"side,omitempty"`
	StartedAt       int64                 `json:"started_at,omitempty"`
	AsOfAt          int64                 `json:"as_of_at,omitempty"`
	IsClosed        bool                  `json:"is_closed,omitempty"`
	SizeAfter       string                `json:"size_after,omitempty"`
	EntryPrice      string                `json:"entry_price,omitempty"`
	AsOfPrice       string                `json:"as_of_price,omitempty"`
	PnL             string                `json:"pnl,omitempty"`
	PnLPercent      *string               `json:"pnl_percent,omitempty"`
	Leverage        *uint32               `json:"leverage,omitempty"`
	Chart           PositionSnapshotChart `json:"chart,omitzero"`
}

// PositionSnapshotChart contains normalized positions of candles and markers.
type PositionSnapshotChart struct {
	Candles []PositionSnapshotCandle `json:"candles,omitempty"`
	Markers []PositionSnapshotMarker `json:"markers,omitempty"`
}

// PositionSnapshotCandle is an OHLC point at a normalized chart position.
type PositionSnapshotCandle struct {
	Position float64 `json:"position,omitempty"`
	Open     float64 `json:"open,omitempty"`
	High     float64 `json:"high,omitempty"`
	Low      float64 `json:"low,omitempty"`
	Close    float64 `json:"close,omitempty"`
}

// PositionSnapshotMarker marks an increase or decrease along the chart.
type PositionSnapshotMarker struct {
	Position float64 `json:"position,omitempty"`
	Kind     string  `json:"kind,omitempty"`
}

// GetPositionSnapshots retrieves position share cards. By default the request
// is anonymous, even if the client has credentials.
func (c *Client) GetPositionSnapshots(ctx context.Context, params *PositionSnapshotsParams, out *PositionSnapshots) error {
	if out == nil {
		return ErrNilOutput
	}
	if err := params.validate(); err != nil {
		return err
	}
	const path = "/v1/info/position-snapshots"
	body := params.requestBody()
	var response positionSnapshotsResponse
	var err error
	if params.Authenticated {
		err = credentialRequest(ctx, c, http.MethodPost, path, nil, body, &response)
	} else {
		err = requestInto(ctx, c.http, http.MethodPost, path, nil, body, nil, &response)
	}
	if err != nil {
		return err
	}
	return response.decode(params, out)
}

type positionSnapshotResultRow struct {
	PositionSnapshotResult
	InstrumentID *InstrumentID             `json:"instrument_id,omitempty"`
	Snapshot     *positionCardSnapshotWire `json:"snapshot,omitempty"`
}

type positionSnapshotsResponse struct {
	HistoryAsOfAt *int64                                  `json:"history_as_of_at,omitempty"`
	Active        shared.Slice[positionSnapshotResultRow] `json:"active,omitempty"`
	History       shared.Slice[positionSnapshotResultRow] `json:"history,omitempty"`
}

func (r *positionSnapshotsResponse) decode(params *PositionSnapshotsParams, out *PositionSnapshots) error {
	if r.HistoryAsOfAt == nil || *r.HistoryAsOfAt < 0 || r.Active == nil || r.History == nil {
		return errors.New("perps: position snapshots response requires active, history and a valid history horizon")
	}
	if len(r.Active) != len(params.ActiveInstrumentIDs) || len(r.History) != len(params.HistoryFills) {
		return errors.New("perps: position snapshots result count does not match the request")
	}
	active := make([]PositionSnapshotResult, len(r.Active))
	for i, row := range r.Active {
		result, ok := row.match(params.ActiveInstrumentIDs[i], "")
		if !ok {
			return fmt.Errorf("perps: invalid active position snapshot result at index %d", i)
		}
		active[i] = result
	}
	history := make([]PositionSnapshotResult, len(r.History))
	for i, row := range r.History {
		fill := params.HistoryFills[i]
		// The gateway returns the trade ID without leading zeroes.
		id, _ := strconv.ParseUint(fill.TradeID, 10, 64) // Validated before the request.
		result, ok := row.match(fill.InstrumentID, strconv.FormatUint(id, 10))
		if !ok {
			return fmt.Errorf("perps: invalid historical position snapshot result at index %d", i)
		}
		history[i] = result
	}
	*out = PositionSnapshots{HistoryAsOfAt: *r.HistoryAsOfAt, Active: active, History: history}
	return nil
}

func (r *positionSnapshotResultRow) match(instrumentID InstrumentID, tradeID string) (PositionSnapshotResult, bool) {
	if r.InstrumentID == nil || *r.InstrumentID != instrumentID || r.TradeID != tradeID {
		return PositionSnapshotResult{}, false
	}
	if r.Status == "" || (r.Status == "ok") != (r.Snapshot != nil) {
		return PositionSnapshotResult{}, false
	}
	result := r.PositionSnapshotResult
	result.InstrumentID = *r.InstrumentID
	if r.Snapshot != nil {
		result.Snapshot = &r.Snapshot.PositionCardSnapshot
	}
	return result, true
}

// Validate the wire response without changing how callers encode or decode the public types.
type positionCardSnapshotWire struct{ PositionCardSnapshot }

func (r *positionCardSnapshotWire) UnmarshalJSON(data []byte) error {
	var wire struct {
		PositionCardSnapshot
		StartedAt  *int64                     `json:"started_at,omitempty"`
		AsOfAt     *int64                     `json:"as_of_at,omitempty"`
		IsClosed   *bool                      `json:"is_closed,omitempty"`
		PnLPercent json.RawMessage            `json:"pnl_percent,omitempty"`
		Leverage   json.RawMessage            `json:"leverage,omitempty"`
		Chart      *positionSnapshotChartWire `json:"chart,omitempty"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	card := wire.PositionCardSnapshot
	hasValuation := card.PositionCycleID != "" && card.Side != "" && card.SizeAfter != "" &&
		card.EntryPrice != "" && card.AsOfPrice != "" && card.PnL != ""
	hasTiming := wire.StartedAt != nil && wire.AsOfAt != nil && wire.IsClosed != nil
	hasNullableFields := wire.PnLPercent != nil && wire.Leverage != nil
	if !hasValuation || !hasTiming || !hasNullableFields || wire.Chart == nil {
		return errors.New("perps: incomplete position card snapshot")
	}
	if err := json.Unmarshal(wire.PnLPercent, &card.PnLPercent); err != nil {
		return fmt.Errorf("perps: invalid position card pnl_percent: %w", err)
	}
	if err := json.Unmarshal(wire.Leverage, &card.Leverage); err != nil {
		return fmt.Errorf("perps: invalid position card leverage: %w", err)
	}
	card.StartedAt = *wire.StartedAt
	card.AsOfAt = *wire.AsOfAt
	card.IsClosed = *wire.IsClosed
	card.Chart = wire.Chart.PositionSnapshotChart
	r.PositionCardSnapshot = card
	return nil
}

type positionSnapshotChartWire struct{ PositionSnapshotChart }

func (r *positionSnapshotChartWire) UnmarshalJSON(data []byte) error {
	var wire struct {
		Candles shared.Slice[struct {
			Position *float64 `json:"position,omitempty"`
			Open     *float64 `json:"open,omitempty"`
			High     *float64 `json:"high,omitempty"`
			Low      *float64 `json:"low,omitempty"`
			Close    *float64 `json:"close,omitempty"`
		}] `json:"candles,omitempty"`
		Markers shared.Slice[struct {
			Position *float64 `json:"position,omitempty"`
			Kind     string   `json:"kind,omitempty"`
		}] `json:"markers,omitempty"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if wire.Candles == nil || wire.Markers == nil {
		return errors.New("perps: position snapshot chart requires candles and markers")
	}
	candles := make([]PositionSnapshotCandle, len(wire.Candles))
	for i, candle := range wire.Candles {
		hasOHLC := candle.Open != nil && candle.High != nil && candle.Low != nil && candle.Close != nil
		if candle.Position == nil || !hasOHLC {
			return fmt.Errorf("perps: incomplete position snapshot candle at index %d", i)
		}
		candles[i] = PositionSnapshotCandle{
			Position: *candle.Position, Open: *candle.Open, High: *candle.High, Low: *candle.Low, Close: *candle.Close,
		}
	}
	markers := make([]PositionSnapshotMarker, len(wire.Markers))
	for i, marker := range wire.Markers {
		if marker.Position == nil || marker.Kind == "" {
			return fmt.Errorf("perps: incomplete position snapshot marker at index %d", i)
		}
		markers[i] = PositionSnapshotMarker{Position: *marker.Position, Kind: marker.Kind}
	}
	r.PositionSnapshotChart = PositionSnapshotChart{Candles: candles, Markers: markers}
	return nil
}

type positionSnapshotFillRequest struct {
	InstrumentID *InstrumentID `json:"instrument_id,omitempty"`
	TradeID      string        `json:"trade_id,omitempty"`
	Timestamp    *int64        `json:"timestamp,omitempty"`
}

type positionSnapshotsRequest struct {
	Address             string                        `json:"address,omitempty"`
	ActiveInstrumentIDs []InstrumentID                `json:"active_instrument_ids,omitempty"`
	HistoryFills        []positionSnapshotFillRequest `json:"history_fills,omitempty"`
}

// The wire request requires instrument ID and timestamp to be present even
// when they are zero. The public structs still omit zero values when marshaled.
func (p *PositionSnapshotsParams) requestBody() positionSnapshotsRequest {
	body := positionSnapshotsRequest{Address: p.Address, ActiveInstrumentIDs: p.ActiveInstrumentIDs}
	if len(p.HistoryFills) > 0 {
		body.HistoryFills = make([]positionSnapshotFillRequest, 0, len(p.HistoryFills))
		for _, fill := range p.HistoryFills {
			body.HistoryFills = append(body.HistoryFills, positionSnapshotFillRequest{
				InstrumentID: &fill.InstrumentID, TradeID: fill.TradeID, Timestamp: &fill.Timestamp,
			})
		}
	}
	return body
}

func (p *PositionSnapshotsParams) validate() error {
	if p == nil || !validAddress(p.Address) {
		return errors.New("perps: valid position snapshots account address is required")
	}
	if len(p.ActiveInstrumentIDs) > 20 || len(p.HistoryFills) > 4 ||
		len(p.ActiveInstrumentIDs)+len(p.HistoryFills) == 0 {
		return errors.New("perps: select up to 20 active instruments and 4 historical fills")
	}
	instruments := make(map[InstrumentID]struct{}, len(p.ActiveInstrumentIDs))
	for _, id := range p.ActiveInstrumentIDs {
		if _, exists := instruments[id]; exists {
			return errors.New("perps: duplicate active instrument")
		}
		instruments[id] = struct{}{}
	}
	type fillIdentity struct {
		instrumentID InstrumentID
		tradeID      uint64
	}
	fills := make(map[fillIdentity]struct{}, len(p.HistoryFills))
	for _, fill := range p.HistoryFills {
		id, err := strconv.ParseUint(fill.TradeID, 10, 64)
		if err != nil || len(fill.TradeID) > 20 || fill.Timestamp < 0 || fill.Timestamp > 18446744073709 {
			return errors.New("perps: invalid historical fill selection")
		}
		key := fillIdentity{instrumentID: fill.InstrumentID, tradeID: id}
		if _, exists := fills[key]; exists {
			return errors.New("perps: duplicate historical fill")
		}
		fills[key] = struct{}{}
	}
	return nil
}
