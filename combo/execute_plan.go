package combo

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/bububa/polymarket-client/clob"
	"github.com/bububa/polymarket-client/internal/polyauth"
	"github.com/bububa/polymarket-client/relayer"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

// ExecutePlanArgs binds exactly one reviewed plan to the expected account.
// Set Wallet and ChainID from trusted account configuration, independently of
// the plan. Relayer provides nonce and relay parameters, not submission.
type ExecutePlanArgs struct {
	Plan          *CollateralReturnPlanResponse
	Directional   *DirectionalPlanResponse
	Wallet        common.Address
	ChainID       int64
	WalletType    relayer.NonceType
	Signer        *polyauth.Signer
	SessionSigner bool
	Relayer       *relayer.Client
}

// ExecutePlan signs the supplied Router calls in order and submits once.
// Review the operations, calldata and required inputs before calling. This
// checks the destination and account, not the economics of the plan.
func (c *CollateralReturnClient) ExecutePlan(ctx context.Context, args *ExecutePlanArgs, out *relayer.SubmitTransactionResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	if args == nil || (args.Plan == nil) == (args.Directional == nil) {
		return errors.New("combo: provide exactly one plan")
	}
	if args.Signer == nil || args.Relayer == nil || (c.relayer == nil && c.builder == nil) {
		return errors.New("combo: signer, relayer client and submission credentials required")
	}
	var hash, wallet string
	var chainID int64
	var scope CollateralReturnScope
	var calls []CollateralReturnRouterCall
	if p := args.Plan; p != nil {
		hash, wallet, chainID = p.PlanHash, p.Wallet, p.ChainID
		calls = []CollateralReturnRouterCall{p.RouterCall}
	} else {
		p := args.Directional
		hash, wallet, chainID, scope = p.PlanHash, p.Wallet, p.ChainID, p.Scope
		if scope != CollateralReturnScopeDirectional && scope != CollateralReturnScopeDirectionalSplit {
			return errors.New("combo: invalid directional scope")
		}
		calls = p.RouterCalls
	}
	if args.Wallet == (common.Address{}) || !common.IsHexAddress(wallet) || common.HexToAddress(wallet) != args.Wallet || chainID != args.ChainID {
		return errors.New("combo: plan wallet or chain mismatch")
	}
	if args.SessionSigner && (args.WalletType != relayer.NonceTypeWallet || scope == CollateralReturnScopeDirectionalSplit) {
		return errors.New("combo: this plan requires the wallet owner")
	}
	if raw, err := hexutil.Decode(hash); err != nil || len(raw) == 0 {
		return errors.New("combo: invalid plan hash")
	}
	if len(calls) == 0 {
		return errors.New("combo: empty plan")
	}
	contracts, err := clob.Contracts(chainID)
	if err != nil {
		return err
	}
	for i, call := range calls {
		if contracts.Router == (common.Address{}) || !common.IsHexAddress(call.To) || common.HexToAddress(call.To) != contracts.Router {
			return fmt.Errorf("combo: unexpected Router at call %d", i)
		}
		if raw, err := hexutil.Decode(call.Data); err != nil || len(raw) < 4 {
			return fmt.Errorf("combo: invalid calldata at call %d", i)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var envelope relayer.SubmitTransactionRequest
	if err := args.signPlan(ctx, calls, contracts.SafeMultisendCallOnly, &envelope); err != nil {
		return err
	}
	if scope != "" {
		return c.SubmitDirectional(ctx, &DirectionalPlanSubmitRequest{PlanHash: hash, Scope: scope, Envelope: envelope}, out)
	}
	return c.Submit(ctx, &CollateralReturnSubmitRequest{PlanHash: hash, Envelope: envelope}, out)
}

func (a *ExecutePlanArgs) signPlan(ctx context.Context, calls []CollateralReturnRouterCall, multisend common.Address, out *relayer.SubmitTransactionRequest) error {
	const metadata = "Collateral return"
	owner := a.Signer.Address()
	switch a.WalletType {
	case relayer.NonceTypeWallet:
		if !a.SessionSigner {
			beacon, err := clob.DeriveBeaconDepositWalletAddress(owner, a.ChainID)
			if err != nil {
				return err
			}
			if a.Wallet != beacon {
				uups, err := clob.DeriveUupsDepositWalletAddress(owner, a.ChainID)
				if err != nil {
					return err
				}
				if a.Wallet != uups {
					return errors.New("combo: signer does not own deposit wallet")
				}
			}
		}
		batch := clob.DepositWalletBatchArgs{DepositWallet: a.Wallet.Hex(), Metadata: metadata, SessionSigner: a.SessionSigner, Deadline: strconv.FormatInt(time.Now().Add(10*time.Minute).Unix(), 10)}
		for _, call := range calls {
			batch.Calls = append(batch.Calls, relayer.DepositWalletCall{Target: call.To, Data: call.Data, Value: "0"})
		}
		client := clob.NewClient("", clob.WithSigner(a.Signer), clob.WithChainID(a.ChainID), clob.WithRelayerClient(a.Relayer))
		return client.DepositWalletBatchRelayerRequest(ctx, &batch, out)
	case relayer.NonceTypeSafe:
		safe, err := relayer.DeriveSafeAddress(owner, a.ChainID)
		if err != nil {
			return err
		}
		if safe != a.Wallet {
			return errors.New("combo: signer does not own Safe")
		}
		req := relayer.SafeSubmitTransactionArgs{ChainID: a.ChainID, ProxyWallet: safe.Hex(), Metadata: metadata}
		if a.Directional != nil {
			if multisend == (common.Address{}) {
				return errors.New("combo: missing MultiSendCallOnly")
			}
			req.SafeMultisend = multisend.Hex()
		}
		for _, call := range calls {
			req.Transactions = append(req.Transactions, relayer.SafeTransaction{To: call.To, Operation: relayer.OperationCall, Data: call.Data, Value: "0"})
		}
		return a.Relayer.SafeSubmitTransactionRequest(ctx, a.Signer, &req, out)
	case relayer.NonceTypeProxy:
		if a.Wallet != relayer.DeriveProxyWalletAddress(owner) {
			return errors.New("combo: signer does not own proxy wallet")
		}
		txs := make([]relayer.ProxyTransaction, len(calls))
		for i, call := range calls {
			txs[i] = relayer.ProxyTransaction{To: call.To, TypeCode: relayer.CallTypeCall, Data: call.Data, Value: "0"}
		}
		data, err := relayer.EncodeProxyTransactionData(txs)
		if err != nil {
			return err
		}
		return a.Relayer.ProxySubmitTransactionRequest(ctx, a.Signer, &relayer.ProxySubmitTransactionArgs{Data: data, ProxyWallet: a.Wallet.Hex(), Metadata: metadata}, out)
	default:
		return errors.New("combo: expected WALLET, SAFE or PROXY")
	}
}
