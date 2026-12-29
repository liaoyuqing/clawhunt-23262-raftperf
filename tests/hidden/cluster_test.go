// Package hidden holds the black-box integration tests for the raftperf
// exercise. The tests drive a real three-node Raft cluster whose log storage
// is the candidate implementation, so a candidate that breaks the consensus
// safety properties fails here even when the store looks fast.
package hidden

import (
	"fmt"
	"sort"
	"testing"

	"go.etcd.io/raft/v3"
	pb "go.etcd.io/raft/v3/raftpb"
	"raftperf/store"
)

// cluster is a deterministic in-process Raft cluster.
type cluster struct {
	t     *testing.T
	ids   []uint64
	nodes []*clusterNode
	queue []envelope
	now   int
}

type clusterNode struct {
	id  uint64
	rn  *raft.RawNode
	st  *store.LogStore
	log []pb.Entry
}

type envelope struct {
	to  uint64
	msg pb.Message
	due int
}

func newCluster(t *testing.T, ids []uint64) *cluster {
	t.Helper()
	c := &cluster{t: t, ids: ids}
	peers := make([]raft.Peer, 0, len(ids))
	for _, id := range ids {
		peers = append(peers, raft.Peer{ID: id})
	}
	for _, id := range ids {
		st := store.NewLogStore()
		cfg := &raft.Config{
			ID:              id,
			ElectionTick:    10,
			HeartbeatTick:   1,
			Storage:         st,
			MaxSizePerMsg:   1 << 20,
			MaxInflightMsgs: 256,
		}
		rn, err := raft.NewRawNode(cfg)
		if err != nil {
			t.Fatalf("new raw node %d: %v", id, err)
		}
		if err := rn.Bootstrap(peers); err != nil {
			t.Fatalf("bootstrap %d: %v", id, err)
		}
		c.nodes = append(c.nodes, &clusterNode{id: id, rn: rn, st: st})
	}
	return c
}

// step advances the cluster by one logical tick.
func (c *cluster) step() int {
	c.now++
	for _, n := range c.nodes {
		n.rn.Tick()
	}
	sort.SliceStable(c.queue, func(i, j int) bool { return c.queue[i].due < c.queue[j].due })
	for len(c.queue) > 0 && c.queue[0].due <= c.now {
		e := c.queue[0]
		c.queue = c.queue[1:]
		if n := c.node(e.to); n != nil {
			_ = n.rn.Step(e.msg)
		}
	}
	committed := 0
	for _, n := range c.nodes {
		committed += c.drain(n)
	}
	return committed
}

func (c *cluster) node(id uint64) *clusterNode {
	for _, n := range c.nodes {
		if n.id == id {
			return n
		}
	}
	return nil
}

// drain consumes the Ready loop of one node.
func (c *cluster) drain(n *clusterNode) int {
	committed := 0
	for n.rn.HasReady() {
		rd := n.rn.Ready()
		if len(rd.Entries) > 0 {
			if err := n.st.Append(rd.Entries); err != nil {
				c.t.Fatalf("append to %d: %v", n.id, err)
			}
		}
		if !raft.IsEmptyHardState(rd.HardState) {
			if err := n.st.SetHardState(rd.HardState); err != nil {
				c.t.Fatalf("set hard state %d: %v", n.id, err)
			}
		}
		if !raft.IsEmptySnap(rd.Snapshot) {
			if err := n.st.ApplySnapshot(rd.Snapshot); err != nil {
				c.t.Fatalf("apply snapshot %d: %v", n.id, err)
			}
		}
		for _, e := range rd.CommittedEntries {
			n.log = append(n.log, e)
			committed++
			if e.Type == pb.EntryConfChange {
				var cc pb.ConfChange
				if err := cc.Unmarshal(e.Data); err != nil {
					c.t.Fatalf("unmarshal conf change: %v", err)
				}
				n.rn.ApplyConfChange(cc)
			}
		}
		for _, m := range rd.Messages {
			c.queue = append(c.queue, envelope{to: m.To, msg: m, due: c.now + 1})
		}
		n.rn.Advance(rd)
	}
	return committed
}

