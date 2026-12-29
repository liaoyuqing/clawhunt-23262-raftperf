package store

import (
	"math/rand"
	"reflect"
	"sync"
	"testing"

	pb "go.etcd.io/raft/v3/raftpb"
)

// ---- verbatim baseline reference (original shipped implementation) ----

type trialBaselineStore struct {
	mu        sync.Mutex
	hardState pb.HardState
	snapshot  pb.Snapshot
	ents      []pb.Entry
}

func newTrialBaseline() *trialBaselineStore {
	return &trialBaselineStore{ents: make([]pb.Entry, 1)}
}

func (s *trialBaselineStore) Entries(lo, hi, maxSize uint64) ([]pb.Entry, error) {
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

func (s *trialBaselineStore) Term(i uint64) (uint64, error) {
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

func (s *trialBaselineStore) lastIndex() uint64 { return s.ents[0].Index + uint64(len(s.ents)) - 1 }

func (s *trialBaselineStore) LastIndex() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastIndex(), nil
}

func (s *trialBaselineStore) FirstIndex() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ents[0].Index + 1, nil
}

func (s *trialBaselineStore) Snapshot() (pb.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot, nil
}

func (s *trialBaselineStore) CreateSnapshot(i uint64, cs *pb.ConfState, data []byte) (pb.Snapshot, error) {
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

func (s *trialBaselineStore) ApplySnapshot(snap pb.Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snapshot.Metadata.Index >= snap.Metadata.Index {
		return ErrSnapOutOfDate
	}
	s.snapshot = snap
	s.ents = []pb.Entry{{Term: snap.Metadata.Term, Index: snap.Metadata.Index}}
	return nil
}

func (s *trialBaselineStore) Compact(compactIndex uint64) error {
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

func (s *trialBaselineStore) Append(entries []pb.Entry) error {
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

// ---- helpers ----

type trialStore interface {
	Append([]pb.Entry) error
	Entries(uint64, uint64, uint64) ([]pb.Entry, error)
	Term(uint64) (uint64, error)
	Compact(uint64) error
	CreateSnapshot(uint64, *pb.ConfState, []byte) (pb.Snapshot, error)
	ApplySnapshot(pb.Snapshot) error
	LastIndex() (uint64, error)
	FirstIndex() (uint64, error)
}

func trialCopyEntries(es []pb.Entry) []pb.Entry {
	out := make([]pb.Entry, len(es))
	for i, e := range es {
		out[i] = e
		if e.Data != nil {
			out[i].Data = append([]byte{}, e.Data...)
		}
	}
	return out
}

func trialErrEq(a, b error) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Error() == b.Error()
}

func TestTrialDifferential(t *testing.T) {
	cand := NewLogStore()
	base := newTrialBaseline()
	rng := rand.New(rand.NewSource(12345))

	type saved struct {
		got  []pb.Entry
		want []pb.Entry
	}
	var saveds []saved
	var stateVer uint64

	checkSaved := func(step int) {
		for i, sv := range saveds {
			if !reflect.DeepEqual(sv.got, sv.want) {
				t.Fatalf("step %d saved slice %d changed: got=%v want=%v", step, i, sv.got, sv.want)
			}
		}
	}

	for step := 0; step < 8000; step++ {
		checkSaved(step)
		firstB, _ := base.FirstIndex()
		lastB, _ := base.LastIndex()
		firstC, _ := cand.FirstIndex()
		lastC, _ := cand.LastIndex()
		if firstB != firstC || lastB != lastC {
			t.Fatalf("step %d index mismatch: base(%d,%d) cand(%d,%d)", step, firstB, lastB, firstC, lastC)
		}
		// stateVer lets us occasionally force compaction so the log stays bounded.
		op := rng.Intn(100)
		switch {
		case op < 32: // Append
			var start uint64
			switch rng.Intn(5) {
			case 0:
				if lastC >= 2 && firstC >= 1 {
					start = firstC - 1 // leading entries already compacted
				} else {
					start = lastC + 1
				}
			case 1:
				if lastC > firstC+1 {
					start = lastC - uint64(rng.Intn(int(lastC-firstC)-1)) // overwrite tail
				} else {
					start = lastC + 1
				}
			default:
				start = lastC + 1
			}
			n := rng.Intn(5) // 0..4
			if n == 0 {
				_ = cand.Append(nil)
				_ = base.Append(nil)
				continue
			}
			ents := make([]pb.Entry, n)
			for i := range ents {
				ents[i].Index = start + uint64(i)
				ents[i].Term = uint64(rng.Intn(5) + 1)
				switch rng.Intn(3) {
				case 0:
					ents[i].Data = nil
				case 1:
					ents[i].Data = []byte{}
				default:
					ents[i].Data = []byte{byte(rng.Intn(256)), byte(rng.Intn(256)), byte(rng.Intn(256))}
				}
			}
			eb := base.Append(ents)
			ec := cand.Append(ents)
			if !trialErrEq(eb, ec) {
				t.Fatalf("step %d append err mismatch: base=%v cand=%v", step, eb, ec)
			}
		case op < 47: // Compact
			var idx uint64
			switch {
			case firstC > 1 && rng.Intn(3) == 0:
				idx = firstC - 1 // at/below boundary -> ErrCompacted
			case lastC > firstC:
				idx = firstC + uint64(rng.Intn(int(lastC-firstC)))
			default:
				idx = lastC
			}
			eb := base.Compact(idx)
			ec := cand.Compact(idx)
			if !trialErrEq(eb, ec) {
				t.Fatalf("step %d compact(%d) err mismatch: base=%v cand=%v", step, idx, eb, ec)
			}
			if eb == nil && (step%3 == 0) {
				// force full compaction sometimes to keep the log bounded
				firstC, _ = cand.FirstIndex()
				lastC, _ = cand.LastIndex()
				if lastC > firstC {
					ci := lastC
					base.Compact(ci)
					cand.Compact(ci)
				}
			}
		case op < 57: // CreateSnapshot
			lastC, _ = cand.LastIndex()
			sn, _ := base.Snapshot()
			loIdx := firstC - 1 // compaction boundary; below it would underflow the baseline
			if sn.Metadata.Index > loIdx {
				loIdx = sn.Metadata.Index
			}
			var idx uint64
			if lastC > loIdx && rng.Intn(4) != 0 {
				idx = loIdx + 1 + uint64(rng.Intn(int(lastC-loIdx)))
			} else {
				idx = sn.Metadata.Index // out of date
			}
			var cs *pb.ConfState
			if rng.Intn(2) == 0 {
				cs = &pb.ConfState{Voters: []uint64{1, 2, 3}}
			}
			data := []byte{byte(step), byte(step >> 8)}
			sb, eb := base.CreateSnapshot(idx, cs, data)
			sc, ec := cand.CreateSnapshot(idx, cs, data)
			if !trialErrEq(eb, ec) {
				t.Fatalf("step %d createsnapshot(%d) err mismatch: base=%v cand=%v", step, idx, eb, ec)
			}
			if eb == nil && !reflect.DeepEqual(sb, sc) {
				t.Fatalf("step %d createsnapshot(%d) mismatch: base=%v cand=%v", step, idx, sb, sc)
			}
		case op < 62: // ApplySnapshot
			var idx uint64
			if rng.Intn(3) == 0 {
				sb, _ := base.Snapshot()
				idx = sb.Metadata.Index
			} else {
				idx = lastC + 1 + uint64(rng.Intn(3))
			}
			snap := pb.Snapshot{Data: []byte{byte(step)}, Metadata: pb.SnapshotMetadata{Index: idx, Term: uint64(rng.Intn(5) + 1)}}
			eb := base.ApplySnapshot(snap)
			ec := cand.ApplySnapshot(snap)
			if !trialErrEq(eb, ec) {
				t.Fatalf("step %d applysnapshot err mismatch: base=%v cand=%v", step, eb, ec)
			}
		case op < 84: // Entries
			offsetC := firstC - 1
			lo := offsetC + uint64(rng.Intn(int(lastC-offsetC)+2))
			hi := lo
			if hi <= lastC {
				hi = lo + uint64(rng.Intn(int(lastC-lo)+2))
				if hi > lastC+1 {
					hi = lastC + 1
				}
			}
			if hi > lastC+1 {
				hi = lastC + 1
			}
			if lo > hi {
				lo = hi
			}
			var maxSize uint64
			switch rng.Intn(5) {
			case 0:
				maxSize = ^uint64(0)
			case 1:
				maxSize = 0
			case 2:
				maxSize = uint64(rng.Intn(200))
			default:
				maxSize = uint64(rng.Intn(100000))
			}
			gb, eb := base.Entries(lo, hi, maxSize)
			gc, ec := cand.Entries(lo, hi, maxSize)
			if !trialErrEq(eb, ec) {
				t.Fatalf("step %d entries(%d,%d,%d) err mismatch: base=%v cand=%v", step, lo, hi, maxSize, eb, ec)
			}
			if eb == nil {
				if !reflect.DeepEqual(gb, gc) {
					t.Fatalf("step %d entries(%d,%d,%d) mismatch: base=%v cand=%v", step, lo, hi, maxSize, gb, gc)
				}
				if len(gc) > 0 {
					saveds = append(saveds, saved{got: gc, want: trialCopyEntries(gb)})
					if len(saveds) > 8 {
						saveds = saveds[1:]
					}
					// caller appends to the returned slice; must not corrupt store
					_ = append(gc[:len(gc):len(gc)], pb.Entry{Index: 99999999, Term: 777, Data: []byte("junk")})
					if len(gb) > 0 {
						_ = append(gb, pb.Entry{Index: 99999998, Term: 778})
					}
				}
				stateVer++
			}
		case op < 94: // Term
			offsetC := firstC - 1
			var i uint64
			if offsetC > 0 && rng.Intn(5) == 0 {
				i = offsetC - uint64(rng.Intn(int(offsetC)+1))
			} else {
				i = offsetC + uint64(rng.Intn(int(lastC-offsetC)+3))
			}
			tb, eb := base.Term(i)
			tc, ec := cand.Term(i)
			if !trialErrEq(eb, ec) || tb != tc {
				t.Fatalf("step %d term(%d) mismatch: base=(%d,%v) cand=(%d,%v)", step, i, tb, eb, tc, ec)
			}
		default: // snapshot equality
			sb, eb := base.Snapshot()
			sc, ec := cand.Snapshot()
			if !trialErrEq(eb, ec) || !reflect.DeepEqual(sb, sc) {
				t.Fatalf("step %d snapshot mismatch: base=(%v,%v) cand=(%v,%v)", step, sb, eb, sc, ec)
			}
		}
		_ = stateVer
	}
	checkSaved(8000)
}

func TestTrialDirectConstruction(t *testing.T) {
	ents := []pb.Entry{
		{},
		{Index: 1, Term: 1, Data: []byte("a")},
		{Index: 2, Term: 2, Data: []byte{}},
		{Index: 3, Term: 3},
	}
	cand := &LogStore{ents: append([]pb.Entry(nil), ents...)}
	base := &trialBaselineStore{ents: append([]pb.Entry(nil), ents...)}

	for _, maxSize := range []uint64{^uint64(0), 0, 10, 1000} {
		gb, eb := base.Entries(1, 4, maxSize)
		gc, ec := cand.Entries(1, 4, maxSize)
		if !trialErrEq(eb, ec) || !reflect.DeepEqual(gb, gc) {
			t.Fatalf("entries maxSize=%d mismatch: base=(%v,%v) cand=(%v,%v)", maxSize, gb, eb, gc, ec)
		}
	}
	for i := uint64(0); i <= 4; i++ {
		tb, eb := base.Term(i)
		tc, ec := cand.Term(i)
		if !trialErrEq(eb, ec) || tb != tc {
			t.Fatalf("term(%d) mismatch", i)
		}
	}
	if eb, ec := base.Compact(2), cand.Compact(2); !trialErrEq(eb, ec) {
		t.Fatalf("compact err mismatch")
	}
	more := []pb.Entry{{Index: 4, Term: 4, Data: []byte("e")}}
	base.Append(more)
	cand.Append(more)
	gb, _ := base.Entries(2, 5, ^uint64(0))
	gc, _ := cand.Entries(2, 5, ^uint64(0))
	if !reflect.DeepEqual(gb, gc) {
		t.Fatalf("post-compact entries mismatch: base=%v cand=%v", gb, gc)
	}

	// Caller append must not corrupt the store.
	view, _ := cand.Entries(2, 5, ^uint64(0))
	_ = append(view, pb.Entry{Index: 99, Term: 99, Data: []byte("corrupt")})
	gb, _ = base.Entries(2, 5, ^uint64(0))
	gc, _ = cand.Entries(2, 5, ^uint64(0))
	if !reflect.DeepEqual(gb, gc) {
		t.Fatalf("store corrupted by caller append: base=%v cand=%v", gb, gc)
	}
}

func TestTrialConcurrentUse(t *testing.T) {
	s := NewLogStore()
	payload := []byte("payload")
	var wg sync.WaitGroup
	// Single writer: appends must continue the log monotonically.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := uint64(1); i <= 2000; i++ {
			if err := s.Append([]pb.Entry{{Index: i, Term: i/10 + 1, Data: payload}}); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	// Concurrent readers and metadata writers.
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				_, _ = s.Entries(1, 2, ^uint64(0))
				_, _ = s.Term(1)
				_, _ = s.Snapshot()
				_ = s.SetHardState(pb.HardState{Term: uint64(i)})
				_, _, _ = s.InitialState()
				if g == 0 && i%100 == 0 {
					first, _ := s.FirstIndex()
					last, _ := s.LastIndex()
					if last > first {
						_ = s.Compact(first)
						_, _ = s.CreateSnapshot(last, nil, nil)
					}
				}
			}
		}(g)
	}
	wg.Wait()
	if last, err := s.LastIndex(); err != nil || last != 2000 {
		t.Fatalf("last=%d err=%v", last, err)
	}
}
