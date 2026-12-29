// Command bench runs the deterministic workload suite used to measure the
// raftperf log store and to compare a candidate against the fixed thresholds.
//
// Usage (from environment/workspace):
//
//	go run ./bench            # human readable
//	go run ./bench -json      # one JSON line
//
// Every workload is deterministic: fixed seeds, no wall-clock dependence
// beyond the reported durations, and a checksum that pins the observed
// semantics so a wrong implementation cannot silently pass.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"runtime"
	"time"

	pb "go.etcd.io/raft/v3/raftpb"
	"raftperf/store"
)

// Metric is one measured workload.
type Metric struct {
	Workload  string  `json:"workload"`
	NsPerOp   float64 `json:"ns_per_op"`
	TotalNs   int64   `json:"total_ns"`
	Ops       int     `json:"ops"`
	Checksum  int64   `json:"checksum"`
	AllocedKB int64   `json:"alloc_kb"`
}

const payloadSize = 64

func payload(i int) []byte {
	b := make([]byte, payloadSize)
	for j := range b {
		b[j] = byte(i*31 + j)
	}
	return b
}

// wAppendSeq appends n single-entry batches one at a time. The baseline
// copies the whole log on every call, so this is the dominant cost.
func wAppendSeq(n int) Metric {
	s := store.NewLogStore()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	for i := 1; i <= n; i++ {
		_ = s.Append([]pb.Entry{{Term: 1, Index: uint64(i), Data: payload(i)}})
	}
	el := time.Since(start)
	runtime.ReadMemStats(&after)
	li, _ := s.LastIndex()
	return Metric{"append_seq", float64(el.Nanoseconds()) / float64(n), el.Nanoseconds(), n, int64(li), int64((after.TotalAlloc - before.TotalAlloc) / 1024)}
}

// wAppendBatch appends n entries in batches of size batch.
func wAppendBatch(n, batch int) Metric {
	s := store.NewLogStore()
	start := time.Now()
	idx := 0
	for idx < n {
		m := batch
		if idx+m > n {
			m = n - idx
		}
		ents := make([]pb.Entry, 0, m)
		for i := 0; i < m; i++ {
			idx++
			ents = append(ents, pb.Entry{Term: 1, Index: uint64(idx), Data: payload(idx)})
		}
		_ = s.Append(ents)
	}
	el := time.Since(start)
	li, _ := s.LastIndex()
	return Metric{"append_batch", float64(el.Nanoseconds()) / float64(n), el.Nanoseconds(), n, int64(li), 0}
}

// wTermScan probes random indexes. The baseline scans the whole log.
func wTermScan(n, probes int) Metric {
	s := store.NewLogStore()
	ents := make([]pb.Entry, 0, n)
	for i := 1; i <= n; i++ {
		ents = append(ents, pb.Entry{Term: 1, Index: uint64(i), Data: payload(i)})
	}
	_ = s.Append(ents)
	r := rand.New(rand.NewSource(23262))
	var sum int64
	start := time.Now()
	for i := 0; i < probes; i++ {
		idx := uint64(r.Intn(n) + 1)
		t, err := s.Term(idx)
		if err != nil {
			panic(err)
		}
		sum += int64(t)
	}
	el := time.Since(start)
	return Metric{"term_scan", float64(el.Nanoseconds()) / float64(probes), el.Nanoseconds(), probes, sum, 0}
}

// wEntriesRead reads 100-entry windows. The baseline deep-copies every
// entry on every call.
func wEntriesRead(n, calls int) Metric {
	s := store.NewLogStore()
	ents := make([]pb.Entry, 0, n)
	for i := 1; i <= n; i++ {
		ents = append(ents, pb.Entry{Term: 1, Index: uint64(i), Data: payload(i)})
	}
	_ = s.Append(ents)
	r := rand.New(rand.NewSource(23262))
	var sum int64
	start := time.Now()
	for i := 0; i < calls; i++ {
		lo := uint64(r.Intn(n-200) + 2)
		hi := lo + 100
		e, err := s.Entries(lo, hi, ^uint64(0))
		if err != nil {
			panic(err)
		}
		sum += int64(len(e))
	}
	el := time.Since(start)
	return Metric{"entries_read", float64(el.Nanoseconds()) / float64(calls), el.Nanoseconds(), calls, sum, 0}
}

// wCompactChurn repeatedly snapshots and compacts a growing log. The
// baseline copies the whole remaining log on every compaction.
func wCompactChurn(n, steps int) Metric {
	s := store.NewLogStore()
	ents := make([]pb.Entry, 0, n)
	for i := 1; i <= n; i++ {
		ents = append(ents, pb.Entry{Term: 1, Index: uint64(i), Data: payload(i)})
	}
	_ = s.Append(ents)
	delta := n / steps
	var sum int64
	start := time.Now()
	for i := 1; i <= steps; i++ {
		ci := uint64(i * delta)
		if _, err := s.CreateSnapshot(ci, nil, nil); err != nil {
			panic(err)
		}
		if err := s.Compact(ci); err != nil {
			panic(err)
		}
		fi, _ := s.FirstIndex()
		sum += int64(fi)
	}
	el := time.Since(start)
	return Metric{"compact_churn", float64(el.Nanoseconds()) / float64(steps), el.Nanoseconds(), steps, sum, 0}
}

func main() {
	jsonOut := flag.Bool("json", false, "compact json output")
	flag.Parse()
	out := []Metric{
		wAppendSeq(20000),
		wAppendBatch(200000, 64),
		wTermScan(20000, 200000),
		wEntriesRead(20000, 20000),
		wCompactChurn(40000, 800),
	}
	if *jsonOut {
		b, _ := json.Marshal(out)
		fmt.Println(string(b))
		return
	}
	fmt.Printf("go=%s cpus=%d\n", runtime.Version(), runtime.NumCPU())
	for _, m := range out {
		fmt.Printf("%-14s ns_per_op=%12.1f total_ms=%6d ops=%d checksum=%d alloc_kb=%d\n",
			m.Workload, m.NsPerOp, m.TotalNs/1000000, m.Ops, m.Checksum, m.AllocedKB)
	}
}
