#!/usr/bin/env python3
"""Generate the broken variants of the store package.

Every mutant is the reference implementation with one small, targeted change.
A mutant must be detected either by the hidden tests (semantic mutants) or by
the performance thresholds (performance mutants); tools/run_mutants.py records
which detector fired.

Usage: python3 tools/make_mutants.py
"""
from __future__ import annotations

import json
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
TASK = HERE.parent
BASE = TASK / "solution" / "files" / "store_optimized.go"
OUT = TASK / "mutants"

# (id, name, description, detector, old snippet, new snippet)
MUTATIONS = [
    (
        "M01",
        "naive_full_copy_append",
        "Append copies the whole extant log on every call.",
        "performance",
        """	if offset == s.count {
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
	}""",
        """	if offset == s.count {
		newCount := s.count + len(entries)
		nb := make([]pb.Entry, newCount, newCount)
		copy(nb, s.buf[s.start:s.start+s.count])
		copy(nb[s.count:], entries)
		nt := make([]uint64, newCount, newCount)
		copy(nt, s.terms[s.start:s.start+s.count])
		for i := range entries {
			nt[s.count+i] = entries[i].Term
		}
		s.buf = nb
		s.terms = nt
		s.start = 0
		s.count = newCount
		return nil
	}""",
    ),
    (
        "M02",
        "linear_term_scan",
        "Term scans the whole log linearly instead of using the term index.",
        "performance",
        """	off := s.start + int(i-base)
	if off >= s.live() {
		return 0, ErrUnavailable
	}
	return s.terms[off], nil""",
        """	for j := 0; j < s.count; j++ {
		if s.buf[s.start+j].Index == i {
			return s.buf[s.start+j].Term, nil
		}
	}
	return 0, ErrUnavailable""",
    ),
    (
        "M03",
        "deep_copy_entries",
        "Entries deep-copies every returned entry.",
        "performance",
        """	out := s.buf[from:to]
	if maxSize == ^uint64(0) {
		return out[:len(out):len(out)], nil
	}""",
        """	out := make([]pb.Entry, 0, to-from)
	for j := from; j < to; j++ {
		e := s.buf[j]
		e.Data = append([]byte(nil), e.Data...)
		out = append(out, e)
	}
	if maxSize == ^uint64(0) {
		return out, nil
	}""",
    ),
    (
        "M04",
        "no_max_size_limit",
        "Entries ignores maxSize and always returns the whole range.",
        "semantic",
        """	var total uint64
	limit := len(out)
	for i := range out {
		total += uint64(len(out[i].Data)) + 16
		if total > maxSize && i > 0 {
			limit = i
			break
		}
	}
	return out[:limit:limit], nil""",
        """	return out, nil""",
    ),
    (
                        "M05",
        "compact_noop",
        "Compact does not advance the compaction boundary.",
        "semantic",
        """	off := s.start + int(compactIndex-base)
	term := s.terms[off]
	drop := int(compactIndex - base)
	s.start += drop
	s.count -= drop""",
        """	off := s.start + int(compactIndex-base)
	term := s.terms[off]
	drop := int(compactIndex - base)
	_ = off
	_ = term
	_ = drop
	s.start += 0
	s.count += 0""",
    ),
    (
"M06",
        "term_off_by_one",
        "Term returns the term of the previous index.",
        "semantic",
        """	off := s.start + int(i-base)
	if off >= s.live() {
		return 0, ErrUnavailable
	}
	return s.terms[off], nil""",
        """	off := s.start + int(i-base) - 1
	if off < s.start || off >= s.live() {
		return 0, ErrUnavailable
	}
	return s.terms[off], nil""",
    ),
    (
        "M07",
        "snapshot_term_wrong",
        "CreateSnapshot records the term of the boundary entry instead of the snapshot index.",
        "semantic",
        """	s.snapshot.Metadata.Index = i
	s.snapshot.Metadata.Term = s.terms[off]""",
        """	s.snapshot.Metadata.Index = i
	s.snapshot.Metadata.Term = s.terms[s.start]""",
    ),
    (
                                        "M08",
        "drop_payload",
        "Append drops the payload of the appended entry.",
        "semantic",
        """		copy(s.buf[s.start+s.count:], entries)""",
        """		copy(s.buf[s.start+s.count:], entries)
		s.buf[s.start+s.count].Data = nil""",
    ),
    (
"M09",
        "lastindex_off_by_one",
        "LastIndex reports one less than the real last index.",
        "semantic",
        """func (s *LogStore) lastIndexLocked() uint64 { return s.boundary() + uint64(s.count) - 1 }""",
        """func (s *LogStore) lastIndexLocked() uint64 { return s.boundary() + uint64(s.count) - 2 }""",
    ),
    (
        "M10",
        "entries_ignores_compact",
        "Entries returns entries below the compaction boundary instead of ErrCompacted.",
        "semantic",
        """	base := s.boundary()
	if lo <= base {
		return nil, ErrCompacted
	}
	if hi > s.lastIndexLocked()+1 {""",
        """	base := s.boundary()
	if hi > s.lastIndexLocked()+1 {""",
    ),
    (
        "M11",
        "alias_after_conflict",
        "A conflicting append overwrites entries that were already handed out to a caller.",
        "semantic",
        """	newCount := offset + len(entries)
	nb := make([]pb.Entry, newCount, 2*newCount+64)
	copy(nb, s.buf[s.start:s.start+offset])
	copy(nb[offset:], entries)""",
        """	newCount := offset + len(entries)
	nb := s.buf[:newCount]
	copy(nb[offset:], entries)""",
    ),
    (
        "M12",
        "snapshot_no_data",
        "CreateSnapshot discards the snapshot payload.",
        "semantic",
        """	s.snapshot.Data = data
	return s.snapshot, nil""",
        """	return s.snapshot, nil""",
    ),
]


def main() -> int:
    base = BASE.read_text()
    OUT.mkdir(parents=True, exist_ok=True)
    manifest = []
    for mid, name, desc, detector, old, new in MUTATIONS:
        if old not in base:
            print("mutation %s: base snippet not found" % mid, file=sys.stderr)
            return 1
        text = base.replace(old, new, 1)
        if text == base:
            print("mutation %s: replacement did not apply" % mid, file=sys.stderr)
            return 1
        fname = "%s_%s.go" % (mid.lower(), name)
        (OUT / fname).write_bytes(text.encode("utf-8"))
        manifest.append(
            {
                "id": mid,
                "name": name,
                "description": desc,
                "detector": detector,
                "file": "mutants/" + fname,
            }
        )
    (OUT / "mutants.json").write_bytes((json.dumps(manifest, indent=2) + "\n").encode("utf-8"))
    print("MUTANTS_GENERATED count=%d" % len(manifest))
    return 0


if __name__ == "__main__":
    sys.exit(main())
