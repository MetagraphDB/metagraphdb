package entities

import (
	"encoding/binary"
	"fmt"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

// ######################## FRAGMENT ########################

type Fragment struct {
	Id             graphid.GraphID
	Nodes          []*Node
	Edges          []*Edge
	AssignedEntity MetaEntity

	assignedEntityId graphid.GraphID

	AssignedEntityFetched bool
	NodesFetched          bool
	EdgesFetched          bool
}

func NewFragment(nodes []*Node, edges []*Edge) *Fragment {
	return &Fragment{
		Nodes: nodes,
		Edges: edges,
	}
}

func (f *Fragment) SetGraphId(id graphid.GraphID) {
	f.Id = id
}

// props

func (f *Fragment) GetAssignedEntityId() graphid.GraphID {
	return f.assignedEntityId
}

func (f *Fragment) SetAssignedEntityId(id graphid.GraphID) {
	f.assignedEntityId = id
}

// Runtime

func (f *Fragment) RuntimeData() string {
	return fmt.Sprintf("FRAGMENT %p ID=%v", f, f.Id.EntityId)
}

func (f *Fragment) AddNode(node *Node) {
	f.Nodes = append(f.Nodes, node)
}

func (f *Fragment) AddEdge(edge *Edge) {
	f.Edges = append(f.Edges, edge)
}

func (f *Fragment) AssignToEntity(ent MetaEntity) {
	f.AssignedEntity = ent
	f.assignedEntityId = ent.GraphId()

	f.AssignedEntityFetched = true
}

func (f *Fragment) Clear() {
	f.Nodes = nil
	f.Edges = nil
}

const fragmentRecordSize = 18

func (f *Fragment) ToRecord() (*storage.Record, error) {
	id := f.Id.Marshall()
	data := make([]byte, fragmentRecordSize)
	binary.LittleEndian.PutUint16(data, binaryRecordHeader)
	binary.LittleEndian.PutUint64(data[2:], id)
	binary.LittleEndian.PutUint64(data[10:], f.assignedEntityId.Marshall())
	return storage.NewRecord(id, data), nil
}

func FragmentFromRecord(record *storage.Record) (*Fragment, error) {
	data, err := fixedRecordData(record, fragmentRecordSize)
	if err != nil {
		return nil, err
	}
	id, err := graphid.Unmarshall(record.Id())
	if err != nil {
		return nil, err
	}
	ownerID, err := decodeOptionalID(data[10:])
	if err != nil {
		return nil, err
	}
	return &Fragment{Id: id, assignedEntityId: ownerID}, nil
}
