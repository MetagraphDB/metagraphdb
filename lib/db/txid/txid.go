package txid

import (
	"encoding/hex"
	"fmt"
	"sync/atomic"
	"time"
)

// ID is a sortable transaction identifier.
// Format: 12-char timestamp_ms (6 bytes) + 2-char machine_id (1 byte) + 8-char seq (4 bytes) = 22 hex chars.
// Lexicographic string comparison gives correct temporal ordering.
type ID string

// Generator produces monotonically ordered transaction IDs for a given machine.
type Generator struct {
	machineID uint8
	seq       atomic.Uint32
}

// NewGenerator creates a Generator for the given machine ID.
func NewGenerator(machineID uint8) *Generator {
	return &Generator{machineID: machineID}
}

// Next returns a new transaction ID that is guaranteed to be greater than all
// previously generated IDs on this machine (assuming clock doesn't go backwards).
func (g *Generator) Next() ID {
	ts := uint64(time.Now().UnixMilli())
	seq := g.seq.Add(1)

	// 6 bytes timestamp (big-endian) + 1 byte machine_id + 4 bytes seq (big-endian)
	var buf [11]byte
	buf[0] = byte(ts >> 40)
	buf[1] = byte(ts >> 32)
	buf[2] = byte(ts >> 24)
	buf[3] = byte(ts >> 16)
	buf[4] = byte(ts >> 8)
	buf[5] = byte(ts)
	buf[6] = g.machineID
	buf[7] = byte(seq >> 24)
	buf[8] = byte(seq >> 16)
	buf[9] = byte(seq >> 8)
	buf[10] = byte(seq)

	return ID(hex.EncodeToString(buf[:]))
}

// Parse extracts the components from a transaction ID.
func Parse(id ID) (timestampMs uint64, machineID uint8, seq uint32, err error) {
	if len(id) != 22 {
		return 0, 0, 0, fmt.Errorf("txid: invalid length %d, expected 22", len(id))
	}
	buf, err := hex.DecodeString(string(id))
	if err != nil {
		return 0, 0, 0, fmt.Errorf("txid: invalid hex: %w", err)
	}

	timestampMs = uint64(buf[0])<<40 | uint64(buf[1])<<32 | uint64(buf[2])<<24 |
		uint64(buf[3])<<16 | uint64(buf[4])<<8 | uint64(buf[5])
	machineID = buf[6]
	seq = uint32(buf[7])<<24 | uint32(buf[8])<<16 | uint32(buf[9])<<8 | uint32(buf[10])
	return
}

// Older returns true if a is older (lower priority number = higher priority) than b.
// Equivalent to a < b as strings.
func Older(a, b ID) bool {
	return a < b
}
