package sysmem

import (
	"slices"
	"testing"
)

func TestCollectProcessTree(t *testing.T) {
	parentOf := map[uint32]uint32{
		100: 1,   // root
		200: 100, // direct child 1
		201: 100, // direct child 2
		300: 200, // grandchild
		301: 300, // great-grandchild
		999: 1,   // sibling / unrelated
		888: 999, // unrelated child
	}

	got := CollectProcessTree(100, parentOf)
	slices.Sort(got)
	want := []uint32{100, 200, 201, 300, 301}
	if !slices.Equal(got, want) {
		t.Fatalf("CollectProcessTree mismatch: got %v want %v", got, want)
	}

	// Cycle guard
	cyclic := map[uint32]uint32{
		10: 20,
		20: 10,
		30: 20,
	}
	gotCyclic := CollectProcessTree(10, cyclic)
	slices.Sort(gotCyclic)
	wantCyclic := []uint32{10, 20, 30}
	if !slices.Equal(gotCyclic, wantCyclic) {
		t.Fatalf("CollectProcessTree cycle mismatch: got %v want %v", gotCyclic, wantCyclic)
	}
}

func TestSampleProcessTreeMemory(t *testing.T) {
	u := SampleProcessTreeMemory()
	if u.TotalBytes == 0 {
		t.Fatalf("expected TotalBytes > 0, got %+v", u)
	}
	if u.AppBytes == 0 {
		t.Fatalf("expected AppBytes > 0, got %+v", u)
	}
	if u.ProcessCount < 1 {
		t.Fatalf("expected ProcessCount >= 1, got %+v", u)
	}
	if u.TotalBytes != u.AppBytes+u.WebViewBytes {
		t.Fatalf("expected TotalBytes == AppBytes + WebViewBytes, got %+v", u)
	}
}
