package perps

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
)

// PublicAccountSeriesParams selects a public account's chart window.
type PublicAccountSeriesParams struct {
	Address string
	AccountSeriesParams
}

// GetPublicEquity reads an anonymous page of historical equity samples.
func (c *Client) GetPublicEquity(ctx context.Context, params *PublicAccountSeriesParams, out *HistoryPage[AccountSeriesPoint]) error {
	if out == nil {
		return ErrNilOutput
	}
	q, err := params.query()
	if err != nil {
		return err
	}
	return getHistory(ctx, c, "equity", q, out)
}

// GetPublicPnL reads an anonymous page of realized net PnL buckets.
func (c *Client) GetPublicPnL(ctx context.Context, params *PublicAccountSeriesParams, out *HistoryPage[AccountSeriesPoint]) error {
	if out == nil {
		return ErrNilOutput
	}
	q, err := params.query()
	if err != nil {
		return err
	}
	switch params.Interval {
	case Kline1h, Kline4h, Kline1d, Kline1w:
		return getHistory(ctx, c, "pnl", q, out)
	default:
		return errors.New("perps: invalid PnL interval")
	}
}

// TotalPnLPoint records total account PnL at a timestamp. A nil value denotes
// an unavailable bucket, such as one without sufficient capital history.
type TotalPnLPoint struct {
	Timestamp int64
	Value     *string
}

// UnmarshalJSON decodes [timestamp, value] and preserves null values.
func (p *TotalPnLPoint) UnmarshalJSON(data []byte) error {
	var row []json.RawMessage
	if err := json.Unmarshal(data, &row); err != nil {
		return err
	}
	if len(row) != 2 {
		return errors.New("perps: total PnL point requires a timestamp and value")
	}
	var ts *int64
	if err := json.Unmarshal(row[0], &ts); err != nil {
		return err
	}
	if ts == nil {
		return errors.New("perps: missing total PnL timestamp")
	}
	var value *string
	if err := json.Unmarshal(row[1], &value); err != nil {
		return err
	}
	*p = TotalPnLPoint{Timestamp: *ts, Value: value}
	return nil
}

// MarshalJSON encodes a total PnL point as [timestamp, value].
func (p TotalPnLPoint) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]any{p.Timestamp, p.Value})
}

// GetPublicTotalPnL reads the v2 lifetime PnL series: equity (including unrealized
// PnL) minus cumulative net capital contributions. Unavailable values remain nil.
func (c *Client) GetPublicTotalPnL(ctx context.Context, params *PublicAccountSeriesParams, out *HistoryPage[TotalPnLPoint]) error {
	if out == nil {
		return ErrNilOutput
	}
	q, err := params.query()
	if err != nil {
		return err
	}
	var page historyResponse[TotalPnLPoint]
	if err := requestInto(ctx, c.http, http.MethodGet, "/v2/info/pnl", q, nil, nil, &page); err != nil {
		return err
	}
	if page.Data == nil || page.More == nil {
		return errors.New("perps: total PnL response requires data and more")
	}
	*out = HistoryPage[TotalPnLPoint]{Data: page.Data, More: *page.More, Cursor: page.Cursor}
	return nil
}

func (p *PublicAccountSeriesParams) query() (url.Values, error) {
	if p == nil || !validAddress(p.Address) || !p.Interval.Valid() {
		return nil, errors.New("perps: public account series requires a valid address and interval")
	}
	q, err := (&AccountHistoryParams{StartTimestamp: &p.StartTimestamp, EndTimestamp: p.EndTimestamp}).query()
	if err != nil {
		return nil, err
	}
	q.Set("address", p.Address)
	q.Set("interval", string(p.Interval))
	return q, nil
}
