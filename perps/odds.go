package perps

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"

	"github.com/bububa/polymarket-client/shared"
)

// OddsReferencesParams filters references by both instrument and side.
type OddsReferencesParams struct {
	InstrumentID InstrumentID
	IsBuy        bool
}

// OddsMarket identifies a market and whether its odds capacity is full.
type OddsMarket struct {
	InstrumentID InstrumentID `json:"instrument_id,omitempty"`
	Full         bool         `json:"full,omitempty"`
}

// OddsReferences contains the available references and market capacity summaries.
type OddsReferences struct {
	References []json.RawMessage `json:"references,omitempty"`
	Markets    []OddsMarket      `json:"markets,omitempty"`
}

// GetOddsReferences reads the public odds catalog. A nil filter lists all
// references. Availability of this endpoint does not imply placement is enabled.
func (c *Client) GetOddsReferences(ctx context.Context, params *OddsReferencesParams, out *OddsReferences) error {
	if out == nil {
		return ErrNilOutput
	}
	q := make(url.Values)
	if params != nil {
		setInstrumentID(q, params.InstrumentID)
		q.Set("is_buy", strconv.FormatBool(params.IsBuy))
	}
	var response struct {
		OddsReferences
		References shared.Slice[json.RawMessage] `json:"references,omitempty"`
		Markets    shared.Slice[OddsMarket]      `json:"markets,omitempty"`
	}
	if err := getInto(ctx, c, "odds-references", q, &response); err != nil {
		return err
	}
	response.OddsReferences.References = response.References
	response.OddsReferences.Markets = response.Markets
	*out = response.OddsReferences
	return nil
}

// GetOddsOrders reads the authenticated account's odds orders using optional
// gateway-defined query parameters.
func (c *Client) GetOddsOrders(ctx context.Context, query url.Values, out *json.RawMessage) error {
	return accountGet(ctx, c, "odds-orders", query, out)
}

// GetOddsOrderHistory reads the authenticated account's odds order history using
// optional gateway-defined query parameters.
func (c *Client) GetOddsOrderHistory(ctx context.Context, query url.Values, out *json.RawMessage) error {
	return accountGet(ctx, c, "odds-orders/history", query, out)
}
