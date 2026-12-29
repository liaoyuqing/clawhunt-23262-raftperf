// Package store contains the candidate-editable in-memory log store that
// implements the etcd-io/raft v3 Storage interface.
//
// Baseline (slow) implementation for the performance-optimization exercise.
// Semantics follow go.etcd.io/raft/v3 MemoryStorage; the implementation is a
// deliberately naive form (full-slice copies on every append, linear scans
// for term lookups, full copy on compaction).
package store

import (
	"errors"
	"sync"

	pb "go.etcd.io/raft/v3/raftpb"
)

var (
	ErrCompacted     = errors.New("requested index is unavailable due to compaction")
	ErrSnapOutOfDate = errors.New("requested index is older than the existing snapshot")
	ErrUnavailable   = errors.New("requested entry at index is unavailable")
)

// LogStore is an in-memory implementation of the raft.Storage interface.
type LogStore struct {
	mu        sync.Mutex
	hardState pb.HardState
	snapshot  pb.Snapshot
	ents      []pb.Entry // ents[0] is the dummy boundary entry
}

// NewLogStore creates an empty LogStore.
func NewLogStore() *LogStore {
	return &LogStore{ents: make([]pb.Entry, 1)}
}

func (s *LogStore) InitialState() (pb.HardState, pb.ConfState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hardState, s.snapshot.Metadata.ConfState, nil
}

func (s *LogStore) SetHardState(st pb.HardState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hardState = st
	return nil
}

// Entries returns a slice of consecutive log entries in [lo, hi).
// The baseline deep-copies every returned entry.
func (s *LogStore) Entries(lo, hi, maxSize uint64) ([]pb.Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	offset := s.ents[0].Index
	if lo <= offset {
		return nil, ErrCompacted
	}
	if hi > s.lastIndex()+1 {
		panic("entries hi out of bound")
	}
	if len(s.ents) == 1 {
		return nil, ErrUnavailable
	}
	out := make([]pb.Entry, 0, hi-lo)
	var total uint64
	for i := lo; i < hi; i++ {
		e := s.ents[i-offset]
		cp := e
		cp.Data = append([]byte(nil), e.Data...)
		out = append(out, cp)
		total += uint64(len(e.Data)) + 16
		if maxSize != ^uint64(0) && total > maxSize && len(out) > 1 {
			break
		}
	}
	return out, nil
}

// Term returns the term of the entry at index i. The baseline scans linearly.
func (s *LogStore) Term(i uint64) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	offset := s.ents[0].Index
	if i < offset {
		return 0, ErrCompacted
	}
	for j := range s.ents {
		if s.ents[j].Index == i {
			return s.ents[j].Term, nil
		}
	}
	return 0, ErrUnavailable
}

func (s *LogStore) lastIndex() uint64 { return s.ents[0].Index + uint64(len(s.ents)) - 1 }

func (s *LogStore) LastIndex() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastIndex(), nil
}

func (s *LogStore) FirstIndex() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ents[0].Index + 1, nil
}

func (s *LogStore) Snapshot() (pb.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot, nil
}

func (s *LogStore) ApplySnapshot(snap pb.Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snapshot.Metadata.Index >= snap.Metadata.Index {
		return ErrSnapOutOfDate
	}
	s.snapshot = snap
	s.ents = []pb.Entry{{Term: snap.Metadata.Term, Index: snap.Metadata.Index}}
	return nil
}

func (s *LogStore) CreateSnapshot(i uint64, cs *pb.ConfState, data []byte) (pb.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i <= s.snapshot.Metadata.Index {
		return pb.Snapshot{}, ErrSnapOutOfDate
	}
	offset := s.ents[0].Index
	if i > s.lastIndex() {
		panic("snapshot out of bound")
	}
	s.snapshot.Metadata.Index = i
	s.snapshot.Metadata.Term = s.ents[i-offset].Term
	if cs != nil {
		s.snapshot.Metadata.ConfState = *cs
	}
	s.snapshot.Data = data
	return s.snapshot, nil
}

// Compact discards all log entries prior to compactIndex.
// The baseline copies the whole remaining slice.
func (s *LogStore) Compact(compactIndex uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	offset := s.ents[0].Index
	if compactIndex <= offset {
		return ErrCompacted
	}
	if compactIndex > s.lastIndex() {
		panic("compact out of bound")
	}
	i := compactIndex - offset
	ents := make([]pb.Entry, 0, uint64(len(s.ents))-i+1)
	ents = append(ents, s.ents[i])
	ents = append(ents, s.ents[i+1:]...)
	s.ents = ents
	return nil
}

// Append the new entries to storage. The baseline copies the entire log on
// every call (O(n) per call, O(n^2) over a growing log).
func (s *LogStore) Append(entries []pb.Entry) error {
	if len(entries) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	first := s.ents[0].Index + 1
	last := entries[0].Index + uint64(len(entries)) - 1
	if last < first {
		return nil
	}
	if first > entries[0].Index {
		entries = entries[first-entries[0].Index:]
	}
	offset := entries[0].Index - s.ents[0].Index
	switch {
	case uint64(len(s.ents)) > offset:
		newEnts := make([]pb.Entry, 0, offset+uint64(len(entries)))
		newEnts = append(newEnts, s.ents[:offset]...)
		newEnts = append(newEnts, entries...)
		s.ents = newEnts
	case uint64(len(s.ents)) == offset:
		newEnts := make([]pb.Entry, 0, len(s.ents)+len(entries))
		newEnts = append(newEnts, s.ents...)
		newEnts = append(newEnts, entries...)
		s.ents = newEnts
	default:
		panic("missing log entry")
	}
	return nil
}
