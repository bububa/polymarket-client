package perps

import (
	"context"
	"testing"
)

func TestLeaderboardAndCompetitionRoutes(t *testing.T) {
	const id = 9007199254740993
	testStage4Routes(t, []stage4Route{
		{
			name: "global leaderboard", method: "GET", path: "/v1/info/leaderboard",
			query:    "address=" + testProxy + "&limit=10&offset=20&sort_by=roi&window=week",
			response: `{"window":"week","sort_by":"roi","timestamp":1900,"total":42,"entries":[{"rank":21,"account":"example","roi":"0.000000000000000001"}],"account":{"rank":null,"account":"self","pnl":"0"}}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *Leaderboard) error {
				params := &LeaderboardParams{Window: LeaderboardWeek, SortBy: LeaderboardROI, Limit: 10, Offset: 20, Address: testProxy}
				return c.GetLeaderboard(ctx, params, out)
			}, func(out Leaderboard) bool {
				return out.Timestamp == 1900 && len(out.Entries) == 1 && out.Entries[0].ROI == "0.000000000000000001" &&
					out.Entries[0].Rank != nil && *out.Entries[0].Rank == 21 && out.Account != nil && out.Account.Rank == nil
			}),
		},
		{
			name: "competition list", method: "GET", path: "/v1/info/competitions", query: "address=" + testProxy,
			response: `{"timestamp":1000,"live_competition_id":13,"live_competition_ids":[13,14],
				"landing_competition_id":9007199254740993,"competitions":[
				{"competition_id":9007199254740993,"name":"Next","status":"upcoming","internal":true,"award_kind":"lottery"}]}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *CompetitionList) error {
				return c.GetCompetitions(ctx, testProxy, out)
			}, func(out CompetitionList) bool {
				return out.LiveID != nil && *out.LiveID == 13 && len(out.LiveIDs) == 2 && out.LiveIDs[0] == 13 && out.LiveIDs[1] == 14 &&
					out.LandingID != nil && *out.LandingID == id &&
					len(out.Items) == 1 && out.Items[0].ID == id && out.Items[0].Internal && out.Items[0].AwardKind == "lottery"
			}),
		},
		{
			name: "raffle detail", method: "GET", path: "/v1/info/competition", query: "competition_id=13",
			response: `{"competition_id":13,"status":"live","total_tickets":0,
				"award":{"kind":"lottery","ticket_rule":"per_volume","ticket_unit":"10000","max_tickets_per_account":10}}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *Competition) error {
				return c.GetCompetition(ctx, 13, out)
			}, func(out Competition) bool {
				return out.TotalTickets != nil && *out.TotalTickets == 0 && out.Award != nil &&
					out.Award.Kind == "lottery" && out.Award.TicketUnit == "10000" &&
					out.Award.MaxTicketsPerAccount != nil && *out.Award.MaxTicketsPerAccount == 10
			}),
		},
		{
			name: "raffle cohort", method: "GET", path: "/v1/info/competition/leaderboard",
			query:    "cohort=raffle&competition_id=13&limit=1",
			response: `{"competition_id":13,"cohort":"raffle","entries":[{"account":"` + testProxy + `","tickets":10}]}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *CompetitionLeaderboard) error {
				return c.GetCompetitionLeaderboard(ctx, &CompetitionLeaderboardParams{
					CompetitionID: 13, Limit: 1, Cohort: "raffle",
				}, out)
			}, func(out CompetitionLeaderboard) bool {
				return out.Cohort == "raffle" && len(out.Entries) == 1 && out.Entries[0].Rank == nil &&
					out.Entries[0].Tickets != nil && *out.Entries[0].Tickets == 10
			}),
		},
		{
			name: "competition detail", method: "GET", path: "/v1/info/competition", query: "competition_id=9007199254740993",
			response: `{"competition_id":9007199254740993,"status":"live","start_trading_instrument_id":0,"markets":[{"instrument_id":0,"boost":"2.00"}],"prize_tiers":[{"from_rank":1,"to_rank":1,"amount":"10000.00"}],"award":{"kind":"ranked","score_formula":"pnl_times_sqrt_boosted_volume"}}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *Competition) error {
				return c.GetCompetition(ctx, id, out)
			}, func(out Competition) bool {
				return out.ID == id && out.StartTradingInstrumentID != nil && *out.StartTradingInstrumentID == 0 &&
					out.Award != nil && out.Award.ScoreFormula == "pnl_times_sqrt_boosted_volume" &&
					len(out.Markets) == 1 && out.Markets[0].Boost == "2.00" &&
					len(out.PrizeTiers) == 1 && out.PrizeTiers[0].Amount == "10000.00"
			}),
		},
		{
			name: "competition leaderboard", method: "GET", path: "/v1/info/competition/leaderboard",
			query:    "competition_id=9007199254740993&include_unqualified=false&limit=10&offset=3",
			response: `{"competition_id":9007199254740993,"final_results":true,"offset":3,"entries":[{"rank":4,"row_state":"paid","score":"1.00","prize":"10","paid_at":990}]}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *CompetitionLeaderboard) error {
				params := &CompetitionLeaderboardParams{CompetitionID: id, Limit: 10, Offset: 3, IncludeUnqualified: new(bool)}
				return c.GetCompetitionLeaderboard(ctx, params, out)
			}, func(out CompetitionLeaderboard) bool {
				return out.FinalResults && out.Offset == 3 && len(out.Entries) == 1 &&
					out.Entries[0].PaidAt != nil && *out.Entries[0].PaidAt == 990
			}),
		},
		{
			name: "competition account", method: "GET", path: "/v1/info/competition/account",
			query:    "address=" + testProxy + "&competition_id=9007199254740993",
			response: `{"competition_id":9007199254740993,"rank":null,"qualified":false,"pnl":"0","spots_from_prize_zone":0,"locked_positions":[{"instrument_id":0,"size_at_start":"-5.001","released_at":null}]}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *CompetitionAccount) error {
				return c.GetCompetitionAccount(ctx, id, testProxy, out)
			}, func(out CompetitionAccount) bool {
				return out.CompetitionID == id && out.Rank == nil && out.Qualified != nil && !*out.Qualified &&
					out.SpotsFromPrizeZone != nil && *out.SpotsFromPrizeZone == 0 && len(out.LockedPositions) == 1 &&
					out.LockedPositions[0].SizeAtStart == "-5.001" && out.LockedPositions[0].ReleasedAt == nil
			}),
		},
		{
			name: "raffle widget", method: "GET", path: "/v1/info/competition/widget", query: "address=" + testProxy,
			response: `{"timestamp":1000,"competition_id":13,"qualified":false,"tickets":0,"row_state":"live","rescore_pending":true}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *CompetitionWidget) error {
				return c.GetCompetitionWidget(ctx, testProxy, out)
			}, func(out CompetitionWidget) bool {
				return out.Tickets != nil && *out.Tickets == 0 && out.RowState == "live" &&
					out.Qualified != nil && !*out.Qualified && string(out.RescorePending) == "true"
			}),
		},
		{
			name: "no live widget", method: "GET", path: "/v1/info/competition/widget", response: `{"timestamp":1000}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *CompetitionWidget) error {
				return c.GetCompetitionWidget(ctx, "", out)
			}, func(out CompetitionWidget) bool {
				return out.Timestamp == 1000 && out.CompetitionID == nil && out.Qualified == nil && out.RescorePending == nil
			}),
		},
	})
}
