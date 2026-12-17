package storage

import "os"

type StorageFile struct {
	name        string // Name of the storage file
	recordSize  uint32 // Size of a record
	maxFileSize uint64 // Max size of a storage file on disk

	// free    map[uint64]*Record // Map of records which are stored in memory
	// inUse   map[uint64]*Record // Locked records which are currently being modified
	// inTrans map[uint64]*Record // Records which are in the transaction log but not yet written to disk
	dirty map[uint64]*Record // Dirty little records waiting to be written

	files []*os.File // List of storage files
}
