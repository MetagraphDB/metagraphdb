package entities

import (
	"encoding/binary"
	"fmt"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

// ######################## EDGE ########################

type Edge struct {
	Id               graphid.GraphID
	From             *Node
	To               *Node
	Directed         bool
	AssignedFragment *Fragment

	fromId             graphid.GraphID
	toId               graphid.GraphID
	assignedFragmentId graphid.GraphID

	NodesFetched            bool
	AssignedFragmentFetched bool

	firstAttributeId graphid.GraphID
}

func NewEdge(from *Node, to *Node) *Edge {
	e := &Edge{
		From:     from,
		fromId:   from.GraphId(),
		To:       to,
		toId:     to.GraphId(),
		Directed: true,
	}

	from.MountEdge(e)
	to.MountEdge(e)

	return e
}

// props

func (e *Edge) GraphId() graphid.GraphID {
	return e.Id
}

func (e *Edge) SetGraphId(gid graphid.GraphID) {
	e.Id = gid
}

func (e *Edge) GetAssignedFragmentId() graphid.GraphID {
	return e.assignedFragmentId
}

func (e *Edge) GetFromId() graphid.GraphID {
	return e.fromId
}

func (e *Edge) GetToId() graphid.GraphID {
	return e.toId
}

func (e *Edge) RuntimeData() string {
	return fmt.Sprintf("EDGE %p ID=%v", e, e.Id.EntityId)
}

func (e *Edge) Clear() {
	e.From.UnmountEdge(e)
	e.From = nil

	e.To.UnmountEdge(e)
	e.To = nil

	if e.AssignedFragment != nil {
		e.AssignedFragment.Clear()
		e.AssignedFragment = nil
	}
}

func (e *Edge) IsMeta() bool {
	return e.AssignedFragment != nil
}

func (e *Edge) GetAssignedFragment() *Fragment {
	return e.AssignedFragment
}

func (e *Edge) SetAssignedFragment(f *Fragment) {
	if f != nil {
		e.AssignedFragment = f
		e.assignedFragmentId = f.Id
		e.AssignedFragmentFetched = true
	} else {
		e.AssignedFragment = nil
		e.assignedFragmentId = graphid.GraphID{}
		e.AssignedFragmentFetched = true
	}
}

func (e *Edge) GetFirstAttributeId() graphid.GraphID {
	return e.firstAttributeId
}

func (e *Edge) SetFirstAttributeId(id graphid.GraphID) {
	e.firstAttributeId = id
}

const (
	edgeFirstAttributeOffset = 10
	edgeRecordSize           = 43
	edgeFromOffset           = 26
	edgeToOffset             = 34
)

func (e *Edge) ToRecord() (*storage.Record, error) {
	id := e.Id.Marshall()
	data := make([]byte, edgeRecordSize)
	binary.LittleEndian.PutUint16(data, binaryRecordHeader)
	binary.LittleEndian.PutUint64(data[2:], id)
	binary.LittleEndian.PutUint64(data[edgeFirstAttributeOffset:], e.firstAttributeId.Marshall())
	binary.LittleEndian.PutUint64(data[edgeAssignedFragmentOffset:], e.assignedFragmentId.Marshall())
	binary.LittleEndian.PutUint64(data[edgeFromOffset:], e.fromId.Marshall())
	binary.LittleEndian.PutUint64(data[edgeToOffset:], e.toId.Marshall())
	if e.Directed {
		data[42] = 1
	}
	return storage.NewRecord(id, data), nil
}

func EdgeFromRecord(record *storage.Record) (*Edge, error) {
	edge, err := decodeEdgeRecord(record)
	if err != nil {
		return nil, err
	}
	return &edge, nil
}

func decodeEdgeRecord(record *storage.Record) (Edge, error) {
	data, err := fixedRecordData(record, edgeRecordSize)
	if err != nil {
		return Edge{}, err
	}
	if data[42] > 1 {
		return Edge{}, fmt.Errorf("invalid directed flag in edge record: %d", data[42])
	}
	id, err := graphid.Unmarshall(record.Id())
	if err != nil {
		return Edge{}, err
	}
	firstAttributeID, err := decodeOptionalID(data[edgeFirstAttributeOffset:])
	if err != nil {
		return Edge{}, err
	}
	fragmentID, err := decodeOptionalID(data[edgeAssignedFragmentOffset:])
	if err != nil {
		return Edge{}, err
	}
	fromID, err := decodeOptionalID(data[edgeFromOffset:])
	if err != nil {
		return Edge{}, err
	}
	toID, err := decodeOptionalID(data[edgeToOffset:])
	if err != nil {
		return Edge{}, err
	}
	return Edge{
		Id:                 id,
		Directed:           data[42] == 1,
		fromId:             fromID,
		toId:               toID,
		assignedFragmentId: fragmentID,
		firstAttributeId:   firstAttributeID,
	}, nil
}

func EdgeAttributeHeadFromRecord(record *storage.Record) (graphid.GraphID, error) {
	data, err := fixedRecordData(record, edgeRecordSize)
	if err != nil {
		return graphid.GraphID{}, err
	}
	return decodeAttributeHead(record, data[edgeFirstAttributeOffset:])
}

// AdjacentNodeFromRecord verifies the endpoints against the adjacency index entry.
func AdjacentNodeFromRecord(record *storage.Record, origin graphid.GraphID, incoming bool) (graphid.GraphID, error) {
	edge, err := decodeEdgeRecord(record)
	if err != nil {
		return graphid.GraphID{}, err
	}
	data := record.Data()
	indexOffset, nextOffset, next := edgeFromOffset, edgeToOffset, edge.toId
	if incoming {
		indexOffset, nextOffset, next = edgeToOffset, edgeFromOffset, edge.fromId
	}
	if binary.LittleEndian.Uint64(data[indexOffset:]) != origin.Marshall() ||
		next.EntityType != graphid.ENTITY_TYPE_NODE ||
		binary.LittleEndian.Uint64(data[nextOffset:]) != next.Marshall() {
		return graphid.GraphID{}, fmt.Errorf("invalid endpoint in edge %d", record.Id())
	}
	return next, nil
}
