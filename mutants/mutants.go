// Package mutants holds deliberately broken variants of the candidate-editable
// store package. Each variant is applied on top of the baseline (or the
// reference) implementation and must be caught by the hidden contract tests.
package mutants

// Mutant describes one broken implementation.
type Mutant struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// File is the workspace-relative path of the store implementation that
	// the variant replaces.
	File string `json:"file"`
}

// All lists every mutant of the exercise.
var All = []Mutant{
	{ID: "M01", Name: "naive_full_copy_append", Description: "Append copies the whole extant log on every call (the unoptimized baseline shape).", File: "m01_full_copy_append.go"},
	{ID: "M02", Name: "linear_term_scan", Description: "Term scans the whole log linearly instead of indexing.", File: "m02_linear_term_scan.go"},
	{ID: "M03", Name: "deep_copy_entries", Description: "Entries deep-copies every returned entry, defeating the zero-copy contract.", File: "m03_deep_copy_entries.go"},
	{ID: "M04", Name: "no_max_size_limit", Description: "Entries ignores maxSize and always returns the full range.", File: "m04_no_max_size.go"},
	{ID: "M05", Name: "compact_keeps_compacted_entries", Description: "Compact does not advance the boundary, so compacted entries stay readable.", File: "m05_compact_noop.go"},
	{ID: "M06", Name: "term_off_by_one", Description: "Term returns the term of the previous index.", File: "m06_term_off_by_one.go"},
	{ID: "M07", Name: "snapshot_term_wrong", Description: "CreateSnapshot records the term of the snapshot boundary instead of the snapshot index.", File: "m07_snapshot_term.go"},
	{ID: "M08", Name: "append_drops_payload", Description: "Append drops the entry payload, so the data does not survive.", File: "m08_drop_payload.go"},
	{ID: "M09", Name: "lastindex_off_by_one", Description: "LastIndex reports one less than the real last index.", File: "m09_lastindex_off_by_one.go"},
	{ID: "M10", Name: "entries_ignores_compaction", Description: "Entries returns entries below the compaction boundary instead of ErrCompacted.", File: "m10_entries_ignores_compact.go"},
	{ID: "M11", Name: "alias_after_conflict", Description: "A conflicting append overwrites entries that were already handed out to a caller.", File: "m11_alias_after_conflict.go"},
	{ID: "M12", Name: "snapshot_data_dropped", Description: "CreateSnapshot discards the snapshot payload.", File: "m12_snapshot_no_data.go"},
}
