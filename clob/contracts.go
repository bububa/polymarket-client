package clob

import (
	"fmt"

	"github.com/ethereum/go-ethereum/common"
)

const (
	// ContractAddressCTFExchange is the CTF Exchange V2 contract.
	//
	// Used for normal CLOB order EIP-712 domain separation and settlement of
	// standard, non-negative-risk Polymarket markets.
	ContractAddressCTFExchange = "0xE111180000d2663C0091e4f400237545B87B996B"

	// ContractAddressNegRiskCTFExchange is the negative-risk CTF Exchange V2 contract.
	//
	// Used as the EIP-712 verifying contract when signing orders for negative-risk
	// markets.
	ContractAddressNegRiskCTFExchange = "0xe2222d279d744050d28e00520010520000310F59"

	// ContractAddressExchangeV3 is the Polymarket Protocol V2 ExchangeV3 contract.
	//
	// Used as the EIP-712 verifying contract (domain version "3") for all Protocol V2
	// markets (Binary, NegRisk, and Combo RFQ orders).
	ContractAddressExchangeV3 = "0xe3333700cA9d93003F00f0F71f8515005F6c00Aa"

	// ContractAddressComboExchange is an alias for ContractAddressExchangeV3 used by
	// Combo RFQ orders (EIP-712 protocol version "3").
	ContractAddressComboExchange = ContractAddressExchangeV3

	// ContractAddressPositionManager is the ERC-1155 position manager for all
	// Polymarket Protocol V2 positions (Binary, NegRisk, and Combo).
	ContractAddressPositionManager = "0x006F54F7f9A22e0000CC2AB60031000000ae9fEF"

	// ContractAddressComboPositionManager is an alias for ContractAddressPositionManager.
	ContractAddressComboPositionManager = ContractAddressPositionManager

	// ContractAddressBinaryModule is the Protocol V2 BinaryModule contract.
	ContractAddressBinaryModule = "0x1000008dD9001B968442c1000017eaE6E0dA00Ba"

	// ContractAddressNegRiskModule is the Protocol V2 NegRiskModule contract.
	ContractAddressNegRiskModule = "0x200000900045e3B6259600682756002200028933"

	// ContractAddressCombinatorialModule prepares protocol-v2 Combo conditions.
	ContractAddressCombinatorialModule = "0x30000034706C7d8e12009DAB006Be20000c031A8"

	// ContractAddressRouter splits, merges, and redeems Protocol V2 positions.
	ContractAddressRouter = "0x12121212006e4CD160D18e3f00711DA5c3372600"

	// ContractAddressComboRouter is an alias for ContractAddressRouter.
	ContractAddressComboRouter = ContractAddressRouter

	// ContractAddressAutoRedeemer is the Protocol V2 automatic redeemer contract.
	ContractAddressAutoRedeemer = "0xa1200000d0002264C9a1698e001292D00E1b00af"

	// ContractAddressComboAutoRedeemer is an alias for ContractAddressAutoRedeemer.
	ContractAddressComboAutoRedeemer = ContractAddressAutoRedeemer

	// ContractAddressNegRiskAdapter is the legacy negative-risk adapter contract.
	//
	// The V2 NegRiskCTFCollateralAdapter delegates legacy neg-risk token
	// operations to this contract. SDK callers should normally target the V2
	// collateral adapter so collateral output is returned as pUSD.
	ContractAddressNegRiskAdapter = "0xd91E80cF2E7be2e162c6513ceD06f1dD0dA35296"

	// ContractAddressConditionalTokens is the Gnosis Conditional Tokens Framework
	// contract used by Polymarket.
	//
	// Used for CTF splitPosition, mergePositions, redeemPositions, collection ID,
	// and ERC-1155 conditional-token flows.
	ContractAddressConditionalTokens = "0x4D97DCd97eC945f40cF65F87097ACe5EA0476045"
)

