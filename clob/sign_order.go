package clob

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	ethmath "github.com/ethereum/go-ethereum/common/math"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"

	"github.com/bububa/polymarket-client/internal/polyauth"
)

const (
	orderProtocolName      = "Polymarket CTF Exchange"
	orderProtocolVersion   = "2"
	orderProtocolVersionV2 = "3"
)

// MarketVersion identifies whether a market uses legacy CTF (v1) or Polymarket Protocol V2 (v2).
type MarketVersion string

const (
	MarketVersionV1 MarketVersion = "v1"
	MarketVersionV2 MarketVersion = "v2"
)

// SignOrderOption customizes how SignOrder builds the EIP-712 domain and defaults.
type SignOrderOption func(*signOrderConfig)

type orderDomain struct {
	chainID  int64
	exchange common.Address
	version  string
}

type signOrderConfig struct {
	negRisk           bool
	protocolV2        bool
	domainVersion     string
	verifyingContract common.Address
	sessionSigner     bool
	now               func() time.Time
	salt              *big.Int
}

// WithSignOrderNegRisk signs against the neg-risk exchange contract (for CTF v1 markets).
func WithSignOrderNegRisk(enabled bool) SignOrderOption {
	return func(c *signOrderConfig) { c.negRisk = enabled }
}

// WithSignOrderProtocolV2 signs against Polymarket Protocol V2 ExchangeV3 using EIP-712 domain version "3".
func WithSignOrderProtocolV2(enabled bool) SignOrderOption {
	return func(c *signOrderConfig) {
		c.protocolV2 = enabled
		c.domainVersion = ""
	}
}

// WithSignOrderDomainVersion overrides the EIP-712 domain version ("2" for CTF v1, "3" for Protocol V2).
func WithSignOrderDomainVersion(version string) SignOrderOption {
	return func(c *signOrderConfig) {
		c.domainVersion = strings.TrimSpace(version)
		switch c.domainVersion {
		case orderProtocolVersionV2:
			c.protocolV2 = true
		case orderProtocolVersion:
			c.protocolV2 = false
		}
	}
}

// WithSignOrderSessionSigner wraps a Deposit Wallet POLY_1271 signature in the
// Session Signer ERC-6492 envelope using signer.Address() as the session signer.
func WithSignOrderSessionSigner(enabled bool) SignOrderOption {
	return func(c *signOrderConfig) { c.sessionSigner = enabled }
}

// WithSignOrderVerifyingContract signs against a custom exchange contract address.
func WithSignOrderVerifyingContract(address common.Address) SignOrderOption {
	return func(c *signOrderConfig) { c.verifyingContract = address }
}

// WithSignOrderTime sets the timestamp used when the order has no timestamp.
func WithSignOrderTime(now time.Time) SignOrderOption {
	return func(c *signOrderConfig) { c.now = func() time.Time { return now } }
}

// WithSignOrderSalt sets the salt used when the order has no salt.
func WithSignOrderSalt(salt *big.Int) SignOrderOption {
	return func(c *signOrderConfig) {
		if salt != nil {
			c.salt = new(big.Int).Set(salt)
		}
	}
}

// SignOrder fills missing v2 order defaults and signs order with the client's signer.
func (c *Client) SignOrder(order *SignedOrder, opts ...SignOrderOption) error {
	return c.signOrder(order, nil, opts...)
}

func (c *Client) signOrder(order *SignedOrder, wallet *common.Address, opts ...SignOrderOption) error {
	if c.sessionSigner {
		if wallet != nil {
			if err := c.checkSessionWallet(*wallet); err != nil {
				return err
			}
		} else if c.sessionWallet != nil {
			// The POLY_1271 signing path validates both maker and signer
			// against this wallet before signing.
			wallet = c.sessionWallet
		}
		opts = append(opts, WithSignOrderSessionSigner(true))
	}
	return signOrder(c.auth.Signer, c.auth.ChainID, order, wallet, opts...)
}

// SignOrder selects the protocol from the asset ID unless explicitly overridden,
// fills missing defaults and writes the EIP-712 signature into order.
func SignOrder(signer *polyauth.Signer, chainID int64, order *SignedOrder, opts ...SignOrderOption) error {
	return signOrder(signer, chainID, order, nil, opts...)
}

