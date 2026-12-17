package replication

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"metagraph-db/lib/storage"
	"metagraph-db/service/replication/pb"
)

type transferStream struct {
	pb.Replication_PullClient
	frames []*pb.Frame
}

func (s *transferStream) Recv() (*pb.Frame, error) {
	if len(s.frames) == 0 {
		return nil, io.EOF
	}
	next := s.frames[0]
	s.frames = s.frames[1:]
	return next, nil
}

func TestReplicationFrameIntegrity(t *testing.T) {
	h := &pb.Header{Lsn: 23}
	payload := []byte("test")
	checksum, err := digest(h)
	if err != nil {
		t.Fatal(err)
	}
	checksum.Write(payload)
	chunk := &pb.Frame{Body: &pb.Frame_Chunk{Chunk: payload}}
	end := &pb.Frame{Body: &pb.Frame_Sha256{Sha256: checksum.Sum(nil)}}
	for _, tc := range []struct {
		name   string
		frames []*pb.Frame
		lsn    uint64
		want   error
	}{
		{"valid", []*pb.Frame{chunk, end}, 23, nil},
		{"disconnected", []*pb.Frame{chunk}, 23, io.ErrUnexpectedEOF},
		{"changed position", []*pb.Frame{chunk, end}, 24, storage.ErrBadReplicationData},
		{"changed payload", []*pb.Frame{chunk, chunk, end}, 23, storage.ErrBadReplicationData},
		{"unexpected header", []*pb.Frame{{Body: &pb.Frame_Header{Header: h}}}, 23, storage.ErrBadReplicationData},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sum, err := digest(&pb.Header{Lsn: tc.lsn})
			if err != nil {
				t.Fatal(err)
			}
			r := &frameReader{stream: &transferStream{frames: tc.frames}, sum: sum}
			got, err := io.ReadAll(r)
			if !errors.Is(err, tc.want) || err == nil && !bytes.Equal(got, payload) {
				t.Fatalf("got %q err=%v", got, err)
			}
		})
	}
}
