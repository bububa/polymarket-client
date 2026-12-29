package perps

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"

	"github.com/bububa/polymarket-client/shared"
)

// LeaderboardWindow selects a UTC-anchored ranking interval.
type LeaderboardWindow string

const (
	LeaderboardDay   LeaderboardWindow = "day"
	LeaderboardWeek  LeaderboardWindow = "week"
	LeaderboardMonth LeaderboardWindow = "month"
	LeaderboardAll   LeaderboardWindow = "all"
)

// LeaderboardSort is the ranking metric for the global leaderboard.
type LeaderboardSort string

const (
	LeaderboardPnL          LeaderboardSort = "pnl"
	LeaderboardNotional     LeaderboardSort = "notional"
	LeaderboardAccountValue LeaderboardSort = "account_value"
	LeaderboardROI          LeaderboardSort = "roi"
)

// LeaderboardParams filters the global board and optionally adds an account's standing.
type LeaderboardParams struct {
	Window  LeaderboardWindow
	SortBy  LeaderboardSort
	Limit   int
	Offset  int
	Address string
}

// LeaderboardEntry is an account's ranking and performance. An unranked
// account requested by address has no rank.
type LeaderboardEntry struct {
	Rank              *uint64        `json:"rank,omitempty"`
	Account           string         `json:"account,omitempty"`
	PnL               string         `json:"pnl,omitempty"`
	Notional          string         `json:"notional,omitempty"`
	AccountValue      string         `json:"account_value,omitempty"`
	ROI               string         `json:"roi,omitempty"`
	InstrumentsTraded *uint64        `json:"instruments_traded,omitempty"`
	TopInstrumentIDs  []InstrumentID `json:"top_instrument_ids,omitempty"`
}

// Leaderboard is one page of the global Perps leaderboard.
type Leaderboard struct {
	Window    LeaderboardWindow  `json:"window,omitempty"`
	SortBy    LeaderboardSort    `json:"sort_by,omitempty"`
	Timestamp int64              `json:"timestamp,omitempty"`
	Total     uint64             `json:"total,omitempty"`
	Entries   []LeaderboardEntry `json:"entries,omitempty"`
	Account   *LeaderboardEntry  `json:"account,omitempty"`
}

// UnmarshalJSON decodes a leaderboard page.
func (l *Leaderboard) UnmarshalJSON(data []byte) error {
	type leaderboard Leaderboard
	response := struct {
		leaderboard
		Entries shared.Slice[LeaderboardEntry] `json:"entries,omitempty"`
	}{leaderboard: leaderboard(*l), Entries: l.Entries}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.leaderboard.Entries = response.Entries
	*l = Leaderboard(response.leaderboard)
	return nil
}

// GetLeaderboard retrieves a page of the anonymous global leaderboard.
func (c *Client) GetLeaderboard(ctx context.Context, params *LeaderboardParams, out *Leaderboard) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return getInto(ctx, c, "leaderboard", nil, out)
	}
	switch params.Window {
	case "", LeaderboardDay, LeaderboardWeek, LeaderboardMonth, LeaderboardAll:
	default:
		return errors.New("perps: invalid leaderboard window")
	}
	switch params.SortBy {
	case "", LeaderboardPnL, LeaderboardNotional, LeaderboardAccountValue, LeaderboardROI:
	default:
		return errors.New("perps: invalid leaderboard ranking metric")
	}
	q := make(url.Values)
	setOptionalQuery(q, "window", string(params.Window))
	setOptionalQuery(q, "sort_by", string(params.SortBy))
	if err := setLimitOffset(q, params.Limit, params.Offset); err != nil {
		return err
	}
	if err := setOptionalAddress(q, params.Address); err != nil {
		return err
	}
	return getInto(ctx, c, "leaderboard", q, out)
}

