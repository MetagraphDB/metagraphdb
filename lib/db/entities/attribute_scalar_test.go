package entities

import (
	"encoding/binary"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

func TestScalarRecordValidation(t *testing.T) {
	id := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: 1, MachineId: 1}
	owner := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2, MachineId: 1}
	for _, tc := range []struct {
		kind    AttributeType
		value   any
		invalid any
		corrupt []byte
	}{
		{AttributeTypeBool, false, 1, []byte{2}},
		{AttributeTypeFloat, 0.125, math.NaN(), binary.LittleEndian.AppendUint64(nil, math.Float64bits(math.Inf(-1)))},
		{AttributeTypeDecimal, "0.123", -1, []byte("1.000")},
		{AttributeTypeDate, "2024-02-29", "2023-02-29", []byte("2023-02-29")},
		{AttributeTypeDateTime, "2026-01-01T00:00:00Z", "2024-01-01", []byte("2026-01-01T00:00:00+00:00")},
		{AttributeTypeDuration, -time.Minute, int64(0), []byte{0}},
		{AttributeTypeGraphID, owner, graphid.GraphID{}, binary.LittleEndian.AppendUint64(nil, owner.Marshall()|1<<60)},
		{AttributeTypeBytes, []byte{255, 0, 1}, "abc", nil},
		{AttributeTypeNull, nil, 0, []byte{0}},
	} {
		attr := &Attribute{Id: id, Name: "x", AttrType: tc.kind, Value: tc.value, entityId: owner}
		record, err := attr.ToRecord()
		if err != nil {
			t.Fatalf("kind %d: %v", tc.kind, err)
		}
		size := len(record.Data())
		if attr.ValidateForRecord(size) != nil || !errors.Is(attr.ValidateForRecord(size-1), storage.ErrAttributeRecordLimit) {
			t.Fatalf("kind %d: size %d", tc.kind, size)
		}
		decoded, err := AttributeFromRecord(record)
		if err != nil || decoded.AttrType != tc.kind || !reflect.DeepEqual(decoded.Value, tc.value) {
			t.Fatalf("kind %d: %#v %v", tc.kind, decoded, err)
		}
		attr.Value = tc.invalid
		if _, err := attr.ToRecord(); err == nil {
			t.Errorf("kind %d accepted %#v", tc.kind, tc.invalid)
		}
		if tc.corrupt == nil {
			continue
		}
		data := append(record.Data()[:attributeRecordHeaderSize+1], tc.corrupt...)
		if _, err := AttributeFromRecord(storage.NewRecord(record.Id(), data)); err == nil {
			t.Errorf("kind %d: accepted corrupt record", tc.kind)
		}
		if _, err := AttributeForQuery(data, "x", owner.EntityType); err == nil {
			t.Errorf("kind %d: scan accepted corrupt record", tc.kind)
		}
	}
}
