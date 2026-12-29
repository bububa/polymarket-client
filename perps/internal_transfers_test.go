package perps

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestListInternalTransfersTimestampBoundary(t *testing.T) {
	tests := []struct {
		name        string
		boundary    string
		wantFailure bool
	}{
		{
			name:     "overlap and boundary probe",
			boundary: `{"data":[{"transfer_id":2,"created_timestamp":20},{"transfer_id":3,"created_timestamp":20}],"more":false}`,
		},
		{
			name:        "full millisecond",
			boundary:    `{"data":[{"transfer_id":2,"created_timestamp":20},{"transfer_id":3,"created_timestamp":20}],"more":true}`,
			wantFailure: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requests := []struct{ start, end, response string }{
				{"10", "50", `{"data":[{"transfer_id":1,"created_timestamp":45},{"transfer_id":2,"created_timestamp":20}],"more":true}`},
				{"10", "20", `{"data":[{"transfer_id":2,"created_timestamp":20},{"transfer_id":3,"created_timestamp":20}],"more":true}`},
				{"20", "20", tt.boundary},
			}
			if !tt.wantFailure {
				requests = append(requests, struct{ start, end, response string }{
					"10", "19", `{"data":[{"transfer_id":4,"created_timestamp":19}],"more":false}`,
				})
			}
			call := 0
			transport := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				if call >= len(requests) {
					t.Fatalf("unexpected page %d", call+1)
				}
				fixture := requests[call]
				call++
				checkStage4Request(t, r, http.MethodGet, "/v1/account/internal-transfers", true,
					fmt.Sprintf("direction=out&end_timestamp=%s&start_timestamp=%s", fixture.end, fixture.start))
				return jsonTestResponse(http.StatusOK, fixture.response), nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: transport}, Credentials: stage4Credentials()})
			start, end := int64(10), int64(50)
			params := &InternalTransfersParams{
				AccountHistoryParams: AccountHistoryParams{StartTimestamp: &start, EndTimestamp: &end},
				Direction:            "out",
			}
			results, err := client.ListInternalTransfers(t.Context(), params)
			if call != len(requests) || start != 10 || end != 50 {
				t.Fatalf("requests = %d, original bounds = %d—%d", call, start, end)
			}
			if tt.wantFailure {
				if !errors.Is(err, ErrInternalTransfersCannotContinue) || results != nil {
					t.Fatalf("results = %+v, %v", results, err)
				}
				return
			}
			if err != nil || len(results) != 4 {
				t.Fatalf("results = %+v, %v", results, err)
			}
			for i, transfer := range results {
				if transfer.TransferID != uint64(i+1) {
					t.Fatalf("unexpected transfer at %d: %+v", i, transfer)
				}
			}
		})
	}
}

func TestListInternalTransfersAdjacentMilliseconds(t *testing.T) {
	transport := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Query().Get("end_timestamp") {
		case "21":
			return jsonTestResponse(http.StatusOK,
				`{"data":[{"transfer_id":4,"created_timestamp":21},{"transfer_id":3,"created_timestamp":21},
					{"transfer_id":2,"created_timestamp":20}],"more":true}`), nil
		case "20":
			return jsonTestResponse(http.StatusOK,
				`{"data":[{"transfer_id":2,"created_timestamp":20},{"transfer_id":1,"created_timestamp":20}],"more":false}`), nil
		default:
			t.Fatalf("unexpected transfer page: %s", r.URL)
			return nil, nil
		}
	})
	client := New(Config{HTTPClient: &http.Client{Transport: transport}, Credentials: stage4Credentials()})
	start, end := int64(10), int64(21)
	filter := &InternalTransfersParams{AccountHistoryParams: AccountHistoryParams{StartTimestamp: &start, EndTimestamp: &end}}
	rows, err := client.ListInternalTransfers(t.Context(), filter)
	if err != nil || len(rows) != 4 {
		t.Fatalf("adjacent milliseconds = %+v, %v", rows, err)
	}
	for i, row := range rows {
		if row.TransferID != uint64(4-i) {
			t.Fatalf("unexpected transfer at %d: %+v", i, row)
		}
	}
}

func TestListInternalTransfersIncompleteResponse(t *testing.T) {
	transport := tradeTestTransport(func(*http.Request) (*http.Response, error) {
		return jsonTestResponse(http.StatusOK, `{"data":[]}`), nil
	})
	client := New(Config{HTTPClient: &http.Client{Transport: transport}, Credentials: stage4Credentials()})
	if result, err := client.ListInternalTransfers(t.Context(), nil); err == nil || result != nil {
		t.Fatalf("result = %+v, %v", result, err)
	}
}
