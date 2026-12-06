package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testSHA1 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testSHA2 = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)

func baseRIRManifest() *Manifest {
	m := &Manifest{
		SchemaVersion: CurrentSchemaVersion,
		ReleaseType:   ReleaseRIR,
		SnapshotID:    "rir-2026-12-06",
		Execution: ExecutionMetadata{
			BuildID:     "build-1",
			GeneratedAt: "2026-12-06T03:17:00Z",
		},
		Sources: []SourceProvenance{
			{
				SourceID:            "rir_afrinic",
				Kind:                "rir_delegated",
				URL:                 "https://ftp.ripe.net/pub/stats/afrinic/delegated-afrinic-extended-latest",
				AcquisitionMode:     AcquisitionMirror,
				Freshness:           FreshnessCurrent,
				Validation:          ValidationValid,
				ObservedAt:          "2026-12-05T00:00:00Z",
				UpstreamSerial:      "20261205",
				FetchedAt:           "2026-12-06T03:17:02Z",
				SHA256:              testSHA1,
				RecordCount:         20000,
				PublicationStatus:   PublicationAllowed,
				AttributionRequired: false,
			},
		},
		Artifacts: []ArtifactEntry{
			{Name: "delegated-rir-extended.txt.gz", SHA256: testSHA1, Bytes: 12345},
		},
	}
	if err := m.Finalize(); err != nil {
		panic(err)
	}
	return m
}

func TestAC009_SourceFreshnessAndAcquisition(t *testing.T) {
	// MIRROR + CURRENT must be valid and NOT marked stale (A-03).
	m := baseRIRManifest()
	if m.HasStaleSource {
		t.Fatal("AC-009: MIRROR + CURRENT source must not set has_stale_source=true")
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("AC-009: MIRROR + CURRENT manifest failed validation: %v", err)
	}

	// CACHE or STALE without stale_reason / original_snapshot_id must fail.
	mBadStale := baseRIRManifest()
	mBadStale.Sources[0].AcquisitionMode = AcquisitionCache
	mBadStale.Sources[0].Freshness = FreshnessStale
	_ = mBadStale.Finalize()
	if err := mBadStale.Validate(); err == nil {
		t.Fatal("AC-009: CACHE/STALE source missing stale_reason and original_snapshot_id must fail")
	}

	// Properly annotated CACHE + STALE validates and sets has_stale_source=true.
	mBadStale.Sources[0].StaleReason = "upstream timeout"
	mBadStale.Sources[0].OriginalSnapshotID = "rir-2026-12-05"
	if err := mBadStale.Finalize(); err != nil {
		t.Fatal(err)
	}
	if !mBadStale.HasStaleSource {
		t.Fatal("expected has_stale_source=true for CACHE/STALE source")
	}
	if err := mBadStale.Validate(); err != nil {
		t.Fatalf("annotated stale manifest failed validation: %v", err)
	}

	// Execution timestamps & mirror URL changes must NOT alter dataset_id or edition_id (A-01).
	mPrimary := baseRIRManifest()
	mPrimary.Sources[0].URL = "https://ftp.afrinic.net/pub/stats/afrinic/delegated-afrinic-extended-latest"
	mPrimary.Sources[0].AcquisitionMode = AcquisitionPrimary
	mPrimary.Sources[0].FetchedAt = "2026-12-06T09:00:00Z"
	mPrimary.Execution.BuildID = "build-999"
	mPrimary.Execution.GeneratedAt = "2026-12-06T09:00:10Z"
	if err := mPrimary.Finalize(); err != nil {
		t.Fatal(err)
	}
	if m.DatasetID != mPrimary.DatasetID || m.EditionID != mPrimary.EditionID {
		t.Fatalf("A-01 violation: execution/mirror change altered content identity: (%s,%s) vs (%s,%s)",
			m.DatasetID, m.EditionID, mPrimary.DatasetID, mPrimary.EditionID)
	}
}

func TestAC010_ManifestSchemaValidation(t *testing.T) {
	// Validation status INVALID must fail.
	mInv := baseRIRManifest()
	mInv.Sources[0].Validation = ValidationInvalid
	_ = mInv.Finalize()
	if err := mInv.Validate(); err == nil {
		t.Fatal("AC-010: source with validation=INVALID must fail")
	}

	// Tampered dataset_id must fail.
	mTamper := baseRIRManifest()
	mTamper.DatasetID = testSHA2
	if err := mTamper.Validate(); err == nil {
		t.Fatal("AC-010: mismatched dataset_id must fail validation")
	}

	// Attribution required without notice must fail.
	mAttr := baseRIRManifest()
	mAttr.Sources[0].AttributionRequired = true
	_ = mAttr.Finalize()
	if err := mAttr.Validate(); err == nil {
		t.Fatal("AC-010: attribution_required=true without attribution_notice must fail")
	}

	// Header parser smoke test.
	raw := "# header\n2|ripencc|1764979199|350000|19830705|20261205|+0000\n"
	h, ok, err := ParseRIRHeader(strings.NewReader(raw))
	if err != nil || !ok || h.ObservedAtRFC3339() != "2026-12-05T00:00:00Z" {
		t.Fatalf("ParseRIRHeader unexpected: %+v ok=%v err=%v", h, ok, err)
	}
}

