package perps

import (
	"context"
	"errors"
	"net/http"
	"strconv"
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
	if params.Authenticated {
		return credentialRequest(ctx, c, http.MethodPost, path, nil, body, out)
	}
	return requestInto(ctx, c.http, http.MethodPost, path, nil, body, nil, out)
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
	fills := make(map[PositionSnapshotFill]struct{}, len(p.HistoryFills))
	for _, fill := range p.HistoryFills {
		id, err := strconv.ParseUint(fill.TradeID, 10, 64)
		if err != nil || len(fill.TradeID) > 20 || fill.Timestamp < 0 || fill.Timestamp > 18446744073709 {
			return errors.New("perps: invalid historical fill selection")
		}
		fill.TradeID = strconv.FormatUint(id, 10)
		if _, exists := fills[fill]; exists {
			return errors.New("perps: duplicate historical fill")
		}
		fills[fill] = struct{}{}
	}
	return nil
}