func signOrder(signer *polyauth.Signer, chainID int64, order *SignedOrder, wallet *common.Address, opts ...SignOrderOption) error {
	if signer == nil {
		return errors.New("polymarket: signer is required to sign order")
	}
	if order == nil {
		return errors.New("polymarket: order is nil")
	}

	config := signOrderConfig{now: time.Now, protocolV2: IsV2PositionID(order.TokenID.String())}
	for _, opt := range opts {
		if opt != nil {
			opt(&config)
		}
	}

	contracts, err := contractsReadOnly(chainID)
	if err != nil {
		return err
	}
	verifyingContract, domainVersion := resolveOrderSigningDomain(contracts, config)
	if verifyingContract == (common.Address{}) {
		return fmt.Errorf("polymarket: exchange is not configured for chain %d", chainID)
	}

	domain := orderDomain{chainID: chainID, exchange: verifyingContract, version: domainVersion}
	if wallet != nil || order.SignatureType == SignatureTypePoly1271 {
		var depositWallet common.Address
		if wallet != nil {
			depositWallet = *wallet
		} else {
			depositWallet, err = inferDepositWalletForSigning(order)
			if err != nil {
				return err
			}
		}
		if depositWallet == (common.Address{}) {
			return errors.New("polymarket: deposit wallet address is required")
		}

		if err := prepareDepositWalletOrderForSigning(order, depositWallet, config); err != nil {
			return err
		}

		signature, err := buildDepositWalletOrderSignature(signer, chainID, verifyingContract, domainVersion, depositWallet, order, config.sessionSigner)
		if err != nil {
			return err
		}
		order.Signature = signature
		order.signedDomain = domain
		return nil
	}
	if config.sessionSigner {
		return errors.New("polymarket: session signer wrapping requires SignatureTypePoly1271")
	}

	if err := prepareOrderForSigning(signer, order, config); err != nil {
		return err
	}
	typedData := buildOrderTypedDataWithVersion(chainID, verifyingContract, domainVersion, order)
	signature, err := polyauth.SignTypedData(signer, &typedData)
	if err != nil {
		return err
	}
	order.Signature = signature
	order.signedDomain = domain
	return nil
}

func resolveOrderSigningDomain(contracts *ContractConfig, config signOrderConfig) (common.Address, string) {
	verifyingContract := contracts.Exchange
	domainVersion := orderProtocolVersion
	if config.protocolV2 {
		verifyingContract = contracts.ExchangeV3
		domainVersion = orderProtocolVersionV2
	} else if config.negRisk {
		verifyingContract = contracts.NegRiskExchange
	}
	if config.verifyingContract != (common.Address{}) {
		verifyingContract = config.verifyingContract
	}
	if config.domainVersion != "" {
		domainVersion = config.domainVersion
	}
	return verifyingContract, domainVersion
}

func prepareOrderForSigning(signer *polyauth.Signer, order *SignedOrder, config signOrderConfig) error {
	signerAddress := signer.Address().Hex()
	if order.Maker == "" {
		order.Maker = signerAddress
	} else if !common.IsHexAddress(order.Maker) {
		return fmt.Errorf("polymarket: invalid maker address %q", order.Maker)
	} else {
		order.Maker = common.HexToAddress(order.Maker).Hex()
	}
	if order.Signer == "" {
		order.Signer = signerAddress
	} else if !common.IsHexAddress(order.Signer) {
		return fmt.Errorf("polymarket: invalid signer address %q", order.Signer)
	} else {
		order.Signer = common.HexToAddress(order.Signer).Hex()
	}
	if !equalAddress(order.Signer, signerAddress) {
		return fmt.Errorf("polymarket: order signer %s does not match signer %s", order.Signer, signerAddress)
	}

	if order.Metadata == "" {
		order.Metadata = ZeroBytes32
	} else if err := ValidateBytes32Hex("metadata", order.Metadata); err != nil {
		return err
	}
	if order.Builder == "" {
		order.Builder = ZeroBytes32
	} else if err := ValidateBytes32Hex("builder", order.Builder); err != nil {
		return err
	}
	if err := validateOrderFields(order); err != nil {
		return err
	}
	if order.Salt == 0 {
		salt := config.salt
		if salt == nil {
			generated, err := randomOrderSalt()
			if err != nil {
				return err
			}
			salt = generated
		} else {
			if salt.Sign() < 0 {
				return fmt.Errorf("polymarket: salt must be non-negative")
			}
			if !salt.IsInt64() || salt.Int64() > MaxSafeOrderSalt {
				return fmt.Errorf("polymarket: salt exceeds max safe integer (%d)", MaxSafeOrderSalt)
			}
		}
		order.Salt = Int64(salt.Int64())
	} else if order.Salt < 0 {
		return fmt.Errorf("polymarket: salt must be non-negative")
	} else if int64(order.Salt) > MaxSafeOrderSalt {
		return fmt.Errorf("polymarket: salt exceeds max safe integer (%d)", MaxSafeOrderSalt)
	}
	if order.Timestamp == "" {
		order.Timestamp = String(strconv.FormatInt(config.now().UnixMilli(), 10))
	} else if err := validateUint256String("timestamp", order.Timestamp, true, true); err != nil {
		return err
	}
	if order.Expiration == "" {
		order.Expiration = "0"
	} else if err := validateUint256String("expiration", order.Expiration, false, false); err != nil {
		return err
	}
	return nil
}

