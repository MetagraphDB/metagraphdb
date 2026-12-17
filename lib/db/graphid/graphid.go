package graphid

import (
	"errors"
	"strconv"
	"sync"
	// "math/rand"
	// log "github.com/sirupsen/logrus"
)

const MACHINE_ID = 1

type EntityType uint8 // actually uint4
type EntityId uint32
type MachineId uint8

var ErrGIDParsing_LengthError = errors.New("GraphID unparsable")
var ErrGIDParsing_IncorrectEntityType = errors.New("error parsing: entity type")
var ErrGIDParsing_IncorrectEntityId = errors.New("error parsing: incorrect entity id")
var ErrGIDParsing_IncorrectMachineId = errors.New("error parsing: incorrect machine id")

const (
	ENTITY_TYPE_NODE EntityType = iota + 1
	ENTITY_TYPE_EDGE
	ENTITY_TYPE_ATTRIBUTE
	ENTITY_TYPE_FRAGMENT
)

const (
	EntityTypeLengthBits uint8 = 4
	EntityIdLengthBits   uint8 = 32
	MachineIdLengthBits  uint8 = 8

	MinEntityType EntityType = 1
	MaxEntityType EntityType = 1<<EntityTypeLengthBits - 1

	MinEntityId EntityId = 1
	MaxEntityId EntityId = 1<<EntityIdLengthBits - 1

	MinMachineID MachineId = 1
	MaxMachineID MachineId = 1<<MachineIdLengthBits - 1

	EntityTypeOffsetLeft uint8 = EntityIdLengthBits + MachineIdLengthBits // 40 bits
	EntityIdOffsetLeft   uint8 = MachineIdLengthBits                      // 8 bits
)

var EntityTypeToString = map[EntityType]string{
	ENTITY_TYPE_NODE:      "node",
	ENTITY_TYPE_EDGE:      "edge",
	ENTITY_TYPE_FRAGMENT:  "fragment",
	ENTITY_TYPE_ATTRIBUTE: "attribute",
}

type IdGenerator interface {
	NewID() EntityId
}

type autoInc struct {
	sync.RWMutex // ensures autoInc is goroutine-safe
	id           EntityId
}

type GraphID struct {
	EntityType EntityType
	EntityId   EntityId
	MachineId  MachineId
}

func (gid GraphID) Text() string {
	var buffer [24]byte
	text := append(buffer[:0], EntityTypeToString[gid.EntityType]...)
	text = strconv.AppendUint(append(text, '-'), uint64(gid.EntityId), 10)
	text = strconv.AppendUint(append(text, ':'), uint64(gid.MachineId), 10)
	return string(text)
}

func (gid GraphID) Marshall() uint64 {
	if gid.Undefined() {
		return 0
	}

	marshalledId := (uint64(gid.EntityType)<<uint64(EntityTypeOffsetLeft) | (uint64(gid.EntityId) << uint64(EntityIdOffsetLeft)) | uint64(gid.MachineId))
	return marshalledId
}

func (gid GraphID) Undefined() bool {
	return gid.EntityId == 0 || gid.EntityType == 0
}

func Less(a, b GraphID) bool {
	return a.Marshall() < b.Marshall()
}

func UndefinedGraphId() GraphID {
	return GraphID{}
}

func Unmarshall(gidUint64 uint64) (GraphID, error) {
	entityType := EntityType(gidUint64 >> uint64(EntityTypeOffsetLeft))
	if entityType >= MaxEntityType || entityType < MinEntityType {
		return GraphID{}, ErrGIDParsing_IncorrectEntityType
	}

	mId := MachineId(gidUint64 & uint64(MaxMachineID))

	if mId >= MaxMachineID || mId < MinMachineID {
		return GraphID{}, ErrGIDParsing_IncorrectMachineId
	}

	entityId := EntityId(gidUint64 & (uint64(MaxEntityId) << uint64(EntityIdOffsetLeft)) >> EntityIdOffsetLeft)

	if entityId >= MaxEntityId || entityId < MinEntityId {
		return GraphID{}, ErrGIDParsing_IncorrectEntityId
	}

	return GraphID{
		EntityType: entityType,
		EntityId:   entityId,
		MachineId:  mId,
	}, nil
}
