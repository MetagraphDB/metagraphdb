package metadb

import (
	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/service/metadb/pb"
)

type MetaDBService struct {
	pb.UnimplementedMetagraphDBServer
	access *accessController
	Mdb    *db.MetagraphDb
}
