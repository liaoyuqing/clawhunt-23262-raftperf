// Package store contains the candidate-editable in-memory log store that
// implements the etcd-io/raft v3 Storage interface.
//
// Entries are kept in a single slice whose first element is the dummy entry at
// the compaction boundary. The slice is never modified in place once a
// sub-slice may have been handed to a caller: appends that overwrite an
// existing tail allocate a new backing array, and compaction only re-slices.
// This lets Entries return a capacity-limited view without copying entry
// payloads while keeping previously returned slices stable across mutations.
//
// A parallel prefix-sum array over entry sizes (len(Data)+16, matching the
// baseline's maxSize accounting) makes the maxSize-limited Entries lookup
// O(log n) instead of a linear scan. It is rebuilt lazily if a LogStore is
// constructed directly with only ents populated.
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
	// sizes[i] is a monotonically increasing cumulative size (sum of
	// len(Data)+16) over ents[:i]. sizes[0] need not be zero after compaction;
	// only differences are used, so compaction can re-slice it in O(1).
	sizes []uint64
	// cleanData records that no stored entry has a non-nil, zero-length Data
	// slice (the baseline normalises those to nil when returning entries).
	cleanData bool
}

// NewLogStore creates an empty LogStore.
func NewLogStore() *LogStore {
	return &LogStore{
		ents:      make([]pb.Entry, 1),
		sizes:     []uint64{0, 16},
		cleanData: true,
	}
}

// ensureSizes rebuilds the prefix sums for stores that were not created via
// NewLogStore (e.g. a literal with only ents set).
func (s *LogStore) ensureSizes() {
	if len(s.sizes) == len(s.ents)+1 {
		return
	}
	sizes := make([]uint64, len(s.ents)+1)
	clean := true
	var total uint64
	for i := range s.ents {
		d := s.ents[i].Data
		if d != nil && len(d) == 0 {
			clean = false
		}
		total += uint64(len(d)) + 16
		sizes[i+1] = total
	}
	s.sizes = sizes
	s.cleanData = clean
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
// The returned slice aliases the store's backing array but is capacity-limited
// so that a caller append cannot overwrite neighbouring entries.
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
	s.ensureSizes()
	start := lo - offset
	limit := hi - offset
	count := limit - start

	// Match the baseline's maxSize accounting exactly: the entry that pushes
	// the running total (len(Data)+16 per entry) over maxSize is still
	// included, at least two entries are returned when available, and a
	// maxSize of ^uint64(0) disables the limit.
	var n uint64
	switch {
	case count == 0:
		n = 0
	case maxSize == ^uint64(0), count == 1:
		n = count
	case s.sizes[limit]-s.sizes[start] <= maxSize:
		n = count
	default:
		loN, hiN := uint64(2), count
		for loN < hiN {
			mid := loN + (hiN-loN)/2
			if s.sizes[start+mid]-s.sizes[start] > maxSize {
				hiN = mid
			} else {
				loN = mid + 1
			}
		}
		n = loN
	}
	end := start + n
	if !s.cleanData {
		// The baseline materialises each entry's Data through
		// append([]byte(nil), ...), which turns an empty non-nil payload into
		// nil. Only stores built directly with such entries take this path.
		needCopy := false
		for i := start; i < end; i++ {
			if d := s.ents[i].Data; d != nil && len(d) == 0 {
				needCopy = true
				break
			}
		}
		if needCopy {
			out := make([]pb.Entry, n)
			copy(out, s.ents[start:end])
			for i := range out {
				if out[i].Data != nil && len(out[i].Data) == 0 {
					out[i].Data = nil
				}
			}
			return out, nil
		}
	}
	return s.ents[start:end:end], nil
}

// Term returns the term of the entry at index i.
func (s *LogStore) Term(i uint64) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	offset := s.ents[0].Index
	if i < offset {
		return 0, ErrCompacted
	}
	if i-offset >= uint64(len(s.ents)) {
		return 0, ErrUnavailable
	}
	return s.ents[i-offset].Term, nil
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
	s.sizes = []uint64{0, 16}
	s.cleanData = true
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
// Re-slicing keeps the backing array intact, so slices previously returned by
// Entries remain valid, and makes compaction O(1).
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
	s.ensureSizes()
	i := compactIndex - offset
	s.ents = s.ents[i:]
	s.sizes = s.sizes[i:]
	return nil
}

// Append adds the new entries to storage in amortized O(len(entries)) time.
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
	if uint64(len(s.ents)) < offset {
		panic("missing log entry")
	}
	s.ensureSizes()
	// Keep the invariant used by Entries: stored entries with a zero-length
	// payload have nil Data, matching what the baseline returns. Copy the
	// input slice only in this rare case so the caller's entries are not
	// modified.
	normalize := false
	for i := range entries {
		if d := entries[i].Data; d != nil && len(d) == 0 {
			normalize = true
			break
		}
	}
	if normalize {
		cp := make([]pb.Entry, len(entries))
		copy(cp, entries)
		for i := range cp {
			if cp[i].Data != nil && len(cp[i].Data) == 0 {
				cp[i].Data = nil
			}
		}
		entries = cp
	}
	switch {
	case uint64(len(s.ents)) > offset:
		// Overwriting an existing tail: cap the prefix at offset so append
		// allocates a fresh array and cannot disturb slices handed out by
		// Entries for entries at index >= offset.
		sizes := s.sizes[:offset+1]
		base := sizes[offset]
		for i := range entries {
			base += uint64(len(entries[i].Data)) + 16
			sizes = append(sizes, base)
		}
		s.ents = append(s.ents[:offset:offset], entries...)
		s.sizes = sizes
	case uint64(len(s.ents)) == offset:
		base := s.sizes[len(s.ents)]
		sizes := s.sizes
		for i := range entries {
			base += uint64(len(entries[i].Data)) + 16
			sizes = append(sizes, base)
		}
		s.ents = append(s.ents, entries...)
		s.sizes = sizes
	default:
		panic("missing log entry")
	}
	return nil
}
