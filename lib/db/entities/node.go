package entities

import (
	"encoding/binary"
	"fmt"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

// ######################## NODE ########################

type Node struct {
	Id               graphid.GraphID
	AssignedFragment *Fragment

	edgesTo   map[*Edge]struct{}
	edgesFrom map[*Edge]struct{}

	assignedFragmentId graphid.GraphID
	firstAttributeId   graphid.GraphID

	incomingEdgesCount int

	AssignedFragmentFetched bool
	EdgesFetched            bool
}

func NewNode() *Node {
	n := Node{
		edgesTo:   make(map[*Edge]struct{}),
		edgesFrom: make(map[*Edge]struct{}),
	}
	return &n
}

// CopyForRead создаёт независимую вершину в состоянии после чтения записи.
// Идентификаторы и сохранённый счётчик сохраняются; связи в памяти загружаются
// отдельно и не разделяют изменяемое состояние с исходной вершиной.
func (n *Node) CopyForRead() *Node {
	return &Node{
		Id:                 n.Id,
		assignedFragmentId: n.assignedFragmentId,
		firstAttributeId:   n.firstAttributeId,
		incomingEdgesCount: n.incomingEdgesCount,
		edgesTo:            make(map[*Edge]struct{}),
		edgesFrom:          make(map[*Edge]struct{}),
	}
}

// props

func (n *Node) GraphId() graphid.GraphID {
	return n.Id
}

func (n *Node) SetGraphId(id graphid.GraphID) {
	n.Id = id
}

func (n *Node) GetAssignedFragmentId() graphid.GraphID {
	return n.assignedFragmentId
}

func (n *Node) GetAssignedFragment() *Fragment {
	return n.AssignedFragment
}

func (n *Node) SetAssignedFragment(f *Fragment) {
	if f != nil {
		n.AssignedFragment = f
		n.assignedFragmentId = f.Id
		n.AssignedFragmentFetched = true
	} else {
		n.AssignedFragment = nil
		n.assignedFragmentId = graphid.GraphID{}
		n.AssignedFragmentFetched = true
	}
}

func (n *Node) GetFirstAttributeId() graphid.GraphID {
	return n.firstAttributeId
}

func (n *Node) SetFirstAttributeId(id graphid.GraphID) {
	n.firstAttributeId = id
}

func (n *Node) RuntimeData() string {
	return fmt.Sprintf("NODE %p ID=%v", n, n.Id.EntityId)
}

func (n *Node) GetEdgesFrom() []*Edge {
	keys := make([]*Edge, 0, len(n.edgesFrom))
	for k := range n.edgesFrom {
		keys = append(keys, k)
	}
	return keys
}

func (n *Node) GetEdgesTo() []*Edge {
	keys := make([]*Edge, 0, len(n.edgesTo))
	for k := range n.edgesTo {
		keys = append(keys, k)
	}
	return keys
}

// Runtime

func (n *Node) MountEdge(e *Edge) error {
	if e.GetFromId() == n.GraphId() {
		n.edgesFrom[e] = struct{}{}
	} else if e.GetToId() == n.GraphId() {
		n.edgesTo[e] = struct{}{}
		n.incomingEdgesCount++
	} else {
		return fmt.Errorf("edge %v does not originate from or target to node %v", e.Id.EntityId, n.Id.EntityId)
	}

	return nil
}

func (n *Node) UnmountEdge(e *Edge) error {
	if e.GetFromId() == n.GraphId() {
		delete(n.edgesFrom, e)
	} else if e.GetToId() == n.GraphId() {
		delete(n.edgesTo, e)
		n.incomingEdgesCount--
	} else {
		return fmt.Errorf("edge %v does not originate from or target to node %v", e.Id.EntityId, n.Id.EntityId)
	}

	return nil
}

func (n *Node) Clear() {
	for e := range n.edgesFrom {
		delete(n.edgesFrom, e)
	}

	for e := range n.edgesTo {
		delete(n.edgesTo, e)
	}

	if n.AssignedFragment != nil {
		n.AssignedFragment.Clear()
		n.AssignedFragment = nil
	}
}

func (n *Node) IsMeta() bool {
	return n.AssignedFragment != nil
}

const (
	nodeRecordSize           = 34
	nodeFirstAttributeOffset = 18
)

func (n *Node) ToRecord() (*storage.Record, error) {
	id := n.Id.Marshall()
	data := make([]byte, nodeRecordSize)
	binary.LittleEndian.PutUint16(data, binaryRecordHeader)
	binary.LittleEndian.PutUint64(data[2:], id)
	binary.LittleEndian.PutUint64(data[nodeAssignedFragmentOffset:], n.assignedFragmentId.Marshall())
	binary.LittleEndian.PutUint64(data[nodeFirstAttributeOffset:], n.firstAttributeId.Marshall())
	binary.LittleEndian.PutUint64(data[26:], uint64(n.incomingEdgesCount))
	return storage.NewRecord(id, data), nil
}

func NodeFromRecord(record *storage.Record) (*Node, error) {
	node, err := decodeNodeRecord(record)
	if err != nil {
		return nil, err
	}
	node.edgesTo = make(map[*Edge]struct{})
	node.edgesFrom = make(map[*Edge]struct{})
	return &node, nil
}

// ValidateNodeRecord проверяет запись вершины без выделения памяти для её связей.
func ValidateNodeRecord(record *storage.Record) error {
	_, err := decodeNodeRecord(record)
	return err
}

func ValidatedNodeAttributeHead(record *storage.Record) (graphid.GraphID, error) {
	node, err := decodeNodeRecord(record)
	return node.firstAttributeId, err
}

func decodeNodeRecord(record *storage.Record) (Node, error) {
	data, err := fixedRecordData(record, nodeRecordSize)
	if err != nil {
		return Node{}, err
	}
	id, err := graphid.Unmarshall(record.Id())
	if err != nil {
		return Node{}, err
	}
	fragmentID, err := decodeOptionalID(data[nodeAssignedFragmentOffset:])
	if err != nil {
		return Node{}, err
	}
	firstAttributeID, err := decodeOptionalID(data[nodeFirstAttributeOffset:])
	if err != nil {
		return Node{}, err
	}
	count := int64(binary.LittleEndian.Uint64(data[26:]))
	if int64(int(count)) != count {
		return Node{}, fmt.Errorf("incoming edge count %d exceeds int range", count)
	}
	return Node{
		Id:                 id,
		assignedFragmentId: fragmentID,
		firstAttributeId:   firstAttributeID,
		incomingEdgesCount: int(count),
	}, nil
}

func NodeAttributeHeadFromRecord(record *storage.Record) (graphid.GraphID, error) {
	data, err := fixedRecordData(record, nodeRecordSize)
	if err != nil {
		return graphid.GraphID{}, err
	}
	return decodeAttributeHead(record, data[nodeFirstAttributeOffset:])
}

func decodeAttributeHead(record *storage.Record, data []byte) (graphid.GraphID, error) {
	raw := binary.LittleEndian.Uint64(data)
	if raw == 0 {
		return graphid.GraphID{}, nil
	}
	id, err := graphid.Unmarshall(raw)
	if err != nil || id.EntityType != graphid.ENTITY_TYPE_ATTRIBUTE || id.Marshall() != raw {
		return graphid.GraphID{}, fmt.Errorf("invalid attribute head for entity %d", record.Id())
	}
	return id, nil
}
