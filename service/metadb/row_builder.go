package metadb

import (
	"errors"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"metagraph-db/lib/db/queryexec"
	"metagraph-db/lib/query"
	"metagraph-db/service/metadb/pb"
)

// Keep one protobuf table, measuring each row once. The final proto.Size
// check in Query remains authoritative for the complete unary response.
type rowBuilder struct {
	rows        *pb.QueryRows
	format      pb.QueryGraphIdFormat
	size, limit int
}

func newRowBuilder(p *query.Plan, format pb.QueryGraphIdFormat, limit int) *rowBuilder {
	rows := &pb.QueryRows{CompleteMetagraph: p.CompleteMetagraph()}
	for _, col := range p.Columns() {
		rows.Columns = append(rows.Columns, col.Name)
	}
	return &rowBuilder{rows: rows, format: format, size: proto.Size(rows), limit: limit}
}

func (b *rowBuilder) add(cells []queryexec.Cell) error {
	row := &pb.QueryRow{Values: make([]*pb.QueryValue, len(cells))}
	for i, cell := range cells {
		row.Values[i] = encodeCell(cell, b.format)
		if row.Values[i] == nil {
			return errors.New("unexpected query result type")
		}
	}
	// QueryRows.rows = 2, QueryResponse.rows = 1. Outer framing changes
	// whenever the inner length crosses a varint boundary.
	next := b.size + protowire.SizeTag(2) + protowire.SizeBytes(proto.Size(row))
	size := protowire.SizeTag(1) + protowire.SizeBytes(next)
	if next < b.size || size < next || size > b.limit {
		return &queryexec.BudgetError{Reason: "response_wire_bytes", Operator: "protobuf", Limit: b.limit, Requested: size, Rows: len(b.rows.Rows)}
	}
	b.rows.Rows = append(b.rows.Rows, row)
	b.size = next
	return nil
}
