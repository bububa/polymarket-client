package clob

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

type depositWalletAddressGoldenFile struct {
	Kind    string                             `json:"kind"`
	Source  string                             `json:"source"`
	Vectors []depositWalletAddressGoldenVector `json:"vectors"`
}

type depositWalletAddressGoldenVector struct {
	Name           string `json:"name"`
	ChainID        int64  `json:"chainId"`
	Owner          string `json:"owner"`
	Factory        string `json:"factory"`
	Implementation string `json:"implementation"`
	DepositWallet  string `json:"depositWallet"`
}

func TestDeriveUupsDepositWalletAddress_GoldenBuilderRelayerClient(t *testing.T) {
	golden := loadDepositWalletAddressGolden(t)
	if golden.Kind != "builder_relayer_client_deposit_wallet_address" {
		t.Fatalf("golden kind = %q", golden.Kind)
	}
	if len(golden.Vectors) == 0 {
		t.Fatal("golden vectors are empty")
	}

	for _, vector := range golden.Vectors {
		t.Run(vector.Name, func(t *testing.T) {
			owner := common.HexToAddress(vector.Owner)
			factory := common.HexToAddress(vector.Factory)
			implementation := common.HexToAddress(vector.Implementation)

			got, err := deriveDepositWalletAddress(owner, factory, implementation)
			if err != nil {
				t.Fatalf("deriveDepositWalletAddress: %v", err)
			}
			if !strings.EqualFold(got.Hex(), vector.DepositWallet) {
				t.Fatalf("explicit UUPS deposit wallet = %s, want %s", got.Hex(), vector.DepositWallet)
			}

			got, err = DeriveUupsDepositWalletAddress(owner, vector.ChainID)
			if err != nil {
				t.Fatalf("DeriveUupsDepositWalletAddress: %v", err)
			}
			if !strings.EqualFold(got.Hex(), vector.DepositWallet) {
				t.Fatalf("chain config UUPS deposit wallet = %s, want %s", got.Hex(), vector.DepositWallet)
			}
		})
	}
}

func TestDeriveBeaconDepositWalletAddress_OfficialVector(t *testing.T) {
	owner := common.HexToAddress("0x0000000000000000000000000000000000000001")

	// Official ts-sdk & builder-relayer-client vectors for owner 0x...0001 on Polygon mainnet.
	const (
		wantBeacon = "0x94bf330955a0b957662feaf878de77bf25f76cd9"
		wantUups   = "0x57ffbc34de23124faeb8387fcd689d314e57accd"
	)

	gotDefault, err := DeriveDepositWalletAddress(owner, PolygonChainID)
	if err != nil {
		t.Fatalf("DeriveDepositWalletAddress: %v", err)
	}
	if !strings.EqualFold(gotDefault.Hex(), wantBeacon) {
		t.Fatalf("DeriveDepositWalletAddress = %s, want beacon %s", gotDefault.Hex(), wantBeacon)
	}

	gotBeacon, err := DeriveBeaconDepositWalletAddress(owner, PolygonChainID)
	if err != nil {
		t.Fatalf("DeriveBeaconDepositWalletAddress: %v", err)
	}
	if gotBeacon != gotDefault {
		t.Fatalf("DeriveBeaconDepositWalletAddress = %s, want %s", gotBeacon.Hex(), gotDefault.Hex())
	}

	gotUups, err := DeriveUupsDepositWalletAddress(owner, PolygonChainID)
	if err != nil {
		t.Fatalf("DeriveUupsDepositWalletAddress: %v", err)
	}
	if !strings.EqualFold(gotUups.Hex(), wantUups) {
		t.Fatalf("DeriveUupsDepositWalletAddress = %s, want %s", gotUups.Hex(), wantUups)
	}
}

