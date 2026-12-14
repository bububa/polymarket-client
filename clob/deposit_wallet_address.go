package clob

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
)

var (
	depositWalletERC1967Const1 = common.FromHex("0xcc3735a920a3ca505d382bbc545af43d6000803e6038573d6000fd5b3d6000f3")
	depositWalletERC1967Const2 = common.FromHex("0x5155f3363d3d373d3d363d7f360894a13ba1a3210667c828492db98dca3e2076")
	depositWalletERC1967Prefix = new(big.Int).SetBytes(common.FromHex("0x61003d3d8160233d3973"))

	depositWalletBeaconConst1          = common.FromHex("0xb3582b35133d50545afa5036515af43d6000803e604d573d6000fd5b3d6000f3")
	depositWalletBeaconConst2          = common.FromHex("0x1b60e01b36527fa3f0ad74e5423aebfd80d3ef4346578335a9a72aeaee59ff6c")
	depositWalletBeaconConst3          = common.FromHex("0x60195155f3363d3d373d3d363d602036600436635c60da")
	depositWalletBeaconPrefix          = new(big.Int).SetBytes(common.FromHex("0x6100523d8160233d3973"))
	depositWalletFactoryBeaconSelector = common.FromHex("0x49493a4d")
)

// DeriveDepositWalletAddress derives Polymarket's default deterministic ERC-1967
// Beacon deposit wallet address for owner on chainID.
//
// For legacy UUPS deposit wallets deployed before the Beacon migration, use
// DeriveUupsDepositWalletAddress. To auto-detect on-chain whether the factory
// currently deploys Beacon or UUPS wallets, use Client.ResolveDepositWalletAddress.
func DeriveDepositWalletAddress(owner common.Address, chainID int64) (common.Address, error) {
	return DeriveBeaconDepositWalletAddress(owner, chainID)
}

// DeriveBeaconDepositWalletAddress derives Polymarket's deterministic ERC-1967
// Beacon deposit wallet address for owner on chainID.
func DeriveBeaconDepositWalletAddress(owner common.Address, chainID int64) (common.Address, error) {
	if owner == (common.Address{}) {
		return common.Address{}, errors.New("polymarket: deposit wallet owner is required")
	}

	contracts, err := Contracts(chainID)
	if err != nil {
		return common.Address{}, err
	}
	if contracts.DepositWalletFactory == (common.Address{}) {
		return common.Address{}, fmt.Errorf("polymarket: deposit wallet factory is not configured for chain %d", chainID)
	}
	if contracts.DepositWalletBeacon == (common.Address{}) {
		return common.Address{}, fmt.Errorf("polymarket: deposit wallet beacon is not configured for chain %d", chainID)
	}

	return deriveBeaconDepositWalletAddress(owner, contracts.DepositWalletFactory, contracts.DepositWalletBeacon)
}

// DeriveUupsDepositWalletAddress derives Polymarket's legacy deterministic UUPS
// ERC-1967 deposit wallet address for owner on chainID.
func DeriveUupsDepositWalletAddress(owner common.Address, chainID int64) (common.Address, error) {
	if owner == (common.Address{}) {
		return common.Address{}, errors.New("polymarket: deposit wallet owner is required")
	}

	contracts, err := Contracts(chainID)
	if err != nil {
		return common.Address{}, err
	}
	if contracts.DepositWalletFactory == (common.Address{}) {
		return common.Address{}, fmt.Errorf("polymarket: deposit wallet factory is not configured for chain %d", chainID)
	}
	if contracts.DepositWalletImplementation == (common.Address{}) {
		return common.Address{}, fmt.Errorf("polymarket: deposit wallet implementation is not configured for chain %d", chainID)
	}

	return deriveDepositWalletAddress(owner, contracts.DepositWalletFactory, contracts.DepositWalletImplementation)
}

// DeriveDepositWalletAddress derives the default deterministic Beacon deposit
// wallet address for the client's signer and chain ID.
func (c *Client) DeriveDepositWalletAddress() (common.Address, error) {
	if c == nil || c.auth.Signer == nil {
		return common.Address{}, errors.New("polymarket: signer is required")
	}
	return DeriveDepositWalletAddress(c.auth.Signer.Address(), c.auth.ChainID)
}

