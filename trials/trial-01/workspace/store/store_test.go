package store

import "testing"

// TestEmptyStore is a smoke test for the candidate-visible package.
func TestEmptyStore(t *testing.T) {
	s := NewLogStore()
	if _, err := s.LastIndex(); err != nil {
		t.Fatal(err)
	}
}