const (
	// ContractAddressPUSD is the pUSD collateral token proxy.
	//
	// Use this address as the collateral token in CTF split/merge/redeem calldata.
	// This is also the token address relevant for collateral balance/allowance
	// checks and deposit-wallet approvals.
	ContractAddressPUSD = "0xC011a7E12a19f7B1f670d46F03B03f3342E82DFB"

	// ContractAddressPerpsDeposit is the Polygon pUSD deposit contract for Perps.
	ContractAddressPerpsDeposit = "0xDCa4af75705dbB50f62437045afF9921947917d2"

	// ContractAddressPUSDImplementation is the pUSD implementation contract.
	//
	// This is mostly useful for audits, debugging, and contract verification. SDK
	// callers should usually interact with ContractAddressPUSD, the proxy address.
	ContractAddressPUSDImplementation = "0xCe84E053301A82937F90ee2C2c1889cAb1db25dE"

	// ContractAddressCollateralOnramp is the collateral onramp contract.
	//
	// Used by Polymarket's collateral onboarding/deposit infrastructure. Most CLOB
	// trading flows do not call this contract directly.
	ContractAddressCollateralOnramp = "0x93070a847efEf7F70739046A929D47a521F5B8ee"

	// ContractAddressCollateralOfframp is the collateral offramp contract.
	//
	// Used by Polymarket's collateral withdrawal/offboarding infrastructure. Most
	// CLOB trading flows do not call this contract directly.
	ContractAddressCollateralOfframp = "0x2957922Eb93258b93368531d39fAcCA3B4dC5854"

	// ContractAddressPermissionedRamp is the permissioned ramp contract.
	//
	// Used by Polymarket ramp infrastructure. It is included for completeness and
	// should not be used for normal order signing or CTF split/merge/redeem calls.
	ContractAddressPermissionedRamp = "0xebC2459Ec962869ca4c0bd1E06368272732BCb08"

	// ContractAddressCTFCollateralAdapter is the collateral adapter for standard
	// CTF flows.
	//
	// Standard split, merge, and redeem helpers target this adapter so pUSD is
	// bridged to the underlying Conditional Tokens collateral.
	ContractAddressCTFCollateralAdapter = "0xAdA100Db00Ca00073811820692005400218FcE1f"

	// ContractAddressNegRiskCTFCollateralAdapter is the collateral adapter for
	// negative-risk CTF flows.
	//
	// Neg-risk split, merge, redeem, and conversion helpers target this adapter so
	// legacy USDC.e collateral is wrapped into pUSD before being returned.
	ContractAddressNegRiskCTFCollateralAdapter = "0xadA2005600Dec949baf300f4C6120000bDB6eAab"
)

const (
	// ContractAddressGnosisSafeFactory is Polymarket's Gnosis Safe factory.
	//
	// Used by legacy SAFE wallet onboarding and SAFE relayer flows. New API users
	// should prefer deposit wallets when applicable.
	ContractAddressGnosisSafeFactory = "0xaacfeea03eb1561c4e67d661e40682bd20e3541b"

	// ContractAddressSafeMultisendCallOnly is the Gnosis Safe MultiSendCallOnly
	// contract on Polygon mainnet, used when Safe wallets batch multiple Router calls
	// (such as multi-call Directional plans).
	ContractAddressSafeMultisendCallOnly = "0x40A2aCCbd92BCA938b02010E17A5b8929b49130D"

	// ContractAddressPolymarketProxyFactory is Polymarket's proxy wallet factory.
	//
	// Used by legacy PROXY wallet onboarding and PROXY relayer flows.
	ContractAddressPolymarketProxyFactory = "0xaB45c5A4B0c941a2F231C04C3f49182e1A254052"

	// ContractAddressDepositWalletFactory is the deposit wallet factory for Polygon
	// mainnet.
	//
	// Used as the "to" address for relayer WALLET-CREATE requests and as the
	// factory address for deterministic deposit wallet derivation. This address is
	// documented in the deposit wallet migration guide, not in the resources/contracts
	// page.
	ContractAddressDepositWalletFactory = "0x00000000000Fb5C9ADea0298D729A0CB3823Cc07"

	// ContractAddressDepositWalletImplementation is the Polygon mainnet deposit
	// wallet implementation used by the factory's deterministic CREATE2 address
	// derivation.
	ContractAddressDepositWalletImplementation = "0x58CA52ebe0DadfdF531Cde7062e76746de4Db1eB"

	// ContractAddressDepositWalletBeacon is the Polygon mainnet deposit wallet beacon.
	ContractAddressDepositWalletBeacon = "0x7A18EDfe055488A3128f01F563e5B479D92ffc3a"
)

const (
	// ContractAddressUMAAdapterV3 is Polymarket's UmaCtfAdapter v3.1.0.
	ContractAddressUMAAdapterV3 = "0x157Ce2d672854c848c9b79C49a8Cc6cc89176a49"

	// ContractAddressUMAAdapter is Polymarket's UMA adapter (v2.0.0).
	//
	// Used as the oracle address when deriving CTF condition IDs from question IDs.
	ContractAddressUMAAdapter = "0x6A9D222616C90FcA5754cd1333cFD9b7fb6a4F74"

	// ContractAddressUMAOptimisticOracle is UMA's Optimistic Oracle contract used
	// in Polymarket resolution infrastructure.
	//
	// Included for integrations that need resolution/audit context. Most SDK callers
	// should use UMAAdapter for condition ID derivation.
	ContractAddressUMAOptimisticOracle = "0xCB1822859cEF82Cd2Eb4E6276C7916e692995130"

	// ContractAddressOracleAggregator is the Protocol V2 OracleAggregator proxy.
	ContractAddressOracleAggregator = "0x0A0a0A0A8B00C51b7D810501b03F230028C04a87"

	// ContractAddressOOReporterModule is the Protocol V2 OOReporterModule proxy.
	ContractAddressOOReporterModule = "0x000012e0009c84078c4924fba808A41b9f67527f"

	// ContractAddressChainlinkReporterModule is the Protocol V2 ChainlinkReporterModule proxy.
	ContractAddressChainlinkReporterModule = "0xc12EC12E0000326890Ca5560dEf5EB5C22b16814"

	// ContractAddressEOAReporterModule is the Protocol V2 EOAReporterModule proxy.
	ContractAddressEOAReporterModule = "0x8Ef9D6d668798b1f363b305D916F30739d2b0419"
)

