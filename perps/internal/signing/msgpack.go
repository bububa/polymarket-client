// Package signing encodes the positional MessagePack input of Perps EIP-712 operations.
package signing

import (
	"encoding/binary"
	"fmt"
)

// Pack encodes the subset of MessagePack used by Perps. Nil tuple entries are
// discarded at each nesting level, as in the official TypeScript and Python SDKs.
func Pack(op []any) ([]byte, error) { return appendValue(nil, op) }

func appendValue(dst []byte, value any) ([]byte, error) {
	switch x := value.(type) {
	case []any:
		n := 0
		for _, item := range x {
			if item != nil {
				n++
			}
		}
		switch {
		case n < 16:
			dst = append(dst, 0x90|byte(n))
		case n <= 0xffff:
			dst = binary.BigEndian.AppendUint16(append(dst, 0xdc), uint16(n))
		default:
			dst = binary.BigEndian.AppendUint32(append(dst, 0xdd), uint32(n))
		}
		for _, item := range x {
			if item != nil {
				var err error
				dst, err = appendValue(dst, item)
				if err != nil {
					return nil, err
				}
			}
		}
		return dst, nil
	case string:
		switch n := len(x); {
		case n < 32:
			dst = append(dst, 0xa0|byte(n))
		case n <= 0xff:
			dst = append(dst, 0xd9, byte(n))
		case n <= 0xffff:
			dst = binary.BigEndian.AppendUint16(append(dst, 0xda), uint16(n))
		default:
			dst = binary.BigEndian.AppendUint32(append(dst, 0xdb), uint32(n))
		}
		return append(dst, x...), nil
	case bool:
		if x {
			return append(dst, 0xc3), nil
		}
		return append(dst, 0xc2), nil
	case uint64:
		switch {
		case x <= 0x7f:
			return append(dst, byte(x)), nil
		case x <= 0xff:
			return append(dst, 0xcc, byte(x)), nil
		case x <= 0xffff:
			return binary.BigEndian.AppendUint16(append(dst, 0xcd), uint16(x)), nil
		case x <= 0xffffffff:
			return binary.BigEndian.AppendUint32(append(dst, 0xce), uint32(x)), nil
		default:
			return binary.BigEndian.AppendUint64(append(dst, 0xcf), x), nil
		}
	default:
		return nil, fmt.Errorf("perps: unsupported MessagePack value %T", value)
	}
}