// CompetitionSummary describes a trading competition in the public list.
type CompetitionSummary struct {
	ID               uint64 `json:"competition_id,omitempty"`
	Number           uint64 `json:"number,omitempty"`
	Name             string `json:"name,omitempty"`
	SectorLabel      string `json:"sector_label,omitempty"`
	BoostDescription string `json:"boost_description,omitempty"`
	Status           string `json:"status,omitempty"`
	StartTime        int64  `json:"start_time,omitempty"`
	EndTime          int64  `json:"end_time,omitempty"`
	PrizePool        string `json:"prize_pool,omitempty"`
	PrizeAssetID     uint64 `json:"prize_asset_id,omitempty"`
	Internal         bool   `json:"internal,omitempty"`
	AwardKind        string `json:"award_kind,omitempty"`
	Featured         *bool  `json:"featured,omitempty"`
	Slug             string `json:"slug,omitempty"`
}

// CompetitionList includes the exchange's suggested live and landing competition.
type CompetitionList struct {
	Timestamp int64                `json:"timestamp,omitempty"`
	LiveID    *uint64              `json:"live_competition_id,omitempty"`
	LiveIDs   []uint64             `json:"live_competition_ids,omitempty"`
	LandingID *uint64              `json:"landing_competition_id,omitempty"`
	Items     []CompetitionSummary `json:"competitions,omitempty"`
}

// Competition includes the ranking and prize rules for a single competition.
type Competition struct {
	CompetitionSummary
	AllMarkets               bool                   `json:"all_markets,omitempty"`
	Markets                  []CompetitionMarket    `json:"markets,omitempty"`
	MinVolume                string                 `json:"min_volume,omitempty"`
	CountUnrealized          bool                   `json:"count_unrealized,omitempty"`
	PrizeTiers               []CompetitionPrizeTier `json:"prize_tiers,omitempty"`
	PaidPlaces               uint64                 `json:"paid_places,omitempty"`
	StartTradingInstrumentID *InstrumentID          `json:"start_trading_instrument_id,omitempty"`
	UpdatedAt                *int64                 `json:"updated_at,omitempty"`
	Ranked                   uint64                 `json:"ranked,omitempty"`
	Participants             uint64                 `json:"participants,omitempty"`
	PrizeCutoffScore         *string                `json:"prize_cutoff_score,omitempty"`
	FinalResults             bool                   `json:"final_results,omitempty"`
	ScoringVersion           uint64                 `json:"scoring_version,omitempty"`
	Award                    *CompetitionAward      `json:"award,omitempty"`
	TotalTickets             *uint64                `json:"total_tickets,omitempty"`
	RequiresPositivePnL      *bool                  `json:"requires_positive_pnl,omitempty"`
}

// CompetitionAward describes how prizes are awarded, including lottery ticket rules.
type CompetitionAward struct {
	Kind                 string  `json:"kind,omitempty"`
	ScoreFormula         string  `json:"score_formula,omitempty"`
	TicketRule           string  `json:"ticket_rule,omitempty"`
	TicketUnit           string  `json:"ticket_unit,omitempty"`
	MaxTicketsPerAccount *uint64 `json:"max_tickets_per_account,omitempty"`
	SeedCommitment       string  `json:"seed_commitment,omitempty"`
}

// CompetitionMarket states one instrument's competition volume multiplier.
type CompetitionMarket struct {
	InstrumentID InstrumentID `json:"instrument_id,omitempty"`
	Boost        string       `json:"boost,omitempty"`
}

// CompetitionPrizeTier defines the payout for a range of ranks.
type CompetitionPrizeTier struct {
	FromRank uint64 `json:"from_rank,omitempty"`
	ToRank   uint64 `json:"to_rank,omitempty"`
	Amount   string `json:"amount,omitempty"`
}

// CompetitionLeaderboardParams selects a page of the published standings.
type CompetitionLeaderboardParams struct {
	CompetitionID      uint64
	Limit              int
	Offset             int
	IncludeUnqualified *bool
	// Cohort selects a standings group, such as "raffle". Empty uses the venue default.
	Cohort string
}