// DeriveBeaconDepositWalletAddress derives the deterministic Beacon deposit
// wallet address for the client's signer and chain ID.
func (c *Client) DeriveBeaconDepositWalletAddress() (common.Address, error) {
	if c == nil || c.auth.Signer == nil {
		return common.Address{}, errors.New("polymarket: signer is required")
	}
	return DeriveBeaconDepositWalletAddress(c.auth.Signer.Address(), c.auth.ChainID)
}

// DeriveUupsDepositWalletAddress derives the legacy deterministic UUPS deposit
// wallet address for the client's signer and chain ID.
func (c *Client) DeriveUupsDepositWalletAddress() (common.Address, error) {
	if c == nil || c.auth.Signer == nil {
		return common.Address{}, errors.New("polymarket: signer is required")
	}
	return DeriveUupsDepositWalletAddress(c.auth.Signer.Address(), c.auth.ChainID)
}

// ResolveDepositWalletAddress queries the configured DepositWalletFactory's
// beacon() method via JSON-RPC (WithRPCURL) and derives the current Beacon
// deposit wallet address when a non-zero beacon is returned, or falls back to
// the legacy UUPS derivation when beacon() reverts or returns the zero address.
// If owner is the zero address, the client's configured signer address is used.
func (c *Client) ResolveDepositWalletAddress(ctx context.Context, owner common.Address) (common.Address, error) {
	if c == nil {
		return common.Address{}, errors.New("polymarket: nil client")
	}
	if owner == (common.Address{}) {
		if c.auth.Signer == nil {
			return common.Address{}, errors.New("polymarket: deposit wallet owner or signer is required")
		}
		owner = c.auth.Signer.Address()
	}
	if strings.TrimSpace(c.rpcURL) == "" {
		return common.Address{}, errors.New("polymarket: rpc url is required to resolve deposit wallet factory beacon")
	}

	contracts, err := Contracts(c.auth.ChainID)
	if err != nil {
		return common.Address{}, err
	}
	if contracts.DepositWalletFactory == (common.Address{}) {
		return common.Address{}, fmt.Errorf("polymarket: deposit wallet factory is not configured for chain %d", c.auth.ChainID)
	}

	beacon, err := fetchDepositWalletFactoryBeacon(ctx, c.rpcURL, contracts.DepositWalletFactory)
	if err != nil {
		return common.Address{}, err
	}
	if beacon != (common.Address{}) {
		return deriveBeaconDepositWalletAddress(owner, contracts.DepositWalletFactory, beacon)
	}
	if contracts.DepositWalletImplementation == (common.Address{}) {
		return common.Address{}, fmt.Errorf("polymarket: deposit wallet implementation is not configured for chain %d", c.auth.ChainID)
	}
	return deriveDepositWalletAddress(owner, contracts.DepositWalletFactory, contracts.DepositWalletImplementation)
}

func fetchDepositWalletFactoryBeacon(ctx context.Context, rpcURL string, factory common.Address) (common.Address, error) {
	ec, err := ethclient.DialContext(ctx, rpcURL)
	if err != nil {
		return common.Address{}, fmt.Errorf("polymarket: dial rpc: %w", err)
	}
	defer ec.Close()

	data, err := ec.CallContract(ctx, ethereum.CallMsg{
		To:   &factory,
		Data: depositWalletFactoryBeaconSelector,
	}, nil)
	if err != nil {
		if isJSONRPCContractRevert(err) {
			return common.Address{}, nil
		}
		return common.Address{}, fmt.Errorf("polymarket: call deposit wallet factory beacon(): %w", err)
	}
	if len(data) < 32 {
		return common.Address{}, nil
	}
	return common.BytesToAddress(data[len(data)-20:]), nil
}

