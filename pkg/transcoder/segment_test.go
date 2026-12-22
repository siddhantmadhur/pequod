package transcoder

import (
	"testing"
)

func TestNewSegment(t *testing.T) {
	initialSegment := NewSegment(0, 100)

	if err := initialSegment.AddNewSegment(30); err != nil {
		t.Fatalf("unexpected error adding segment 30: %v", err)
	}

	if err := initialSegment.AddNewSegment(13); err != nil {
		t.Fatalf("unexpected error adding segment 13: %v", err)
	}

	cur := initialSegment
	idx := 0
	expected := []int64{0, 12, 13, 29, 30, 100}
	for cur != nil {
		if cur.StartSegment != expected[idx] || cur.EndSegment != expected[idx+1] {
			t.Fatalf("Expected: [%d, %d], got: [%d, %d]", expected[idx], expected[idx+1], cur.StartSegment, cur.EndSegment)
		}
		idx += 2
		cur = cur.NextSegment
	}
	if idx != len(expected) {
		t.Fatalf("expected %d bounds, consumed %d", len(expected), idx)
	}
}

func TestSegmentOutOfBounds(t *testing.T) {
	s := NewSegment(0, 10)
	if err := s.AddNewSegment(11); err == nil {
		t.Fatal("expected error for out-of-range segment")
	}
	if got := s.GetCurrentSegment(-1); got != nil {
		t.Fatalf("expected nil for negative segment, got %+v", got)
	}
}
