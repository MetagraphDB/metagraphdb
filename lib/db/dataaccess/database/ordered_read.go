package database

import (
	"context"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
)

type EntityResult struct {
	Entity     entities.MetaEntity
	Attributes []*entities.Attribute
}

// ReadOrderedEntities selects the repository batch path for a read snapshot.
func (db *MetagraphDb) ReadOrderedEntities(ctx context.Context, ids []graphid.GraphID, omitAttributes bool) ([]EntityResult, bool, error) {
	if db.pebbleView == nil || !db.pebbleView.IsSnapshot() || db.Config.System.PebbleBatchMin == 0 || len(ids) < db.Config.System.PebbleBatchMin {
		return nil, false, nil
	}
	nodes, nodesOK := db.NodeRepo.(repo.BatchReader[*entities.Node])
	attrs, attrsOK := db.AttributeRepo.(repo.BatchReader[*entities.Attribute])
	if !nodesOK || !omitAttributes && !attrsOK {
		return nil, false, nil
	}
	if omitAttributes {
		attrs = nil
	}
	result, err := db.readOrderedEntities(ctx, ids, nodes, attrs)
	return result, true, err
}

func (db *MetagraphDb) readOrderedEntities(ctx context.Context, ids []graphid.GraphID, nodeRepo repo.BatchReader[*entities.Node], attrRepo repo.BatchReader[*entities.Attribute]) ([]EntityResult, error) {
	var nodeIDs, edgeIDs []uint64
	for _, id := range ids {
		switch id.EntityType {
		case graphid.ENTITY_TYPE_NODE:
			nodeIDs = append(nodeIDs, id.Marshall())
		case graphid.ENTITY_TYPE_EDGE:
			edgeIDs = append(edgeIDs, id.Marshall())
		}
	}
	nodes := make(map[uint64]*entities.Node, len(nodeIDs))
	if err := nodeRepo.ReadMany(ctx, nodeIDs, nodes); err != nil {
		return nil, err
	}
	edges := make(map[uint64]*entities.Edge, len(edgeIDs))
	if err := db.EdgeRepo.ReadMany(ctx, edgeIDs, edges); err != nil {
		return nil, err
	}

	endpoints := nodeIDs[:0]
	for _, edge := range edges {
		for _, id := range [...]graphid.GraphID{edge.GetFromId(), edge.GetToId()} {
			key := id.Marshall()
			if _, exists := nodes[key]; key != 0 && !exists {
				nodes[key] = nil
				endpoints = append(endpoints, key)
			}
		}
	}
	if err := nodeRepo.ReadMany(ctx, endpoints, nodes); err != nil {
		return nil, err
	}

	results := make([]EntityResult, 0, len(ids))
	var heads []uint64
	if attrRepo != nil {
		heads = make([]uint64, 0, len(ids))
	}
	for _, id := range ids {
		key := id.Marshall()
		switch id.EntityType {
		case graphid.ENTITY_TYPE_NODE:
			node := nodes[key]
			if node == nil {
				continue
			}
			results = append(results, EntityResult{Entity: node})
		case graphid.ENTITY_TYPE_EDGE:
			edge := edges[key]
			if edge == nil {
				continue
			}
			edge.From = nodes[edge.GetFromId().Marshall()]
			edge.To = nodes[edge.GetToId().Marshall()]
			if edge.From == nil || edge.To == nil {
				continue
			}
			results = append(results, EntityResult{Entity: edge})
		default:
			continue
		}
		if attrRepo != nil {
			if head := results[len(results)-1].Entity.GetFirstAttributeId().Marshall(); head != 0 {
				heads = append(heads, head)
			}
		}
	}
	if attrRepo == nil {
		return results, nil
	}
	return readBatchAttributes(ctx, attrRepo, results, heads)
}

func readBatchAttributes(ctx context.Context, attrRepo repo.BatchReader[*entities.Attribute], results []EntityResult, wave []uint64) ([]EntityResult, error) {
	attributes := make(map[uint64]*entities.Attribute, len(wave))
	var headPredecessors []uint64
	var nextWave []uint64
	for first := true; len(wave) > 0; first = false {
		for _, id := range wave {
			attributes[id] = nil
		}
		if err := attrRepo.ReadMany(ctx, wave, attributes); err != nil {
			return nil, err
		}
		for _, id := range wave {
			attr := attributes[id]
			if attr == nil {
				continue
			}
			if first && !attr.GetPrevAttrId().Undefined() {
				headPredecessors = append(headPredecessors, attr.GetPrevAttrId().Marshall())
			}
			if next := attr.GetNextAttrId().Marshall(); next != 0 {
				if _, alreadyRead := attributes[next]; !alreadyRead {
					attributes[next] = nil
					nextWave = append(nextWave, next)
				}
			}
		}
		wave, nextWave = nextWave, wave[:0]
	}
	if err := attrRepo.ReadMany(ctx, headPredecessors, attributes); err != nil {
		return nil, err
	}

	seen := make(map[uint64]int)
	valid := results[:0]
	for i, result := range results {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		head := result.Entity.GetFirstAttributeId().Marshall()
		if attr := attributes[head]; attr != nil && !attr.GetPrevAttrId().Undefined() && attributes[attr.GetPrevAttrId().Marshall()] == nil {
			continue
		}

		// Track each chain independently, since the request may repeat an entity.
		tag := i + 1
		next := head
		for next != 0 {
			attr := attributes[next]
			if attr == nil || seen[next] == tag {
				break
			}
			seen[next] = tag
			result.Attributes = append(result.Attributes, attr)
			next = attr.GetNextAttrId().Marshall()
		}
		if next == 0 {
			valid = append(valid, result)
		}
	}
	return valid, nil
}
