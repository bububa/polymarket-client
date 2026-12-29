package perps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bububa/polymarket-client/perps/internal/wire"
	"github.com/bububa/polymarket-client/shared"
)

// InviteCheck reports whether a code can be used for signup.
type InviteCheck struct {
	Valid bool   `json:"valid,omitempty"`
	Error string `json:"error,omitempty"`
}

// AccountInvite is the primary invite returned by the create-or-get endpoint.
type AccountInvite struct {
	Code               string `json:"code,omitempty"`
	ReferralsAvailable uint64 `json:"referrals_available,omitempty"`
	CooldownMillis     uint64 `json:"cooldown_ms,omitempty"`
	// HasCooldown is true when the API returned a numeric cooldown, including zero.
	HasCooldown bool `json:"-"`
}

type accountInviteJSON struct {
	Code               string          `json:"code,omitempty"`
	ReferralsAvailable *uint64         `json:"referrals_available,omitempty"`
	CooldownMillis     json.RawMessage `json:"cooldown_ms,omitempty"`
}

// MarshalJSON preserves a null cooldown separately from an explicit zero.
func (a AccountInvite) MarshalJSON() ([]byte, error) {
	cooldown := json.RawMessage("null")
	if a.HasCooldown || a.CooldownMillis != 0 {
		cooldown = strconv.AppendUint(nil, a.CooldownMillis, 10)
	}
	return json.Marshal(accountInviteJSON{
		Code: a.Code, ReferralsAvailable: &a.ReferralsAvailable, CooldownMillis: cooldown,
	})
}

// UnmarshalJSON restores the cooldown state, including when reading cached invites.
func (a *AccountInvite) UnmarshalJSON(data []byte) error {
	var wire accountInviteJSON
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	invite, err := wire.invite()
	if err != nil {
		return err
	}
	*a = invite
	return nil
}

func (a accountInviteJSON) invite() (AccountInvite, error) {
	out := AccountInvite{Code: a.Code}
	if a.ReferralsAvailable != nil {
		out.ReferralsAvailable = *a.ReferralsAvailable
	}
	if a.CooldownMillis != nil {
		var cooldown *uint64
		if err := json.Unmarshal(a.CooldownMillis, &cooldown); err != nil {
			return AccountInvite{}, fmt.Errorf("perps: decode invite cooldown_ms: %w", err)
		}
		if cooldown != nil {
			out.CooldownMillis = *cooldown
			out.HasCooldown = true
		}
	}
	return out, nil
}

// AccountReferral describes the authenticated account's invite and referral.
type AccountReferral struct {
	Code                string  `json:"code,omitempty"`
	Parent              *string `json:"parent,omitempty"`
	ChildrenCount       uint64  `json:"children_count,omitempty"`
	ActiveChildrenCount uint64  `json:"active_children_count,omitempty"`
	ChildrenVolume      string  `json:"children_volume,omitempty"`
	ChildrenFees        string  `json:"children_fees,omitempty"`
	ReferralsLeft       uint64  `json:"referrals_left,omitempty"`
	FeeShareRate        string  `json:"fee_share_rate,omitempty"`
}

// AccountRewardsParams filters by UTC reward dates. Use YYYY-MM-DD.
type AccountRewardsParams struct {
	Date      string
	StartDate string
	EndDate   string
	Limit     int
}

// AccountReward is a liquidity-reward period, labeled by its UTC end date.
type AccountReward struct {
	Date              string                    `json:"date,omitempty"`
	MakerShare7D      string                    `json:"maker_share_7d,omitempty"`
	RewardDistributed bool                      `json:"reward_distributed,omitempty"`
	Breakdown         []AccountRewardInstrument `json:"breakdown,omitempty"`
}

// UnmarshalJSON validates the instrument breakdown before publishing the reward.
func (r *AccountReward) UnmarshalJSON(data []byte) error {
	type reward AccountReward
	response := struct {
		reward
		Breakdown shared.Slice[AccountRewardInstrument] `json:"breakdown,omitempty"`
	}{reward: reward(*r), Breakdown: r.Breakdown}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.reward.Breakdown = response.Breakdown
	*r = AccountReward(response.reward)
	return nil
}

// AccountRewardInstrument is a single instrument's contribution to a reward.
type AccountRewardInstrument struct {
	InstrumentID InstrumentID `json:"instrument_id,omitempty"`
	RewardPool   string       `json:"reward_pool,omitempty"`
	RewardAmount string       `json:"reward_amount,omitempty"`
}

// MarkNotificationsReadParams selects notification IDs or a history cursor.
type MarkNotificationsReadParams struct {
	IDs    []string `json:"ids,omitempty"`
	Before string   `json:"before,omitempty"`
}

