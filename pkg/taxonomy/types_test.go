package taxonomy

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/soft-cloud-dev/rirdb/pkg/specialpurpose"
)

func TestA04_A05_A08_TaxonomyInvariants(t *testing.T) {
	// A-04: Independent per-dimension confidence with null for UNKNOWN.
	rec := ClassificationRecord{
		IP:             "203.0.113.5",
		AddressType:    specialpurpose.AddressUnicast,
		RoutingStatus:  RoutingObserved,
		ShortCircuited: false,
		Infrastructure: KnownDimension(InfraAccess, ConfidenceHigh),
		AccessType:     KnownDimension(AccessResidential, ConfidenceMedium),
		OperatorType:   KnownDimension(OperatorISP, ConfidenceHigh),
		EndpointRole:   UnknownDimension(RoleUnknown),
		Attributes:     []Attribute{},
		Evidence:       []Evidence{},
		RulesetVersion: "1.0.0",
		SnapshotID:     "intel-2026-12-06-0123456789ab",
	}

	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	er := decoded["endpoint_role"].(map[string]any)
	if er["value"] != "UNKNOWN" || er["confidence"] != nil {
		t.Fatalf("A-04 violation: expected UNKNOWN endpoint_role with null confidence, got %+v", er)
	}
	inf := decoded["infrastructure"].(map[string]any)
	if inf["value"] != "ACCESS" || inf["confidence"] != "HIGH" {
		t.Fatalf("unexpected infrastructure dimension: %+v", inf)
	}

	// A-05: Documentation address short-circuits under default policy.
	addr := netip.MustParseAddr("192.0.2.10")
	insp := specialpurpose.Inspect(addr)
	spRec := NewAddressInspectionRecord(addr, insp, specialpurpose.DefaultShortCircuitPolicy(), RoutingUnknown, "1.0.0", "intel-2026-12-06-0123456789ab")
	if spRec.AddressType != specialpurpose.AddressSpecialPurpose || !spRec.ShortCircuited || spRec.Infrastructure.Value != InfraUnknown {
		t.Fatalf("A-05 violation for 192.0.2.10: %+v", spRec)
	}

	// A-08: ROA alone must NOT confirm BYOIP.
	if attr, ok := ResolveBYOIPAttribute(BYOIPSourceOriginMismatch, BYOIPSourceROA); !ok || attr != AttrPossibleBYOIP {
		t.Fatalf("A-08 violation: ROA + mismatch must yield POSSIBLE_BYOIP, got (%s, %v)", attr, ok)
	}
	if attr, ok := ResolveBYOIPAttribute(BYOIPSourceROA, BYOIPSourceProviderAttestation); !ok || attr != AttrBYOIP {
		t.Fatalf("A-08: provider attestation should confirm BYOIP, got (%s, %v)", attr, ok)
	}
}
