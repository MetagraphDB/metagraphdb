package metadb

import (
	"sync/atomic"

	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/service/metadb/pb"
)

type MetaDBService struct {
	pb.UnimplementedMetagraphDBServer
	writers      atomic.Int64
	points       pointReads
	members      readSlots
	shortMembers readSlots
	access       *accessController
	Mdb          *db.MetagraphDb
}
