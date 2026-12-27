package gamma

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/bububa/polymarket-client/internal/polyhttp"
)

const MaxTierAddresses = 100

var (
	// ErrNilOutput is returned when a caller passes a nil output pointer.
	ErrNilOutput = errors.New("gamma: output pointer is nil")
	// ErrMissingIdentifier is returned when a required ID, slug, or address is missing.
	ErrMissingIdentifier = errors.New("gamma: missing identifier")
)

const DefaultHost = "https://gamma-api.polymarket.com"

type tierAddressesRequest struct {
	Addresses []string `json:"addresses"`
}

type Client struct {
	host string
	http *polyhttp.Client
}

// Config configures a Gamma API client.
type Config struct {
	Host       string
	HTTPClient *http.Client
	UserAgent  string
}

// New creates a Gamma API client.
func New(config Config) *Client {
	host := strings.TrimSpace(config.Host)
	if host == "" {
		host = DefaultHost
	}
	if config.HTTPClient == nil {
		config.HTTPClient = polyhttp.NewDefaultHTTPClient()
	}
	if config.UserAgent == "" {
		config.UserAgent = "polymarket-client-go/gamma"
	}
	return &Client{
		host: host,
		http: &polyhttp.Client{BaseURL: host, HTTPClient: config.HTTPClient, UserAgent: config.UserAgent},
	}
}

// Host returns the configured Gamma API host.
func (c *Client) Host() string { return c.host }

// GetStatus performs a Gamma API health check via GET /status.
func (c *Client) GetStatus(ctx context.Context) (string, error) {
	var out string
	return out, c.http.GetJSON(ctx, "/status", nil, polyhttp.AuthNone, &out)
}

// GetMarket writes a market into out using out.ID, or out.Slug when ID is empty.
func (c *Client) GetMarket(ctx context.Context, out *Market, opts ...MarketGetOptions) error {
	if out == nil {
		return ErrNilOutput
	}
	if out.ID < 0 {
		return ErrMissingIdentifier
	}
	var q url.Values
	if len(opts) > 0 {
		q = filterValues(&opts[0])
	}
	if out.ID > 0 {
		return c.http.GetJSON(ctx, "/markets/"+strconv.Itoa(int(out.ID)), q, polyhttp.AuthNone, polyhttp.Seeded(out, Market{ID: out.ID}))
	}
	if strings.TrimSpace(out.Slug) != "" {
		return c.GetMarketBySlug(ctx, out, opts...)
	}
	return ErrMissingIdentifier
}

// GetMarketBySlug writes a market by out.Slug into out.
func (c *Client) GetMarketBySlug(ctx context.Context, out *Market, opts ...MarketGetOptions) error {
	if out == nil {
		return ErrNilOutput
	}
	slug := strings.TrimSpace(out.Slug)
	if slug == "" {
		return ErrMissingIdentifier
	}
	var q url.Values
	if len(opts) > 0 {
		q = filterValues(&opts[0])
	}
	return c.http.GetJSON(ctx, "/markets/slug/"+url.PathEscape(slug), q, polyhttp.AuthNone, polyhttp.Seeded(out, Market{Slug: out.Slug}))
}

// GetMarkets returns markets matching params.
//
// Deprecated: Polymarket plans to retire offset pagination. Use ListMarketsKeyset.
func (c *Client) GetMarkets(ctx context.Context, params *MarketFilterParams) ([]Market, error) {
	var q url.Values
	if params != nil {
		if err := validateVersions(params.Version); err != nil {
			return nil, err
		}
		q = filterValues(params)
	}
	if err := validateMarketQuery(q); err != nil {
		return nil, err
	}
	var out []Market
	return out, c.http.GetJSON(ctx, "/markets", q, polyhttp.AuthNone, &out)
}