func inferDepositWalletForSigning(order *SignedOrder) (common.Address, error) {
	if order == nil {
		return common.Address{}, errors.New("polymarket: order is nil")
	}

	maker := strings.TrimSpace(order.Maker)
	signer := strings.TrimSpace(order.Signer)

	switch {
	case maker != "":
		if !common.IsHexAddress(maker) {
			return common.Address{}, fmt.Errorf("polymarket: invalid maker address %q", order.Maker)
		}
		return common.HexToAddress(maker), nil

	case signer != "":
		if !common.IsHexAddress(signer) {
			return common.Address{}, fmt.Errorf("polymarket: invalid signer address %q", order.Signer)
		}
		return common.HexToAddress(signer), nil

	default:
		return common.Address{}, errors.New("polymarket: deposit wallet order requires maker or signer deposit wallet address")
	}
}

func buildOrderTypedData(chainID int64, verifyingContract common.Address, order *SignedOrder) apitypes.TypedData {
	return buildOrderTypedDataWithVersion(chainID, verifyingContract, orderProtocolVersion, order)
}

func buildOrderTypedDataWithVersion(chainID int64, verifyingContract common.Address, domainVersion string, order *SignedOrder) apitypes.TypedData {
	if domainVersion == "" {
		domainVersion = orderProtocolVersion
	}
	return apitypes.TypedData{
		Types: apitypes.Types{
			"EIP712Domain": {
				{Name: "name", Type: "string"},
				{Name: "version", Type: "string"},
				{Name: "chainId", Type: "uint256"},
				{Name: "verifyingContract", Type: "address"},
			},
			"Order": {
				{Name: "salt", Type: "uint256"},
				{Name: "maker", Type: "address"},
				{Name: "signer", Type: "address"},
				{Name: "tokenId", Type: "uint256"},
				{Name: "makerAmount", Type: "uint256"},
				{Name: "takerAmount", Type: "uint256"},
				{Name: "side", Type: "uint8"},
				{Name: "signatureType", Type: "uint8"},
				{Name: "timestamp", Type: "uint256"},
				{Name: "metadata", Type: "bytes32"},
				{Name: "builder", Type: "bytes32"},
			},
		},
		PrimaryType: "Order",
		Domain: apitypes.TypedDataDomain{
			Name:              orderProtocolName,
			Version:           domainVersion,
			ChainId:           ethmath.NewHexOrDecimal256(chainID),
			VerifyingContract: verifyingContract.Hex(),
		},
		Message: apitypes.TypedDataMessage{
			"salt":          strconv.FormatInt(int64(order.Salt), 10),
			"maker":         order.Maker,
			"signer":        order.Signer,
			"tokenId":       order.TokenID.String(),
			"makerAmount":   order.MakerAmount.String(),
			"takerAmount":   order.TakerAmount.String(),
			"side":          strconv.Itoa(orderSideValue(order.Side)),
			"signatureType": strconv.Itoa(int(order.SignatureType)),
			"timestamp":     order.Timestamp.String(),
			"metadata":      order.Metadata,
			"builder":       order.Builder,
		},
	}
}

func orderSideValue(side Side) int {
	if side == Sell {
		return 1
	}
	return 0
}

// randomOrderSalt mirrors the official py-clob-client-v2 generator:
//
//	int(random.random() * (time.time_ns() // 1_000_000))
//
// Bug discovered 2026-04-28 vs production CLOB v2: full uint256 salts
// (256-bit random, ~78 decimal digits) are rejected with the generic
// "Invalid order payload" error. Polymarket parses salt as a JSON
// Number, which only safely represents integers ≤ 2^53 − 1 (~9.0e15,
// 16 decimal digits) — anything larger overflows and is corrupted.
//
// We emit a salt in [0, ms_timestamp) which is always ≤ ~1.8e12
// (13 digits) — well within Number's safe range, identical to Python.
//
// Function name kept as randomUint256 was renamed for honesty.
func randomOrderSalt() (*big.Int, error) {
	ms := big.NewInt(time.Now().UnixMilli())
	if ms.Sign() <= 0 {
		return big.NewInt(0), nil
	}
	salt, err := rand.Int(rand.Reader, ms)
	if err != nil {
		return nil, fmt.Errorf("polymarket: generate order salt: %w", err)
	}
	return salt, nil
}

func equalAddress(a, b string) bool {
	return common.HexToAddress(a) == common.HexToAddress(b)
}
