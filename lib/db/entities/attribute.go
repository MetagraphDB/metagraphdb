package entities

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/scalar"
	"metagraph-db/lib/storage"
	// log "github.com/sirupsen/logrus"
)

type AttributeName = string
type AttributeType = uint16

const AttributeNameSize = 64

const (
	AttributeTypeString AttributeType = iota + 1
	AttributeTypeInt
	AttributeTypeFloat
	AttributeTypeGraphID
	AttributeTypeBool
	AttributeTypeDecimal
	AttributeTypeDate
	AttributeTypeDateTime
	AttributeTypeDuration
	AttributeTypeBytes
	AttributeTypeNull

	// Deprecated: use AttributeTypeGraphID.
	AttribiteTypeGraphID = AttributeTypeGraphID
)

type AttributeValue interface {
	cast(attributeType AttributeType)
}

type Attribute struct {
	Id graphid.GraphID

	Name     AttributeName
	AttrType AttributeType
	Value    any

	NextAttribute   *Attribute
	nextAttributeId graphid.GraphID
	NextAttrFetched bool

	PrevAttribute   *Attribute
	prevAttributeId graphid.GraphID
	PrevAttrFetched bool

	Entity        MetaEntity
	entityId      graphid.GraphID
	EntityFetched bool
}

func NewAttribute(name AttributeName, attrType AttributeType, value any, prevAttr *Attribute, nextAttr *Attribute, entity MetaEntity) *Attribute {
	attr := &Attribute{
		// Id:              graphid.GetNewGraphID(graphid.ENTITY_TYPE_ATTRIBUTE),
		Name:            name,
		AttrType:        attrType,
		Value:           value,
		PrevAttribute:   prevAttr,
		PrevAttrFetched: true,
		NextAttribute:   nextAttr,
		NextAttrFetched: true,
		Entity:          entity,
		EntityFetched:   true,
	}

	if attr.PrevAttribute != nil {
		attr.prevAttributeId = prevAttr.GraphId()
	}

	if attr.NextAttribute != nil {
		attr.nextAttributeId = nextAttr.GraphId()
	}

	if attr.Entity != nil {
		attr.entityId = entity.GraphId()
	}

	return attr
}

// Props
func (a *Attribute) GraphId() graphid.GraphID {
	return a.Id
}

func (a *Attribute) SetGraphId(id graphid.GraphID) {
	a.Id = id
}

func (a *Attribute) GetPrevAttrId() graphid.GraphID {
	return a.prevAttributeId
}

func (a *Attribute) GetNextAttrId() graphid.GraphID {
	return a.nextAttributeId
}

func (a *Attribute) GetEntityId() graphid.GraphID {
	return a.entityId
}

// GetNextAttribute returns the next linked attribute.
func (a *Attribute) GetNextAttribute() *Attribute {
	return a.NextAttribute
}

// SetNextAttribute sets the next linked attribute and updates nextAttributeId.
func (a *Attribute) SetNextAttribute(nextAttr *Attribute) {
	a.NextAttribute = nextAttr
	if nextAttr != nil {
		a.nextAttributeId = nextAttr.GraphId()
	} else {
		a.nextAttributeId = graphid.GraphID{}
	}
}

// GetPrevAttribute returns the previous linked attribute.
func (a *Attribute) GetPrevAttribute() *Attribute {
	return a.PrevAttribute
}

// SetPrevAttribute sets the previous linked attribute and updates prevAttributeId.
func (a *Attribute) SetPrevAttribute(prevAttr *Attribute) {
	a.PrevAttribute = prevAttr
	if prevAttr != nil {
		a.prevAttributeId = prevAttr.GraphId()
	} else {
		a.prevAttributeId = graphid.GraphID{}
	}
}

//

func (a *Attribute) TryGetValue() (any, error) {
	var ok bool
	switch a.AttrType {
	case AttributeTypeString:
		_, ok = a.Value.(string)
	case AttributeTypeInt:
		_, ok = a.Value.(int64)
	case AttributeTypeFloat:
		f, valid := a.Value.(float64)
		ok = valid && !math.IsNaN(f) && !math.IsInf(f, 0)
	case AttributeTypeGraphID:
		id, valid := a.Value.(graphid.GraphID)
		parsed, err := graphid.Unmarshall(id.Marshall())
		ok = valid && err == nil && parsed == id && graphid.EntityTypeToString[id.EntityType] != ""
	case AttributeTypeBool:
		_, ok = a.Value.(bool)
	case AttributeTypeDuration:
		_, ok = a.Value.(time.Duration)
	case AttributeTypeBytes:
		_, ok = a.Value.([]byte)
	case AttributeTypeNull:
		ok = a.Value == nil
	case AttributeTypeDecimal, AttributeTypeDate, AttributeTypeDateTime:
		if text, valid := a.Value.(string); valid {
			var canonical string
			var err error
			switch a.AttrType {
			case AttributeTypeDecimal:
				canonical, err = scalar.Decimal(text)
			case AttributeTypeDate:
				canonical, err = scalar.Date(text)
			case AttributeTypeDateTime:
				canonical, err = scalar.DateTime(text)
			}
			ok = err == nil && text == canonical
		}
	}
	if !ok {
		return nil, fmt.Errorf("invalid value for attribute type %d", a.AttrType)
	}
	return a.Value, nil
}

