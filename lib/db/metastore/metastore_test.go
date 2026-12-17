package metastore

import (
	"os"
	"reflect"
	"testing"
)

// newTestMetastore creates a Metastore backed by a temp directory.
func newTestMetastore(t *testing.T) (*Metastore, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "metastore_test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	ms, err := NewMetastore(dir)
	if err != nil {
		os.RemoveAll(dir)
		t.Fatalf("NewMetastore failed: %v", err)
	}
	return ms, dir
}

// TestMetastoreKey_ToBytes verifies that key serialization is deterministic
// and does not include gob framing.
func TestMetastoreKey_ToBytes(t *testing.T) {
	k, _ := NewMetastoreKey("foo", "bar")
	b, err := k.ToBytes()
	if err != nil {
		t.Fatalf("ToBytes error: %v", err)
	}
	want := []byte("foo/bar")
	if !reflect.DeepEqual(b, want) {
		t.Errorf("ToBytes = %q, want %q", b, want)
	}
}

// TestValue_ToBytes_Uint64Size verifies that a uint64 value serializes to
// exactly 9 bytes (1 type tag + 8 data bytes).
func TestValue_ToBytes_Uint64Size(t *testing.T) {
	v := Value{Type: Uint64Type, Value: uint64(42)}
	b, err := v.ToBytes()
	if err != nil {
		t.Fatalf("ToBytes error: %v", err)
	}
	if len(b) != 9 {
		t.Errorf("uint64 serialized to %d bytes, want 9", len(b))
	}
	if b[0] != tagUint64 {
		t.Errorf("type tag = 0x%02x, want 0x%02x", b[0], tagUint64)
	}
}

// TestRoundTrip_Uint64 verifies Store→Retrieve for uint64.
func TestRoundTrip_Uint64(t *testing.T) {
	ms, dir := newTestMetastore(t)
	defer os.RemoveAll(dir)
	defer ms.Close()

	key, _ := NewMetastoreKey("counter")
	var want uint64 = 1234567890

	if err := ms.Store(key, want); err != nil {
		t.Fatalf("Store error: %v", err)
	}

	got, err := ms.Retrieve(key)
	if err != nil {
		t.Fatalf("Retrieve error: %v", err)
	}
	if got != want {
		t.Errorf("Retrieve = %v (%T), want %v (%T)", got, got, want, want)
	}
}

// TestRoundTrip_Int64 verifies Store→Retrieve for int64, including negative.
func TestRoundTrip_Int64(t *testing.T) {
	ms, dir := newTestMetastore(t)
	defer os.RemoveAll(dir)
	defer ms.Close()

	key, _ := NewMetastoreKey("delta")
	var want int64 = -42

	if err := ms.Store(key, want); err != nil {
		t.Fatalf("Store error: %v", err)
	}

	got, err := ms.Retrieve(key)
	if err != nil {
		t.Fatalf("Retrieve error: %v", err)
	}
	if got != want {
		t.Errorf("Retrieve = %v (%T), want %v (%T)", got, got, want, want)
	}
}

// TestRoundTrip_String verifies Store→Retrieve for string.
func TestRoundTrip_String(t *testing.T) {
	ms, dir := newTestMetastore(t)
	defer os.RemoveAll(dir)
	defer ms.Close()

	key, _ := NewMetastoreKey("label")
	want := "hello, world"

	if err := ms.Store(key, want); err != nil {
		t.Fatalf("Store error: %v", err)
	}

	got, err := ms.Retrieve(key)
	if err != nil {
		t.Fatalf("Retrieve error: %v", err)
	}
	if got != want {
		t.Errorf("Retrieve = %q, want %q", got, want)
	}
}

// TestRoundTrip_Bytes verifies Store→Retrieve for []byte.
func TestRoundTrip_Bytes(t *testing.T) {
	ms, dir := newTestMetastore(t)
	defer os.RemoveAll(dir)
	defer ms.Close()

	key, _ := NewMetastoreKey("blob")
	want := []byte{0xDE, 0xAD, 0xBE, 0xEF}

	if err := ms.Store(key, want); err != nil {
		t.Fatalf("Store error: %v", err)
	}

	got, err := ms.Retrieve(key)
	if err != nil {
		t.Fatalf("Retrieve error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Retrieve = %v, want %v", got, want)
	}
}

// TestRetrieve_MissingKey verifies that Retrieve returns (nil, nil) for absent keys.
func TestRetrieve_MissingKey(t *testing.T) {
	ms, dir := newTestMetastore(t)
	defer os.RemoveAll(dir)
	defer ms.Close()

	key, _ := NewMetastoreKey("nonexistent")
	got, err := ms.Retrieve(key)
	if err != nil {
		t.Fatalf("Retrieve error: %v", err)
	}
	if got != nil {
		t.Errorf("Retrieve for missing key = %v, want nil", got)
	}
}
