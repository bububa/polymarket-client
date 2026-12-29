package perps

import (
	"context"
	"testing"
)

func TestProgramRoutes(t *testing.T) {
	testStage4Routes(t, []stage4Route{
		{
			name: "check blank invite", method: "GET", path: "/v1/info/invite", query: "code=",
			response: `{"valid":false,"error":"code is required"}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *InviteCheck) error {
				return c.CheckInviteCode(ctx, "", "", out)
			}, func(out InviteCheck) bool { return !out.Valid && out.Error == "code is required" }),
		},
		{
			name: "check whitespace invite", method: "GET", path: "/v1/info/invite", query: "code=+++",
			response: `{"valid":false,"error":"code is required"}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *InviteCheck) error {
				return c.CheckInviteCode(ctx, "   ", "", out)
			}, func(out InviteCheck) bool { return !out.Valid && out.Error == "code is required" }),
		},
		{
			name: "check invite", method: "GET", path: "/v1/info/invite", query: "address=" + testProxy + "&code=CODE",
			response: `{"valid":false,"error":"already_registered"}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *InviteCheck) error {
				return c.CheckInviteCode(ctx, "CODE", testProxy, out)
			}, func(out InviteCheck) bool { return !out.Valid && out.Error == "already_registered" }),
		},
		{
			name: "create invite", method: "POST", path: "/v1/account/invite", private: true, body: `{}`,
			response: `{"status":"ok","code":"CODE","referrals_available":5,"cooldown_ms":250}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *AccountInvite) error {
				return c.CreateAccountInvite(ctx, out)
			}, func(out AccountInvite) bool {
				return out.Code == "CODE" && out.ReferralsAvailable == 5 && out.CooldownMillis == 250
			}),
		},
		{
			name: "get referral", method: "GET", path: "/v1/account/referral", private: true,
			response: `{"code":"CODE","parent":null,"children_count":2,"active_children_count":1,"children_volume":"1.00","children_fees":"0.01","referrals_left":4,"fee_share_rate":"0.1"}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *AccountReferral) error {
				return c.GetAccountReferral(ctx, out)
			}, func(out AccountReferral) bool {
				return out.Parent == nil && out.Code == "CODE" && out.ChildrenFees == "0.01" && out.ChildrenCount == 2
			}),
		},
		{
			name: "apply referral", method: "POST", path: "/v1/account/referral", private: true,
			body: `{"code":"PARENT"}`, response: `{"status":"ok"}`,
			call: func(t *testing.T, c *Client) {
				if err := c.ApplyReferralCode(t.Context(), "PARENT"); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "read rewards", method: "GET", path: "/v1/account/rewards", private: true,
			query:    "end_date=2026-07-09&limit=20&start_date=2026-07-07",
			response: `{"data":[{"date":"2026-07-07","maker_share_7d":"0.01","reward_distributed":true,"breakdown":[{"instrument_id":0,"reward_pool":"100.00","reward_amount":"1.00"}]}],"more":false}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *HistoryPage[AccountReward]) error {
				filter := &AccountRewardsParams{StartDate: "2026-07-07", EndDate: "2026-07-09", Limit: 20}
				return c.GetAccountRewards(ctx, filter, out)
			}, func(out HistoryPage[AccountReward]) bool {
				return !out.More && len(out.Data) == 1 && len(out.Data[0].Breakdown) == 1 &&
					out.Data[0].Breakdown[0].InstrumentID == 0 && out.Data[0].Breakdown[0].RewardAmount == "1.00"
			}),
		},
		{
			name: "mark IDs", method: "POST", path: "/v1/account/notifications/read", private: true,
			body: `{"ids":["n1","n2"]}`, response: `{"status":"ok"}`,
			call: func(t *testing.T, c *Client) {
				if err := c.MarkNotificationsRead(t.Context(), &MarkNotificationsReadParams{IDs: []string{"n1", "n2"}}); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "mark before cursor", method: "POST", path: "/v1/account/notifications/read", private: true,
			body: `{"before":"opaque"}`, response: `{"status":"ok"}`,
			call: func(t *testing.T, c *Client) {
				if err := c.MarkNotificationsRead(t.Context(), &MarkNotificationsReadParams{Before: "opaque"}); err != nil {
					t.Fatal(err)
				}
			},
		},
	})
}

func TestProgramValidationBeforeIO(t *testing.T) {
	client := New(Config{})
	if err := client.MarkNotificationsRead(t.Context(), &MarkNotificationsReadParams{
		IDs: []string{"n1"}, Before: "cursor",
	}); err == nil || err.Error() != "perps: specify notification IDs or a before cursor" {
		t.Fatalf("conflicting selectors: %v", err)
	}
	var out HistoryPage[AccountReward]
	if err := client.GetAccountRewards(t.Context(), &AccountRewardsParams{Date: "2026-02-29"}, &out); err == nil ||
		err.Error() != "perps: invalid reward date, expected YYYY-MM-DD" {
		t.Fatalf("invalid date: %v", err)
	}
}
