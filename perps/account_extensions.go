package perps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/bububa/polymarket-client/internal/polyhttp"
	"github.com/bububa/polymarket-client/perps/internal/wire"
)

const favoritesPath = "/v1/account/favorites"

// ErrAccountWriteResultUnknown means a credential-authorized write may have applied.
var ErrAccountWriteResultUnknown = errors.New("perps: account write result is unknown")

// GetRecentlyTraded reads the account's recently traded instruments, newest
// first. It preserves the gateway's per-instrument activity metadata.
func (c *Client) GetRecentlyTraded(ctx context.Context, out *json.RawMessage) error {
	return accountGet(ctx, c, "recently-traded", nil, out)
}

// FavoritesParams selects a page of saved market favorites.
type FavoritesParams struct {
	Cursor string
	Limit  int
}

// Favorite is one saved market and the time it was added in Unix milliseconds.
type Favorite struct {
	InstrumentID InstrumentID    `json:"instrument_id,omitempty"`
	FavoritedAt  int64           `json:"favorited_at,omitempty"`
	Logo         *InstrumentLogo `json:"logo,omitempty"`
}

// FavoritesPage contains saved markets and their opaque continuation.
type FavoritesPage = HistoryPage[Favorite]

// GetFavorites reads the raw page of saved markets using Perps credentials or
// a session cookie supplied by the configured HTTP client.
func (c *Client) GetFavorites(ctx context.Context, params *FavoritesParams, out *json.RawMessage) error {
	return readFavorites(ctx, c, params, out)
}

// GetFavoritesPage reads a typed page of saved markets.
func (c *Client) GetFavoritesPage(ctx context.Context, params *FavoritesParams, out *FavoritesPage) error {
	if out == nil {
		return ErrNilOutput
	}
	var page historyResponse[json.RawMessage]
	if err := readFavorites(ctx, c, params, &page); err != nil {
		return err
	}
	if page.Data == nil || page.More == nil {
		return errors.New("perps: favorites response requires data and more")
	}
	if *page.More && (page.Cursor == "" || (params != nil && page.Cursor == params.Cursor)) {
		return errors.New("perps: favorites response requires a new continuation cursor")
	}
	favorites, err := wire.DecodeRows[Favorite](page.Data, "favorite", "instrument_id", "favorited_at")
	if err != nil {
		return err
	}
	*out = FavoritesPage{Data: favorites, More: *page.More, Cursor: page.Cursor}
	return nil
}

func readFavorites[T any](ctx context.Context, c *Client, params *FavoritesParams, out *T) error {
	if out == nil {
		return ErrNilOutput
	}
	q := make(url.Values)
	if params != nil {
		if err := setLimitOffset(q, params.Limit, 0); err != nil {
			return err
		}
		setOptionalQuery(q, "cursor", params.Cursor)
	}
	if c.credentials == nil && c.accountHTTP.HTTPClient.Jar != nil {
		return requestInto(ctx, c.accountHTTP, http.MethodGet, favoritesPath, q, nil, nil, out)
	}
	return accountGet(ctx, c, "favorites", q, out)
}

// AddFavorite saves one instrument using Perps credentials or a session cookie.
func (c *Client) AddFavorite(ctx context.Context, instrumentID InstrumentID) error {
	var receipt json.RawMessage
	return c.writeAccountJSON(ctx, http.MethodPost, favoritesPath, favoriteOperation{InstrumentID: &instrumentID}, &receipt)
}

// RemoveFavorite removes one saved instrument.
func (c *Client) RemoveFavorite(ctx context.Context, instrumentID InstrumentID) error {
	var receipt json.RawMessage
	return c.writeAccountJSON(ctx, http.MethodDelete, favoritesPath, favoriteOperation{InstrumentID: &instrumentID}, &receipt)
}

type favoriteOperation struct {
	InstrumentID *InstrumentID `json:"instrument_id,omitempty"`
}

// AddFavorites submits a raw favorites operation.
func (c *Client) AddFavorites(ctx context.Context, body json.RawMessage, out *json.RawMessage) error {
	return c.writeAccountJSON(ctx, http.MethodPost, favoritesPath, body, out)
}

// RemoveFavorites submits a raw remove-favorites operation.
func (c *Client) RemoveFavorites(ctx context.Context, body json.RawMessage, out *json.RawMessage) error {
	return c.writeAccountJSON(ctx, http.MethodDelete, favoritesPath, body, out)
}

// GetTradingCreditOffers reads public offers for an account address.
func (c *Client) GetTradingCreditOffers(ctx context.Context, address string, out *json.RawMessage) error {
	if out == nil {
		return ErrNilOutput
	}
	if !validAddress(address) {
		return errors.New("perps: invalid account address")
	}
	return requestInto(ctx, c.http, http.MethodGet, "/v1/credit/offers", url.Values{"address": {address}}, nil, nil, out)
}

