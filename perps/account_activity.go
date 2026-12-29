package perps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/bububa/polymarket-client/perps/internal/wire"
	"github.com/bububa/polymarket-client/shared"
)

// TransferHistoryParams filters deposit or withdrawal history.
type TransferHistoryParams struct {
	AccountHistoryParams
	Status string
	Hash   string
}

// Deposit is an incoming on-chain transfer.
type Deposit struct {
	Hash                  string `json:"hash,omitempty"`
	Asset                 string `json:"asset,omitempty"`
	Amount                string `json:"amount,omitempty"`
	From                  string `json:"from,omitempty"`
	To                    string `json:"to,omitempty"`
	Status                string `json:"status,omitempty"`
	Confirmations         uint64 `json:"confirmations,omitempty"`
	RequiredConfirmations uint64 `json:"required_confirmations,omitempty"`
	CreatedTimestamp      int64  `json:"created_timestamp,omitempty"`
	ConfirmedTimestamp    *int64 `json:"confirmed_timestamp,omitempty"`
}

// Withdrawal is an outgoing on-chain transfer.
type Withdrawal struct {
	WithdrawalID          uint64 `json:"withdraw_id,omitempty"`
	Asset                 string `json:"asset,omitempty"`
	Amount                string `json:"amount,omitempty"`
	To                    string `json:"to,omitempty"`
	Fee                   string `json:"fee,omitempty"`
	Status                string `json:"status,omitempty"`
	Hash                  string `json:"hash,omitempty"`
	Confirmations         uint64 `json:"confirmations,omitempty"`
	RequiredConfirmations uint64 `json:"required_confirmations,omitempty"`
	CreatedTimestamp      int64  `json:"created_timestamp,omitempty"`
	ConfirmedTimestamp    *int64 `json:"confirmed_timestamp,omitempty"`
}

// InternalTransfersParams filters internal transfer history.
type InternalTransfersParams struct {
	AccountHistoryParams
	Direction string // Empty, "in", or "out".
}

// InternalTransfer is a collateral transfer between Perps accounts.
type InternalTransfer struct {
	TransferID       uint64 `json:"transfer_id,omitempty"`
	Type             string `json:"type,omitempty"`
	Asset            string `json:"asset,omitempty"`
	Amount           string `json:"amount,omitempty"`
	Direction        string `json:"direction,omitempty"`
	Counterparty     string `json:"counterparty,omitempty"`
	Label            string `json:"label,omitempty"`
	CreatedTimestamp int64  `json:"created_timestamp,omitempty"`
}

// GetDeposits retrieves one page of the account's deposit history.
func (c *Client) GetDeposits(ctx context.Context, params *TransferHistoryParams, out *HistoryPage[Deposit]) error {
	return transferHistory(ctx, c, "deposits", "deposit_status", params, out, "hash", "asset", "amount", "status")
}

// GetWithdrawals retrieves one page of the account's withdrawal history.
func (c *Client) GetWithdrawals(ctx context.Context, params *TransferHistoryParams, out *HistoryPage[Withdrawal]) error {
	return transferHistory(ctx, c, "withdrawals", "withdrawal_status", params, out, "withdraw_id", "asset", "amount", "status")
}

func transferHistory[T Deposit | Withdrawal](
	ctx context.Context, c *Client, route, statusKey string, p *TransferHistoryParams, out *HistoryPage[T], required ...string,
) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if p != nil {
		var err error
		q, err = p.query()
		if err != nil {
			return err
		}
		setOptionalQuery(q, statusKey, p.Status)
		setOptionalQuery(q, "hash", p.Hash)
	}
	return validatedAccountHistoryPage(ctx, c, route, q, out, required...)
}

// GetInternalTransfers retrieves one page of the account's internal transfers.
func (c *Client) GetInternalTransfers(ctx context.Context, params *InternalTransfersParams, out *HistoryPage[InternalTransfer]) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if params != nil {
		if params.Direction != "" && params.Direction != "in" && params.Direction != "out" {
			return errors.New("perps: invalid transfer direction")
		}
		var err error
		q, err = params.query()
		if err != nil {
			return err
		}
		setOptionalQuery(q, "direction", params.Direction)
	}
	type transferRow struct {
		InternalTransfer
		ID        *uint64 `json:"transfer_id,omitempty"`
		CreatedAt *int64  `json:"created_timestamp,omitempty"`
	}
	var page historyResponse[transferRow]
	if err := accountGet(ctx, c, "internal-transfers", q, &page); err != nil {
		return err
	}
	if page.Data == nil || page.More == nil {
		return errors.New("perps: internal transfers response requires data and more")
	}
	rows := make([]InternalTransfer, len(page.Data))
	for i, row := range page.Data {
		if row.ID == nil || row.CreatedAt == nil {
			return errors.New("perps: internal transfer requires an ID and creation timestamp")
		}
		rows[i] = row.InternalTransfer
		rows[i].TransferID, rows[i].CreatedTimestamp = *row.ID, *row.CreatedAt
	}
	*out = HistoryPage[InternalTransfer]{Data: rows, More: *page.More}
	return nil
}