func attributeSize(value any) int {
	switch v := value.(type) {
	case nil:
		return 0
	case bool:
		return 1
	case []byte:
		return len(v)
	case string:
		return len(v)
	default:
		return 8
	}
}

const (
	attributeRecordHeaderSize = 32
	attributePrevOffset       = 2
	attributeNextOffset       = 10
	attributeOwnerOffset      = 18
)

// ValidateForRecord checks the value before the attribute is linked to its owner.
func (a *Attribute) ValidateForRecord(limit int) error {
	value, err := a.recordValue()
	if err != nil {
		return err
	}
	valueLength := attributeSize(value)
	if size := attributeRecordHeaderSize + len(a.Name) + valueLength; size > limit {
		return &storage.AttributeRecordSizeError{Size: size, Limit: limit}
	}
	return nil
}

func (a *Attribute) recordValue() (any, error) {
	if uint64(len(a.Name)) > math.MaxUint32 {
		return nil, errors.New("attribute name is too long for an entity record")
	}
	return a.TryGetValue()
}

func (a *Attribute) ToRecord() (*storage.Record, error) {
	value, err := a.recordValue()
	if err != nil {
		return nil, err
	}

	valueOffset := attributeRecordHeaderSize + len(a.Name)
	data := make([]byte, valueOffset+attributeSize(value))
	out := data[valueOffset:]
	switch v := value.(type) {
	case string:
		copy(out, v)
	case []byte:
		copy(out, v)
	case bool:
		if v {
			out[0] = 1
		}
	case int64:
		binary.LittleEndian.PutUint64(out, uint64(v))
	case float64:
		binary.LittleEndian.PutUint64(out, math.Float64bits(v))
	case time.Duration:
		binary.LittleEndian.PutUint64(out, uint64(v))
	case graphid.GraphID:
		binary.LittleEndian.PutUint64(out, v.Marshall())
	}
	binary.LittleEndian.PutUint16(data, binaryRecordHeader)
	binary.LittleEndian.PutUint64(data[attributePrevOffset:], a.prevAttributeId.Marshall())
	binary.LittleEndian.PutUint64(data[attributeNextOffset:], a.nextAttributeId.Marshall())
	binary.LittleEndian.PutUint64(data[attributeOwnerOffset:], a.entityId.Marshall())
	binary.LittleEndian.PutUint16(data[26:], a.AttrType)
	binary.LittleEndian.PutUint32(data[28:], uint32(len(a.Name)))
	copy(data[attributeRecordHeaderSize:], a.Name)
	return storage.NewRecord(a.Id.Marshall(), data), nil
}

// QueryAttribute decodes the name and owner before the value. Text refers to the
// iterator's record and is valid only until the iterator advances.
type QueryAttribute struct {
	Owner graphid.GraphID
	Type  AttributeType
	Text  []byte
	Int64 int64
	Extra any
}

func AttributeForQuery(data []byte, name string, ownerKind graphid.EntityType) (QueryAttribute, error) {
	if err := validateRecordHeader(data, attributeRecordHeaderSize); err != nil {
		return QueryAttribute{}, err
	}
	nameLen := binary.LittleEndian.Uint32(data[28:])
	if uint64(nameLen) > uint64(len(data)-attributeRecordHeaderSize) {
		return QueryAttribute{}, errors.New("attribute name exceeds entity record size")
	}
	offset := attributeRecordHeaderSize + int(nameLen)
	if string(data[attributeRecordHeaderSize:offset]) != name {
		return QueryAttribute{}, nil
	}
	rawOwner := binary.LittleEndian.Uint64(data[attributeOwnerOffset:])
	owner, err := graphid.Unmarshall(rawOwner)
	if err != nil || owner.Marshall() != rawOwner || owner.Undefined() ||
		(owner.EntityType != graphid.ENTITY_TYPE_NODE && owner.EntityType != graphid.ENTITY_TYPE_EDGE) {
		return QueryAttribute{}, errors.New("invalid attribute owner")
	}
	if owner.EntityType != ownerKind {
		return QueryAttribute{}, nil
	}
	attr := QueryAttribute{Owner: owner, Type: binary.LittleEndian.Uint16(data[26:])}
	attr.Text, attr.Int64, attr.Extra, err = decodeAttributeValue(attr.Type, data[offset:])
	if err != nil {
		return QueryAttribute{}, err
	}
	return attr, nil
}

func AttributeFromRecord(record *storage.Record) (*Attribute, error) {
	view, err := decodeAttributeRecord(record)
	if err != nil {
		return nil, err
	}
	return view.attribute(), nil
}

// AttributeRecordView borrows the name and string value from the record.
// The byte slices remain valid only as long as the input record.
type AttributeRecordView struct {
	ID, Previous, Next, Owner graphid.GraphID
	Name, Text                []byte
	Type                      AttributeType
	Int64                     int64
	Extra                     any
}

