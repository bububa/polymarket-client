package perps

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

// ErrBuilderResultUnknown means a signed Builder update may have applied.
var ErrBuilderResultUnknown = errors.New("perps: builder operation result is unknown")

var builderFeeCap = decimal.New(1, -3)

// BuilderProfile is the public Builder profile and current fee eligibility.
type BuilderProfile struct {
	Address          string  `json:"address,omitempty"`
	Registered       bool    `json:"registered,omitempty"`
	Enabled          bool    `json:"enabled,omitempty"`
	AdmissionEnabled bool    `json:"admission_enabled,omitempty"`
	MaxFeeRate       string  `json:"max_fee_rate,omitempty"`
	Name             *string `json:"name,omitempty"`
}

// BuilderApproval is an account's versioned consent. Revocations are retained
// with a zero fee rate so callers can read the version before approving again.
type BuilderApproval struct {
	Trader     string `json:"trader,omitempty"`
	Builder    string `json:"builder,omitempty"`
	MaxFeeRate string `json:"max_fee_rate,omitempty"`
	Version    uint64 `json:"approval_version,omitempty"`
	Timestamp  int64  `json:"timestamp,omitempty"`
	Sequence   uint64 `json:"sequence,omitempty"`
}

// BuilderApprovalParams signs a fee approval as the account owner. Use one for
// the first version or the saved version plus one. A zero fee rate revokes it.
type BuilderApprovalParams struct {
	Owner      Signer
	Builder    string
	MaxFeeRate string
	Version    uint64
}

// UpdateBuilderParams changes the display name of the Builder owned by Owner.
type UpdateBuilderParams struct {
	Owner Signer
	Name  string
}

// BuilderEarningsSummaryParams fixes the same window and cutoff as the detail list.
type BuilderEarningsSummaryParams struct {
	AccountHistoryParams
	AsOfSequence *uint64
}

// BuilderEarningsAsset aggregates the account's receipts for one fee asset.
type BuilderEarningsAsset struct {
	FeeAsset   string `json:"fee_asset,omitempty"`
	FillCount  uint64 `json:"fill_count,omitempty"`
	Notional   string `json:"notional,omitempty"`
	BuilderFee string `json:"builder_fee,omitempty"`
}

// BuilderEarningsSummary contains aggregate earnings and the effective window.
type BuilderEarningsSummary struct {
	Data                []BuilderEarningsAsset `json:"data,omitempty"`
	StartTimestamp      int64                  `json:"start_timestamp,omitempty"`
	EndTimestamp        int64                  `json:"end_timestamp,omitempty"`
	AsOfSequence        uint64                 `json:"as_of_sequence,omitempty"`
	TraderCount         uint64                 `json:"trader_count,omitempty"`
	ActiveApprovalCount uint64                 `json:"active_approval_count,omitempty"`
}

// GetBuilder retrieves a Builder's public profile.
func (c *Client) GetBuilder(ctx context.Context, address string, out *BuilderProfile) error {
	if out == nil {
		return ErrNilOutput
	}
	if !validAddress(address) {
		return errors.New("perps: invalid builder address")
	}
	return getInto(ctx, c, "builder", url.Values{"address": {address}}, out)
}

// GetBuilderApprovals reads approvals for the authenticated account. An empty
// address requests all approvals, including retained revocations.
func (c *Client) GetBuilderApprovals(ctx context.Context, builder string) ([]BuilderApproval, error) {
	q := make(url.Values)
	if builder != "" {
		if !validAddress(builder) {
			return nil, errors.New("perps: invalid builder address")
		}
		q.Set("builder", builder)
	}
	var result struct {
		Data []BuilderApproval `json:"data,omitempty"`
	}
	if err := accountGet(ctx, c, "builder-approvals", q, &result); err != nil {
		return nil, err
	}
	if result.Data == nil {
		return nil, errors.New("perps: builder approvals response requires data")
	}
	return result.Data, nil
}

// GetBuilderEarningsSummary reads settled earnings for the authenticated Builder.
func (c *Client) GetBuilderEarningsSummary(
	ctx context.Context, params *BuilderEarningsSummaryParams, out *BuilderEarningsSummary,
) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return accountGet(ctx, c, "builder-earnings-summary", nil, out)
	}
	q, err := builderEarningsQuery(&params.AccountHistoryParams, params.AsOfSequence)
	if err != nil {
		return err
	}
	return accountGet(ctx, c, "builder-earnings-summary", q, out)
}

