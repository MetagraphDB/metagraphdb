package storage

import (
	"encoding/binary"
)

type Recordable interface {
	ToRecord() (*Record, error)
}

type Record struct {
	id   uint64 // 64-bit record id (marshalled GraphID)
	data []byte // Slice of the whole data byte array
	// dirty      bool        // Firty flag to indicate change
}

func NewRecord(id uint64, data []byte) *Record {
	return &Record{id, data}
}

func (r Record) Id() uint64 {
	return r.id
}

func (r Record) Data() []byte {
	return r.data
}

func Uint64ToBytes(value uint64) []byte {
	data := make([]byte, 8)
	binary.LittleEndian.PutUint64(data, value)
	return data
}

func BytesToUint64(data []byte) uint64 {
	return binary.LittleEndian.Uint64(data)
}
