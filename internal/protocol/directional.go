// Package protocol validates identifiers shared by the trading and data clients.
package protocol

import (
	"encoding/binary"
	"fmt"
)

const (
	// DirectionalInstrumentBucket identifies a range-event bucket condition (0..bucketCount-1).
	DirectionalInstrumentBucket = "bucket"
	// DirectionalInstrumentVoid identifies the range-event void condition (index == bucketCount).
	DirectionalInstrumentVoid = "void"
	// DirectionalInstrumentThreshold identifies a range-event threshold line condition (1..bucketCount-1).
	DirectionalInstrumentThreshold = "threshold"

	directionalModulePrefix   byte   = 0x04
	directionalMaxBucketCount uint16 = 0x7fff
	directionalThresholdFlag  uint16 = 0x8000
	directionalThresholdMask  uint16 = 0x7fff
)

func ValidateDirectionalEvent(eventID [29]byte, raw string) ([29]byte, uint16, error) {
	if eventID[0] != directionalModulePrefix {
		return [29]byte{}, 0, fmt.Errorf("polymarket: protocol v2 directional event id %q must have module prefix 0x04", raw)
	}
	for i := 19; i < 27; i++ {
		if eventID[i] != 0 {
			return [29]byte{}, 0, fmt.Errorf("polymarket: protocol v2 directional event id %q reserved bits must be zero", raw)
		}
	}
	bucketCount := binary.BigEndian.Uint16(eventID[17:19])
	if bucketCount < 2 || bucketCount > directionalMaxBucketCount {
		return [29]byte{}, 0, fmt.Errorf("polymarket: protocol v2 directional event id %q bucket count %d out of range [2, %d]", raw, bucketCount, directionalMaxBucketCount)
	}
	return eventID, bucketCount, nil
}

func ParseDirectionalCondition(cond [31]byte, raw string) (eventID [29]byte, bucketCount uint16, kind string, index uint16, err error) {
	copy(eventID[:], cond[:29])
	eventID, bucketCount, err = ValidateDirectionalEvent(eventID, raw)
	if err != nil {
		return [29]byte{}, 0, "", 0, err
	}
	condIndex := binary.BigEndian.Uint16(cond[29:31])
	if (condIndex & directionalThresholdFlag) == 0 {
		if condIndex > bucketCount {
			return [29]byte{}, 0, "", 0, fmt.Errorf("polymarket: protocol v2 directional condition index %d exceeds bucket count %d", condIndex, bucketCount)
		}
		if condIndex == bucketCount {
			return eventID, bucketCount, DirectionalInstrumentVoid, condIndex, nil
		}
		return eventID, bucketCount, DirectionalInstrumentBucket, condIndex, nil
	}
	line := condIndex & directionalThresholdMask
	if line < 1 || line >= bucketCount {
		return [29]byte{}, 0, "", 0, fmt.Errorf("polymarket: protocol v2 directional threshold line %d out of range [1, %d)", line, bucketCount)
	}
	return eventID, bucketCount, DirectionalInstrumentThreshold, line, nil
}