func decodeAttributeRecord(record *storage.Record) (AttributeRecordView, error) {
	data := record.Data()
	if err := validateRecordHeader(data, attributeRecordHeaderSize); err != nil {
		return AttributeRecordView{}, err
	}
	nameLen := binary.LittleEndian.Uint32(data[28:])
	if uint64(nameLen) > uint64(len(data)-attributeRecordHeaderSize) {
		return AttributeRecordView{}, errors.New("attribute name exceeds entity record size")
	}
	valueOffset := attributeRecordHeaderSize + int(nameLen)
	attr := AttributeRecordView{
		Name: data[attributeRecordHeaderSize:valueOffset],
		Type: binary.LittleEndian.Uint16(data[26:]),
	}
	var err error
	attr.Text, attr.Int64, attr.Extra, err = decodeAttributeValue(attr.Type, data[valueOffset:])
	if err != nil {
		return AttributeRecordView{}, err
	}
	attr.ID, err = graphid.Unmarshall(record.Id())
	if err != nil {
		return AttributeRecordView{}, err
	}
	attr.Previous, err = decodeOptionalID(data[attributePrevOffset:])
	if err != nil {
		return AttributeRecordView{}, err
	}
	attr.Next, err = decodeOptionalID(data[attributeNextOffset:])
	if err != nil {
		return AttributeRecordView{}, err
	}
	attr.Owner, err = decodeOptionalID(data[attributeOwnerOffset:])
	if err != nil {
		return AttributeRecordView{}, err
	}
	return attr, nil
}

// Keep the string and integer scan paths allocation-free. Other types
// are decoded once for both point reads and scans.
func decodeAttributeValue(kind AttributeType, data []byte) ([]byte, int64, any, error) {
	var v any
	switch kind {
	case AttributeTypeString:
		return data, 0, nil, nil
	case AttributeTypeInt, AttributeTypeFloat, AttributeTypeDuration, AttributeTypeGraphID:
		if len(data) != 8 {
			return nil, 0, nil, errors.New("invalid 8-byte attribute")
		}
		raw := binary.LittleEndian.Uint64(data)
		switch kind {
		case AttributeTypeInt:
			return nil, int64(raw), nil, nil
		case AttributeTypeFloat:
			v = math.Float64frombits(raw)
		case AttributeTypeDuration:
			v = time.Duration(raw)
		case AttributeTypeGraphID:
			id, err := graphid.Unmarshall(raw)
			if err != nil || id.Marshall() != raw {
				return nil, 0, nil, errors.New("invalid graph ID attribute")
			}
			v = id
		}
	case AttributeTypeBool:
		if len(data) != 1 || data[0] > 1 {
			return nil, 0, nil, errors.New("invalid boolean attribute")
		}
		v = data[0] == 1
	case AttributeTypeNull:
		if len(data) != 0 {
			return nil, 0, nil, errors.New("invalid null attribute")
		}
	case AttributeTypeBytes:
		v = bytes.Clone(data)
	case AttributeTypeDecimal, AttributeTypeDate, AttributeTypeDateTime:
		v = string(data)
	default:
		return nil, 0, nil, fmt.Errorf("unsupported attribute record type: %d", kind)
	}
	_, err := (&Attribute{AttrType: kind, Value: v}).TryGetValue()
	return nil, 0, v, err
}

func (view AttributeRecordView) Value() any {
	switch view.Type {
	case AttributeTypeString:
		return string(view.Text)
	case AttributeTypeInt:
		return view.Int64
	default:
		return view.Extra
	}
}

func (view AttributeRecordView) attribute() *Attribute {
	return &Attribute{
		Id:              view.ID,
		Name:            string(view.Name),
		AttrType:        view.Type,
		Value:           view.Value(),
		prevAttributeId: view.Previous,
		nextAttributeId: view.Next,
		entityId:        view.Owner,
	}
}

// AttributeWithCanonicalLinks checks the stored IDs before a query uses the links.
func AttributeWithCanonicalLinks(record *storage.Record) (*Attribute, error) {
	view, err := AttributeViewWithCanonicalLinks(record)
	if err != nil {
		return nil, err
	}
	return view.attribute(), nil
}

// AttributeViewWithCanonicalLinks validates the complete record without copying strings.
func AttributeViewWithCanonicalLinks(record *storage.Record) (AttributeRecordView, error) {
	view, err := decodeAttributeRecord(record)
	if err != nil {
		return AttributeRecordView{}, err
	}
	data := record.Data()
	if binary.LittleEndian.Uint64(data[attributePrevOffset:]) != view.Previous.Marshall() ||
		binary.LittleEndian.Uint64(data[attributeNextOffset:]) != view.Next.Marshall() ||
		binary.LittleEndian.Uint64(data[attributeOwnerOffset:]) != view.Owner.Marshall() ||
		(!view.Next.Undefined() && view.Next.EntityType != graphid.ENTITY_TYPE_ATTRIBUTE) {
		return AttributeRecordView{}, fmt.Errorf("invalid links for attribute %d", record.Id())
	}
	return view, nil
}
