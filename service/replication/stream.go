// Package replication serves a separate, mutually authenticated replication
// endpoint. Its RPCs are never registered on the public Query listener.
package replication

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"hash"
	"io"

	log "github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"metagraph-db/lib/storage"
	"metagraph-db/service/replication/pb"
)

const chunkSize = 256 << 10

type source struct {
	pb.UnimplementedReplicationServer
	journal *storage.Replication
}

func (s *source) Pull(stream pb.Replication_PullServer) error {
	caps := metadata.ValueFromIncomingContext(stream.Context(), "metagraph-property-index")
	supported := len(caps) == 1 && caps[0] == "v1"
	var expected *pb.Cursor
	for {
		c, err := stream.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if expected != nil && !proto.Equal(expected, c) {
			return status.Error(codes.FailedPrecondition, "unexpected replica acknowledgement")
		}
		peer := storage.Position{Cluster: c.Cluster, Instance: c.Instance, Format: c.Format, Epoch: c.Epoch, History: c.History, LSN: c.Lsn}
		err = s.journal.Export(stream.Context(), peer, func(t storage.Transfer, write func(io.Writer) error) error {
			// Check each transfer. An index may have been installed while
			// an older follower was waiting on the stream.
			if !supported && s.journal.UsesPropertyIndexes() {
				return status.Error(codes.FailedPrecondition, "replica must support property-index-v1")
			}
			h := &pb.Header{History: t.History, Lsn: t.LSN, Snapshot: t.Snapshot, Head: t.Head, More: t.More}
			if err := sendTransfer(stream, h, write); err != nil {
				return err
			}
			expected = &pb.Cursor{Cluster: c.Cluster, Instance: c.Instance, Format: c.Format, Epoch: c.Epoch, History: t.History, Lsn: t.LSN}
			return nil
		})
		if errors.Is(err, storage.ErrHistory) {
			return status.Error(codes.FailedPrecondition, err.Error())
		}
		if err != nil {
			return err
		}
	}
}

type chunks struct{ stream pb.Replication_PullServer }

func (c chunks) Write(p []byte) (int, error) {
	sent := 0
	for len(p) > 0 {
		n := min(len(p), chunkSize)
		// gRPC tracing may retain a message after Send returns.
		if err := c.stream.Send(&pb.Frame{Body: &pb.Frame_Chunk{Chunk: bytes.Clone(p[:n])}}); err != nil {
			return sent, err
		}
		sent += n
		p = p[n:]
	}
	return sent, nil
}

func digest(h *pb.Header) (hash.Hash, error) {
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(h)
	if err != nil {
		return nil, err
	}
	sum := sha256.New()
	sum.Write(data)
	return sum, nil
}

func sendTransfer(stream pb.Replication_PullServer, h *pb.Header, write func(io.Writer) error) error {
	sum, err := digest(h)
	if err != nil {
		return err
	}
	if err := stream.Send(&pb.Frame{Body: &pb.Frame_Header{Header: h}}); err != nil {
		return err
	}
	out := bufio.NewWriterSize(chunks{stream}, chunkSize)
	if err := write(io.MultiWriter(out, sum)); err != nil {
		return err
	}
	if err := out.Flush(); err != nil {
		return err
	}
	return stream.Send(&pb.Frame{Body: &pb.Frame_Sha256{Sha256: sum.Sum(nil)}})
}

type frameReader struct {
	stream pb.Replication_PullClient
	sum    hash.Hash
	rest   []byte
	done   bool
}

func (r *frameReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, io.EOF
	}
	if len(r.rest) == 0 {
		f, err := r.stream.Recv()
		if err == io.EOF {
			return 0, io.ErrUnexpectedEOF
		}
		if err != nil {
			return 0, err
		}
		if end, ok := f.Body.(*pb.Frame_Sha256); ok {
			if !bytes.Equal(end.Sha256, r.sum.Sum(nil)) {
				return 0, storage.ErrBadReplicationData
			}
			r.done = true
			return 0, io.EOF
		}
		r.rest = f.GetChunk()
		if len(r.rest) == 0 || len(r.rest) > chunkSize {
			return 0, storage.ErrBadReplicationData
		}
		r.sum.Write(r.rest)
	}
	n := copy(p, r.rest)
	r.rest = r.rest[n:]
	return n, nil
}

func follow(ctx context.Context, client pb.ReplicationClient, r *storage.Replication) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream, err := client.Pull(metadata.AppendToOutgoingContext(ctx, "metagraph-property-index", "v1"))
	if err != nil {
		return err
	}
	for {
		pos, ready := r.Status()
		if !ready {
			pos.History = ""
		}
		c := &pb.Cursor{Cluster: pos.Cluster, Instance: pos.Instance, Format: pos.Format, Epoch: pos.Epoch, History: pos.History, Lsn: pos.LSN}
		if err := stream.Send(c); err != nil {
			return err
		}
		for {
			f, err := stream.Recv()
			if err != nil {
				return err
			}
			h := f.GetHeader()
			if h == nil || h.Snapshot && h.More {
				return storage.ErrBadReplicationData
			}
			sum, err := digest(h)
			if err != nil {
				return err
			}
			t := storage.Transfer{History: h.History, LSN: h.Lsn, Head: h.Head, Snapshot: h.Snapshot, More: h.More}
			if err := r.Receive(ctx, t, &frameReader{stream: stream, sum: sum}); err != nil {
				return err
			}
			if h.Snapshot {
				log.Infof("Replica snapshot applied at LSN %d", h.Lsn)
			}
			if !h.More {
				log.Debugf("Replica applied LSN %d, source head %d", h.Lsn, h.Head)
				break
			}
		}
	}
}