// Notification keeps the stable identity and the original type-specific JSON.
// New notification types remain accessible through Payload.
type Notification struct {
	ID      string          `json:"id,omitempty"`
	Type    string          `json:"type,omitempty"`
	Payload json.RawMessage `json:"-"`
}

// UnmarshalJSON preserves the full notification for type-specific decoding.
func (n *Notification) UnmarshalJSON(data []byte) error {
	type identity Notification
	var v identity
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if v.ID == "" || v.Type == "" {
		return errors.New("perps: notification requires id and type")
	}
	v.Payload = append(json.RawMessage(nil), data...)
	*n = Notification(v)
	return nil
}

// MarshalJSON preserves fields from the original notification.
func (n Notification) MarshalJSON() ([]byte, error) {
	if len(n.Payload) != 0 {
		return n.Payload, nil
	}
	type identity Notification
	return json.Marshal(identity(n))
}

// NotificationItem is a stored notification and the account's read status.
type NotificationItem struct {
	Notification Notification `json:"notification,omitzero"`
	ReadAt       *int64       `json:"read_at,omitempty"`
	Timestamp    int64        `json:"ts,omitempty"`
}

type notificationItemRow struct {
	NotificationItem
	ReadAt    json.RawMessage `json:"read_at,omitempty"`
	Timestamp *int64          `json:"ts,omitempty"`
}

// NotificationsParams filters a notifications page. During backfill, keep
// SinceSequence and Limit fixed while advancing Cursor.
type NotificationsParams struct {
	Cursor        string
	SinceSequence *uint64
	Limit         int
}

// NotificationsPage includes the durable ingestion watermark. It can lag the
// live feed; retry the original backfill window until it covers the gap.
type NotificationsPage struct {
	Items                 []NotificationItem `json:"items,omitempty"`
	Unread                uint64             `json:"unread,omitempty"`
	DurableSourceSequence uint64             `json:"durable_source_seq,omitempty"`
	HasMore               bool               `json:"has_more,omitempty"`
	NextCursor            *string            `json:"next_cursor,omitempty"`
}

// GetNotifications reads one page of notifications for the authenticated account.
func (c *Client) GetNotifications(ctx context.Context, params *NotificationsParams, out *NotificationsPage) error {
	if out == nil {
		return ErrNilOutput
	}
	q := make(url.Values)
	if params != nil {
		if params.Limit < 0 {
			return errors.New("perps: notification limit cannot be negative")
		}
		setOptionalQuery(q, "cursor", params.Cursor)
		if params.SinceSequence != nil {
			q.Set("since_seq", strconv.FormatUint(*params.SinceSequence, 10))
		}
		if params.Limit != 0 {
			q.Set("limit", strconv.Itoa(params.Limit))
		}
	}
	var page struct {
		NotificationsPage
		Items                 shared.Slice[notificationItemRow] `json:"items,omitempty"`
		HasMore               *bool                             `json:"has_more,omitempty"`
		DurableSourceSequence *uint64                           `json:"durable_source_seq,omitempty"`
		Unread                *uint64                           `json:"unread,omitempty"`
		NextCursor            json.RawMessage                   `json:"next_cursor,omitempty"`
	}
	if err := accountGet(ctx, c, "notifications", q, &page); err != nil {
		return err
	}
	if page.Items == nil || page.HasMore == nil || page.DurableSourceSequence == nil || page.Unread == nil || page.NextCursor == nil {
		return errors.New("perps: notifications response requires items, has_more, durable_source_seq, unread and next_cursor")
	}
	var cursor *string
	if err := json.Unmarshal(page.NextCursor, &cursor); err != nil {
		return fmt.Errorf("perps: decode notifications cursor: %w", err)
	}
	if *page.HasMore && (cursor == nil || *cursor == "" || *cursor == q.Get("cursor")) {
		return errors.New("perps: notifications response requires a new continuation cursor")
	}
	items := make([]NotificationItem, len(page.Items))
	for i, row := range page.Items {
		if row.Notification.ID == "" || row.Timestamp == nil || row.ReadAt == nil {
			return fmt.Errorf("perps: incomplete notification item at index %d", i)
		}
		items[i] = row.NotificationItem
		items[i].Timestamp = *row.Timestamp
		if err := json.Unmarshal(row.ReadAt, &items[i].ReadAt); err != nil {
			return fmt.Errorf("perps: decode read_at for notification item at index %d: %w", i, err)
		}
	}
	page.NotificationsPage.Items = items
	page.NotificationsPage.HasMore = *page.HasMore
	page.NotificationsPage.DurableSourceSequence = *page.DurableSourceSequence
	page.NotificationsPage.Unread = *page.Unread
	page.NotificationsPage.NextCursor = cursor
	*out = page.NotificationsPage
	return nil
}