func isJSONRPCContractRevert(err error) bool {
	if err == nil {
		return false
	}
	var rpcErr rpc.Error
	if errors.As(err, &rpcErr) {
		msg := strings.ToLower(rpcErr.Error())
		if rpcErr.ErrorCode() == 3 || strings.Contains(msg, "revert") || strings.Contains(msg, "execution") {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "execution reverted")
}

func encodeDepositWalletArgs(owner, factory common.Address) ([]byte, error) {
	addressT, _ := abi.NewType("address", "", nil)
	bytes32T, _ := abi.NewType("bytes32", "", nil)
	args := abi.Arguments{{Type: addressT}, {Type: bytes32T}}

	var walletID [32]byte
	copy(walletID[12:], owner.Bytes())

	encodedArgs, err := args.Pack(factory, walletID)
	if err != nil {
		return nil, fmt.Errorf("polymarket: encode deposit wallet args: %w", err)
	}
	return encodedArgs, nil
}

func deriveDepositWalletAddress(owner, factory, implementation common.Address) (common.Address, error) {
	encodedArgs, err := encodeDepositWalletArgs(owner, factory)
	if err != nil {
		return common.Address{}, err
	}

	salt := crypto.Keccak256Hash(encodedArgs)
	bytecodeHash, err := depositWalletInitCodeHashERC1967(implementation, encodedArgs)
	if err != nil {
		return common.Address{}, err
	}

	return create2Address(factory, salt, bytecodeHash), nil
}

func deriveBeaconDepositWalletAddress(owner, factory, beacon common.Address) (common.Address, error) {
	encodedArgs, err := encodeDepositWalletArgs(owner, factory)
	if err != nil {
		return common.Address{}, err
	}

	salt := crypto.Keccak256Hash(encodedArgs)
	bytecodeHash, err := depositWalletInitCodeHashERC1967Beacon(beacon, encodedArgs)
	if err != nil {
		return common.Address{}, err
	}

	return create2Address(factory, salt, bytecodeHash), nil
}

func depositWalletInitCodeHashERC1967(implementation common.Address, args []byte) (common.Hash, error) {
	if len(args) > 0xffff {
		return common.Hash{}, fmt.Errorf("polymarket: deposit wallet args too long: %d", len(args))
	}

	combined := new(big.Int).Set(depositWalletERC1967Prefix)
	combined.Add(combined, new(big.Int).Lsh(big.NewInt(int64(len(args))), 56))

	code := leftPadBytes(combined.Bytes(), 10)
	code = append(code, implementation.Bytes()...)
	code = append(code, 0x60, 0x09)
	code = append(code, depositWalletERC1967Const2...)
	code = append(code, depositWalletERC1967Const1...)
	code = append(code, args...)

	return crypto.Keccak256Hash(code), nil
}

func depositWalletInitCodeHashERC1967Beacon(beacon common.Address, args []byte) (common.Hash, error) {
	if len(args) > 0xffff {
		return common.Hash{}, fmt.Errorf("polymarket: deposit wallet args too long: %d", len(args))
	}

	combined := new(big.Int).Set(depositWalletBeaconPrefix)
	combined.Add(combined, new(big.Int).Lsh(big.NewInt(int64(len(args))), 56))

	code := leftPadBytes(combined.Bytes(), 10)
	code = append(code, beacon.Bytes()...)
	code = append(code, depositWalletBeaconConst3...)
	code = append(code, depositWalletBeaconConst2...)
	code = append(code, depositWalletBeaconConst1...)
	code = append(code, args...)

	return crypto.Keccak256Hash(code), nil
}

func create2Address(factory common.Address, salt, bytecodeHash common.Hash) common.Address {
	buf := make([]byte, 0, 1+20+32+32)
	buf = append(buf, 0xff)
	buf = append(buf, factory.Bytes()...)
	buf = append(buf, salt.Bytes()...)
	buf = append(buf, bytecodeHash.Bytes()...)

	return common.BytesToAddress(crypto.Keccak256(buf)[12:])
}

func leftPadBytes(in []byte, size int) []byte {
	if len(in) >= size {
		return in[len(in)-size:]
	}
	out := make([]byte, size)
	copy(out[size-len(in):], in)
	return out
}
