package perps

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/bububa/polymarket-client/shared"
)

// RewardPrograms describes published liquidity programs and competitions.
// Account-specific amounts are present only when the venue grants access.
type RewardPrograms struct {
	ServerTime               int64             `json:"server_time,omitempty"`
	HasAccount               *bool             `json:"has_account,omitempty"`
	Pools                    []RewardPool      `json:"pools,omitempty"`
	PoolsAccountTotal        json.RawMessage   `json:"pools_account_total,omitempty"`
	Competitions             []json.RawMessage `json:"competitions,omitempty"`
	CompetitionsAccountTotal json.RawMessage   `json:"competitions_account_total,omitempty"`
}

// UnmarshalJSON decodes the reward pools and competitions.
func (r *RewardPrograms) UnmarshalJSON(data []byte) error {
	type programs RewardPrograms
	response := struct {
		programs
		Pools        shared.Slice[RewardPool]      `json:"pools,omitempty"`
		Competitions shared.Slice[json.RawMessage] `json:"competitions,omitempty"`
	}{programs: programs(*r), Pools: r.Pools, Competitions: r.Competitions}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.programs.Pools = response.Pools
	response.programs.Competitions = response.Competitions
	*r = RewardPrograms(response.programs)
	return nil
}

// RewardPool contains the published programs for one market.
type RewardPool struct {
	InstrumentID InstrumentID    `json:"instrument_id,omitempty"`
	Programs     []RewardProgram `json:"programs,omitempty"`
	AccountTotal json.RawMessage `json:"account_total,omitempty"`
}

// UnmarshalJSON decodes the programs within one reward pool.
func (p *RewardPool) UnmarshalJSON(data []byte) error {
	type pool RewardPool
	response := struct {
		pool
		Programs shared.Slice[RewardProgram] `json:"programs,omitempty"`
	}{pool: pool(*p), Programs: p.Programs}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.pool.Programs = response.Programs
	*p = RewardPool(response.pool)
	return nil
}

// RewardProgram describes a published pool and its program-specific terms.
type RewardProgram struct {
	Kind           string          `json:"kind,omitempty"`
	ID             string          `json:"id,omitempty"`
	Label          string          `json:"label,omitempty"`
	Status         string          `json:"status,omitempty"`
	Start          *int64          `json:"start,omitempty"`
	End            *int64          `json:"end,omitempty"`
	Instruments    []InstrumentID  `json:"instruments,omitempty"`
	Pool           *string         `json:"pool,omitempty"`
	Group          string          `json:"group,omitempty"`
	MinVolume      string          `json:"min_volume,omitempty"`
	MaxPerAccount  string          `json:"max_per_account,omitempty"`
	Account        json.RawMessage `json:"account,omitempty"`
	PayoutSchedule string          `json:"payout_schedule,omitempty"`
	PayoutLabel    string          `json:"payout_label,omitempty"`
	PayoutAt       *int64          `json:"payout_at,omitempty"`
	Terms          json.RawMessage `json:"terms,omitempty"`
}

// GetRewardPrograms reads published reward terms anonymously.
func (c *Client) GetRewardPrograms(ctx context.Context, out *RewardPrograms) error {
	return getInto(ctx, c, "rewards", nil, out)
}

// GetAccountRewardPrograms uses credentials to also request the account's program earnings.
func (c *Client) GetAccountRewardPrograms(ctx context.Context, out *RewardPrograms) error {
	return credentialRequest(ctx, c, http.MethodGet, "/v1/info/rewards", nil, nil, out)
}

// GetTakerRewards reads the exchange's public view of a taker reward program.
func (c *Client) GetTakerRewards(ctx context.Context, program string, out *json.RawMessage) error {
	if out == nil {
		return ErrNilOutput
	}
	if strings.TrimSpace(program) == "" {
		return errors.New("perps: taker reward program is required")
	}
	return getInto(ctx, c, "taker-rewards", url.Values{"program": {program}}, out)
}

// GetTakerRewardsAccount reads the public account view of a taker reward program.
func (c *Client) GetTakerRewardsAccount(ctx context.Context, program, address string, out *json.RawMessage) error {
	if out == nil {
		return ErrNilOutput
	}
	if strings.TrimSpace(program) == "" || !validAddress(address) {
		return errors.New("perps: taker reward program and valid account address are required")
	}
	return getInto(ctx, c, "taker-rewards/account", url.Values{"program": {program}, "address": {address}}, out)
}

// BuilderStatsPeriod selects the rolling period for public Builder statistics.
type BuilderStatsPeriod string

const (
	BuilderStatsDay     BuilderStatsPeriod = "1d"
	BuilderStatsWeek    BuilderStatsPeriod = "1w"
	BuilderStatsMonth   BuilderStatsPeriod = "1m"
	BuilderStatsYear    BuilderStatsPeriod = "1y"
	BuilderStatsAllTime BuilderStatsPeriod = "alltime"
)