// CompetitionLeaderboard is one page of published standings.
type CompetitionLeaderboard struct {
	CompetitionID uint64             `json:"competition_id,omitempty"`
	Cohort        string             `json:"cohort,omitempty"`
	Status        string             `json:"status,omitempty"`
	UpdatedAt     *int64             `json:"updated_at,omitempty"`
	Total         uint64             `json:"total,omitempty"`
	Offset        uint64             `json:"offset,omitempty"`
	FinalResults  bool               `json:"final_results,omitempty"`
	NextUpdateAt  *int64             `json:"next_update_at,omitempty"`
	Entries       []CompetitionEntry `json:"entries,omitempty"`
}

// CompetitionEntry holds an account's performance and optional ranking and payout.
type CompetitionEntry struct {
	Rank              *uint64        `json:"rank,omitempty"`
	Tickets           *uint64        `json:"tickets,omitempty"`
	Account           string         `json:"account,omitempty"`
	Score             string         `json:"score,omitempty"`
	PnL               string         `json:"pnl,omitempty"`
	RealizedPnL       string         `json:"realized_pnl,omitempty"`
	UnrealizedPnL     string         `json:"unrealized_pnl,omitempty"`
	Volume            string         `json:"volume,omitempty"`
	BoostedVolume     string         `json:"boosted_volume,omitempty"`
	FirstFillAt       *int64         `json:"first_fill_at,omitempty"`
	Qualified         *bool          `json:"qualified,omitempty"`
	Prize             *string        `json:"prize,omitempty"`
	RowState          string         `json:"row_state,omitempty"`
	PayoutTxHash      *string        `json:"payout_tx_hash,omitempty"`
	PaidAt            *int64         `json:"paid_at,omitempty"`
	InstrumentsTraded *uint64        `json:"instruments_traded,omitempty"`
	TopInstrumentIDs  []InstrumentID `json:"top_instrument_ids,omitempty"`
}

// CompetitionAccount is an account's standing and positions at the start of a competition.
type CompetitionAccount struct {
	CompetitionEntry
	CompetitionID         uint64                      `json:"competition_id,omitempty"`
	Status                string                      `json:"status,omitempty"`
	UpdatedAt             *int64                      `json:"updated_at,omitempty"`
	NextUpdateAt          *int64                      `json:"next_update_at,omitempty"`
	Fees                  string                      `json:"fees,omitempty"`
	Funding               string                      `json:"funding,omitempty"`
	MinVolume             string                      `json:"min_volume,omitempty"`
	VolumeToQualify       string                      `json:"volume_to_qualify,omitempty"`
	QualificationProgress string                      `json:"qualification_progress,omitempty"`
	SpotsFromPrizeZone    *int64                      `json:"spots_from_prize_zone,omitempty"`
	ScoreToPrizeZone      *string                     `json:"score_to_prize_zone,omitempty"`
	LockedPositions       []CompetitionLockedPosition `json:"locked_positions,omitempty"`
}

// CompetitionLockedPosition describes a position held when the competition started.
type CompetitionLockedPosition struct {
	InstrumentID InstrumentID `json:"instrument_id,omitempty"`
	SizeAtStart  string       `json:"size_at_start,omitempty"`
	ReleasedAt   *int64       `json:"released_at,omitempty"`
}

// CompetitionWidget reports the live competition, if any, and optional account progress.
type CompetitionWidget struct {
	NextUpdateAt          *int64  `json:"next_update_at,omitempty"`
	Timestamp             int64   `json:"timestamp,omitempty"`
	CompetitionID         *uint64 `json:"competition_id,omitempty"`
	Number                *uint64 `json:"number,omitempty"`
	EndTime               *int64  `json:"end_time,omitempty"`
	Rank                  *uint64 `json:"rank,omitempty"`
	Qualified             *bool   `json:"qualified,omitempty"`
	Tickets               *uint64 `json:"tickets,omitempty"`
	RowState              string  `json:"row_state,omitempty"`
	Volume                string  `json:"volume,omitempty"`
	MinVolume             string  `json:"min_volume,omitempty"`
	QualificationProgress string  `json:"qualification_progress,omitempty"`
	SpotsFromPrizeZone    *int64  `json:"spots_from_prize_zone,omitempty"`
	UpdatedAt             *int64  `json:"updated_at,omitempty"`
	// RescorePending preserves the optional gateway value, which is outside the public schema.
	RescorePending json.RawMessage `json:"rescore_pending,omitempty"`
}

