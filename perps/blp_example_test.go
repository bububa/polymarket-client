package perps_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/bububa/polymarket-client/perps"
	perpsws "github.com/bububa/polymarket-client/perps/ws"
)

func ExampleClient_GetBLPLiquidations() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/v1/blp/liquidations" || q.Get("start_timestamp") != "1000" ||
			q.Get("end_timestamp") != "2000" || q.Get("sort") != "asc" {
			http.Error(w, "wrong backfill window", http.StatusBadRequest)
			return
		}
		switch q.Get("cursor") {
		case "":
			_, _ = fmt.Fprint(w, `{"data":[{"liquidation_id":71,"timestamp":1400,"cross":false,"margin":"0","trades":[]},
				{"liquidation_id":72,"timestamp":1500,"cross":false,"margin":"0","trades":[]}],"more":true}`)
		case "72":
			_, _ = fmt.Fprint(w, `{"data":[{"liquidation_id":73,"timestamp":1600,"cross":true,"margin":"0","trades":[]}],"more":false}`)
		default:
			http.Error(w, "wrong cursor", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	client := perps.New(perps.Config{
		Host: server.URL,
		Credentials: &perps.Credentials{
			Proxy: "0x9965507D1a55bcC2695C58ba16FB37d819B0A4dc", Secret: "fixture-secret",
		},
	})
	// Reuse the IDs already processed on WS when a ResyncEvent arrives.
	lastLive := perpsws.BackstopEvent{Backstop: perpsws.BackstopUpdate{LiquidationID: 71}}
	seen := map[uint64]bool{lastLive.Backstop.LiquidationID: true}
	start, end := int64(1000), int64(2000)
	filter := &perps.BLPLiquidationsParams{
		AccountHistoryParams: perps.AccountHistoryParams{StartTimestamp: &start, EndTimestamp: &end},
		Sort:                 perps.SortAscending,
	}
	for {
		var page perps.BLPLiquidationsPage
		if err := client.GetBLPLiquidations(context.Background(), filter, &page); err != nil {
			panic(err)
		}
		for _, liquidation := range page.Data {
			if !seen[liquidation.LiquidationID] {
				fmt.Println(liquidation.LiquidationID)
				seen[liquidation.LiquidationID] = true
			}
		}
		if !page.More {
			break
		}
		filter.Cursor = page.Cursor
	}
	// Keep using seen for subsequent buffered WS updates.

	// Output:
	// 72
	// 73
}