// BuilderStats contains public Builder volume and fees by fee asset.
type BuilderStats struct {
	Address        string              `json:"address,omitempty"`
	Name           *string             `json:"name,omitempty"`
	Period         BuilderStatsPeriod  `json:"period,omitempty"`
	StartTimestamp int64               `json:"start_timestamp,omitempty"`
	EndTimestamp   int64               `json:"end_timestamp,omitempty"`
	AsOfSequence   uint64              `json:"as_of_sequence,omitempty"`
	UserCount      uint64              `json:"user_count,omitempty"`
	Data           []BuilderStatsAsset `json:"data,omitempty"`
}

// BuilderStatsAsset groups volume and signed fees denominated in one fee asset.
type BuilderStatsAsset struct {
	FeeAsset      string            `json:"fee_asset,omitempty"`
	Volume        string            `json:"volume,omitempty"`
	ExchangeFee   string            `json:"exchange_fee,omitempty"`
	BuilderFee    string            `json:"builder_fee,omitempty"`
	VolumeByAsset []json.RawMessage `json:"volume_by_asset,omitempty"`
}

// UnmarshalJSON decodes the volume records within one fee asset.
func (s *BuilderStatsAsset) UnmarshalJSON(data []byte) error {
	type asset BuilderStatsAsset
	response := struct {
		asset
		VolumeByAsset shared.Slice[json.RawMessage] `json:"volume_by_asset,omitempty"`
	}{asset: asset(*s), VolumeByAsset: s.VolumeByAsset}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.asset.VolumeByAsset = response.VolumeByAsset
	*s = BuilderStatsAsset(response.asset)
	return nil
}

// GetBuilderStats reads a Builder's public statistics for the selected period.
func (c *Client) GetBuilderStats(ctx context.Context, address string, period BuilderStatsPeriod, out *BuilderStats) error {
	if out == nil {
		return ErrNilOutput
	}
	if !validAddress(address) {
		return errors.New("perps: invalid builder address")
	}
	switch period {
	case BuilderStatsDay, BuilderStatsWeek, BuilderStatsMonth, BuilderStatsYear, BuilderStatsAllTime:
	default:
		return errors.New("perps: invalid builder statistics period")
	}
	var response struct {
		BuilderStats
		Data shared.Slice[BuilderStatsAsset] `json:"data,omitempty"`
	}
	if err := getInto(ctx, c, "builder-stats", url.Values{"address": {address}, "period": {string(period)}}, &response); err != nil {
		return err
	}
	response.BuilderStats.Data = response.Data
	*out = response.BuilderStats
	return nil
}

// LeaderboardWinsParams selects the ranking window and maximum number of wins.
type LeaderboardWinsParams struct {
	Window LeaderboardWindow
	Limit  int
}

// LeaderboardWins lists large realized wins over a public ranking window.
type LeaderboardWins struct {
	Window    LeaderboardWindow `json:"window,omitempty"`
	Timestamp int64             `json:"timestamp,omitempty"`
	Entries   []LeaderboardWin  `json:"entries,omitempty"`
}

// UnmarshalJSON decodes the published leaderboard wins.
func (l *LeaderboardWins) UnmarshalJSON(data []byte) error {
	type wins LeaderboardWins
	response := struct {
		wins
		Entries shared.Slice[LeaderboardWin] `json:"entries,omitempty"`
	}{wins: wins(*l), Entries: l.Entries}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.wins.Entries = response.Entries
	*l = LeaderboardWins(response.wins)
	return nil
}

// LeaderboardWin is a profitable closed position and its recorded leverage.
type LeaderboardWin struct {
	Rank         uint64       `json:"rank,omitempty"`
	Account      string       `json:"account,omitempty"`
	InstrumentID InstrumentID `json:"instrument_id,omitempty"`
	Symbol       string       `json:"symbol,omitempty"`
	Side         TradeSide    `json:"side,omitempty"`
	PnL          string       `json:"pnl,omitempty"`
	Timestamp    int64        `json:"timestamp,omitempty"`
	Leverage     *uint32      `json:"leverage,omitempty"`
}

// GetLeaderboardWins reads the published wins leaderboard.
func (c *Client) GetLeaderboardWins(ctx context.Context, params *LeaderboardWinsParams, out *LeaderboardWins) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return getInto(ctx, c, "leaderboard/wins", nil, out)
	}
	switch params.Window {
	case "", LeaderboardDay, LeaderboardWeek, LeaderboardMonth, LeaderboardAll:
	default:
		return errors.New("perps: invalid leaderboard window")
	}
	q := make(url.Values)
	setOptionalQuery(q, "window", string(params.Window))
	if err := setLimitOffset(q, params.Limit, 0); err != nil {
		return err
	}
	return getInto(ctx, c, "leaderboard/wins", q, out)
}