// GetCompetitions retrieves the public competition list. An optional address
// filters visibility of internal competitions in the list.
func (c *Client) GetCompetitions(ctx context.Context, address string, out *CompetitionList) error {
	if out == nil {
		return ErrNilOutput
	}
	q := make(url.Values)
	if err := setOptionalAddress(q, address); err != nil {
		return err
	}
	var response struct {
		CompetitionList
		Items shared.Slice[CompetitionSummary] `json:"competitions,omitempty"`
	}
	if err := getInto(ctx, c, "competitions", q, &response); err != nil {
		return err
	}
	response.CompetitionList.Items = response.Items
	*out = response.CompetitionList
	return nil
}

// GetCompetition retrieves the details of one public competition.
func (c *Client) GetCompetition(ctx context.Context, id uint64, out *Competition) error {
	if out == nil {
		return ErrNilOutput
	}
	q, err := competitionQuery(id)
	if err != nil {
		return err
	}
	var response struct {
		Competition
		Markets    shared.Slice[CompetitionMarket]    `json:"markets,omitempty"`
		PrizeTiers shared.Slice[CompetitionPrizeTier] `json:"prize_tiers,omitempty"`
	}
	if err := getInto(ctx, c, "competition", q, &response); err != nil {
		return err
	}
	response.Competition.Markets = response.Markets
	response.Competition.PrizeTiers = response.PrizeTiers
	*out = response.Competition
	return nil
}

// GetCompetitionLeaderboard retrieves a page of a competition's standings.
func (c *Client) GetCompetitionLeaderboard(
	ctx context.Context, params *CompetitionLeaderboardParams, out *CompetitionLeaderboard,
) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return errors.New("perps: competition leaderboard params are required")
	}
	q, err := competitionQuery(params.CompetitionID)
	if err != nil {
		return err
	}
	if err := setLimitOffset(q, params.Limit, params.Offset); err != nil {
		return err
	}
	if params.IncludeUnqualified != nil {
		q.Set("include_unqualified", strconv.FormatBool(*params.IncludeUnqualified))
	}
	setOptionalQuery(q, "cohort", params.Cohort)
	var response struct {
		CompetitionLeaderboard
		Entries shared.Slice[CompetitionEntry] `json:"entries,omitempty"`
	}
	if err := getInto(ctx, c, "competition/leaderboard", q, &response); err != nil {
		return err
	}
	response.CompetitionLeaderboard.Entries = response.Entries
	*out = response.CompetitionLeaderboard
	return nil
}

// GetCompetitionAccount retrieves the public standing of one account.
func (c *Client) GetCompetitionAccount(ctx context.Context, id uint64, address string, out *CompetitionAccount) error {
	if out == nil {
		return ErrNilOutput
	}
	q, err := competitionQuery(id)
	if err != nil {
		return err
	}
	if !validAddress(address) {
		return errors.New("perps: valid competition account address is required")
	}
	q.Set("address", address)
	var response struct {
		CompetitionAccount
		LockedPositions shared.Slice[CompetitionLockedPosition] `json:"locked_positions,omitempty"`
	}
	if err := getInto(ctx, c, "competition/account", q, &response); err != nil {
		return err
	}
	response.CompetitionAccount.LockedPositions = response.LockedPositions
	*out = response.CompetitionAccount
	return nil
}

// GetCompetitionWidget retrieves live competition data and optional account progress.
func (c *Client) GetCompetitionWidget(ctx context.Context, address string, out *CompetitionWidget) error {
	if out == nil {
		return ErrNilOutput
	}
	q := make(url.Values)
	if err := setOptionalAddress(q, address); err != nil {
		return err
	}
	return getInto(ctx, c, "competition/widget", q, out)
}

func competitionQuery(id uint64) (url.Values, error) {
	if id == 0 {
		return nil, errors.New("perps: positive competition ID is required")
	}
	return url.Values{"competition_id": {strconv.FormatUint(id, 10)}}, nil
}
