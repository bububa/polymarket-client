package data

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

const DefaultHost = "https://data-api.polymarket.com"

type Client struct {
	host string
	http *polyhttp.Client
}

// Config configures a Data API v2 client.
type Config struct {
	Host       string
	HTTPClient *http.Client
	UserAgent  string
}

// New creates a Data API v2 client.
func New(config Config) *Client {
	if config.Host == "" {
		config.Host = DefaultHost
	}
	if config.HTTPClient == nil {
		config.HTTPClient = polyhttp.NewDefaultHTTPClient()
	}
	if config.UserAgent == "" {
		config.UserAgent = "polymarket-client-go/data"
	}
	return &Client{
		host: config.Host,
		http: &polyhttp.Client{BaseURL: config.Host, HTTPClient: config.HTTPClient, UserAgent: config.UserAgent},
	}
}

// Host returns the configured Data API host.
func (c *Client) Host() string { return c.host }

// GetStatus returns Data API ingestion and serving freshness via GET /v2/status.
func (c *Client) GetStatus(ctx context.Context, out *ServiceStatus) error {
	if out == nil {
		return errors.New("data: status output is nil")
	}
	var env Envelope[ServiceStatus]
	if err := c.http.GetJSON(ctx, "/v2/status", nil, polyhttp.AuthNone, &env); err != nil {
		return err
	}
	*out = env.Data
	return nil
}

// GetPositions returns a cursor-paginated page of positions via GET /v2/positions.
// Covers open, redeemable, redeemable-lost, mergeable, closed, and market-anchored reads.
func (c *Client) GetPositions(ctx context.Context, params PositionParams) (*Page[Position], error) {
	params.User = strings.TrimSpace(params.User)
	params.Conditions = cleanStringSlice(params.Conditions)
	if params.User == "" && len(params.Conditions) == 0 {
		return nil, errors.New("data: positions requires user or condition")
	}
	if params.User == "" && len(params.Conditions) != 1 {
		return nil, errors.New("data: market-anchored positions (empty user) requires exactly 1 condition")
	}
	if err := validateConditionsLimit(params.Conditions, MaxConditionsPerQuery); err != nil {
		return nil, err
	}
	if err := validatePositiveIntList("event_id", params.EventIDs, MaxConditionsPerQuery); err != nil {
		return nil, err
	}
	if len(params.EventIDs) > 0 {
		if params.User == "" {
			return nil, errors.New("data: positions event_id filter requires user")
		}
		if len(params.Conditions) > 0 {
			return nil, errors.New("data: positions cannot combine condition and event_id filters")
		}
	}
	if params.IncludeArchived != nil && *params.IncludeArchived && params.Status == PositionStatusClosed {
		return nil, errors.New("data: include_archived=true is not supported for status=CLOSED")
	}
	if params.Status == PositionStatusRedeemableLost && params.User == "" {
		return nil, errors.New("data: status=REDEEMABLE_LOST requires user")
	}
	if err := validatePageLimit("positions", params.Limit, 1000); err != nil {
		return nil, err
	}
	if strings.EqualFold(params.SortBy, "AVG_PRICE") &&
		(params.Status == PositionStatusRedeemableLost || (params.Status == PositionStatusClosed && params.User != "")) {
		return nil, fmt.Errorf("data: sort_by=AVG_PRICE is not supported for status=%s", params.Status)
	}
	var out Page[Position]
	return &out, c.http.GetJSON(ctx, "/v2/positions", params.values(), polyhttp.AuthNone, &out)
}

// GetPositionsSnapshot returns a wallet's positions at the end of a closed UTC day
// via GET /v2/positions/snapshot (for tax and accounting exports).
func (c *Client) GetPositionsSnapshot(ctx context.Context, params PositionsSnapshotParams) (*PositionsSnapshotPage, error) {
	params.User = strings.TrimSpace(params.User)
	params.Date = strings.TrimSpace(params.Date)
	params.Cursor = strings.TrimSpace(params.Cursor)
	if params.User == "" {
		return nil, errors.New("data: user is required")
	}
	if params.Date == "" && params.Cursor == "" {
		return nil, errors.New("data: date (YYYY-MM-DD) is required when cursor is empty")
	}
	if err := validatePageLimit("positions snapshot", params.Limit, 1000); err != nil {
		return nil, err
	}
	var out PositionsSnapshotPage
	return &out, c.http.GetJSON(ctx, "/v2/positions/snapshot", params.values(), polyhttp.AuthNone, &out)
}

