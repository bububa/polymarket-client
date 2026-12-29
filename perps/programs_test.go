package perps

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCredentialWritesReportLostAcknowledgements(t *testing.T) {
	t.Parallel()
	var writes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkStage4Request(t, r, http.MethodPost, r.URL.Path, true, "")
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Errorf("read write request: %v", err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		writes.Add(1)
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("close connection before acknowledgement: %v", err)
			return
		}
		_ = conn.Close()
	}))
	defer srv.Close()
	client := New(Config{Host: srv.URL, Credentials: stage4Credentials()})
	for _, tc := range []struct {
		name  string
		write func(context.Context) error
	}{
		{"apply referral", func(ctx context.Context) error { return client.ApplyReferralCode(ctx, "PARENT") }},
		{"mark notifications", func(ctx context.Context) error {
			return client.MarkNotificationsRead(ctx, &MarkNotificationsReadParams{IDs: []string{"n1"}})
		}},
		{"change BLP subscription", func(ctx context.Context) error {
			return client.SetBLPSubscription(ctx, &BLPSubscription{InstrumentID: 1, Active: true})
		}},
		{"create invite", func(ctx context.Context) error {
			prior := AccountInvite{Code: "PRIOR", ReferralsAvailable: 8}
			out := prior
			err := client.CreateAccountInvite(ctx, &out)
			if out != prior {
				t.Errorf("lost invite acknowledgement changed output: %+v", out)
			}
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := writes.Load()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err := tc.write(ctx); !errors.Is(err, context.Canceled) || errors.Is(err, ErrAccountWriteResultUnknown) ||
				writes.Load() != before {
				t.Fatalf("cancellation before send: err = %v, writes = %d", err, writes.Load()-before)
			}
			if err := tc.write(t.Context()); !errors.Is(err, ErrAccountWriteResultUnknown) || !errors.Is(err, io.EOF) ||
				writes.Load() != before+1 {
				t.Fatalf("lost acknowledgement: err = %v, writes = %d", err, writes.Load()-before)
			}
		})
	}
}

func TestCredentialWriteClassifiesRejections(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body, code string
		status           int
		unknown          bool
	}{
		{"invalid acknowledgement", `{}`, "", http.StatusOK, true},
		{"HTTP validation failure", `{"status":"err","error":"invalid_code"}`, "invalid_code", http.StatusBadRequest, false},
		{"explicit rejection", `{"status":"err","error":"invalid_code"}`, "invalid_code", http.StatusOK, false},
		{"indeterminate acknowledgement", `{"status":"err","error":"internal_error"}`, "internal_error", http.StatusOK, true},
		{"HTTP unavailable", `{"status":"err","error":"service_unavailable","message":"` + stage4Secret + `"}`,
			"service_unavailable", http.StatusServiceUnavailable, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodPost, "/v1/account/referral", true, "")
				resp := jsonTestResponse(tc.status, tc.body)
				resp.Header = http.Header{"Retry-After": {"1"}}
				return resp, nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			err := client.ApplyReferralCode(t.Context(), "PARENT")
			if err == nil || errors.Is(err, ErrAccountWriteResultUnknown) != tc.unknown ||
				strings.Contains(err.Error(), stage4Secret) {
				t.Fatalf("write error = %v", err)
			}
			if tc.code != "" {
				api, ok := errors.AsType[*APIError](err)
				if !ok || api.StatusCode != tc.status || api.Code != tc.code || strings.Contains(string(api.Body), stage4Secret) {
					t.Fatalf("write rejection = %+v, %v", api, err)
				}
				if tc.status == http.StatusServiceUnavailable && api.RetryAfter != time.Second {
					t.Fatalf("Retry-After = %s", api.RetryAfter)
				}
			}
		})
	}
}

func TestCreateAccountInviteRequiresQuotaAndCooldown(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, body string }{
		{"missing quota and cooldown", `{"status":"ok","code":"CODE"}`},
		{"null quota", `{"status":"ok","code":"CODE","referrals_available":null,"cooldown_ms":null}`},
		{"missing cooldown", `{"status":"ok","code":"CODE","referrals_available":0}`},
		{"invalid cooldown", `{"status":"ok","code":"CODE","referrals_available":0,"cooldown_ms":false}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodPost, "/v1/account/invite", true, "")
				return jsonTestResponse(http.StatusOK, tc.body), nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			prior := AccountInvite{Code: "PRIOR", ReferralsAvailable: 8}
			out := prior
			if err := client.CreateAccountInvite(t.Context(), &out); !errors.Is(err, ErrAccountWriteResultUnknown) || out != prior {
				t.Fatalf("incomplete invite changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestReferralChildrenRequiresDataAndMore(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, body string }{
		{"missing more", `{"data":[]}`},
		{"null more", `{"data":[],"more":null}`},
		{"missing data", `{"more":false}`},
		{"null data", `{"data":null,"more":false}`},
		{"null record", `{"data":[null],"more":true,"cursor":"next"}`},
		{"empty record", `{"data":[{}],"more":true,"cursor":"next"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/account/referral/children", true, "cursor=prior")
				return jsonTestResponse(http.StatusOK, tc.body), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			checkAccountHistoryPage(t, "referral children", false, ReferralChild{Account: testOwner}, func(out *HistoryPage[ReferralChild]) error {
				return c.GetReferralChildren(t.Context(), "prior", out)
			})
		})
	}
}