// ContractConfig contains the on-chain contract addresses used by Polymarket on a chain.
type ContractConfig struct {
	// Exchange is the CTF Exchange V2 contract used for standard market order
	// signing and settlement.
	Exchange common.Address

	// NegRiskExchange is the CTF Exchange V2 contract used for negative-risk
	// market order signing and settlement.
	NegRiskExchange common.Address

	// ExchangeV3 is the Protocol V2 ExchangeV3 contract used for all Protocol V2
	// market order signing (EIP-712 domain version "3") and settlement.
	ExchangeV3 common.Address

	// PositionManager is the Protocol V2 ERC-1155 ledger holding Binary, NegRisk,
	// and Combo positions.
	PositionManager common.Address

	// Router executes Protocol V2 split, merge, and redeem operations.
	Router common.Address

	// BinaryModule manages Protocol V2 binary conditions.
	BinaryModule common.Address

	// NegRiskModule manages Protocol V2 negative-risk conditions.
	NegRiskModule common.Address

	// AutoRedeemer is the Protocol V2 automatic redemption contract.
	AutoRedeemer common.Address

	// ComboExchange is the ExchangeV3 contract used by Combo RFQ orders.
	ComboExchange common.Address

	// ComboPositionManager is the ERC-1155 contract holding Combo positions.
	ComboPositionManager common.Address

	// CombinatorialModule derives and prepares Combo conditions from their legs.
	CombinatorialModule common.Address

	// ComboRouter executes Combo split, merge, and redeem operations.
	ComboRouter common.Address

	// ComboAutoRedeemer is the protocol-v2 automatic redemption contract.
	ComboAutoRedeemer common.Address

	// NegRiskAdapter is the legacy adapter used internally by the V2 negative-risk
	// collateral adapter.
	NegRiskAdapter common.Address

	// ConditionalTokens is the Gnosis Conditional Tokens Framework contract used
	// by Polymarket outcome tokens.
	ConditionalTokens common.Address

	// Collateral is the pUSD collateral token proxy used by CTF split, merge,
	// redeem, balance, allowance, and approval flows.
	Collateral common.Address

	// CollateralImplementation is the pUSD implementation contract behind the
	// proxy. Most callers should use Collateral instead.
	CollateralImplementation common.Address

	// CollateralOnramp is Polymarket's collateral onramp contract.
	CollateralOnramp common.Address

	// CollateralOfframp is Polymarket's collateral offramp contract.
	CollateralOfframp common.Address

	// PermissionedRamp is Polymarket's permissioned ramp contract.
	PermissionedRamp common.Address

	// CTFCollateralAdapter is the collateral adapter for standard CTF flows.
	CTFCollateralAdapter common.Address

	// NegRiskCTFCollateralAdapter is the V2 collateral adapter for negative-risk
	// CTF split, merge, redeem, and conversion flows.
	NegRiskCTFCollateralAdapter common.Address

	// GnosisSafeFactory is the factory used for legacy SAFE wallet deployments.
	GnosisSafeFactory common.Address

	// SafeMultisendCallOnly is the Gnosis Safe MultiSendCallOnly contract used for
	// multi-call Safe batches (e.g. Directional collateral-return and split plans).
	SafeMultisendCallOnly common.Address

	// ProxyFactory is Polymarket's legacy proxy wallet factory.
	ProxyFactory common.Address

	// DepositWalletFactory is the factory used to deploy deterministic deposit
	// wallets through relayer WALLET-CREATE requests.
	DepositWalletFactory common.Address

	// DepositWalletImplementation is the implementation used when deriving the
	// deterministic ERC-1967 deposit wallet proxy address.
	DepositWalletImplementation common.Address

	// DepositWalletBeacon is the Polygon deposit wallet beacon contract.
	DepositWalletBeacon common.Address

	// UMAAdapterV3 is Polymarket's UmaCtfAdapter v3.1.0 contract.
	UMAAdapterV3 common.Address

	// UMAAdapter is the oracle adapter used when deriving condition IDs from
	// question IDs.
	UMAAdapter common.Address

	// UMAOptimisticOracle is the UMA Optimistic Oracle used by resolution
	// infrastructure.
	UMAOptimisticOracle common.Address

	// OracleAggregator is the Protocol V2 oracle aggregator contract.
	OracleAggregator common.Address

	// OOReporterModule is the Protocol V2 optimistic oracle reporter module.
	OOReporterModule common.Address

	// ChainlinkReporterModule is the Protocol V2 Chainlink reporter module.
	ChainlinkReporterModule common.Address

	// EOAReporterModule is the Protocol V2 EOA reporter module.
	EOAReporterModule common.Address
}