// GetValue returns a wallet's total portfolio value via GET /v2/value.
func (c *Client) GetValue(ctx context.Context, user string, conditions []string, out *PortfolioValue) error {
	user = strings.TrimSpace(user)
	if user == "" {
		return errors.New("data: user is required")
	}
	if out == nil {
		return errors.New("data: value output is nil")
	}
	conditions = cleanStringSlice(conditions)
	if err := validateConditionsLimit(conditions, MaxConditionsPerQuery); err != nil {
		return err
	}
	q := url.Values{"user": []string{user}}
	setCommaList(q, "condition", conditions)
	var env Envelope[PortfolioValue]
	if err := c.http.GetJSON(ctx, "/v2/value", q, polyhttp.AuthNone, &env); err != nil {
		return err
	}
	*out = env.Data
	return nil
}

// GetTrades returns a cursor-paginated trade feed via GET /v2/trades.
func (c *Client) GetTrades(ctx context.Context, params TradeParams) (*Page[Trade], error) {
	params.Conditions = cleanStringSlice(params.Conditions)
	if err := validateConditionsLimit(params.Conditions, MaxConditionsPerQuery); err != nil {
		return nil, err
	}
	if err := validatePositiveIntList("event_id", params.EventIDs, MaxConditionsPerQuery); err != nil {
		return nil, err
	}
	if len(params.Conditions) > 0 && len(params.EventIDs) > 0 {
		return nil, errors.New("data: trades cannot combine condition and event_id filters")
	}
	if err := validatePageLimit("trades", params.Limit, 1000); err != nil {
		return nil, err
	}
	var out Page[Trade]
	return &out, c.http.GetJSON(ctx, "/v2/trades", params.values(), polyhttp.AuthNone, &out)
}

// GetActivity returns a cursor-paginated account activity feed via GET /v2/activity.
func (c *Client) GetActivity(ctx context.Context, params ActivityParams) (*Page[Activity], error) {
	params.User = strings.TrimSpace(params.User)
	if params.User == "" {
		return nil, errors.New("data: user is required")
	}
	params.Conditions = cleanStringSlice(params.Conditions)
	if err := validateConditionsLimit(params.Conditions, MaxConditionsPerQuery); err != nil {
		return nil, err
	}
	if err := validatePositiveIntList("event_id", params.EventIDs, MaxConditionsPerQuery); err != nil {
		return nil, err
	}
	if len(params.Conditions) > 0 && len(params.EventIDs) > 0 {
		return nil, errors.New("data: activity cannot combine condition and event_id filters")
	}
	if err := validatePageLimit("activity", params.Limit, 1000); err != nil {
		return nil, err
	}
	var out Page[Activity]
	return &out, c.http.GetJSON(ctx, "/v2/activity", params.values(), polyhttp.AuthNone, &out)
}

// GetHolders returns top holders grouped by outcome token via GET /v2/holders.
func (c *Client) GetHolders(ctx context.Context, params HoldersParams) (*Page[MetaHolder], error) {
	params.Conditions = cleanStringSlice(params.Conditions)
	if len(params.Conditions) == 0 {
		return nil, errors.New("data: at least one condition is required")
	}
	if err := validateConditionsLimit(params.Conditions, MaxConditionsPerQuery); err != nil {
		return nil, err
	}
	if params.IncludePnL != nil && *params.IncludePnL {
		if len(params.Conditions) != 1 {
			return nil, errors.New("data: holders include_pnl=true requires exactly 1 condition")
		}
		if err := validatePageLimit("holders include_pnl=true", params.Limit, 100); err != nil {
			return nil, err
		}
	} else if err := validatePageLimit("holders", params.Limit, 1000); err != nil {
		return nil, err
	}
	var out Page[MetaHolder]
	return &out, c.http.GetJSON(ctx, "/v2/holders", params.values(), polyhttp.AuthNone, &out)
}

