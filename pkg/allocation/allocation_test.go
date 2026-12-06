package allocation

import (
	"path/filepath"
	"testing"
)

func TestAC002_SnapshotScopedHolderIdentity(t *testing.T) {
	a := HolderID{Registry: "ripencc", SnapshotID: "rir-2026-12-05", OpaqueID: "abc-123"}
	b := HolderID{Registry: "ripencc", SnapshotID: "rir-2026-12-06", OpaqueID: "abc-123"}
	c := HolderID{Registry: "ripencc", SnapshotID: "rir-2026-12-05", OpaqueID: "abc-123"}
	empty1 := HolderID{Registry: "lacnic", SnapshotID: "rir-2026-12-05", OpaqueID: ""}
	empty2 := HolderID{Registry: "lacnic", SnapshotID: "rir-2026-12-05", OpaqueID: "   "}

	if a.String() != "ripencc:rir-2026-12-05:abc-123" {
		t.Fatalf("unexpected composite HolderID: %q", a.String())
	}
	if a.Equal(b) {
		t.Fatal("AC-002 violation: identical opaque-id across different snapshots must never compare equal")
	}
	if !a.Equal(c) {
		t.Fatal("same registry, snapshot, and opaque-id must compare equal")
	}
	if empty1.Equal(empty2) || !empty1.IsEmpty() || !empty2.IsEmpty() {
		t.Fatal("AC-002 / A-02 violation: empty opaque-ids must never compare equal")
	}

	recs, err := ReadFile(filepath.Join("..", "..", "testdata", "prev_snapshot.txt"), "rir-2026-12-05")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	grouped, ungrouped := GroupByHolder(recs)
	if len(ungrouped) != 2 {
		t.Fatalf("expected 2 ungrouped records with empty opaque-id (available/reserved), got %d", len(ungrouped))
	}
	for h := range grouped {
		if h.IsEmpty() {
			t.Fatal("A-02 violation: empty opaque-id was placed in grouped holder map")
		}
	}
}

func TestAC007_DuplicateAndConflictingRecords(t *testing.T) {
	recs, err := ReadFile(filepath.Join("..", "..", "testdata", "conflicts.txt"), "rir-2026-12-06")
	if err != nil {
		t.Fatalf("ReadFile conflicts.txt: %v", err)
	}
	conflicts := DetectConflicts(recs)

	counts := map[ConflictKind]int{}
	for _, c := range conflicts {
		counts[c.Kind]++
	}
	if counts[ConflictDuplicateRecord] != 1 {
		t.Fatalf("expected 1 DUPLICATE_RECORD conflict, got %d (%+v)", counts[ConflictDuplicateRecord], conflicts)
	}
	if counts[ConflictConflictingRecord] != 1 {
		t.Fatalf("expected 1 CONFLICTING_RECORD conflict, got %d (%+v)", counts[ConflictConflictingRecord], conflicts)
	}
	if counts[ConflictOverlap] != 1 {
		t.Fatalf("expected 1 OVERLAPPING_INTERVAL conflict, got %d (%+v)", counts[ConflictOverlap], conflicts)
	}
}