var contractConfigs = map[int64]*ContractConfig{
	PolygonChainID: {
		Exchange:                    common.HexToAddress(ContractAddressCTFExchange),
		NegRiskExchange:             common.HexToAddress(ContractAddressNegRiskCTFExchange),
		ExchangeV3:                  common.HexToAddress(ContractAddressExchangeV3),
		PositionManager:             common.HexToAddress(ContractAddressPositionManager),
		Router:                      common.HexToAddress(ContractAddressRouter),
		BinaryModule:                common.HexToAddress(ContractAddressBinaryModule),
		NegRiskModule:               common.HexToAddress(ContractAddressNegRiskModule),
		AutoRedeemer:                common.HexToAddress(ContractAddressAutoRedeemer),
		ComboExchange:               common.HexToAddress(ContractAddressComboExchange),
		ComboPositionManager:        common.HexToAddress(ContractAddressComboPositionManager),
		CombinatorialModule:         common.HexToAddress(ContractAddressCombinatorialModule),
		ComboRouter:                 common.HexToAddress(ContractAddressComboRouter),
		ComboAutoRedeemer:           common.HexToAddress(ContractAddressComboAutoRedeemer),
		NegRiskAdapter:              common.HexToAddress(ContractAddressNegRiskAdapter),
		ConditionalTokens:           common.HexToAddress(ContractAddressConditionalTokens),
		Collateral:                  common.HexToAddress(ContractAddressPUSD),
		CollateralImplementation:    common.HexToAddress(ContractAddressPUSDImplementation),
		CollateralOnramp:            common.HexToAddress(ContractAddressCollateralOnramp),
		CollateralOfframp:           common.HexToAddress(ContractAddressCollateralOfframp),
		PermissionedRamp:            common.HexToAddress(ContractAddressPermissionedRamp),
		CTFCollateralAdapter:        common.HexToAddress(ContractAddressCTFCollateralAdapter),
		NegRiskCTFCollateralAdapter: common.HexToAddress(ContractAddressNegRiskCTFCollateralAdapter),
		GnosisSafeFactory:           common.HexToAddress(ContractAddressGnosisSafeFactory),
		SafeMultisendCallOnly:       common.HexToAddress(ContractAddressSafeMultisendCallOnly),
		ProxyFactory:                common.HexToAddress(ContractAddressPolymarketProxyFactory),
		DepositWalletFactory:        common.HexToAddress(ContractAddressDepositWalletFactory),
		DepositWalletImplementation: common.HexToAddress(ContractAddressDepositWalletImplementation),
		DepositWalletBeacon:         common.HexToAddress(ContractAddressDepositWalletBeacon),
		UMAAdapterV3:                common.HexToAddress(ContractAddressUMAAdapterV3),
		UMAAdapter:                  common.HexToAddress(ContractAddressUMAAdapter),
		UMAOptimisticOracle:         common.HexToAddress(ContractAddressUMAOptimisticOracle),
		OracleAggregator:            common.HexToAddress(ContractAddressOracleAggregator),
		OOReporterModule:            common.HexToAddress(ContractAddressOOReporterModule),
		ChainlinkReporterModule:     common.HexToAddress(ContractAddressChainlinkReporterModule),
		EOAReporterModule:           common.HexToAddress(ContractAddressEOAReporterModule),
	},
}

// Contracts returns the known Polymarket contract addresses for chainID.
// The returned pointer references a fresh copy so callers cannot mutate package state.
func Contracts(chainID int64) (*ContractConfig, error) {
	config, ok := contractConfigs[chainID]
	if !ok {
		return nil, fmt.Errorf("polymarket: unsupported chain id %d", chainID)
	}
	cp := *config
	return &cp, nil
}

// contractsReadOnly returns the internal read-only ContractConfig pointer without copying.
func contractsReadOnly(chainID int64) (*ContractConfig, error) {
	config, ok := contractConfigs[chainID]
	if !ok {
		return nil, fmt.Errorf("polymarket: unsupported chain id %d", chainID)
	}
	return config, nil
}