func TestAC011_ArtifactIntegrityVerification(t *testing.T) {
	tmp := t.TempDir()
	artPath := filepath.Join(tmp, "sample.txt")
	if err := os.WriteFile(artPath, []byte("hello rirdb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum, size, err := HashFile(artPath)
	if err != nil {
		t.Fatal(err)
	}

	m := baseRIRManifest()
	m.Artifacts = []ArtifactEntry{{Name: "sample.txt", SHA256: sum, Bytes: size}}
	if err := m.Finalize(); err != nil {
		t.Fatal(err)
	}
	if err := m.VerifyArtifacts(tmp); err != nil {
		t.Fatalf("AC-011: VerifyArtifacts should pass: %v", err)
	}

	// Corrupt artifact and confirm verification fails.
	if err := os.WriteFile(artPath, []byte("tampered!!!\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.VerifyArtifacts(tmp); err == nil {
		t.Fatal("AC-011: VerifyArtifacts must fail on corrupted artifact")
	}
}

func TestAC014_PublicationAuthorizationEnforcement(t *testing.T) {
	// Unreviewed source must be blocked from public publication (A-06).
	mUnreviewed := baseRIRManifest()
	mUnreviewed.Sources[0].PublicationStatus = PublicationUnreviewed
	if err := mUnreviewed.Finalize(); err != nil {
		t.Fatal(err)
	}
	if err := mUnreviewed.ValidateForPublication(TargetPublic); err == nil {
		t.Fatal("AC-014: PUBLICATION_UNREVIEWED source must fail public publication gate")
	}
	if err := mUnreviewed.ValidateForPublication(TargetInternal); err != nil {
		t.Fatalf("AC-014: internal validation should still allow unreviewed source: %v", err)
	}

	// Restricted source must also be blocked from public publication.
	mRestricted := baseRIRManifest()
	mRestricted.Sources[0].PublicationStatus = PublicationRestricted
	if err := mRestricted.Finalize(); err != nil {
		t.Fatal(err)
	}
	if err := mRestricted.ValidateForPublication(TargetPublic); err == nil {
		t.Fatal("AC-014: PUBLICATION_RESTRICTED source must fail public publication gate")
	}

	// Allowed source passes.
	mAllowed := baseRIRManifest()
	if err := mAllowed.ValidateForPublication(TargetPublic); err != nil {
		t.Fatalf("AC-014: PUBLICATION_ALLOWED manifest should pass: %v", err)
	}
}

func TestAC015_ImmutableIntelEditions(t *testing.T) {
	makeIntel := func(sha string) *Manifest {
		m := &Manifest{
			SchemaVersion:   CurrentSchemaVersion,
			ReleaseType:     ReleaseIntel,
			RulesetVersion:  "1.0.0",
			BaseRIRSnapshot: "rir-2026-12-06",
			Execution: ExecutionMetadata{
				BuildID:     "build-intel",
				GeneratedAt: "2026-12-06T04:00:00Z",
			},
			Sources: []SourceProvenance{
				{
					SourceID:            "bgp_caida",
					Kind:                "bgp_prefix2as",
					URL:                 "https://publicdata.caida.org/example",
					AcquisitionMode:     AcquisitionPrimary,
					Freshness:           FreshnessCurrent,
					Validation:          ValidationValid,
					ObservedAt:          "2026-12-06T00:00:00Z",
					FetchedAt:           "2026-12-06T04:00:00Z",
					SHA256:              sha,
					RecordCount:         950000,
					PublicationStatus:   PublicationAllowed,
					AttributionRequired: true,
					AttributionNotice:   "CAIDA RouteViews prefix2as dataset",
				},
			},
			Artifacts: []ArtifactEntry{
				{Name: "classified-prefixes.txt.gz", SHA256: sha, Bytes: 5000},
			},
		}
		if err := m.Finalize(); err != nil {
			t.Fatal(err)
		}
		tag, err := FormatIntelEditionTag("2026-12-06", m.EditionID)
		if err != nil {
			t.Fatal(err)
		}
		m.SnapshotID = tag
		return m
	}

	ed1 := makeIntel(testSHA1)
	ed2 := makeIntel(testSHA2)

	if err := ed1.Validate(); err != nil {
		t.Fatalf("AC-015: valid immutable edition failed: %v", err)
	}
	if ed1.SnapshotID == ed2.SnapshotID {
		t.Fatalf("AC-015: same-day rebuild with different inputs must yield distinct edition tag: %s", ed1.SnapshotID)
	}

	// Mutable tag without edition_id prefix must be rejected.
	ed1.SnapshotID = "intel-2026-12-06"
	if err := ed1.Validate(); err == nil {
		t.Fatal("AC-015: mutable intel tag without edition_id prefix must be rejected")
	}
}