func TestResolveDepositWalletAddress(t *testing.T) {
	owner := common.HexToAddress("0x0000000000000000000000000000000000000001")
	wantBeacon, err := DeriveBeaconDepositWalletAddress(owner, PolygonChainID)
	if err != nil {
		t.Fatalf("DeriveBeaconDepositWalletAddress: %v", err)
	}
	wantUups, err := DeriveUupsDepositWalletAddress(owner, PolygonChainID)
	if err != nil {
		t.Fatalf("DeriveUupsDepositWalletAddress: %v", err)
	}

	tests := []struct {
		name      string
		rpcResult string
		rpcError  map[string]any
		want      common.Address
	}{
		{
			name:      "factory returns beacon address",
			rpcResult: "0x000000000000000000000000" + strings.TrimPrefix(ContractAddressDepositWalletBeacon, "0x"),
			want:      wantBeacon,
		},
		{
			name:      "factory returns zero address falls back to UUPS",
			rpcResult: "0x0000000000000000000000000000000000000000000000000000000000000000",
			want:      wantUups,
		},
		{
			name:     "factory reverts beacon() falls back to UUPS",
			rpcError: map[string]any{"code": 3, "message": "execution reverted"},
			want:     wantUups,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotTo, gotData string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					ID     any               `json:"id"`
					Method string            `json:"method"`
					Params []json.RawMessage `json:"params"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Errorf("decode rpc request: %v", err)
					return
				}
				if req.Method == "eth_call" && len(req.Params) > 0 {
					var call map[string]string
					_ = json.Unmarshal(req.Params[0], &call)
					gotTo = call["to"]
					gotData = call["data"]
					if gotData == "" {
						gotData = call["input"]
					}
				}
				resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
				if tt.rpcError != nil {
					resp["error"] = tt.rpcError
				} else {
					resp["result"] = tt.rpcResult
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(resp)
			}))
			defer srv.Close()

			client := NewClient("", WithChainID(PolygonChainID), WithRPCURL(srv.URL))
			got, err := client.ResolveDepositWalletAddress(context.Background(), owner)
			if err != nil {
				t.Fatalf("ResolveDepositWalletAddress: %v", err)
			}
			if got != tt.want {
				t.Fatalf("resolved address = %s, want %s", got.Hex(), tt.want.Hex())
			}
			if !strings.EqualFold(gotTo, ContractAddressDepositWalletFactory) {
				t.Fatalf("eth_call to = %s, want %s", gotTo, ContractAddressDepositWalletFactory)
			}
			if !strings.EqualFold(gotData, "0x49493a4d") {
				t.Fatalf("eth_call data = %s, want 0x49493a4d", gotData)
			}
		})
	}
}

func loadDepositWalletAddressGolden(t *testing.T) depositWalletAddressGoldenFile {
	t.Helper()

	path := filepath.Join("..", "testdata", "golden", "builder-relayer-client", "deposit_wallet_address.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read deposit wallet address golden file %s: %v", path, err)
	}
	var out depositWalletAddressGoldenFile
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode deposit wallet address golden file %s: %v", path, err)
	}
	return out
}

func TestClientDeriveDepositWalletAddress(t *testing.T) {
	signer, err := ParsePrivateKey(depositWalletTestPrivateKey)
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
	client := NewClient("", WithSigner(signer), WithChainID(PolygonChainID))

	got, err := client.DeriveDepositWalletAddress()
	if err != nil {
		t.Fatalf("DeriveDepositWalletAddress: %v", err)
	}
	want, err := DeriveBeaconDepositWalletAddress(signer.Address(), PolygonChainID)
	if err != nil {
		t.Fatalf("package DeriveBeaconDepositWalletAddress: %v", err)
	}
	if got != want {
		t.Fatalf("client deposit wallet = %s, want %s", got.Hex(), want.Hex())
	}

	gotBeacon, err := client.DeriveBeaconDepositWalletAddress()
	if err != nil || gotBeacon != want {
		t.Fatalf("client DeriveBeaconDepositWalletAddress = (%s, %v), want %s", gotBeacon.Hex(), err, want.Hex())
	}

	gotUups, err := client.DeriveUupsDepositWalletAddress()
	wantUups, _ := DeriveUupsDepositWalletAddress(signer.Address(), PolygonChainID)
	if err != nil || gotUups != wantUups {
		t.Fatalf("client DeriveUupsDepositWalletAddress = (%s, %v), want %s", gotUups.Hex(), err, wantUups.Hex())
	}
}

func TestClientDeriveDepositWalletAddressRejectsMissingSigner(t *testing.T) {
	client := NewClient("", WithChainID(PolygonChainID))
	_, err := client.DeriveDepositWalletAddress()
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "signer is required") {
		t.Fatalf("error = %q, want signer error", err.Error())
	}
}