// CheckInviteCode checks a signup code anonymously. An optional address also
// checks whether that wallet has already registered.
func (c *Client) CheckInviteCode(ctx context.Context, code, address string, out *InviteCheck) error {
	if out == nil {
		return ErrNilOutput
	}
	q := url.Values{"code": {code}}
	if err := setOptionalAddress(q, address); err != nil {
		return err
	}
	var response struct {
		Valid *bool  `json:"valid,omitempty"`
		Error string `json:"error,omitempty"`
	}
	if err := getInto(ctx, c, "invite", q, &response); err != nil {
		return err
	}
	if response.Valid == nil {
		return errors.New("perps: invite check response requires valid")
	}
	*out = InviteCheck{Valid: *response.Valid, Error: response.Error}
	return nil
}

// CreateAccountInvite creates or returns the authenticated account's primary invite.
func (c *Client) CreateAccountInvite(ctx context.Context, out *AccountInvite) error {
	if out == nil {
		return ErrNilOutput
	}
	var result struct {
		operationStatus
		accountInviteJSON
	}
	err := credentialSubmission(ctx, c, "/v1/account/invite", struct{}{}, &result)
	if err != nil {
		return err
	}
	if err := c.checkAccountStatus(result.operationStatus); err != nil {
		return err
	}
	if strings.TrimSpace(result.Code) == "" || result.ReferralsAvailable == nil || result.CooldownMillis == nil {
		return fmt.Errorf("%w: account invite requires code, referrals_available and cooldown_ms", ErrAccountWriteResultUnknown)
	}
	invite, err := result.invite()
	if err != nil {
		return errors.Join(ErrAccountWriteResultUnknown, err)
	}
	*out = invite
	return nil
}

// GetAccountReferral reads the authenticated account's referral status.
func (c *Client) GetAccountReferral(ctx context.Context, out *AccountReferral) error {
	return accountGet(ctx, c, "referral", nil, out)
}

// ReferralChild records a referred account and its contribution to earnings.
type ReferralChild struct {
	Account             string `json:"account,omitempty"`
	RegisteredTimestamp int64  `json:"registered_timestamp,omitempty"`
	Earnings            string `json:"earnings,omitempty"`
}

// GetReferralChildren reads one page of referred accounts. Pass the returned
// Cursor unchanged to continue.
func (c *Client) GetReferralChildren(ctx context.Context, cursor string, out *HistoryPage[ReferralChild]) error {
	if out == nil {
		return ErrNilOutput
	}
	q := make(url.Values)
	setOptionalQuery(q, "cursor", cursor)
	var page HistoryPage[ReferralChild]
	if err := accountHistoryPage(ctx, c, "referral/children", q, &page); err != nil {
		return err
	}
	if page.More && (page.Cursor == "" || page.Cursor == cursor) {
		return errors.New("perps: referral children response requires a new continuation cursor")
	}
	*out = page
	return nil
}

// ReferralHistoryParams filters referral earnings by UTC date (YYYY-MM-DD).
type ReferralHistoryParams struct {
	StartDate string
	EndDate   string
}

// GetReferralHistory reads the account's referral-earnings history.
func (c *Client) GetReferralHistory(ctx context.Context, params *ReferralHistoryParams, out *json.RawMessage) error {
	if out == nil {
		return ErrNilOutput
	}
	q := make(url.Values)
	if params != nil {
		for key, value := range map[string]string{"start_date": params.StartDate, "end_date": params.EndDate} {
			if value == "" {
				continue
			}
			if date, err := time.Parse(time.DateOnly, value); err != nil || date.Format(time.DateOnly) != value {
				return fmt.Errorf("perps: invalid referral %s, expected YYYY-MM-DD", key)
			}
			q.Set(key, value)
		}
		if params.EndDate != "" && params.StartDate > params.EndDate {
			return errors.New("perps: referral start date follows end date")
		}
	}
	return accountGet(ctx, c, "referral/history", q, out)
}

// GetReferralProgress reads the authenticated account's referral progress.
func (c *Client) GetReferralProgress(ctx context.Context, out *json.RawMessage) error {
	return credentialRequest(ctx, c, http.MethodGet, "/v1/perps/referrals/progress", nil, nil, out)
}

// ApplyReferralCode binds a referral code to the authenticated account.
func (c *Client) ApplyReferralCode(ctx context.Context, code string) error {
	if strings.TrimSpace(code) == "" {
		return errors.New("perps: referral code is required")
	}
	return credentialWrite(ctx, c, "/v1/account/referral", map[string]string{"code": code})
}

