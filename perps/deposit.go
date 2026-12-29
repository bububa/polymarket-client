package perps

import (
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/bububa/polymarket-client/clob"
	"github.com/bububa/polymarket-client/relayer"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

const minDepositBaseUnits = 10_000_000

// DepositParams builds a Polygon pUSD deposit from a Polymarket wallet.
type DepositParams struct {
	Account string   // Destination Perps owner, not the wallet funding it.
	Amount  *big.Int // Raw pUSD base units.
	// Allowance is the funding wallet's current pUSD allowance to the Perps
	// deposit contract. Pass zero for an unapproved wallet. Insufficient
	// allowance adds the documented maximum approval to the call list.
	Allowance *big.Int
}

var depositABI, depositABIErr = abi.JSON(strings.NewReader(`[
	{"type":"function","name":"approve","inputs":[{"type":"address"},{"type":"uint256"}],"outputs":[{"type":"bool"}]},
	{"type":"function","name":"deposit","inputs":[{"type":"address"},{"type":"uint256"},{"type":"address"}],"outputs":[]}
]`))

// BuildDepositCalls returns ordered wallet calls without signing, submitting or
// waiting. Use the funding wallet's transaction path to send them.
func BuildDepositCalls(params *DepositParams) ([]relayer.DepositWalletCall, error) {
	if params == nil || !validAddress(params.Account) {
		return nil, errors.New("perps: deposit requires a valid Perps owner address")
	}
	if !positiveUint256(params.Amount) || params.Amount.Cmp(big.NewInt(minDepositBaseUnits)) < 0 {
		return nil, errors.New("perps: deposit amount must be a uint256 of at least 10000000 pUSD base units")
	}
	if params.Allowance == nil || params.Allowance.Sign() < 0 || params.Allowance.BitLen() > 256 {
		return nil, errors.New("perps: deposit requires the funding wallet's uint256 allowance")
	}
	if depositABIErr != nil {
		return nil, fmt.Errorf("perps: parse deposit ABI: %w", depositABIErr)
	}

	token := common.HexToAddress(clob.ContractAddressPUSD)
	contract := common.HexToAddress(clob.ContractAddressPerpsDeposit)
	calls := make([]relayer.DepositWalletCall, 0, 2)
	if params.Allowance.Cmp(params.Amount) < 0 {
		data, err := depositABI.Pack("approve", contract, clob.MaxApprovalAmount())
		if err != nil {
			return nil, fmt.Errorf("perps: encode pUSD approval: %w", err)
		}
		calls = append(calls, relayer.DepositWalletCall{Target: token.Hex(), Value: "0", Data: hexutil.Encode(data)})
	}
	data, err := depositABI.Pack("deposit", token, params.Amount, common.HexToAddress(params.Account))
	if err != nil {
		return nil, fmt.Errorf("perps: encode deposit: %w", err)
	}
	return append(calls, relayer.DepositWalletCall{Target: contract.Hex(), Value: "0", Data: hexutil.Encode(data)}), nil
}
