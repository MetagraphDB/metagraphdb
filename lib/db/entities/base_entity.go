package entities

import (
	"metagraph-db/lib/db/graphid"
)

const (
	UINT8_SIZE  = 1
	UINT16_SIZE = 2
	UINT32_SIZE = 4
	UINT64_SIZE = 8
)

type MetaEntity interface {
	GraphId() graphid.GraphID
	IsMeta() bool
	GetAssignedFragmentId() graphid.GraphID

	GetAssignedFragment() *Fragment
	SetAssignedFragment(*Fragment)

	GetFirstAttributeId() graphid.GraphID
	SetFirstAttributeId(graphid.GraphID)
}
