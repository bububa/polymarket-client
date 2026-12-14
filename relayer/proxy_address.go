package relayer

import (
	"encoding/hex"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	// proxyImplementationPolygon is the official Polymarket Polygon proxy wallet implementation.
	proxyImplementationPolygon = "0x44e999d5c2F66Ef0861317f9A4805AC2e90aEB4f"

	// proxyBytecodeTemplate is Polymarket's CloneFactory creation bytecode template:
	// first %s = proxyFactory (lowercase hex without 0x), second %s = proxyImplementation.
	// On Polygon mainnet this hashes to 0xd21df8dc65880a8606f09fe0ce3df9b8869287ab0b058be05aa9e8af6330a00b.
	proxyBytecodeTemplate = "3d3d606380380380913d393d73%s5af4602a57600080fd5b602d8060366000396000f3363d3d373d3d3d363d73%s5af43d82803e903d91602b57fd5bf352e831dd00000000000000000000000000000000000000000000000000000000000000200000000000000000000000000000000000000000000000000000000000000000"
)

// DeriveProxyWalletAddress derives the Polymarket proxy wallet address for a signer.
//
// This mirrors the proxy-wallet flow used by Polymarket Magic users and matches
// ts-sdk / builder-relayer-client CREATE2 derivation.
func DeriveProxyWalletAddress(owner common.Address) common.Address {
	factory := common.HexToAddress(proxyFactoryPolygon)
	implementation := common.HexToAddress(proxyImplementationPolygon)

	salt := crypto.Keccak256Hash(owner.Bytes())
	initCodeHash := proxyCloneFactoryInitCodeHash(factory, implementation)

	var buf []byte
	buf = append(buf, 0xff)
	buf = append(buf, factory.Bytes()...)
	buf = append(buf, salt.Bytes()...)
	buf = append(buf, initCodeHash.Bytes()...)

	return common.BytesToAddress(crypto.Keccak256(buf)[12:])
}

func proxyCloneFactoryInitCodeHash(factory, implementation common.Address) common.Hash {
	factoryHex := strings.ToLower(hex.EncodeToString(factory.Bytes()))
	implHex := strings.ToLower(hex.EncodeToString(implementation.Bytes()))
	rawHex := strings.Replace(proxyBytecodeTemplate, "%s", factoryHex, 1)
	rawHex = strings.Replace(rawHex, "%s", implHex, 1)
	code, err := hex.DecodeString(rawHex)
	if err != nil {
		panic("relayer: invalid proxy bytecode template: " + err.Error())
	}
	return crypto.Keccak256Hash(code)
}