// elect campaigns node 1 and runs the cluster until a leader appears.
func (c *cluster) elect() uint64 {
	c.t.Helper()
	if err := c.nodes[0].rn.Campaign(); err != nil {
		c.t.Fatalf("campaign: %v", err)
	}
	for i := 0; i < 200; i++ {
		c.step()
		for _, n := range c.nodes {
			if n.rn.Status().RaftState == raft.StateLeader {
				return n.id
			}
		}
	}
	c.t.Fatal("no leader elected")
	return 0
}

// propose submits one command from the leader and waits until it is committed
// on the leader and on every follower.
func (c *cluster) propose(leader uint64, payload []byte, expected int) {
	c.t.Helper()
	ln := c.node(leader)
	if err := ln.rn.Propose(payload); err != nil {
		c.t.Fatalf("propose: %v", err)
	}
	for i := 0; i < 500; i++ {
		c.step()
		ok := true
		for _, n := range c.nodes {
			if len(n.log) < expected {
				ok = false
			}
		}
		if ok {
			return
		}
	}
	c.t.Fatalf("entry %d was not committed everywhere", expected)
}

// TestClusterCommitsIdenticalLog checks the log matching property: after a
// successful election every node must hold the same committed prefix.
func TestClusterCommitsIdenticalLog(t *testing.T) {
	c := newCluster(t, []uint64{1, 2, 3})
	leader := c.elect()
	for i := 0; i < 50; i++ {
		c.propose(leader, []byte(fmt.Sprintf("cmd-%d", i)), 4+i)
	}
	base := c.nodes[0].log
	for _, n := range c.nodes {
		if len(n.log) != len(base) {
			t.Fatalf("node %d committed %d entries, node 1 committed %d", n.id, len(n.log), len(base))
		}
		for i := range base {
			if n.log[i].Term != base[i].Term || n.log[i].Index != base[i].Index ||
				string(n.log[i].Data) != string(base[i].Data) {
				t.Fatalf("node %d entry %d = %+v, node 1 = %+v", n.id, i, n.log[i], base[i])
			}
		}
	}
}

// TestStoreAgreesWithClusterLog checks that the entries the store returns are
// the entries the cluster committed.
func TestStoreAgreesWithClusterLog(t *testing.T) {
	c := newCluster(t, []uint64{1, 2, 3})
	leader := c.elect()
	for i := 0; i < 20; i++ {
		c.propose(leader, []byte(fmt.Sprintf("v%d", i)), 4+i)
	}
	n := c.nodes[0]
	for _, e := range n.log {
		term, err := n.st.Term(e.Index)
		if err != nil {
			t.Fatalf("term %d: %v", e.Index, err)
		}
		if term != e.Term {
			t.Fatalf("term %d = %d; want %d", e.Index, term, e.Term)
		}
	}
	li, _ := n.st.LastIndex()
	if li < uint64(len(n.log)) {
		t.Fatalf("store LastIndex = %d; want at least %d", li, len(n.log))
	}
}

// TestCompactionKeepsClusterReadable compacts the leader log and checks that
// the cluster keeps working and the compacted range reports ErrCompacted.
func TestCompactionKeepsClusterReadable(t *testing.T) {
	c := newCluster(t, []uint64{1, 2, 3})
	leader := c.elect()
	for i := 0; i < 20; i++ {
		c.propose(leader, []byte(fmt.Sprintf("v%d", i)), 4+i)
	}
	n := c.node(leader)
	li, _ := n.st.LastIndex()
	cut := li - 5
	if _, err := n.st.CreateSnapshot(cut, nil, []byte("state")); err != nil {
		t.Fatalf("create snapshot: %v", err)
	}
	if err := n.st.Compact(cut); err != nil {
		t.Fatalf("compact: %v", err)
	}
	if _, err := n.st.Term(cut - 1); err == nil {
		t.Fatalf("Term(%d) after compaction = nil error; want ErrCompacted", cut-1)
	}
	for i := 0; i < 5; i++ {
		c.propose(leader, []byte(fmt.Sprintf("post-%d", i)), 24+i)
	}
}
