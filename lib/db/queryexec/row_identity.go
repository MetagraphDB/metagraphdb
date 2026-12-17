package queryexec

import (
	"encoding/binary"
	"math"
	"slices"

	"metagraph-db/lib/query"
)

// Typed, self-delimiting keys for DISTINCT, GROUP BY and set operations.
// Entity equality only depends on the GraphID, even if the projection
// includes context-specific membership links.
func rowIdentity(row []Cell) string {
	var key []byte
	for _, v := range row {
		key = appendIdentity(key, v)
	}
	return string(key)
}

func identityString(b []byte, s string) []byte {
	return append(binary.AppendUvarint(b, uint64(len(s))), s...)
}

func appendIdentity(b []byte, v Cell) []byte {
	if v.Null {
		return append(b, 0)
	}
	switch v.Type {
	case query.TYPE_NODE, query.TYPE_EDGE, query.TYPE_FRAGMENT, query.TYPE_ENTITY, query.TYPE_MEMBER, query.TYPE_OCCURRENCE:
		return binary.AppendUvarint(append(b, byte(query.TYPE_ENTITY)), v.GraphID.Marshall())
	}
	b = append(b, byte(v.Type))
	switch v.Type {
	case query.TYPE_INTEGER, query.TYPE_DURATION:
		return binary.AppendVarint(b, v.Int64)
	case query.TYPE_GRAPH_ID:
		return binary.AppendUvarint(b, v.GraphID.Marshall())
	case query.TYPE_FLOAT:
		if v.Float64 == 0 {
			v.Float64 = 0
		} // normalize negative zero
		return binary.LittleEndian.AppendUint64(b, math.Float64bits(v.Float64))
	case query.TYPE_BOOL:
		if v.Bool {
			return append(b, 1)
		}
		return append(b, 0)
	case query.TYPE_LIST:
		b = binary.AppendUvarint(b, uint64(len(v.List)))
		for _, item := range v.List {
			b = appendIdentity(b, item)
		}
		return b
	case query.TYPE_PATH:
		b = binary.AppendUvarint(b, uint64(len(v.Path.Nodes)))
		for _, id := range v.Path.Nodes {
			b = binary.AppendUvarint(b, id.Marshall())
		}
		b = binary.AppendUvarint(b, uint64(len(v.Path.Edges)))
		for _, id := range v.Path.Edges {
			b = binary.AppendUvarint(b, id.Marshall())
		}
		return b
	case query.TYPE_PROPERTIES:
		keys := make([]string, 0, len(v.Properties.Values))
		for k := range v.Properties.Values {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		b = binary.AppendUvarint(b, uint64(len(keys)))
		for _, k := range keys {
			b = appendIdentity(identityString(b, k), v.Properties.Values[k])
		}
		return b
	default:
		return identityString(b, v.String)
	}
}