// GetOpenInterest returns priced gross open interest per market via GET /v2/oi.
func (c *Client) GetOpenInterest(ctx context.Context, conditions []string) ([]OpenInterest, error) {
	conditions = cleanStringSlice(conditions)
	if err := validateConditionsLimit(conditions, MaxConditionsPerQuery); err != nil {
		return nil, err
	}
	q := url.Values{}
	setCommaList(q, "condition", conditions)
	var env Envelope[[]OpenInterest]
	if err := c.http.GetJSON(ctx, "/v2/oi", q, polyhttp.AuthNone, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

// GetLiveVolume returns cumulative one-side (taker) volume for an event via GET /v2/live-volume.
func (c *Client) GetLiveVolume(ctx context.Context, eventID int, out *LiveVolume) error {
	if eventID <= 0 {
		return errors.New("data: event_id is required")
	}
	return c.GetLiveVolumes(ctx, []int{eventID}, out)
}

// GetLiveVolumes returns cumulative one-side (taker) volume for 1..20 events via GET /v2/live-volume.
func (c *Client) GetLiveVolumes(ctx context.Context, eventIDs []int, out *LiveVolume) error {
	if len(eventIDs) == 0 {
		return errors.New("data: at least one event_id is required")
	}
	if len(eventIDs) > MaxConditionsPerQuery {
		return fmt.Errorf("data: at most %d event_ids are allowed, got %d", MaxConditionsPerQuery, len(eventIDs))
	}
	for _, id := range eventIDs {
		if id <= 0 {
			return errors.New("data: event_id must be positive")
		}
	}
	if out == nil {
		return errors.New("data: live volume output is nil")
	}
	q := url.Values{}
	setIntList(q, "event_id", eventIDs)
	var env Envelope[LiveVolume]
	if err := c.http.GetJSON(ctx, "/v2/live-volume", q, polyhttp.AuthNone, &env); err != nil {
		return err
	}
	*out = env.Data
	return nil
}

// GetApprovals returns Polygon token/operator approval state for a wallet via GET /v2/approvals.
func (c *Client) GetApprovals(ctx context.Context, user string, out *Approvals) error {
	if user == "" {
		return errors.New("data: user is required")
	}
	if out == nil {
		return errors.New("data: approvals output is nil")
	}
	var env Envelope[Approvals]
	if err := c.http.GetJSON(ctx, "/v2/approvals", url.Values{"user": []string{user}}, polyhttp.AuthNone, &env); err != nil {
		return err
	}
	*out = env.Data
	return nil
}

// GetResolutions returns complete resolution state (including UMA state for V2 markets) via GET /v2/resolutions.
func (c *Client) GetResolutions(ctx context.Context, params ResolutionsParams) ([]Resolution, error) {
	params.QuestionID = strings.TrimSpace(params.QuestionID)
	params.QuestionIDs = cleanStringSlice(params.QuestionIDs)
	params.Conditions = cleanStringSlice(params.Conditions)
	qids := len(params.QuestionIDs)
	if params.QuestionID != "" {
		qids++
	}
	if qids > 1 {
		return nil, errors.New("data: resolutions supports at most 1 question_id")
	}
	selectors := 0
	if qids > 0 {
		selectors++
	}
	if len(params.Conditions) > 0 {
		selectors++
	}
	if len(params.EventIDs) > 0 {
		selectors++
	}
	if selectors != 1 {
		return nil, errors.New("data: resolutions requires exactly one selector family (question_id, condition, or event_id)")
	}
	if err := validateConditionsLimit(params.Conditions, MaxConditionsPerQuery); err != nil {
		return nil, err
	}
	if err := validatePositiveIntList("event_id", params.EventIDs, MaxConditionsPerQuery); err != nil {
		return nil, err
	}
	var env Envelope[[]Resolution]
	if err := c.http.GetJSON(ctx, "/v2/resolutions", params.values(), polyhttp.AuthNone, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

// GetTokens resolves up to 50 token IDs or all tokens of up to 10 conditions via GET /v2/tokens.
func (c *Client) GetTokens(ctx context.Context, params TokensParams) ([]TokenRef, error) {
	params.TokenIDs = cleanStringSlice(params.TokenIDs)
	params.Conditions = cleanStringSlice(params.Conditions)
	hasTokens := len(params.TokenIDs) > 0
	hasConditions := len(params.Conditions) > 0
	if hasTokens == hasConditions {
		return nil, errors.New("data: tokens requires setting exactly one of token_id or condition")
	}
	if len(params.TokenIDs) > MaxTokenLookupIDs {
		return nil, fmt.Errorf("data: tokens supports at most %d token_ids, got %d", MaxTokenLookupIDs, len(params.TokenIDs))
	}
	if err := validateConditionsLimit(params.Conditions, MaxTokenLookupConditions); err != nil {
		return nil, err
	}
	var env Envelope[[]TokenRef]
	if err := c.http.GetJSON(ctx, "/v2/tokens", params.values(), polyhttp.AuthNone, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

// GetPricesHistory returns price-history observations for one outcome token via GET /v2/prices-history.
func (c *Client) GetPricesHistory(ctx context.Context, params PriceHistoryParams) (*Page[PricePoint], error) {
	params.TokenID = strings.TrimSpace(params.TokenID)
	if params.TokenID == "" {
		return nil, errors.New("data: token_id is required")
	}
	if params.Start < 0 || params.End < 0 || params.AsOf < 0 {
		return nil, errors.New("data: prices-history start, end, and as_of must be non-negative")
	}
	if params.End > 0 && params.Start <= 0 {
		return nil, errors.New("data: prices-history end requires a positive start")
	}
	if params.End > 0 && params.End <= params.Start {
		return nil, errors.New("data: prices-history end must be greater than start")
	}
	hasRange := params.Start > 0 || params.End > 0
	hasInterval := strings.TrimSpace(params.Interval) != ""
	hasAsOf := params.AsOf > 0
	modes := 0
	if hasRange {
		modes++
	}
	if hasInterval {
		modes++
	}
	if hasAsOf {
		modes++
	}
	if modes > 1 {
		return nil, errors.New("data: prices-history start/end, interval, and as_of are mutually exclusive")
	}
	if modes == 0 && strings.TrimSpace(params.Cursor) == "" {
		return nil, errors.New("data: prices-history requires one of start/end, interval, as_of, or cursor")
	}
	if hasAsOf && params.BucketSeconds > 0 {
		return nil, errors.New("data: prices-history cannot combine as_of with bucket_seconds")
	}
	if params.BucketSeconds < 0 || (params.BucketSeconds > 0 && (params.BucketSeconds < 60 || params.BucketSeconds > 86400)) {
		return nil, fmt.Errorf("data: prices-history bucket_seconds must be between 60 and 86400, got %d", params.BucketSeconds)
	}
	if err := validatePageLimit("prices-history", params.Limit, 10000); err != nil {
		return nil, err
	}
	var out Page[PricePoint]
	return &out, c.http.GetJSON(ctx, "/v2/prices-history", params.values(), polyhttp.AuthNone, &out)
}

// GetUserPnL returns a wallet's cumulative PnL series via GET /v2/user-pnl.
func (c *Client) GetUserPnL(ctx context.Context, params UserPnlParams, out *UserPnlSeries) error {
	if params.User == "" {
		return errors.New("data: user is required")
	}
	if out == nil {
		return errors.New("data: user pnl output is nil")
	}
	var env Envelope[UserPnlSeries]
	if err := c.http.GetJSON(ctx, "/v2/user-pnl", params.values(), polyhttp.AuthNone, &env); err != nil {
		return err
	}
	*out = env.Data
	return nil
}

// GetUserStats returns a wallet's profile stats card via GET /v2/user-stats.
// Returns (nil, nil) when the user is unknown (data: null).
func (c *Client) GetUserStats(ctx context.Context, user string) (*UserStats, error) {
	if user == "" {
		return nil, errors.New("data: user is required")
	}
	var env Envelope[*UserStats]
	if err := c.http.GetJSON(ctx, "/v2/user-stats", url.Values{"user": []string{user}}, polyhttp.AuthNone, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

// GetUserVolume returns one wallet's trading volume over a window via GET /v2/user-volume.
func (c *Client) GetUserVolume(ctx context.Context, params UserVolumeParams, out *UserVolume) error {
	if params.User == "" {
		return errors.New("data: user is required")
	}
	if out == nil {
		return errors.New("data: user volume output is nil")
	}
	var env Envelope[UserVolume]
	if err := c.http.GetJSON(ctx, "/v2/user-volume", params.values(), polyhttp.AuthNone, &env); err != nil {
		return err
	}
	*out = env.Data
	return nil
}

// GetLeaderboard returns a cursor-paginated trader leaderboard page via GET /v2/leaderboard.
func (c *Client) GetLeaderboard(ctx context.Context, params LeaderboardParams) (*Page[LeaderboardEntry], error) {
	if err := validatePageLimit("leaderboard", params.Limit, 1000); err != nil {
		return nil, err
	}
	var out Page[LeaderboardEntry]
	return &out, c.http.GetJSON(ctx, "/v2/leaderboard", params.values(), polyhttp.AuthNone, &out)
}

// GetUserLeaderboardRank returns a single user's leaderboard standing via GET /v2/leaderboard?user=...
// Returns (nil, nil) when the user has no ranking entry (data: null).
func (c *Client) GetUserLeaderboardRank(ctx context.Context, params UserLeaderboardParams) (*LeaderboardUserEntry, error) {
	params.User = strings.TrimSpace(params.User)
	if params.User == "" {
		return nil, errors.New("data: user is required")
	}
	var env Envelope[*LeaderboardUserEntry]
	if err := c.http.GetJSON(ctx, "/v2/leaderboard", params.values(), polyhttp.AuthNone, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

// GetBiggestWinners returns the biggest single winning positions via GET /v2/biggest-winners.
func (c *Client) GetBiggestWinners(ctx context.Context, params BiggestWinnersParams) (*Page[BiggestWinner], error) {
	if err := validatePageLimit("biggest-winners", params.Limit, 1000); err != nil {
		return nil, err
	}
	var out Page[BiggestWinner]
	return &out, c.http.GetJSON(ctx, "/v2/biggest-winners", params.values(), polyhttp.AuthNone, &out)
}

// GetBuilderLeaderboard returns the ranked builder leaderboard via GET /v2/builders/leaderboard.
func (c *Client) GetBuilderLeaderboard(ctx context.Context, params BuilderLeaderboardParams) (*Page[BuilderStanding], error) {
	if err := validatePageLimit("builders leaderboard", params.Limit, 1000); err != nil {
		return nil, err
	}
	var out Page[BuilderStanding]
	return &out, c.http.GetJSON(ctx, "/v2/builders/leaderboard", params.values(), polyhttp.AuthNone, &out)
}

// GetBuilderVolume returns the per-builder volume time series via GET /v2/builders/volume.
func (c *Client) GetBuilderVolume(ctx context.Context, params BuilderVolumeParams) ([]BuilderVolumePoint, error) {
	if params.Limit < 0 || params.Limit > 90 {
		return nil, fmt.Errorf("data: builders volume limit must be between 1 and 90, got %d", params.Limit)
	}
	if params.Interval != "" {
		switch params.Interval {
		case TimePeriodDay, TimePeriodWeek, TimePeriodMonth, TimePeriodAll:
		default:
			return nil, fmt.Errorf("data: builders volume interval must be day, week, month, or all, got %q", params.Interval)
		}
	}
	var env Envelope[[]BuilderVolumePoint]
	if err := c.http.GetJSON(ctx, "/v2/builders/volume", params.values(), polyhttp.AuthNone, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

func cleanStringSlice(vals []string) []string {
	if len(vals) == 0 {
		return nil
	}
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func validatePageLimit(endpoint string, limit, max int) error {
	if limit < 0 || limit > max {
		return fmt.Errorf("data: %s limit must be between 1 and %d, got %d", endpoint, max, limit)
	}
	return nil
}

func validateConditionsLimit(conditions []string, max int) error {
	if len(conditions) > max {
		return fmt.Errorf("data: at most %d conditions are allowed, got %d", max, len(conditions))
	}
	return nil
}

func validatePositiveIntList(name string, vals []int, max int) error {
	if len(vals) > max {
		return fmt.Errorf("data: at most %d %ss are allowed, got %d", max, name, len(vals))
	}
	for _, v := range vals {
		if v <= 0 {
			return fmt.Errorf("data: %s must be positive, got %d", name, v)
		}
	}
	return nil
}

func setInt(q url.Values, key string, val int) {
	if val > 0 {
		q.Set(key, strconv.Itoa(val))
	}
}

func setInt64(q url.Values, key string, val int64) {
	if val > 0 {
		q.Set(key, strconv.FormatInt(val, 10))
	}
}

func setInt64Ptr(q url.Values, key string, val *int64) {
	if val != nil {
		q.Set(key, strconv.FormatInt(*val, 10))
	}
}

func setString(q url.Values, key, val string) {
	if val != "" {
		q.Set(key, val)
	}
}

func setBool(q url.Values, key string, val *bool) {
	if val != nil {
		q.Set(key, strconv.FormatBool(*val))
	}
}

func setCommaList[T ~string](q url.Values, key string, vals []T) {
	if len(vals) == 0 {
		return
	}
	parts := make([]string, 0, len(vals))
	for _, val := range vals {
		if s := strings.TrimSpace(string(val)); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) > 0 {
		q.Set(key, strings.Join(parts, ","))
	}
}

func setIntList(q url.Values, key string, vals []int) {
	if len(vals) == 0 {
		return
	}
	parts := make([]string, 0, len(vals))
	for _, val := range vals {
		if val > 0 {
			parts = append(parts, strconv.Itoa(val))
		}
	}
	if len(parts) > 0 {
		q.Set(key, strings.Join(parts, ","))
	}
}
