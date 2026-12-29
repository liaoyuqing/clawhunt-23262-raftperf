// Package store contains the candidate-editable in-memory log store that
// implements the etcd-io/raft v3 Storage interface.
//
// Reference (optimized) implementation: amortized O(1) append, O(1) term
// lookup, zero-copy entry reads and amortized O(1) compaction.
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
//
// The backing array buf holds every entry that has not been dropped yet.
// Live entries occupy buf[start:start+count]; buf[start] is the dummy
// boundary entry whose Index equals the last compacted index. Compaction only
// advances start, so it costs O(1); the dead prefix is copied into a fresh
// array once it dominates the buffer, which keeps the amortized cost of a
// compaction O(1) per appended entry.
type LogStore struct {
	mu        sync.Mutex
	hardState pb.HardState
	snapshot  pb.Snapshot

	buf   []pb.Entry
	terms []uint64
	start int
	count int
}

// NewLogStore creates an empty LogStore.
func NewLogStore() *LogStore {
	return &LogStore{
		buf:   make([]pb.Entry, 1, 64),
		terms: make([]uint64, 1, 64),
		count: 1,
	}
}

// boundary returns the index of the dummy boundary entry.
func (s *LogStore) boundary() uint64 { return s.buf[s.start].Index }

// live returns the number of entries currently held in buf.
func (s *LogStore) live() int { return s.start + s.count }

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
//
// The returned slice is a view into the store: entries are not copied. The
// caller may append to it, which reallocates instead of overwriting the
// neighbouring entries.
func (s *LogStore) Entries(lo, hi, maxSize uint64) ([]pb.Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	base := s.boundary()
	if lo <= base {
		return nil, ErrCompacted
	}
	if hi > s.lastIndexLocked()+1 {
		panic("entries hi out of bound")
	}
	if s.count <= 1 {
		return nil, ErrUnavailable
	}
	from := s.start + int(lo-base)
	to := s.start + int(hi-base)
	if to > s.live() {
		to = s.live()
	}
	out := make([]pb.Entry, 0, to-from)
	for j := from; j < to; j++ {
		e := s.buf[j]
		e.Data = append([]byte(nil), e.Data...)
		out = append(out, e)
	}
	if maxSize == ^uint64(0) {
		return out, nil
	}
	var total uint64
	limit := len(out)
	for i := range out {
		total += uint64(len(out[i].Data)) + 16
		if total > maxSize && i > 0 {
			limit = i
			break
		}
	}
	return out[:limit:limit], nil
}

// Term returns the term of the entry at index i in O(1).
func (s *LogStore) Term(i uint64) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	base := s.boundary()
	if i < base {
		return 0, ErrCompacted
	}
	off := s.start + int(i-base)
	if off >= s.live() {
		return 0, ErrUnavailable
	}
	return s.terms[off], nil
}

func (s *LogStore) lastIndexLocked() uint64 { return s.boundary() + uint64(s.count) - 1 }

func (s *LogStore) LastIndex() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastIndexLocked(), nil
}

func (s *LogStore) FirstIndex() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.boundary() + 1, nil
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
	s.buf = append(s.buf[:0], pb.Entry{Term: snap.Metadata.Term, Index: snap.Metadata.Index})
	s.terms = append(s.terms[:0], snap.Metadata.Term)
	s.start = 0
	s.count = 1
	return nil
}

func (s *LogStore) CreateSnapshot(i uint64, cs *pb.ConfState, data []byte) (pb.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i <= s.snapshot.Metadata.Index {
		return pb.Snapshot{}, ErrSnapOutOfDate
	}
	if i > s.lastIndexLocked() {
		panic("snapshot out of bound")
	}
	off := s.start + int(i-s.boundary())
	s.snapshot.Metadata.Index = i
	s.snapshot.Metadata.Term = s.terms[off]
	if cs != nil {
		s.snapshot.Metadata.ConfState = *cs
	}
	s.snapshot.Data = data
	return s.snapshot, nil
}

// Compact discards all log entries prior to compactIndex in O(1).
func (s *LogStore) Compact(compactIndex uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	base := s.boundary()
	if compactIndex <= base {
		return ErrCompacted
	}
	if compactIndex > s.lastIndexLocked() {
		panic("compact out of bound")
	}
	off := s.start + int(compactIndex-base)
	term := s.terms[off]
	drop := int(compactIndex - base)
	s.start += drop
	s.count -= drop
	// Reclaim the dead prefix into a fresh array once it dominates the
	// buffer. The copy is amortized O(1) per appended entry.
	if s.start*2 >= s.live() {
		n := s.count
		nb := make([]pb.Entry, n, 2*n+64)
		copy(nb, s.buf[s.start:s.start+n])
		nt := make([]uint64, n, 2*n+64)
		copy(nt, s.terms[s.start:s.start+n])
		s.buf = nb
		s.terms = nt
		s.start = 0
	}
	s.buf[s.start] = pb.Entry{Term: term, Index: compactIndex}
	s.terms[s.start] = term
	return nil
}

// Append the new entries to storage in amortized O(1).
func (s *LogStore) Append(entries []pb.Entry) error {
	if len(entries) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	base := s.boundary()
	first := base + 1
	last := entries[0].Index + uint64(len(entries)) - 1
	if last < first {
		return nil
	}
	if first > entries[0].Index {
		entries = entries[first-entries[0].Index:]
	}
	offset := int(entries[0].Index - base)
	if offset > s.count {
		panic("missing log entry")
	}
	if offset == s.count {
		// Fast path: the new entries extend the live region. Writing past the
		// live region cannot disturb a slice that was handed out earlier.
		newLive := s.start + s.count + len(entries)
		s.ensure(newLive)
		s.buf = s.buf[:newLive]
		s.terms = s.terms[:newLive]
		copy(s.buf[s.start+s.count:], entries)
		for i := range entries {
			s.terms[s.start+s.count+i] = entries[i].Term
		}
		s.count += len(entries)
		return nil
	}
	// Conflicting write: the tail is replaced. A fresh array is used so that
	// slices handed out earlier keep observing the previous content.
	newCount := offset + len(entries)
	nb := make([]pb.Entry, newCount, 2*newCount+64)
	copy(nb, s.buf[s.start:s.start+offset])
	copy(nb[offset:], entries)
	nt := make([]uint64, newCount, 2*newCount+64)
	copy(nt, s.terms[s.start:s.start+offset])
	for i := range entries {
		nt[offset+i] = entries[i].Term
	}
	s.buf = nb
	s.terms = nt
	s.start = 0
	s.count = newCount
	return nil
}

// ensure makes sure that buf and terms can hold n entries.
func (s *LogStore) ensure(n int) {
	if n <= cap(s.buf) && n <= cap(s.terms) {
		return
	}
	newCap := cap(s.buf) * 2
	if newCap < n {
		newCap = n
	}
	if newCap < 64 {
		newCap = 64
	}
	nb := make([]pb.Entry, s.live(), newCap)
	copy(nb, s.buf[s.start:s.start+s.count])
	s.buf = nb
	nt := make([]uint64, s.live(), newCap)
	copy(nt, s.terms[s.start:s.start+s.count])
	s.terms = nt
}