// BuilderEarning is one indexed or live builder receipt.
type BuilderEarning struct {
	EarningID     string       `json:"earning_id,omitempty"`
	TradeID       uint64       `json:"trade_id,omitempty"`
	OrderID       uint64       `json:"order_id,omitempty"`
	InstrumentID  InstrumentID `json:"instrument_id,omitempty"`
	Trader        *string      `json:"trader,omitempty"`
	Buy           bool         `json:"buy,omitempty"`
	Price         string       `json:"price,omitempty"`
	Quantity      string       `json:"quantity,omitempty"`
	ClientOrderID *string      `json:"client_order_id,omitempty"`
	Side          string       `json:"side,omitempty"`
	Timestamp     int64        `json:"timestamp,omitempty"`
	Sequence      uint64       `json:"sequence,omitempty"`
	Notional      string       `json:"notional,omitempty"`
	FeeAsset      string       `json:"fee_asset,omitempty"`
	Fee           string       `json:"fee,omitempty"`
	BuilderFee    string       `json:"builder_fee,omitempty"`
	TotalFee      string       `json:"total_fee,omitempty"`
	FeeRate       string       `json:"fee_rate,omitempty"`
}

// BuilderEarningsParams selects a time window and indexed sequence cutoff.
type BuilderEarningsParams struct {
	AccountHistoryParams
	AsOfSequence *uint64
	Cursor       string
}

// BuilderEarningsPage includes the effective window and cutoff for continuation.
type BuilderEarningsPage struct {
	Data           []BuilderEarning `json:"data,omitempty"`
	More           bool             `json:"more,omitempty"`
	Cursor         string           `json:"cursor,omitempty"`
	StartTimestamp int64            `json:"start_timestamp,omitempty"`
	EndTimestamp   int64            `json:"end_timestamp,omitempty"`
	AsOfSequence   uint64           `json:"as_of_sequence,omitempty"`
}

// GetBuilderEarnings reads one page of builder receipts. Continue with Cursor
// and the returned window and cutoff. Deduplicate overlapping backfills by EarningID.
func (c *Client) GetBuilderEarnings(ctx context.Context, params *BuilderEarningsParams, out *BuilderEarningsPage) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if params != nil {
		var err error
		q, err = builderEarningsQuery(&params.AccountHistoryParams, params.AsOfSequence)
		if err != nil {
			return err
		}
		setOptionalQuery(q, "cursor", params.Cursor)
	}
	var page struct {
		historyResponse[json.RawMessage]
		StartTimestamp *int64  `json:"start_timestamp,omitempty"`
		EndTimestamp   *int64  `json:"end_timestamp,omitempty"`
		AsOfSequence   *uint64 `json:"as_of_sequence,omitempty"`
	}
	if err := accountGet(ctx, c, "builder-earnings", q, &page); err != nil {
		return err
	}
	if page.Data == nil || page.More == nil || page.StartTimestamp == nil || page.EndTimestamp == nil || page.AsOfSequence == nil {
		return errors.New("perps: builder earnings response requires data, more, the time window and as_of_sequence")
	}
	if err := validateWindow(page.StartTimestamp, page.EndTimestamp); err != nil {
		return fmt.Errorf("perps: invalid builder earnings window: %w", err)
	}
	if params != nil && params.Cursor != "" &&
		((params.StartTimestamp != nil && *params.StartTimestamp != *page.StartTimestamp) ||
			(params.EndTimestamp != nil && *params.EndTimestamp != *page.EndTimestamp) ||
			(params.AsOfSequence != nil && *params.AsOfSequence != *page.AsOfSequence)) {
		return errors.New("perps: builder earnings continuation changed the time window or cutoff")
	}
	if params != nil && params.AsOfSequence != nil && *page.AsOfSequence > *params.AsOfSequence {
		return errors.New("perps: builder earnings response exceeds the requested cutoff")
	}
	if *page.More && (page.Cursor == "" || page.Cursor == q.Get("cursor")) {
		return errors.New("perps: builder earnings response requires a new continuation cursor")
	}
	earnings, err := wire.DecodeBuilderEarnings[BuilderEarning](page.Data)
	if err != nil {
		return err
	}
	for i, earning := range earnings {
		if earning.Timestamp < *page.StartTimestamp || earning.Timestamp > *page.EndTimestamp || earning.Sequence > *page.AsOfSequence {
			return fmt.Errorf("perps: builder earning at index %d is outside the response window or cutoff", i)
		}
	}
	*out = BuilderEarningsPage{
		Data:           earnings,
		More:           *page.More,
		Cursor:         page.Cursor,
		StartTimestamp: *page.StartTimestamp,
		EndTimestamp:   *page.EndTimestamp,
		AsOfSequence:   *page.AsOfSequence,
	}
	return nil
}

func builderEarningsQuery(params *AccountHistoryParams, asOf *uint64) (url.Values, error) {
	q, err := params.query()
	if err != nil {
		return nil, err
	}
	if asOf != nil {
		q.Set("as_of_sequence", strconv.FormatUint(*asOf, 10))
	}
	return q, nil
}
