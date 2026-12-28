package data

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bububa/polymarket-client/internal/polyhttp"
)

const DefaultHost = "https://data-api.polymarket.com"

var (
	// ErrNilOutput is returned when a caller passes a nil output pointer.
	ErrNilOutput = errors.New("data: output pointer is nil")
	// ErrNotFound is returned when the Data API returns data: null for a single-record lookup
	// (such as GetUserStats or GetUserLeaderboardRank).
	ErrNotFound = errors.New("data: record not found")
)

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
	host := strings.TrimSpace(config.Host)
	if host == "" {
		host = DefaultHost
	}
	if config.HTTPClient == nil {
		config.HTTPClient = polyhttp.NewDefaultHTTPClient()
	}
	if config.UserAgent == "" {
		config.UserAgent = "polymarket-client-go/data"
	}
	return &Client{
		host: host,
		http: &polyhttp.Client{BaseURL: host, HTTPClient: config.HTTPClient, UserAgent: config.UserAgent},
	}
}

// Host returns the configured Data API host.
func (c *Client) Host() string { return c.host }

// GetStatus returns Data API ingestion and serving freshness via GET /v2/status.
func (c *Client) GetStatus(ctx context.Context, out *ServiceStatus) error {
	if out == nil {
		return ErrNilOutput
	}
	var env Envelope[ServiceStatus]
	if err := c.http.GetJSON(ctx, "/v2/status", nil, polyhttp.AuthNone, &env); err != nil {
		return err
	}
	*out = env.Data
	return nil
}

