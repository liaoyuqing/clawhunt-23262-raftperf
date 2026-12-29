// Contract tests for the raftperf log store.
//
// These tests are black-box over the exported Storage API. They are copied
// into the candidate workspace by the verifier and must pass for any correct
// implementation, baseline or optimized.
package store

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	pb "go.etcd.io/raft/v3/raftpb"
)

func ents(terms ...uint64) []pb.Entry {
	out := make([]pb.Entry, 0, len(terms))
	for i, t := range terms {
		out = append(out, pb.Entry{Term: t, Index: uint64(i + 1), Data: []byte(fmt.Sprintf("v%d", i+1))})
	}
	return out
}

func TestAppendThenLastIndex(t *testing.T) {
	s := NewLogStore()
	if li, err := s.LastIndex(); err != nil || li != 0 {
		t.Fatalf("empty LastIndex = %d, %v; want 0, nil", li, err)
	}
	if fi, err := s.FirstIndex(); err != nil || fi != 1 {
		t.Fatalf("empty FirstIndex = %d, %v; want 1, nil", fi, err)
	}
	for i := 0; i < 5; i++ {
		if err := s.Append([]pb.Entry{{Term: 1, Index: uint64(i + 1), Data: []byte("x")}}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	if li, _ := s.LastIndex(); li != 5 {
		t.Fatalf("LastIndex = %d; want 5", li)
	}
}

func TestTermLookup(t *testing.T) {
	s := NewLogStore()
	if err := s.Append(ents(3, 4, 5)); err != nil {
		t.Fatal(err)
	}
	for i, want := range []uint64{3, 4, 5} {
		got, err := s.Term(uint64(i + 1))
		if err != nil || got != want {
			t.Fatalf("Term(%d) = %d, %v; want %d", i+1, got, err, want)
		}
	}
	if _, err := s.Term(9); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Term(9) error = %v; want ErrUnavailable", err)
	}
}

func TestTermAfterCompact(t *testing.T) {
	s := NewLogStore()
	if err := s.Append(ents(3, 4, 5)); err != nil {
		t.Fatal(err)
	}
	if err := s.Compact(2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Term(1); !errors.Is(err, ErrCompacted) {
		t.Fatalf("Term(1) after compact error = %v; want ErrCompacted", err)
	}
	got, err := s.Term(2)
	if err != nil || got != 4 {
		t.Fatalf("Term(2) = %d, %v; want 4", got, err)
	}
}

func TestEntriesRange(t *testing.T) {
	s := NewLogStore()
	if err := s.Append(ents(3, 4, 5, 6)); err != nil {
		t.Fatal(err)
	}
	e, err := s.Entries(2, 5, ^uint64(0))
	if err != nil {
		t.Fatal(err)
	}
	if len(e) != 3 {
		t.Fatalf("len(Entries) = %d; want 3", len(e))
	}
	for i, want := range []uint64{4, 5, 6} {
		if e[i].Term != want || e[i].Index != uint64(i+2) {
			t.Fatalf("entry %d = %+v; want term %d index %d", i, e[i], want, i+2)
		}
	}
	all, err := s.Entries(1, 5, ^uint64(0))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"v1", "v2", "v3", "v4"} {
		if string(all[i].Data) != want {
			t.Fatalf("entry %d payload = %q; want %q (the payload must survive an append)", i+1, all[i].Data, want)
		}
	}
	if err := s.Compact(2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Entries(1, 3, ^uint64(0)); !errors.Is(err, ErrCompacted) {
		t.Fatalf("Entries(1,3) after compact error = %v; want ErrCompacted", err)
	}
}

func TestEntriesRespectsMaxSize(t *testing.T) {
	s := NewLogStore()
	if err := s.Append(ents(1, 1, 1, 1)); err != nil {
		t.Fatal(err)
	}
	e, err := s.Entries(1, 5, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(e) < 1 {
		t.Fatalf("len(Entries with maxSize=1) = %d; want at least 1", len(e))
	}
	if len(e) >= 4 {
		t.Fatalf("len(Entries with maxSize=1) = %d; want fewer than 4 (maxSize must limit the result)", len(e))
	}
}

func TestEntriesDoNotAliasLaterWrites(t *testing.T) {
	s := NewLogStore()
	if err := s.Append(ents(1, 1, 1, 1)); err != nil {
		t.Fatal(err)
	}
	first, err := s.Entries(1, 5, ^uint64(0))
	if err != nil {
		t.Fatal(err)
	}
	before := fmt.Sprintf("%v", first)
	// A conflicting append replaces the tail of the log.
	if err := s.Append([]pb.Entry{{Term: 2, Index: 3, Data: []byte("conflicting")}}); err != nil {
		t.Fatal(err)
	}
	after := fmt.Sprintf("%v", first)
	if before != after {
		t.Fatalf("previously returned entries changed after a conflicting append:\n before %s\n after  %s", before, after)
	}
}

func TestConflictingAppendTruncates(t *testing.T) {
	s := NewLogStore()
	if err := s.Append(ents(1, 1, 1, 1)); err != nil {
		t.Fatal(err)
	}
	if err := s.Append([]pb.Entry{{Term: 2, Index: 2, Data: []byte("x")}}); err != nil {
		t.Fatal(err)
	}
	if li, _ := s.LastIndex(); li != 2 {
		t.Fatalf("LastIndex after conflicting append = %d; want 2", li)
	}
	got, err := s.Term(2)
	if err != nil || got != 2 {
		t.Fatalf("Term(2) = %d, %v; want 2", got, err)
	}
}

func TestCompactAdvancesFirstIndex(t *testing.T) {
	s := NewLogStore()
	if err := s.Append(ents(1, 1, 1, 1, 1)); err != nil {
		t.Fatal(err)
	}
	if err := s.Compact(3); err != nil {
		t.Fatal(err)
	}
	if fi, _ := s.FirstIndex(); fi != 4 {
		t.Fatalf("FirstIndex after Compact(3) = %d; want 4", fi)
	}
	if err := s.Compact(2); !errors.Is(err, ErrCompacted) {
		t.Fatalf("Compact(2) error = %v; want ErrCompacted", err)
	}
}

func TestSnapshotLifecycle(t *testing.T) {
	s := NewLogStore()
	if err := s.Append(ents(3, 4, 5)); err != nil {
		t.Fatal(err)
	}
	cs := &pb.ConfState{Voters: []uint64{1, 2, 3}}
	snap, err := s.CreateSnapshot(2, cs, []byte("state"))
	if err != nil {
		t.Fatal(err)
	}
	if snap.Metadata.Index != 2 || snap.Metadata.Term != 4 {
		t.Fatalf("snapshot metadata = %+v; want index 2 term 4", snap.Metadata)
	}
	if _, err := s.CreateSnapshot(1, cs, nil); !errors.Is(err, ErrSnapOutOfDate) {
		t.Fatalf("CreateSnapshot(1) error = %v; want ErrSnapOutOfDate", err)
	}
	got, err := s.Snapshot()
	if err != nil || string(got.Data) != "state" {
		t.Fatalf("Snapshot() = %q, %v; want \"state\"", got.Data, err)
	}
}

func TestApplySnapshotResetsLog(t *testing.T) {
	s := NewLogStore()
	if err := s.Append(ents(1, 1, 1)); err != nil {
		t.Fatal(err)
	}
	snap := pb.Snapshot{Metadata: pb.SnapshotMetadata{Index: 10, Term: 2, ConfState: pb.ConfState{Voters: []uint64{1}}}}
	if err := s.ApplySnapshot(snap); err != nil {
		t.Fatal(err)
	}
	if li, _ := s.LastIndex(); li != 10 {
		t.Fatalf("LastIndex after ApplySnapshot = %d; want 10", li)
	}
	if fi, _ := s.FirstIndex(); fi != 11 {
		t.Fatalf("FirstIndex after ApplySnapshot = %d; want 11", fi)
	}
}

func TestConcurrentAppendAndRead(t *testing.T) {
	// The raft Storage contract requires appends in index order, so a single
	// writer appends while other goroutines read concurrently.
	s := NewLogStore()
	const total = 2000
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for r := 0; r < 3; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				li, _ := s.LastIndex()
				if li == 0 {
					continue
				}
				_, _ = s.Term(li)
				_, _ = s.Entries(1, li+1, ^uint64(0))
			}
		}()
	}
	for i := 1; i <= total; i++ {
		if err := s.Append([]pb.Entry{{Term: 1, Index: uint64(i), Data: []byte("c")}}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	close(stop)
	wg.Wait()
	if li, _ := s.LastIndex(); li != total {
		t.Fatalf("LastIndex = %d; want %d", li, total)
	}
}

func TestInitialStateHardStateAndConfState(t *testing.T) {
	s := NewLogStore()
	hs, cs, err := s.InitialState()
	if err != nil {
		t.Fatal(err)
	}
	if hs.Term != 0 || hs.Vote != 0 || hs.Commit != 0 || len(cs.Voters) != 0 {
		t.Fatalf("InitialState of a fresh store = %+v, %+v; want zero values", hs, cs)
	}
	if err := s.SetHardState(pb.HardState{Term: 3, Vote: 2, Commit: 7}); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(ents(1, 1, 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSnapshot(2, &pb.ConfState{Voters: []uint64{1, 2, 3}}, []byte("d")); err != nil {
		t.Fatal(err)
	}
	hs, cs, err = s.InitialState()
	if err != nil {
		t.Fatal(err)
	}
	if hs.Term != 3 || hs.Vote != 2 || hs.Commit != 7 {
		t.Fatalf("HardState after SetHardState = %+v; want term 3 vote 2 commit 7", hs)
	}
	if len(cs.Voters) != 3 {
		t.Fatalf("ConfState voters after CreateSnapshot = %v; want 3 voters", cs.Voters)
	}
}

func TestAppendEmptyAndBeforeFirstNoOp(t *testing.T) {
	s := NewLogStore()
	if err := s.Append(ents(1, 1, 1)); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(nil); err != nil {
		t.Fatalf("Append(nil) = %v; want nil", err)
	}
	if li, _ := s.LastIndex(); li != 3 {
		t.Fatalf("LastIndex after empty append = %d; want 3", li)
	}
	if err := s.Compact(2); err != nil {
		t.Fatal(err)
	}
	if err := s.Append([]pb.Entry{{Term: 9, Index: 1, Data: []byte("old")}}); err != nil {
		t.Fatalf("Append of already compacted entry = %v; want nil", err)
	}
	if li, _ := s.LastIndex(); li != 3 {
		t.Fatalf("LastIndex after appending compacted entries = %d; want 3", li)
	}
	if term, err := s.Term(3); err != nil || term != 1 {
		t.Fatalf("Term(3) after ignored append = %d, %v; want 1, nil", term, err)
	}
}

func TestApplySnapshotOutOfDate(t *testing.T) {
	s := NewLogStore()
	if err := s.ApplySnapshot(pb.Snapshot{Metadata: pb.SnapshotMetadata{Index: 10, Term: 2}}); err != nil {
		t.Fatal(err)
	}
	old := pb.Snapshot{Metadata: pb.SnapshotMetadata{Index: 9, Term: 2}}
	if err := s.ApplySnapshot(old); !errors.Is(err, ErrSnapOutOfDate) {
		t.Fatalf("ApplySnapshot of an older snapshot = %v; want ErrSnapOutOfDate", err)
	}
}

func TestOutOfBoundPanics(t *testing.T) {
	s := NewLogStore()
	if err := s.Append(ents(1, 1, 1)); err != nil {
		t.Fatal(err)
	}
	mustPanic := func(name string, f func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("%s: expected a panic", name)
			}
		}()
		f()
	}
	mustPanic("CreateSnapshot beyond last index", func() { _, _ = s.CreateSnapshot(99, nil, nil) })
	mustPanic("Compact beyond last index", func() { _ = s.Compact(99) })
	mustPanic("Entries hi beyond last index", func() { _, _ = s.Entries(1, 99, ^uint64(0)) })
}

func TestGrowthAndCompactionCycle(t *testing.T) {
	s := NewLogStore()
	idx := uint64(0)
	for b := 0; b < 10; b++ {
		batch := make([]pb.Entry, 0, 50)
		for i := 0; i < 50; i++ {
			idx++
			batch = append(batch, pb.Entry{Term: idx/100 + 1, Index: idx, Data: []byte(fmt.Sprintf("p%d", idx))})
		}
		if err := s.Append(batch); err != nil {
			t.Fatalf("batch %d: %v", b, err)
		}
	}
	if li, _ := s.LastIndex(); li != 500 {
		t.Fatalf("LastIndex = %d; want 500", li)
	}
	if err := s.Compact(200); err != nil {
		t.Fatal(err)
	}
	if fi, _ := s.FirstIndex(); fi != 201 {
		t.Fatalf("FirstIndex after Compact(200) = %d; want 201", fi)
	}
	e, err := s.Entries(201, 205, ^uint64(0))
	if err != nil {
		t.Fatal(err)
	}
	for i := range e {
		wantIdx := uint64(201 + i)
		if e[i].Index != wantIdx || e[i].Term != wantIdx/100+1 {
			t.Fatalf("entry at %d = %+v; want index %d term %d", wantIdx, e[i], wantIdx, wantIdx/100+1)
		}
	}
	if _, err := s.Entries(200, 205, ^uint64(0)); !errors.Is(err, ErrCompacted) {
		t.Fatalf("Entries(200,205) error = %v; want ErrCompacted", err)
	}
	tail := make([]pb.Entry, 0, 10)
	for i := 0; i < 10; i++ {
		idx++
		tail = append(tail, pb.Entry{Term: 9, Index: idx, Data: []byte("tail")})
	}
	if err := s.Append(tail); err != nil {
		t.Fatal(err)
	}
	if li, _ := s.LastIndex(); li != 510 {
		t.Fatalf("LastIndex after tail = %d; want 510", li)
	}
	if term, err := s.Term(510); err != nil || term != 9 {
		t.Fatalf("Term(510) = %d, %v; want 9, nil", term, err)
	}
	if term, err := s.Term(250); err != nil || term != 3 {
		t.Fatalf("Term(250) = %d, %v; want 3, nil", term, err)
	}
}

func TestEntriesEmptyRange(t *testing.T) {
	s := NewLogStore()
	if err := s.Append(ents(1, 1, 1)); err != nil {
		t.Fatal(err)
	}
	e, err := s.Entries(2, 2, ^uint64(0))
	if err != nil || len(e) != 0 {
		t.Fatalf("Entries(2,2) = %v, %v; want empty, nil", e, err)
	}
}
