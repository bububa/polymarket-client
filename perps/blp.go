package perps

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

// BLPEnrollment describes the authenticated participant's instrument subscriptions.
type BLPEnrollment struct {
	BLP         bool            `json:"blp,omitempty"`
	Instruments []BLPInstrument `json:"instruments,omitempty"`
}

// BLPInstrument identifies an instrument to which the participant is subscribed.
type BLPInstrument struct {
	InstrumentID InstrumentID `json:"instrument_id,omitempty"`
	Symbol       string       `json:"symbol,omitempty"`
}

// BLPSubscription sets the desired backstop subscription for one instrument.
type BLPSubscription struct {
	InstrumentID InstrumentID
	Active       bool
}

// BLPLiquidationsParams selects an account's received liquidations. Use the
// last liquidation ID as Cursor and keep the same sort and bounds on each page.
type BLPLiquidationsParams struct {
	AccountHistoryParams
	Cursor *uint64
	Sort   SortDirection
}

// BLPLiquidation is one absorption recorded for a BLP participant.
type BLPLiquidation struct {
	LiquidationID uint64                `json:"liquidation_id,omitempty"`
	Timestamp     int64                 `json:"timestamp,omitempty"`
	Cross         bool                  `json:"cross,omitempty"`
	Margin        string                `json:"margin,omitempty"`
	Trades        []BLPLiquidationTrade `json:"trades,omitempty"`
}

// BLPLiquidationTrade is a booked trade for a position absorbed by the BLP.
type BLPLiquidationTrade struct {
	TradeID      uint64       `json:"trade_id,omitempty"`
	InstrumentID InstrumentID `json:"instrument_id,omitempty"`
	Side         TradeSide    `json:"side,omitempty"`
	Quantity     string       `json:"quantity,omitempty"`
	Price        string       `json:"price,omitempty"`
}

// BLPLiquidationsPage contains one page and the numeric continuation, when present.
type BLPLiquidationsPage struct {
	Data   []BLPLiquidation `json:"data,omitempty"`
	More   bool             `json:"more,omitempty"`
	Cursor *uint64          `json:"-"`
}

// GetBLPEnrollment reads subscriptions. An account outside the program receives HTTP 404.
func (c *Client) GetBLPEnrollment(ctx context.Context, out *BLPEnrollment) error {
	return credentialRequest(ctx, c, http.MethodGet, "/v1/blp/enrollment", nil, nil, out)
}

// SetBLPSubscription subscribes or unsubscribes a participant. Subscribing sets
// and locks leverage at 3x; unsubscribing unlocks leverage without changing it.
func (c *Client) SetBLPSubscription(ctx context.Context, params *BLPSubscription) error {
	if params == nil {
		return errors.New("perps: BLP subscription params are required")
	}
	body := struct {
		InstrumentID *InstrumentID `json:"instrument_id,omitempty"`
		Active       *bool         `json:"active,omitempty"`
	}{InstrumentID: &params.InstrumentID, Active: &params.Active}
	return credentialWrite(ctx, c, "/v1/blp/enroll", &body)
}

// GetBLPLiquidations reads one page of the participant's liquidation history.
func (c *Client) GetBLPLiquidations(ctx context.Context, params *BLPLiquidationsParams, out *BLPLiquidationsPage) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if params != nil {
		var err error
		q, err = params.AccountHistoryParams.query()
		if err != nil {
			return err
		}
		if params.Sort != "" && params.Sort != SortAscending && params.Sort != SortDescending {
			return errors.New("perps: invalid BLP liquidation sort direction")
		}
		setOptionalQuery(q, "sort", string(params.Sort))
		if params.Cursor != nil {
			q.Set("cursor", strconv.FormatUint(*params.Cursor, 10))
		}
	}
	type liquidationRow struct {
		BLPLiquidation
		ID *uint64 `json:"liquidation_id,omitempty"`
	}
	var result historyResponse[liquidationRow]
	if err := credentialRequest(ctx, c, http.MethodGet, "/v1/blp/liquidations", q, nil, &result); err != nil {
		return err
	}
	if result.Data == nil || result.More == nil {
		return errors.New("perps: BLP liquidations response requires data and more")
	}
	page := BLPLiquidationsPage{Data: make([]BLPLiquidation, len(result.Data)), More: *result.More}
	for i, row := range result.Data {
		if row.ID == nil {
			return errors.New("perps: BLP liquidation is missing its ID")
		}
		page.Data[i] = row.BLPLiquidation
		page.Data[i].LiquidationID = *row.ID
	}
	if page.More {
		if len(page.Data) == 0 {
			return errors.New("perps: BLP liquidations response has no continuation")
		}
		cursor := page.Data[len(page.Data)-1].LiquidationID
		if params != nil && params.Cursor != nil && *params.Cursor == cursor {
			return errors.New("perps: BLP liquidations cursor did not advance")
		}
		page.Cursor = &cursor
	}
	*out = page
	return nil
}