// GetPositions writes a cursor-paginated page of positions into out via GET /v2/positions.
// Covers open, redeemable, redeemable-lost, mergeable, closed, and market-anchored reads.
func (c *Client) GetPositions(ctx context.Context, params *PositionParams, out *Page[Position]) error {
	if params == nil {
		return errors.New("data: position params are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	user := strings.TrimSpace(params.User)
	if params.User != "" {
		if err := validateUser(user); err != nil {
			return err
		}
	}
	conditions, err := normalizeConditions(params.Conditions, marketCondition)
	if err != nil {
		return err
	}
	if user == "" && len(conditions) == 0 {
		return errors.New("data: positions requires user or condition")
	}
	if user == "" && len(conditions) != 1 {
		return errors.New("data: market-anchored positions (empty user) requires exactly 1 condition")
	}
	eventIDs, err := normalizeEventIDs(params.EventIDs)
	if err != nil {
		return err
	}
	if len(eventIDs) > 0 {
		if user == "" {
			return errors.New("data: positions event_id filter requires user")
		}
		if len(conditions) > 0 {
			return errors.New("data: positions cannot combine condition and event_id filters")
		}
	}
	if params.IncludeArchived != nil && *params.IncludeArchived && params.Status == PositionStatusClosed {
		return errors.New("data: include_archived=true is not supported for status=CLOSED")
	}
	if err := params.validateFilters(user); err != nil {
		return err
	}
	if err := validatePageLimit("positions", params.Limit, 1000); err != nil {
		return err
	}
	if strings.EqualFold(params.SortBy, "AVG_PRICE") &&
		(params.Status == PositionStatusRedeemableLost || (params.Status == PositionStatusClosed && user != "")) {
		return fmt.Errorf("data: sort_by=AVG_PRICE is not supported for status=%s", params.Status)
	}
	return c.http.GetJSON(ctx, "/v2/positions", params.valuesWith(user, conditions, eventIDs), polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetPositionsSnapshot writes a wallet's end-of-day positions snapshot into out
// via GET /v2/positions/snapshot (for tax and accounting exports).
func (c *Client) GetPositionsSnapshot(ctx context.Context, params *PositionsSnapshotParams, out *PositionsSnapshotPage) error {
	if params == nil {
		return errors.New("data: positions snapshot params are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	user := strings.TrimSpace(params.User)
	date := strings.TrimSpace(params.Date)
	cursor := strings.TrimSpace(params.Cursor)
	if err := validateUser(user); err != nil {
		return err
	}
	if date == "" && cursor == "" {
		return errors.New("data: date (YYYY-MM-DD) is required when cursor is empty")
	}
	if date != "" {
		if _, err := time.Parse(time.DateOnly, date); err != nil || date < "2025-12-31" || date >= time.Now().UTC().Format(time.DateOnly) {
			return errors.New("data: snapshot date must be a completed UTC day (YYYY-MM-DD) on or after 2025-12-31")
		}
	}
	if err := validatePageLimit("positions snapshot", params.Limit, 1000); err != nil {
		return err
	}
	q := url.Values{}
	setString(q, "user", user)
	setString(q, "date", date)
	setInt(q, "limit", params.Limit)
	setString(q, "cursor", cursor)
	return c.http.GetJSON(ctx, "/v2/positions/snapshot", q, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetValue returns a wallet's total portfolio value via GET /v2/value.
func (c *Client) GetValue(ctx context.Context, user string, conditions []string, out *PortfolioValue) error {
	user = strings.TrimSpace(user)
	if out == nil {
		return ErrNilOutput
	}
	if err := validateUser(user); err != nil {
		return err
	}
	conditions, err := normalizeConditions(conditions, marketCondition)
	if err != nil {
		return err
	}
	q := url.Values{"user": []string{user}}
	setJoinedList(q, "condition", conditions)
	var env Envelope[PortfolioValue]
	if err := c.http.GetJSON(ctx, "/v2/value", q, polyhttp.AuthNone, &env); err != nil {
		return err
	}
	*out = env.Data
	return nil
}

// GetTrades writes a cursor-paginated trade feed into out via GET /v2/trades.
func (c *Client) GetTrades(ctx context.Context, params *TradeParams, out *Page[Trade]) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if params != nil {
		conditions, err := normalizeConditions(params.Conditions, feedCondition)
		if err != nil {
			return err
		}
		eventIDs, err := normalizeEventIDs(params.EventIDs)
		if err != nil {
			return err
		}
		if len(conditions) > 0 && len(eventIDs) > 0 {
			return errors.New("data: trades cannot combine condition and event_id filters")
		}
		if err := params.validateFilters(); err != nil {
			return err
		}
		if err := validatePageLimit("trades", params.Limit, 1000); err != nil {
			return err
		}
		q = params.valuesWith(conditions, eventIDs)
	}
	return c.http.GetJSON(ctx, "/v2/trades", q, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetActivity writes a cursor-paginated account activity feed into out via GET /v2/activity.
func (c *Client) GetActivity(ctx context.Context, params *ActivityParams, out *Page[Activity]) error {
	if params == nil {
		return errors.New("data: activity params are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	user := strings.TrimSpace(params.User)
	if err := validateUser(user); err != nil {
		return err
	}
	conditions, err := normalizeConditions(params.Conditions, feedCondition)
	if err != nil {
		return err
	}
	eventIDs, err := normalizeEventIDs(params.EventIDs)
	if err != nil {
		return err
	}
	if len(conditions) > 0 && len(eventIDs) > 0 {
		return errors.New("data: activity cannot combine condition and event_id filters")
	}
	if err := params.validateFilters(); err != nil {
		return err
	}
	if err := validatePageLimit("activity", params.Limit, 1000); err != nil {
		return err
	}
	return c.http.GetJSON(ctx, "/v2/activity", params.valuesWith(user, conditions, eventIDs), polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetHolders writes top holders grouped by outcome token into out via GET /v2/holders.
func (c *Client) GetHolders(ctx context.Context, params *HoldersParams, out *Page[MetaHolder]) error {
	if params == nil {
		return errors.New("data: holders params are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	conditions, err := normalizeConditions(params.Conditions, marketCondition)
	if err != nil {
		return err
	}
	if len(conditions) == 0 {
		return errors.New("data: at least one condition is required")
	}
	if params.IncludePnL != nil && *params.IncludePnL {
		if len(conditions) != 1 {
			return errors.New("data: holders include_pnl=true requires exactly 1 condition")
		}
		if err := validatePageLimit("holders include_pnl=true", params.Limit, 100); err != nil {
			return err
		}
	} else if err := validatePageLimit("holders", params.Limit, 1000); err != nil {
		return err
	}
	return c.http.GetJSON(ctx, "/v2/holders", params.valuesWith(conditions), polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetOpenInterest returns priced gross open interest per market via GET /v2/oi.
func (c *Client) GetOpenInterest(ctx context.Context, conditions []string) ([]OpenInterest, error) {
	conditions, err := normalizeConditions(conditions, marketCondition)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	setJoinedList(q, "condition", conditions)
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
	eventIDs, err := normalizeEventIDs(eventIDs)
	if err != nil {
		return err
	}
	if out == nil {
		return ErrNilOutput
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
	user = strings.TrimSpace(user)
	if out == nil {
		return ErrNilOutput
	}
	if err := validateUser(user); err != nil {
		return err
	}
	var env Envelope[Approvals]
	if err := c.http.GetJSON(ctx, "/v2/approvals", url.Values{"user": []string{user}}, polyhttp.AuthNone, &env); err != nil {
		return err
	}
	*out = env.Data
	return nil
}

// GetResolutions returns complete resolution state (including UMA state for V2 markets) via GET /v2/resolutions.
func (c *Client) GetResolutions(ctx context.Context, params *ResolutionsParams) ([]Resolution, error) {
	if params == nil {
		return nil, errors.New("data: resolutions params are nil")
	}
	questionID := strings.TrimSpace(params.QuestionID)
	questionIDs := cleanStringSlice(params.QuestionIDs)
	conditions, err := normalizeConditions(params.Conditions, marketCondition)
	if err != nil {
		return nil, err
	}
	qids := len(questionIDs)
	if questionID != "" {
		qids++
	}
	if qids > 1 {
		return nil, errors.New("data: resolutions supports at most 1 question_id")
	}
	if questionID != "" && !validHexID(questionID, 64) || len(questionIDs) == 1 && !validHexID(questionIDs[0], 64) {
		return nil, errors.New("data: question_id must be a 0x-prefixed 32-byte hex value")
	}
	eventIDs, err := normalizeEventIDs(params.EventIDs)
	if err != nil {
		return nil, err
	}
	selectors := 0
	if qids > 0 {
		selectors++
	}
	if len(conditions) > 0 {
		selectors++
	}
	if len(eventIDs) > 0 {
		selectors++
	}
	if selectors != 1 {
		return nil, errors.New("data: resolutions requires exactly one selector family (question_id, condition, or event_id)")
	}
	var env Envelope[[]Resolution]
	if err := c.http.GetJSON(ctx, "/v2/resolutions", params.valuesWith(questionID, questionIDs, conditions, eventIDs), polyhttp.AuthNone, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

// GetTokens resolves up to 50 token IDs or all tokens of up to 10 conditions via GET /v2/tokens.
func (c *Client) GetTokens(ctx context.Context, params *TokensParams) ([]TokenRef, error) {
	if params == nil {
		return nil, errors.New("data: tokens params are nil")
	}
	tokenIDs := cleanStringSlice(params.TokenIDs)
	conditions := cleanStringSlice(params.Conditions)
	hasTokens := len(tokenIDs) > 0
	hasConditions := len(conditions) > 0
	if hasTokens == hasConditions {
		return nil, errors.New("data: tokens requires setting exactly one of token_id or condition")
	}
	var err error
	if hasTokens {
		tokenIDs, err = normalizeLookupIDs(tokenIDs, tokenLookup)
	} else {
		conditions, err = normalizeLookupIDs(conditions, feedCondition)
	}
	if err != nil {
		return nil, err
	}
	if len(tokenIDs) > MaxTokenLookupIDs {
		return nil, fmt.Errorf("data: tokens supports at most %d token_ids, got %d", MaxTokenLookupIDs, len(tokenIDs))
	}
	if err := validateConditionsLimit(conditions, MaxTokenLookupConditions); err != nil {
		return nil, err
	}
	var env Envelope[[]TokenRef]
	if err := c.http.GetJSON(ctx, "/v2/tokens", params.valuesWith(tokenIDs, conditions), polyhttp.AuthNone, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

// GetPricesHistory writes price-history observations for one outcome token into out via GET /v2/prices-history.
func (c *Client) GetPricesHistory(ctx context.Context, params *PriceHistoryParams, out *Page[PricePoint]) error {
	if params == nil {
		return errors.New("data: price history params are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	tokenID := strings.TrimSpace(params.TokenID)
	if tokenID == "" {
		return errors.New("data: token_id is required")
	}
	if params.Start < 0 || params.End < 0 || params.AsOf < 0 {
		return errors.New("data: prices-history start, end, and as_of must be non-negative")
	}
	if params.End > 0 && params.Start <= 0 {
		return errors.New("data: prices-history end requires a positive start")
	}
	if params.End > 0 && params.End <= params.Start {
		return errors.New("data: prices-history end must be greater than start")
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
		return errors.New("data: prices-history start/end, interval, and as_of are mutually exclusive")
	}
	if modes == 0 && strings.TrimSpace(params.Cursor) == "" {
		return errors.New("data: prices-history requires one of start/end, interval, as_of, or cursor")
	}
	if hasAsOf && (params.BucketSeconds != 0 || params.Limit != 0 || strings.TrimSpace(params.Cursor) != "") {
		return errors.New("data: prices-history cannot combine as_of with bucket_seconds, limit or cursor")
	}
	if hasRange {
		end := params.End
		if end == 0 {
			end = time.Now().Unix()
		}
		if end <= params.Start || end-params.Start > 15*86400 {
			return errors.New("data: prices-history window must be positive and at most 15 days")
		}
	}
	minimum := int64(60)
	switch params.Interval {
	case "", "1h", "6h", "1d":
	case "1w":
		minimum = 300
	case "1m", "all", "max":
		minimum = 600
	default:
		return errors.New("data: invalid prices-history interval")
	}
	if params.BucketSeconds != 0 && (params.BucketSeconds < minimum || params.BucketSeconds > 86400) {
		return fmt.Errorf("data: prices-history bucket_seconds must be between %d and 86400", minimum)
	}
	if err := validatePageLimit("prices-history", params.Limit, 10000); err != nil {
		return err
	}
	return c.http.GetJSON(ctx, "/v2/prices-history", params.valuesWith(tokenID), polyhttp.AuthNone, polyhttp.Fresh(out))
}

func validPnlInterval(value string) bool {
	switch strings.ToLower(value) {
	case "max", "all", "1m", "1w", "1d", "12h", "6h":
		return true
	}
	return false
}

func validPnlFidelity(value string) bool {
	switch strings.ToLower(value) {
	case "1d", "18h", "12h", "3h", "1h":
		return true
	}
	return false
}

// GetUserPnL returns a wallet's cumulative PnL series via GET /v2/user-pnl.
func (c *Client) GetUserPnL(ctx context.Context, params *UserPnlParams, out *UserPnlSeries) error {
	if params == nil {
		return errors.New("data: user pnl params are nil")
	}
	user := strings.TrimSpace(params.User)
	if out == nil {
		return ErrNilOutput
	}
	if err := validateUser(user); err != nil {
		return err
	}
	query := *params
	query.Interval = strings.ToLower(query.Interval)
	query.Fidelity = strings.ToLower(query.Fidelity)
	if query.Interval != "" && !validPnlInterval(query.Interval) {
		return fmt.Errorf("data: invalid user pnl interval %q", params.Interval)
	}
	if query.Fidelity != "" && !validPnlFidelity(query.Fidelity) {
		return fmt.Errorf("data: invalid user pnl fidelity %q", params.Fidelity)
	}
	var env Envelope[*struct {
		UserPnlSeries
		Points []pnlPoint `json:"points"`
	}]
	if err := c.http.GetJSON(ctx, "/v2/user-pnl", query.valuesWith(user), polyhttp.AuthNone, &env); err != nil {
		return err
	}
	series := env.Data
	if series == nil || series.Points == nil || strings.TrimSpace(series.ProxyWallet) == "" || !validPnlInterval(series.Interval) ||
		!validPnlFidelity(series.Fidelity) || !validPnlFidelity(series.SourceFidelity) {
		return errors.New("data: incomplete user pnl series")
	}
	if (query.Interval != "" && !strings.EqualFold(series.Interval, query.Interval)) ||
		(query.Fidelity != "" && !strings.EqualFold(series.Fidelity, query.Fidelity)) {
		return errors.New("data: user pnl response does not match requested window")
	}
	result := series.UserPnlSeries
	result.Points = make([]UserPnlPoint, len(series.Points))
	for i := range series.Points {
		result.Points[i] = UserPnlPoint(series.Points[i])
	}
	*out = result
	return nil
}

// GetUserStats writes a wallet's profile stats card into out via GET /v2/user-stats.
// Returns ErrNotFound when the user is unknown (data: null).
func (c *Client) GetUserStats(ctx context.Context, user string, out *UserStats) error {
	user = strings.TrimSpace(user)
	if out == nil {
		return ErrNilOutput
	}
	if err := validateUser(user); err != nil {
		return err
	}
	var env Envelope[*struct {
		UserStats
		AllTimePnL *pnlPoint `json:"all_time_pnl"`
	}]
	if err := c.http.GetJSON(ctx, "/v2/user-stats", url.Values{"user": []string{user}}, polyhttp.AuthNone, &env); err != nil {
		return err
	}
	if env.Data == nil {
		return ErrNotFound
	}
	*out = env.Data.UserStats
	out.AllTimePnL = (*UserPnlPoint)(env.Data.AllTimePnL)
	return nil
}

// GetUserVolume returns one wallet's trading volume over a window via GET /v2/user-volume.
func (c *Client) GetUserVolume(ctx context.Context, params *UserVolumeParams, out *UserVolume) error {
	if params == nil {
		return errors.New("data: user volume params are nil")
	}
	user := strings.TrimSpace(params.User)
	if out == nil {
		return ErrNilOutput
	}
	if err := validateUser(user); err != nil {
		return err
	}
	if err := validateRange(params.Start, params.End); err != nil {
		return err
	}
	var env Envelope[walletActivity]
	if err := c.http.GetJSON(ctx, "/v2/user-volume", params.valuesWith(user), polyhttp.AuthNone, &env); err != nil {
		return err
	}
	volume, err := env.Data.volume()
	if err != nil {
		return err
	}
	*out = volume
	return nil
}

// GetLeaderboard writes a cursor-paginated trader leaderboard page into out via GET /v2/leaderboard.
func (c *Client) GetLeaderboard(ctx context.Context, params *LeaderboardParams, out *Page[LeaderboardEntry]) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if params != nil {
		if err := validatePageLimit("leaderboard", params.Limit, 1000); err != nil {
			return err
		}
		q = params.values()
	}
	return c.http.GetJSON(ctx, "/v2/leaderboard", q, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetUserLeaderboardRank writes a single user's leaderboard standing into out via GET /v2/leaderboard?user=...
// Returns ErrNotFound when the user has no ranking entry (data: null).
func (c *Client) GetUserLeaderboardRank(ctx context.Context, params *UserLeaderboardParams, out *LeaderboardUserEntry) error {
	if params == nil {
		return errors.New("data: user leaderboard params are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	user := strings.TrimSpace(params.User)
	if err := validateUser(user); err != nil {
		return err
	}
	var env Envelope[*LeaderboardUserEntry]
	if err := c.http.GetJSON(ctx, "/v2/leaderboard", params.valuesWith(user), polyhttp.AuthNone, &env); err != nil {
		return err
	}
	if env.Data == nil {
		return ErrNotFound
	}
	*out = *env.Data
	return nil
}

// GetBiggestWinners writes the biggest single winning positions into out via GET /v2/biggest-winners.
func (c *Client) GetBiggestWinners(ctx context.Context, params *BiggestWinnersParams, out *Page[BiggestWinner]) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if params != nil {
		if err := validatePageLimit("biggest-winners", params.Limit, 1000); err != nil {
			return err
		}
		q = params.values()
	}
	return c.http.GetJSON(ctx, "/v2/biggest-winners", q, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetBuilderLeaderboard writes the ranked builder leaderboard into out via GET /v2/builders/leaderboard.
func (c *Client) GetBuilderLeaderboard(ctx context.Context, params *BuilderLeaderboardParams, out *Page[BuilderStanding]) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if params != nil {
		if err := validatePageLimit("builders leaderboard", params.Limit, 1000); err != nil {
			return err
		}
		q = params.values()
	}
	return c.http.GetJSON(ctx, "/v2/builders/leaderboard", q, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetBuilderVolume returns the per-builder volume time series via GET /v2/builders/volume.
func (c *Client) GetBuilderVolume(ctx context.Context, params *BuilderVolumeParams) ([]BuilderVolumePoint, error) {
	var q url.Values
	if params != nil {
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
		q = params.values()
	}
	var env Envelope[[]BuilderVolumePoint]
	if err := c.http.GetJSON(ctx, "/v2/builders/volume", q, polyhttp.AuthNone, &env); err != nil {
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

func setFloat(q url.Values, key string, val *float64) {
	if val != nil {
		q.Set(key, strconv.FormatFloat(*val, 'f', -1, 64))
	}
}

func setJoinedList(q url.Values, key string, vals []string) {
	if len(vals) > 0 {
		q.Set(key, strings.Join(vals, ","))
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