// GetTradingCreditCampaigns reads the authenticated account's credit campaigns.
// The payload retains campaign-specific eligibility and claim details.
func (c *Client) GetTradingCreditCampaigns(ctx context.Context, out *json.RawMessage) error {
	return credentialRequest(ctx, c, http.MethodGet, "/v1/credit/campaigns", nil, nil, out)
}

// GetTradingCreditVouchers reads the account's vouchers, including new states
// and program-specific fields such as unlock_volume.
func (c *Client) GetTradingCreditVouchers(ctx context.Context, out *json.RawMessage) error {
	return credentialRequest(ctx, c, http.MethodGet, "/v1/credit/vouchers", nil, nil, out)
}

// ClaimTradingCredit sends a campaign's venue-defined claim payload once.
// Reconcile through campaigns and vouchers if the submission outcome is unknown.
func (c *Client) ClaimTradingCredit(ctx context.Context, body json.RawMessage, out *json.RawMessage) error {
	return c.writeAccountJSON(ctx, http.MethodPost, "/v1/credit/claim", body, out)
}

func (c *Client) writeAccountJSON(ctx context.Context, method, path string, body any, out *json.RawMessage) error {
	if out == nil {
		return ErrNilOutput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var headers map[string]string
	if path != favoritesPath || c.credentials != nil || c.accountHTTP.HTTPClient.Jar == nil {
		var err error
		headers, err = c.credentialHeaders()
		if err != nil {
			return err
		}
	}
	if raw, ok := body.(json.RawMessage); ok {
		raw = bytes.TrimSpace(raw)
		if !bytes.HasPrefix(raw, []byte("{")) || !json.Valid(raw) {
			return errors.New("perps: account operation requires a JSON object")
		}
		body = raw
	}
	httpClient := *c.accountHTTP
	var noContent bool
	if path == favoritesPath {
		httpClient.OnResponse = func(resp *http.Response) {
			noContent = resp.StatusCode == http.StatusNoContent
			if c.accountHTTP.OnResponse != nil {
				c.accountHTTP.OnResponse(resp)
			}
		}
	}
	var raw json.RawMessage
	err := submitHTTP(ctx, &httpClient, ErrAccountWriteResultUnknown, func(ctx context.Context, client *polyhttp.Client) error {
		return client.DoJSONWithHeaders(ctx, method, path, nil, body, headers, polyhttp.AuthNone, nil, &raw)
	})
	if err != nil {
		if api, ok := errors.AsType[*APIError](err); ok && c.credentials != nil {
			redacted := redactAPIError(api, c.credentials.Secret)
			if errors.Is(err, ErrAccountWriteResultUnknown) {
				return errors.Join(ErrAccountWriteResultUnknown, redacted)
			}
			return redacted
		}
		return err
	}
	if noContent {
		*out = nil
		return nil
	}
	payload := bytes.TrimSpace(raw)
	if !bytes.HasPrefix(payload, []byte("{")) {
		return fmt.Errorf("%w: %s acknowledgement must be a JSON object", ErrAccountWriteResultUnknown, path)
	}
	var receipt struct {
		Status json.RawMessage `json:"status,omitempty"`
		Error  string          `json:"error,omitempty"`
	}
	if err := json.Unmarshal(payload, &receipt); err != nil {
		return errors.Join(ErrAccountWriteResultUnknown, err)
	}
	if len(bytes.TrimSpace(payload[1:len(payload)-1])) == 0 {
		return fmt.Errorf("%w: empty %s acknowledgement", ErrAccountWriteResultUnknown, path)
	}
	status := operationStatus{Error: receipt.Error}
	if receipt.Status != nil {
		if err := json.Unmarshal(receipt.Status, &status.Status); err != nil {
			return errors.Join(ErrAccountWriteResultUnknown, err)
		}
	}
	unexpectedFavoriteStatus := path == favoritesPath && receipt.Status != nil && status.Status != "ok"
	if status.Status == "err" || status.Error != "" || unexpectedFavoriteStatus {
		api := receiptRejection(status)
		if api == nil {
			return errors.Join(ErrAccountWriteResultUnknown, errors.New("perps: invalid account operation acknowledgement"))
		}
		if c.credentials != nil {
			api = redactAPIError(api, c.credentials.Secret)
		}
		if !indeterminateAccountRejection(api.Code) {
			return api
		}
		return errors.Join(ErrAccountWriteResultUnknown, api)
	}
	*out = raw
	return nil
}