// ApproveBuilderFee submits an owner-signed approval or revocation once.
// On a version conflict or unknown result, read the saved approval before signing again.
func (c *Client) ApproveBuilderFee(ctx context.Context, params *BuilderApprovalParams, out *BuilderApproval) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil || !validAddress(params.Builder) || params.Version == 0 {
		return errors.New("perps: builder approval requires a valid builder and positive version")
	}
	rate, err := parseTradeDecimal(params.MaxFeeRate)
	if err != nil || rate.IsNegative() || rate.GreaterThan(builderFeeCap) {
		return errors.New("perps: builder fee must be a decimal fraction between 0 and 0.001")
	}
	salt, err := accountSigningSalt(ctx, params.Owner)
	if err != nil {
		return err
	}
	owner := params.Owner.Address().Hex()
	if strings.EqualFold(owner, params.Builder) {
		return errors.New("perps: cannot approve the account itself as builder")
	}
	body := signedAccountBody{
		Operation: signedAccountOperation{Type: "approveBuilder", Args: map[string]any{
			"builder": params.Builder, "max_fee_rate": params.MaxFeeRate, "approval_version": params.Version,
		}},
		Salt: &salt, Timestamp: time.Now().UnixMilli(),
	}
	payload, err := prepareAccountOp(ctx, params.Owner, &body, []any{params.Builder, params.MaxFeeRate, params.Version})
	if err != nil {
		return err
	}
	var result struct {
		operationStatus
		BuilderApproval
	}
	err = submitAccountWrite(ctx, c, http.MethodPost, "/v1/account/builder-approvals", payload, &result, ErrBuilderResultUnknown)
	if err != nil {
		return err
	}
	if err := builderRejection(result.operationStatus); err != nil {
		return err
	}
	returnedRate, rateErr := parseTradeDecimal(result.MaxFeeRate)
	matchingAccounts := strings.EqualFold(result.Trader, owner) && strings.EqualFold(result.Builder, params.Builder)
	if !matchingAccounts || result.Version != params.Version || rateErr != nil || !rate.Equal(returnedRate) {
		return fmt.Errorf("%w: invalid builder approval acknowledgement", ErrBuilderResultUnknown)
	}
	*out = result.BuilderApproval
	return nil
}

// UpdateBuilder submits an owner-signed display name update once.
func (c *Client) UpdateBuilder(ctx context.Context, params *UpdateBuilderParams, out *BuilderProfile) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return errors.New("perps: builder update params are required")
	}
	name := strings.TrimSpace(params.Name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 100 ||
		strings.ContainsFunc(name, unicode.IsControl) {
		return errors.New("perps: builder name must contain 1 to 100 Unicode characters without controls")
	}
	salt, err := accountSigningSalt(ctx, params.Owner)
	if err != nil {
		return err
	}
	body := signedAccountBody{
		Operation: signedAccountOperation{Type: "updateBuilder", Args: map[string]string{"name": name}},
		Salt:      &salt, Timestamp: time.Now().UnixMilli(),
	}
	payload, err := prepareAccountOp(ctx, params.Owner, &body, []any{name})
	if err != nil {
		return err
	}
	var result struct {
		operationStatus
		BuilderProfile
	}
	err = submitAccountWrite(ctx, c, http.MethodPatch, "/v1/account/builder", payload, &result, ErrBuilderResultUnknown)
	if err != nil {
		return err
	}
	if err := builderRejection(result.operationStatus); err != nil {
		return err
	}
	if !strings.EqualFold(result.Address, params.Owner.Address().Hex()) || result.Name == nil || *result.Name != name {
		return fmt.Errorf("%w: invalid builder profile acknowledgement", ErrBuilderResultUnknown)
	}
	*out = result.BuilderProfile
	return nil
}

func builderRejection(status operationStatus) error {
	if rejection := receiptRejection(status); rejection != nil {
		if indeterminateAccountRejection(rejection.Code) {
			return fmt.Errorf("%w: %w", ErrBuilderResultUnknown, rejection)
		}
		return rejection
	}
	// Successful builder writes normally return the resource without status.
	if (status.Status != "" && status.Status != "ok") || status.Error != "" {
		return fmt.Errorf("%w: invalid builder operation status", ErrBuilderResultUnknown)
	}
	return nil
}