func TestCheckInviteCodeRequiresValidFlag(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{name: "missing flag", body: `{"error":"invalid code"}`},
		{name: "null flag", body: `{"valid":null}`},
		{name: "explicit false", body: `{"valid":false,"error":"invalid code"}`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/info/invite", false, "code=CODE")
				return jsonTestResponse(http.StatusOK, tc.body), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: tr}})
			prior := InviteCheck{Valid: true, Error: "prior"}
			out := prior
			err := c.CheckInviteCode(t.Context(), "CODE", "", &out)
			if tc.valid {
				if err != nil || out.Valid || out.Error != "invalid code" {
					t.Fatalf("valid invite check = %+v, %v", out, err)
				}
			} else if err == nil || out != prior {
				t.Fatalf("invalid invite check changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestAccountRewardsRequiresCompleteBreakdown(t *testing.T) {
	t.Parallel()
	const rewardFields = `"date":"2026-12-28","maker_share_7d":"0","reward_distributed":false`
	for _, tc := range []struct {
		name, row string
		valid     bool
	}{
		{name: "missing distribution status", row: `{"date":"2026-12-28","maker_share_7d":"0","breakdown":[]}`},
		{name: "missing maker share", row: `{"date":"2026-12-28","reward_distributed":false,"breakdown":[]}`},
		{name: "null breakdown", row: `{` + rewardFields + `,"breakdown":null}`},
		{name: "missing breakdown amount", row: `{` + rewardFields + `,"breakdown":[{"instrument_id":0,"reward_pool":"0"}]}`},
		{name: "empty breakdown", row: `{` + rewardFields + `,"breakdown":[]}`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/account/rewards", true, "")
				return jsonTestResponse(http.StatusOK, `{"data":[`+tc.row+`],"more":true}`), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			out := HistoryPage[AccountReward]{Data: []AccountReward{{Date: "prior"}}, Cursor: "prior"}
			err := c.GetAccountRewards(t.Context(), nil, &out)
			if tc.valid {
				if err != nil || !out.More || out.Cursor != "" || len(out.Data) != 1 {
					t.Fatalf("valid rewards page = %+v, %v", out, err)
				}
				row := out.Data[0]
				if row.Date != "2026-12-28" || row.RewardDistributed || row.MakerShare7D != "0" ||
					row.Breakdown == nil || len(row.Breakdown) != 0 {
					t.Fatalf("valid reward = %+v", row)
				}
			} else if err == nil || out.More || out.Cursor != "prior" || len(out.Data) != 1 || out.Data[0].Date != "prior" {
				t.Fatalf("invalid rewards page changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestProgramRoutes(t *testing.T) {
	readInvite := func(ctx context.Context, c *Client, out *AccountInvite) error {
		return c.CreateAccountInvite(ctx, out)
	}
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
			call: stage4Read(readInvite, func(out AccountInvite) bool {
				return out.Code == "CODE" && out.ReferralsAvailable == 5 && out.HasCooldown && out.CooldownMillis == 250
			}),
		},
		{
			name: "invite with explicit zero cooldown", method: "POST", path: "/v1/account/invite", private: true, body: `{}`,
			response: `{"status":"ok","code":"CODE","referrals_available":0,"cooldown_ms":0}`,
			call: stage4Read(readInvite, func(out AccountInvite) bool {
				return out.HasCooldown && out.CooldownMillis == 0
			}),
		},
		{
			name: "invite without a cooldown window", method: "POST", path: "/v1/account/invite", private: true, body: `{}`,
			response: `{"status":"ok","code":"CODE","referrals_available":0,"cooldown_ms":null}`,
			call: stage4Read(readInvite, func(out AccountInvite) bool {
				return !out.HasCooldown && out.CooldownMillis == 0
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

func TestAccountInviteCooldownJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, input, cooldownJSON string
		want                      AccountInvite
	}{
		{name: "lifetime cap", input: `,"cooldown_ms":null`, cooldownJSON: "null", want: AccountInvite{Code: "CODE"}},
		{name: "legacy cache without cooldown", cooldownJSON: "null", want: AccountInvite{Code: "CODE"}},
		{name: "explicit zero", input: `,"cooldown_ms":0`, cooldownJSON: "0", want: AccountInvite{Code: "CODE", HasCooldown: true}},
		{name: "positive cooldown", input: `,"cooldown_ms":250`, cooldownJSON: "250", want: AccountInvite{Code: "CODE", CooldownMillis: 250, HasCooldown: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := AccountInvite{HasCooldown: true, CooldownMillis: 99}
			if err := json.Unmarshal([]byte(`{"code":"CODE","referrals_available":0`+tc.input+`}`), &out); err != nil || out != tc.want {
				t.Fatalf("invite = %+v, %v; want %+v", out, err, tc.want)
			}
			encoded, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &fields); err != nil || string(fields["cooldown_ms"]) != tc.cooldownJSON ||
				string(fields["referrals_available"]) != "0" {
				t.Fatalf("encoded invite = %s, %v", encoded, err)
			}
			var cached AccountInvite
			if err := json.Unmarshal(encoded, &cached); err != nil || cached != out {
				t.Fatalf("cached invite = %+v, %v; want %+v", cached, err, out)
			}
		})
	}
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