// ListMarketsKeyset writes markets using cursor-based keyset pagination into out.
func (c *Client) ListMarketsKeyset(ctx context.Context, params *MarketKeysetParams, out *MarketKeysetPage) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if params != nil {
		if err := validateVersions(params.Version); err != nil {
			return err
		}
		q = filterValues(params)
	}
	if err := validateMarketQuery(q); err != nil {
		return err
	}
	return c.http.GetJSON(ctx, "/markets/keyset", q, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetEvent writes an event into out using out.ID, or out.Slug when ID is empty.
func (c *Client) GetEvent(ctx context.Context, out *Event, opts ...EventGetOptions) error {
	if out == nil {
		return ErrNilOutput
	}
	if out.ID < 0 {
		return ErrMissingIdentifier
	}
	var q url.Values
	if len(opts) > 0 {
		q = filterValues(&opts[0])
	}
	if out.ID > 0 {
		return c.http.GetJSON(ctx, "/events/"+strconv.Itoa(int(out.ID)), q, polyhttp.AuthNone, polyhttp.Seeded(out, Event{ID: out.ID}))
	}
	if strings.TrimSpace(out.Slug) != "" {
		return c.GetEventBySlug(ctx, out, opts...)
	}
	return ErrMissingIdentifier
}

// GetEventBySlug writes an event by out.Slug into out.
func (c *Client) GetEventBySlug(ctx context.Context, out *Event, opts ...EventGetOptions) error {
	if out == nil {
		return ErrNilOutput
	}
	slug := strings.TrimSpace(out.Slug)
	if slug == "" {
		return ErrMissingIdentifier
	}
	var q url.Values
	if len(opts) > 0 {
		q = filterValues(&opts[0])
	}
	return c.http.GetJSON(ctx, "/events/slug/"+url.PathEscape(slug), q, polyhttp.AuthNone, polyhttp.Seeded(out, Event{Slug: out.Slug}))
}

// GetEvents returns events matching params.
//
// Deprecated: Polymarket plans to retire offset pagination. Use ListEventsKeyset.
func (c *Client) GetEvents(ctx context.Context, params *EventFilterParams) ([]Event, error) {
	var q url.Values
	if params != nil {
		if err := validateVersions(params.Version); err != nil {
			return nil, err
		}
		q = filterValues(params)
	}
	var out []Event
	return out, c.http.GetJSON(ctx, "/events", q, polyhttp.AuthNone, &out)
}

// ListEventsKeyset writes events using cursor-based keyset pagination into out.
func (c *Client) ListEventsKeyset(ctx context.Context, params *EventKeysetParams, out *EventKeysetPage) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if params != nil {
		if err := validateVersions(params.Version); err != nil {
			return err
		}
		q = filterValues(params)
	}
	return c.http.GetJSON(ctx, "/events/keyset", q, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetMarketTags returns tags attached to a market via GET /markets/{id}/tags.
func (c *Client) GetMarketTags(ctx context.Context, marketID int) ([]Tag, error) {
	if marketID <= 0 {
		return nil, ErrMissingIdentifier
	}
	var out []Tag
	return out, c.http.GetJSON(ctx, "/markets/"+strconv.Itoa(marketID)+"/tags", nil, polyhttp.AuthNone, &out)
}

// ListMarketClarifications lists published market clarifications via GET /market-clarifications.
func (c *Client) ListMarketClarifications(ctx context.Context, params *MarketClarificationParams) ([]MarketClarification, error) {
	var q url.Values
	if params != nil {
		q = filterValues(params)
	}
	var out []MarketClarification
	return out, c.http.GetJSON(ctx, "/market-clarifications", q, polyhttp.AuthNone, &out)
}

// GetTakerTiers returns taker rebate tiers and 30-day weighted volume for up to 100 addresses via POST /tiers.
func (c *Client) GetTakerTiers(ctx context.Context, addresses []string, out *TakerTiersResponse) error {
	if len(addresses) == 0 {
		return errors.New("gamma: at least one address is required")
	}
	if len(addresses) > MaxTierAddresses {
		return fmt.Errorf("gamma: POST /tiers supports at most %d addresses, got %d", MaxTierAddresses, len(addresses))
	}
	if out == nil {
		return ErrNilOutput
	}
	return c.http.PostJSON(ctx, "/tiers", tierAddressesRequest{Addresses: addresses}, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetMakerTiers returns maker rebate tiers, rebate bps, and 30-day weighted volume for up to 100 addresses
// via POST /v1/maker-tier/tiers.
func (c *Client) GetMakerTiers(ctx context.Context, addresses []string, out *MakerTiersResponse) error {
	if len(addresses) == 0 {
		return errors.New("gamma: at least one address is required")
	}
	if len(addresses) > MaxTierAddresses {
		return fmt.Errorf("gamma: POST /v1/maker-tier/tiers supports at most %d addresses, got %d", MaxTierAddresses, len(addresses))
	}
	if out == nil {
		return ErrNilOutput
	}
	return c.http.PostJSON(ctx, "/v1/maker-tier/tiers", tierAddressesRequest{Addresses: addresses}, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// Search writes market, event, tag, and public-profile matches into out via GET /public-search.
func (c *Client) Search(ctx context.Context, params *SearchParams, out *SearchResults) error {
	if params == nil {
		return errors.New("gamma: search query q is required")
	}
	if out == nil {
		return ErrNilOutput
	}
	if strings.TrimSpace(params.Q) == "" {
		return errors.New("gamma: search query q is required")
	}
	return c.http.GetJSON(ctx, "/public-search", filterValues(params), polyhttp.AuthNone, polyhttp.Fresh(out))
}

// PublicSearch writes market, event, tag, and public-profile matches into out via GET /public-search.
func (c *Client) PublicSearch(ctx context.Context, params *SearchParams, out *SearchResults) error {
	return c.Search(ctx, params, out)
}

// ListSeries returns series matching params.
func (c *Client) ListSeries(ctx context.Context, params *SeriesFilterParams) ([]Series, error) {
	var q url.Values
	if params != nil {
		q = filterValues(params)
	}
	var out []Series
	return out, c.http.GetJSON(ctx, "/series", q, polyhttp.AuthNone, &out)
}

// GetSeries writes a series by out.ID into out.
func (c *Client) GetSeries(ctx context.Context, out *Series, opts ...SeriesGetOptions) error {
	if out == nil {
		return ErrNilOutput
	}
	if out.ID <= 0 {
		return ErrMissingIdentifier
	}
	var q url.Values
	if len(opts) > 0 {
		q = filterValues(&opts[0])
	}
	return c.http.GetJSON(ctx, "/series/"+strconv.Itoa(int(out.ID)), q, polyhttp.AuthNone, polyhttp.Seeded(out, Series{ID: out.ID}))
}

// GetTags returns tags matching optional TagFilterParams.
func (c *Client) GetTags(ctx context.Context, params ...TagFilterParams) ([]Tag, error) {
	var q url.Values
	if len(params) > 0 {
		q = filterValues(&params[0])
	}
	var out []Tag
	return out, c.http.GetJSON(ctx, "/tags", q, polyhttp.AuthNone, &out)
}

// GetEventTags returns tags attached to an event.
func (c *Client) GetEventTags(ctx context.Context, eventID int) ([]Tag, error) {
	if eventID <= 0 {
		return nil, ErrMissingIdentifier
	}
	var out []Tag
	return out, c.http.GetJSON(ctx, "/events/"+strconv.Itoa(eventID)+"/tags", nil, polyhttp.AuthNone, &out)
}

// GetTag writes a tag into out using out.ID, or out.Slug when ID is empty.
func (c *Client) GetTag(ctx context.Context, out *Tag, opts ...TagGetOptions) error {
	if out == nil {
		return ErrNilOutput
	}
	if out.ID < 0 {
		return ErrMissingIdentifier
	}
	var q url.Values
	if len(opts) > 0 {
		q = filterValues(&opts[0])
	}
	if out.ID > 0 {
		return c.http.GetJSON(ctx, "/tags/"+strconv.Itoa(int(out.ID)), q, polyhttp.AuthNone, polyhttp.Seeded(out, Tag{ID: out.ID}))
	}
	if strings.TrimSpace(out.Slug) != "" {
		return c.GetTagBySlug(ctx, out, opts...)
	}
	return ErrMissingIdentifier
}

// GetTagBySlug writes a tag by out.Slug into out.
func (c *Client) GetTagBySlug(ctx context.Context, out *Tag, opts ...TagGetOptions) error {
	if out == nil {
		return ErrNilOutput
	}
	slug := strings.TrimSpace(out.Slug)
	if slug == "" {
		return ErrMissingIdentifier
	}
	var q url.Values
	if len(opts) > 0 {
		q = filterValues(&opts[0])
	}
	return c.http.GetJSON(ctx, "/tags/slug/"+url.PathEscape(slug), q, polyhttp.AuthNone, polyhttp.Seeded(out, Tag{Slug: out.Slug}))
}

// GetRelatedTagRelationships returns ranked related-tag relationships for a tag ID.
func (c *Client) GetRelatedTagRelationships(ctx context.Context, id int, params *RelatedTagParams) ([]TagRelationship, error) {
	if id <= 0 {
		return nil, ErrMissingIdentifier
	}
	var q url.Values
	if params != nil {
		q = filterValues(params)
	}
	var out []TagRelationship
	return out, c.http.GetJSON(ctx, "/tags/"+strconv.Itoa(id)+"/related-tags", q, polyhttp.AuthNone, &out)
}

// GetRelatedTagRelationshipsBySlug returns ranked related-tag relationships for a tag slug.
func (c *Client) GetRelatedTagRelationshipsBySlug(ctx context.Context, slug string, params *RelatedTagParams) ([]TagRelationship, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, ErrMissingIdentifier
	}
	var q url.Values
	if params != nil {
		q = filterValues(params)
	}
	var out []TagRelationship
	return out, c.http.GetJSON(ctx, "/tags/slug/"+url.PathEscape(slug)+"/related-tags", q, polyhttp.AuthNone, &out)
}

// GetRelatedTags returns related Tag records for a tag ID.
func (c *Client) GetRelatedTags(ctx context.Context, id int, params *RelatedTagParams) ([]Tag, error) {
	if id <= 0 {
		return nil, ErrMissingIdentifier
	}
	var q url.Values
	if params != nil {
		q = filterValues(params)
	}
	var out []Tag
	return out, c.http.GetJSON(ctx, "/tags/"+strconv.Itoa(id)+"/related-tags/tags", q, polyhttp.AuthNone, &out)
}

// GetRelatedTagsBySlug returns related Tag records for a tag slug.
func (c *Client) GetRelatedTagsBySlug(ctx context.Context, slug string, params *RelatedTagParams) ([]Tag, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, ErrMissingIdentifier
	}
	var q url.Values
	if params != nil {
		q = filterValues(params)
	}
	var out []Tag
	return out, c.http.GetJSON(ctx, "/tags/slug/"+url.PathEscape(slug)+"/related-tags/tags", q, polyhttp.AuthNone, &out)
}

// GetSports returns sports metadata.
func (c *Client) GetSports(ctx context.Context) ([]SportsMetadata, error) {
	var out []SportsMetadata
	return out, c.http.GetJSON(ctx, "/sports", nil, polyhttp.AuthNone, &out)
}

// GetValidSportsMarketTypes writes valid sports market types into out.
func (c *Client) GetValidSportsMarketTypes(ctx context.Context, out *SportsMarketTypesResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.http.GetJSON(ctx, "/sports/market-types", nil, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetTeams returns sports teams matching optional TeamFilterParams.
func (c *Client) GetTeams(ctx context.Context, params ...TeamFilterParams) ([]Team, error) {
	var q url.Values
	if len(params) > 0 {
		q = filterValues(&params[0])
	}
	var out []Team
	return out, c.http.GetJSON(ctx, "/teams", q, polyhttp.AuthNone, &out)
}

// GetComments returns comments matching params.
func (c *Client) GetComments(ctx context.Context, params *CommentFilterParams) ([]Comment, error) {
	var q url.Values
	if params != nil {
		q = filterValues(params)
	}
	var out []Comment
	return out, c.http.GetJSON(ctx, "/comments", q, polyhttp.AuthNone, &out)
}

// ListCommentsKeyset writes comments using cursor-based keyset pagination into out via GET /comments/keyset.
func (c *Client) ListCommentsKeyset(ctx context.Context, params *CommentKeysetParams, out *CommentKeysetPage) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if params != nil {
		q = filterValues(params)
	}
	return c.http.GetJSON(ctx, "/comments/keyset", q, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetComment returns comments for a comment ID.
func (c *Client) GetComment(ctx context.Context, id int, getPositions ...bool) ([]Comment, error) {
	if id <= 0 {
		return nil, ErrMissingIdentifier
	}
	var q url.Values
	if len(getPositions) > 0 {
		q = url.Values{"get_positions": []string{strconv.FormatBool(getPositions[0])}}
	}
	var out []Comment
	return out, c.http.GetJSON(ctx, "/comments/"+strconv.Itoa(id), q, polyhttp.AuthNone, &out)
}

// GetCommentsByUserAddress returns comments for a user wallet address via
// GET /comments/user_address/{user_address}.
func (c *Client) GetCommentsByUserAddress(ctx context.Context, address string, params ...UserCommentsParams) ([]Comment, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return nil, ErrMissingIdentifier
	}
	var q url.Values
	if len(params) > 0 {
		q = filterValues(&params[0])
	}
	var out []Comment
	return out, c.http.GetJSON(ctx, "/comments/user_address/"+url.PathEscape(address), q, polyhttp.AuthNone, &out)
}

// GetPublicProfile writes a public profile by out.Address into out via
// GET /public-profile?address={address}.
func (c *Client) GetPublicProfile(ctx context.Context, out *PublicProfile) error {
	if out == nil {
		return ErrNilOutput
	}
	addr := strings.TrimSpace(out.Address)
	if addr == "" {
		return ErrMissingIdentifier
	}
	q := url.Values{"address": []string{addr}}
	return c.http.GetJSON(ctx, "/public-profile", q, polyhttp.AuthNone, polyhttp.Seeded(out, PublicProfile{Address: addr}))
}

func filterValues(params interface{ appendQuery(url.Values) }) url.Values {
	q := url.Values{}
	params.appendQuery(q)
	return q
}

func setBool(q url.Values, key string, val *bool) {
	if val != nil {
		q.Set(key, strconv.FormatBool(*val))
	}
}

func setInt(q url.Values, key string, val int) {
	if val > 0 {
		q.Set(key, strconv.Itoa(val))
	}
}

func setIntPtr(q url.Values, key string, val *int) {
	if val != nil {
		q.Set(key, strconv.Itoa(*val))
	}
}

func setIntSlice(q url.Values, key string, vals []int) {
	for _, val := range vals {
		q.Add(key, strconv.Itoa(val))
	}
}

func setString(q url.Values, key, val string) {
	if val != "" {
		q.Set(key, val)
	}
}

func setStringSlice(q url.Values, key string, vals []string) {
	for _, val := range vals {
		if val != "" {
			q.Add(key, val)
		}
	}
}

func setFloat(q url.Values, key string, val *float64) {
	if val != nil {
		q.Set(key, strconv.FormatFloat(*val, 'f', -1, 64))
	}
}

// ListMarketNotifications fetches public announcements via GET /market-notifications.
func (c *Client) ListMarketNotifications(ctx context.Context, params *MarketNotificationParams, out *MarketNotificationsPage) error {
	if out == nil {
		return ErrNilOutput
	}
	q := url.Values{}
	if params != nil {
		if params.Limit < 0 || params.Limit > 100 {
			return errors.New("gamma: market notification limit must be 1–100 or omitted")
		}
		setInt(q, "limit", params.Limit)
		setString(q, "after_cursor", params.AfterCursor)
	}
	return c.http.GetJSON(ctx, "/market-notifications", q, polyhttp.AuthNone, polyhttp.Fresh(out))
}

func validateVersions(versions []string) error {
	if versions != nil && len(versions) == 0 {
		return errors.New("gamma: explicit version list must not be empty")
	}
	if len(versions) > 2 {
		return errors.New("gamma: at most two versions allowed")
	}
	for _, v := range versions {
		if v != "v1" && v != "v2" {
			return errors.New("gamma: version must be v1 or v2")
		}
	}
	return nil
}

func validateMarketQuery(q url.Values) error {
	switch q.Get("resolution_status") {
	case "", "inactive", "active", "resolved":
	default:
		return errors.New("gamma: invalid resolution_status")
	}
	identified := false
	for _, key := range []string{"id", "slug", "clob_token_ids", "position_ids", "condition_ids", "request_ids", "onchain_event_ids", "question_ids"} {
		if len(q[key]) > 100 {
			return fmt.Errorf("gamma: at most 100 %s values allowed", key)
		}
		for _, id := range q[key] {
			if strings.TrimSpace(id) == "" {
				return fmt.Errorf("gamma: blank %s", key)
			}
			identified = true
		}
	}
	if q.Get("closed") == "any" && !identified {
		return errors.New("gamma: closed=any requires a market identifier")
	}
	return nil
}