// GetAccountRewards reads one page of the account's liquidity-reward history.
func (c *Client) GetAccountRewards(ctx context.Context, params *AccountRewardsParams, out *HistoryPage[AccountReward]) error {
	if out == nil {
		return ErrNilOutput
	}
	q, err := params.query()
	if err != nil {
		return err
	}
	var page HistoryPage[json.RawMessage]
	if err := accountHistoryPage(ctx, c, "rewards", q, &page); err != nil {
		return err
	}
	type reward AccountReward
	type rewardRow struct {
		reward
		Breakdown shared.Slice[json.RawMessage] `json:"breakdown,omitempty"`
	}
	rows, err := wire.DecodeRows[rewardRow](page.Data, "account reward",
		"date", "maker_share_7d", "reward_distributed", "breakdown")
	if err != nil {
		return err
	}
	rewards := make([]AccountReward, len(rows))
	for i, row := range rows {
		breakdown, err := wire.DecodeRows[AccountRewardInstrument](row.Breakdown, "reward instrument",
			"instrument_id", "reward_pool", "reward_amount")
		if err != nil {
			return fmt.Errorf("perps: account reward at index %d: %w", i, err)
		}
		row.reward.Breakdown = breakdown
		rewards[i] = AccountReward(row.reward)
	}
	*out = HistoryPage[AccountReward]{Data: rewards, More: page.More, Cursor: page.Cursor}
	return nil
}

func (p *AccountRewardsParams) query() (url.Values, error) {
	if p == nil {
		return nil, nil
	}
	q := make(url.Values)
	for key, value := range map[string]string{"date": p.Date, "start_date": p.StartDate, "end_date": p.EndDate} {
		if value == "" {
			continue
		}
		if date, err := time.Parse(time.DateOnly, value); err != nil || date.Format(time.DateOnly) != value {
			return nil, fmt.Errorf("perps: invalid reward %s, expected YYYY-MM-DD", key)
		}
		q.Set(key, value)
	}
	if p.EndDate != "" && p.StartDate > p.EndDate {
		return nil, errors.New("perps: reward start date follows end date")
	}
	if err := setLimitOffset(q, p.Limit, 0); err != nil {
		return nil, err
	}
	return q, nil
}

// MarkNotificationsRead marks explicit IDs or all notifications through an
// inclusive history cursor, using the configured account credentials.
func (c *Client) MarkNotificationsRead(ctx context.Context, params *MarkNotificationsReadParams) error {
	if params == nil || (len(params.IDs) == 0) == (params.Before == "") {
		return errors.New("perps: specify notification IDs or a before cursor")
	}
	for _, id := range params.IDs {
		if strings.TrimSpace(id) == "" {
			return errors.New("perps: notification ID cannot be empty")
		}
	}
	return credentialWrite(ctx, c, "/v1/account/notifications/read", params)
}

func credentialWrite(ctx context.Context, c *Client, path string, body any) error {
	var result operationStatus
	if err := credentialSubmission(ctx, c, path, body, &result); err != nil {
		return err
	}
	return c.checkAccountStatus(result)
}

func credentialSubmission[T any](ctx context.Context, c *Client, path string, body any, out *T) error {
	headers, err := c.credentialHeaders()
	if err != nil {
		return err
	}
	err = submitHTTPRequest(ctx, c, http.MethodPost, path, body, headers, out, ErrAccountWriteResultUnknown)
	if api, ok := errors.AsType[*APIError](err); ok {
		redacted := redactAPIError(api, c.credentials.Secret)
		var status operationStatus
		if redacted.Code == "" && json.Unmarshal(redacted.Body, &status) == nil {
			if rejection := receiptRejection(status); rejection != nil {
				redacted.Code = rejection.Code
			}
		}
		if errors.Is(err, ErrAccountWriteResultUnknown) || indeterminateAccountRejection(redacted.Code) {
			return errors.Join(ErrAccountWriteResultUnknown, redacted)
		}
		return redacted
	}
	return err
}

func (c *Client) checkAccountStatus(result operationStatus) error {
	if rejection := receiptRejection(result); rejection != nil {
		redacted := redactAPIError(rejection, c.credentials.Secret)
		if indeterminateAccountRejection(rejection.Code) {
			return errors.Join(ErrAccountWriteResultUnknown, redacted)
		}
		return redacted
	}
	if result.Status != "ok" || result.Error != "" {
		return fmt.Errorf("%w: invalid account operation acknowledgement", ErrAccountWriteResultUnknown)
	}
	return nil
}

func setOptionalAddress(q url.Values, address string) error {
	if address != "" && !validAddress(address) {
		return errors.New("perps: invalid account address")
	}
	setOptionalQuery(q, "address", address)
	return nil
}

func setLimitOffset(q url.Values, limit, offset int) error {
	if limit < 0 || offset < 0 {
		return errors.New("perps: limit and offset cannot be negative")
	}
	if limit != 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset != 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	return nil
}
