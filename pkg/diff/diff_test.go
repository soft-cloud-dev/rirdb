package diff

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/soft-cloud-dev/rirdb/pkg/allocation"
)

func TestAC003_AC004_AC005_SemanticDiffCategories(t *testing.T) {
	prev, err := allocation.ReadFile(filepath.Join("..", "..", "testdata", "prev_snapshot.txt"), "rir-2026-12-05")
	if err != nil {
		t.Fatalf("read prev_snapshot.txt: %v", err)
	}
	curr, err := allocation.ReadFile(filepath.Join("..", "..", "testdata", "curr_snapshot.txt"), "rir-2026-12-06")
	if err != nil {
		t.Fatalf("read curr_snapshot.txt: %v", err)
	}

	res := Compute(prev, curr)
	s := res.Summary

	// AC-003: 2 RIPE NCC records with identical metadata and rotated opaque-id.
	if s.IdentifierChanges != 2 || s.IdentifierByRegistry["ripencc"] != 2 {
		t.Fatalf("AC-003: expected 2 ripencc IDENTIFIER_CHANGE records, got %+v", s)
	}
	// AC-004: 1 ARIN record where cc + opaque-id changed.
	if s.MetadataChanges != 1 {
		t.Fatalf("AC-004: expected 1 METADATA_CHANGE record, got %d", s.MetadataChanges)
	}
	// AC-005: 1 AFRINIC IPv4 added, 1 LACNIC IPv6 removed.
	if s.AllocationChanges != 2 || s.AllocationAdded != 1 || s.AllocationRemoved != 1 {
		t.Fatalf("AC-005: expected 2 ALLOCATION_CHANGE (1 add, 1 remove), got %+v", s)
	}
	if s.AllocatedCoverageIPv4Added != "256" || s.AllocatedCoverageIPv4Removed != "0" {
		t.Fatalf("unexpected IPv4 coverage delta: +%s / -%s", s.AllocatedCoverageIPv4Added, s.AllocatedCoverageIPv4Removed)
	}

	var sem bytes.Buffer
	if err := res.WriteSemanticChanges(&sem, "rir-2026-12-05", "rir-2026-12-06"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sem.String(), "IDENTIFIER_CHANGE|~|ripencc|ipv4|193.0.0.0|256|opaque_id|DE|DE|20050101|20050101|allocated|allocated|old-uuid-1|new-uuid-1") {
		t.Fatalf("missing expected IDENTIFIER_CHANGE row:\n%s", sem.String())
	}
}

func TestAC006_PrefixSplitZeroCoverageDelta(t *testing.T) {
	prev, err := allocation.ReadFile(filepath.Join("..", "..", "testdata", "split_prev.txt"), "rir-2026-12-05")
	if err != nil {
		t.Fatalf("read split_prev.txt: %v", err)
	}
	curr, err := allocation.ReadFile(filepath.Join("..", "..", "testdata", "split_curr.txt"), "rir-2026-12-06")
	if err != nil {
		t.Fatalf("read split_curr.txt: %v", err)
	}

	res := Compute(prev, curr)
	s := res.Summary

	// Record-level: 3 removed parent blocks + 6 added child blocks = 9 ALLOCATION_CHANGE records.
	if s.AllocationChanges != 9 || s.AllocationRemoved != 3 || s.AllocationAdded != 6 {
		t.Fatalf("expected 9 record-level ALLOCATION_CHANGE (3 removed, 6 added), got %+v", s)
	}

	// Coverage-level (A-02 / AC-006): ZERO net address-space or ASN coverage change!
	if res.Coverage.IPv4.Changed() || res.Coverage.IPv6.Changed() || res.Coverage.ASN.Changed() {
		t.Fatalf("AC-006 violation: prefix splitting produced false coverage delta: v4=(+%s,-%s) v6=(+%s,-%s) asn=(+%s,-%s)",
			s.AllocatedCoverageIPv4Added, s.AllocatedCoverageIPv4Removed,
			s.AllocatedCoverageIPv6Added, s.AllocatedCoverageIPv6Removed,
			s.AllocatedCoverageASNAdded, s.AllocatedCoverageASNRemoved)
	}
	if !s.IPv4RepartitionOnly || !s.IPv6RepartitionOnly || !s.ASNRepartitionOnly {
		t.Fatalf("AC-006: expected all three repartition_only flags true, got v4=%v v6=%v asn=%v",
			s.IPv4RepartitionOnly, s.IPv6RepartitionOnly, s.ASNRepartitionOnly)
	}
}
