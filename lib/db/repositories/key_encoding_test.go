package repositories

import (
	"testing"
)

func TestEncodeKey_SingleValue(t *testing.T) {
	result := encodeKey(12345)

	expectedLength := 8
	if len(result) != expectedLength {
		t.Errorf("Expected length %d, got %d", expectedLength, len(result))
	}
}

func TestEncodeKey_MultipleValues(t *testing.T) {
	result := encodeKey(1, 2, 3)

	expectedLength := 24
	if len(result) != expectedLength {
		t.Errorf("Expected length %d, got %d", expectedLength, len(result))
	}
}

func TestEncodeKey_EmptyInput(t *testing.T) {
	result := encodeKey()

	if len(result) != 0 {
		t.Errorf("Expected empty slice for no arguments, got length %d", len(result))
	}
}

func TestEncodeKey_BigEndianOrder(t *testing.T) {
	result := encodeKey(1, 2)

	if result[0] != 0 || result[1] != 0 || result[2] != 0 || result[3] != 0 || result[4] != 0 || result[5] != 0 || result[6] != 0 || result[7] != 1 {
		t.Errorf("First value should be in high bytes: got %v", result[:8])
	}
	if result[8] != 0 || result[9] != 0 || result[10] != 0 || result[11] != 0 || result[12] != 0 || result[13] != 0 || result[14] != 0 || result[15] != 2 {
		t.Errorf("Second value should be in high bytes: got %v", result[8:16])
	}
}

func TestEncodeKey_RoundTripConsistency(t *testing.T) {
	original := []uint64{100, 200, 300}
	result := encodeKey(original...)

	decoded := decodeKey(result)

	if len(decoded) != len(original) {
		t.Errorf("Decoded length mismatch: got %d, want %d", len(decoded), len(original))
	}

	for i, val := range original {
		if decoded[i] != val {
			t.Errorf("Value mismatch at index %d: got %d, want %d", i, decoded[i], val)
		}
	}
}

func TestDecodeKey_EmptyInput(t *testing.T) {
	result := decodeKey([]byte{})

	if len(result) != 0 {
		t.Errorf("Expected empty slice for empty input, got length %d", len(result))
	}
}

func TestDecodeKey_SingleValue(t *testing.T) {
	data := make([]byte, 8)
	data[7] = 42

	result := decodeKey(data)

	if len(result) != 1 {
		t.Errorf("Expected 1 value, got %d", len(result))
	}
	if result[0] != 42 {
		t.Errorf("Expected value 42, got %d", result[0])
	}
}

func TestDecodeKey_MultipleValues(t *testing.T) {
	data := make([]byte, 16)
	data[15] = 1
	data[7] = 2

	result := decodeKey(data)

	if len(result) != 2 {
		t.Errorf("Expected 2 values, got %d", len(result))
	}
	if result[0] != 2 {
		t.Errorf("First value should be 2, got %d", result[0])
	}
	if result[1] != 1 {
		t.Errorf("Second value should be 1, got %d", result[1])
	}
}

func TestEncodeKey_LargeValues(t *testing.T) {
	largeVal := ^uint64(0)
	result := encodeKey(largeVal)

	if len(result) != 8 {
		t.Errorf("Expected 8 bytes for single uint64, got %d", len(result))
	}

	decoded := decodeKey(result)
	if len(decoded) != 1 {
		t.Errorf("Expected 1 decoded value, got %d", len(decoded))
	}
	if decoded[0] != largeVal {
		t.Errorf("Decoded value mismatch: got %d, want %d", decoded[0], largeVal)
	}
}

func TestEncodeKey_MaxValues(t *testing.T) {
	maxUint64 := ^uint64(0)
	result := encodeKey(maxUint64, maxUint64)

	if len(result) != 16 {
		t.Errorf("Expected 16 bytes for two uint64, got %d", len(result))
	}

	decoded := decodeKey(result)
	if len(decoded) != 2 {
		t.Errorf("Expected 2 decoded values, got %d", len(decoded))
	}
	if decoded[0] != maxUint64 || decoded[1] != maxUint64 {
		t.Errorf("Decoded values mismatch: got %v, want [%d, %d]", decoded, maxUint64, maxUint64)
	}
}

func TestEncodeKey_ZeroValues(t *testing.T) {
	result := encodeKey(0, 0)

	if len(result) != 16 {
		t.Errorf("Expected 16 bytes for two zero uint64, got %d", len(result))
	}

	decoded := decodeKey(result)
	if len(decoded) != 2 {
		t.Errorf("Expected 2 decoded values, got %d", len(decoded))
	}
	if decoded[0] != 0 || decoded[1] != 0 {
		t.Errorf("Decoded values should be zeros: got %v", decoded)
	}
}

func TestDecodeKey_InvalidLength(t *testing.T) {
	data := make([]byte, 7)

	result := decodeKey(data)

	if len(result) != 0 {
		t.Errorf("Expected empty slice for invalid length (not multiple of 8), got %d values", len(result))
	}
}

func TestEncodeDecode_ThreeValues(t *testing.T) {
	original := []uint64{100000, 200000, 300000}
	result := encodeKey(original...)

	decoded := decodeKey(result)

	if len(decoded) != len(original) {
		t.Errorf("Length mismatch: got %d, want %d", len(decoded), len(original))
	}

	for i, val := range original {
		if decoded[i] != val {
			t.Errorf("Value mismatch at index %d: got %d, want %d", i, decoded[i], val)
		}
	}
}

func TestEncodeKey_TenValues(t *testing.T) {
	var values []uint64
	for i := uint64(0); i < 10; i++ {
		values = append(values, i+1)
	}

	result := encodeKey(values...)

	expectedLength := 80
	if len(result) != expectedLength {
		t.Errorf("Expected length %d, got %d", expectedLength, len(result))
	}

	decoded := decodeKey(result)
	if len(decoded) != 10 {
		t.Errorf("Expected 10 decoded values, got %d", len(decoded))
	}

	for i, val := range values {
		if decoded[i] != val {
			t.Errorf("Value mismatch at index %d: got %d, want %d", i, decoded[i], val)
		}
	}
}
