package perps

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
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
	return getInto(ctx, c, "invite", q, out)
}

// CreateAccountInvite creates or returns the authenticated account's primary invite.
func (c *Client) CreateAccountInvite(ctx context.Context, out *AccountInvite) error {
	if out == nil {
		return ErrNilOutput
	}
	var result struct {
		operationStatus
		AccountInvite
	}
	err := credentialRequest(ctx, c, http.MethodPost, "/v1/account/invite", nil, struct{}{}, &result)
	if err != nil {
		return err
	}
	if err := c.checkAccountStatus(result.operationStatus); err != nil {
		return err
	}
	if result.Code == "" {
		return errors.New("perps: missing account invite code")
	}
	*out = result.AccountInvite
	return nil
}

// GetAccountReferral reads the authenticated account's referral status.
func (c *Client) GetAccountReferral(ctx context.Context, out *AccountReferral) error {
	return accountGet(ctx, c, "referral", nil, out)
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
	if params == nil {
		return accountGet(ctx, c, "rewards", nil, out)
	}
	q := make(url.Values)
	for key, value := range map[string]string{"date": params.Date, "start_date": params.StartDate, "end_date": params.EndDate} {
		if value == "" {
			continue
		}
		if date, err := time.Parse(time.DateOnly, value); err != nil || date.Format(time.DateOnly) != value {
			return fmt.Errorf("perps: invalid reward %s, expected YYYY-MM-DD", key)
		}
		q.Set(key, value)
	}
	if params.EndDate != "" && params.StartDate > params.EndDate {
		return errors.New("perps: reward start date follows end date")
	}
	if err := setLimitOffset(q, params.Limit, 0); err != nil {
		return err
	}
	return accountGet(ctx, c, "rewards", q, out)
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
	if err := credentialRequest(ctx, c, http.MethodPost, path, nil, body, &result); err != nil {
		return err
	}
	return c.checkAccountStatus(result)
}

func (c *Client) checkAccountStatus(result operationStatus) error {
	if rejection := receiptRejection(result); rejection != nil {
		return redactAPIError(rejection, c.credentials.Secret)
	}
	if result.Status != "ok" || result.Error != "" {
		return errors.New("perps: invalid account operation acknowledgement")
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
