# Phase 0 Acceptance Criteria Traceability

All 15 Phase 0 acceptance criteria (`AC-001` through `AC-015`) and taxonomy amendments (`A-04`, `A-05`, `A-08`) are verified by the automated Go test suite:

```sh
go test -race -count=1 -v ./...
```

| ID | Verification Requirement | Automated Test(s) |
| --- | --- | --- |
| **AC-001** | Deterministic artifact generation & execution-independent `dataset_id`/`edition_id` | [`cmd/rirdb/acceptance_test.go`](../cmd/rirdb/acceptance_test.go) (`TestAC001_DeterministicArtifactsAndIDs`) |
| **AC-002** | Snapshot-scoped holder identities & empty `opaque-id` non-grouping | [`pkg/allocation/allocation_test.go`](../pkg/allocation/allocation_test.go) (`TestAC002_SnapshotScopedHolderIdentity`) |
| **AC-003** | Identifier-only change detection (`IDENTIFIER_CHANGE`) | [`pkg/diff/diff_test.go`](../pkg/diff/diff_test.go) (`TestAC003_AC004_AC005_SemanticDiffCategories`) |
| **AC-004** | Metadata change detection (`METADATA_CHANGE`) | [`pkg/diff/diff_test.go`](../pkg/diff/diff_test.go) (`TestAC003_AC004_AC005_SemanticDiffCategories`) |
| **AC-005** | Resource addition and removal detection (`ALLOCATION_CHANGE`) | [`pkg/diff/diff_test.go`](../pkg/diff/diff_test.go) (`TestAC003_AC004_AC005_SemanticDiffCategories`) |
| **AC-006** | Prefix splitting without false address-space coverage changes | [`pkg/diff/diff_test.go`](../pkg/diff/diff_test.go) (`TestAC006_PrefixSplitZeroCoverageDelta`) |
| **AC-007** | Duplicate, conflicting, and overlapping record detection | [`pkg/allocation/allocation_test.go`](../pkg/allocation/allocation_test.go) (`TestAC007_DuplicateAndConflictingRecords`) |
| **AC-008** | Special-purpose IPv4/IPv6 & multicast lookup with explicit short-circuit policy | [`pkg/specialpurpose/registry_test.go`](../pkg/specialpurpose/registry_test.go) (`TestAC008_SpecialPurposeAndMulticastLookup`) |
| **AC-009** | Source freshness (`MIRROR`+`CURRENT` vs `CACHE`/`STALE`) and acquisition provenance | [`pkg/manifest/manifest_test.go`](../pkg/manifest/manifest_test.go) (`TestAC009_SourceFreshnessAndAcquisition`) |
| **AC-010** | Manifest schema validation (required fields, enums, conditionals, ID integrity) | [`pkg/manifest/manifest_test.go`](../pkg/manifest/manifest_test.go) (`TestAC010_ManifestSchemaValidation`) |
| **AC-011** | SHA-256 and byte-size artifact integrity verification | [`pkg/manifest/manifest_test.go`](../pkg/manifest/manifest_test.go) (`TestAC011_ArtifactIntegrityVerification`) |
| **AC-012** | Preservation of existing RIRDB `changes.txt` and legacy `changes-counts.txt` keys | [`cmd/rirdb/acceptance_test.go`](../cmd/rirdb/acceptance_test.go) (`TestAC012_LegacyRIRDBCompatibility`) |
| **AC-013** | Decoupled `rir-*` workflow cannot be blocked by intelligence pipeline failures | [`cmd/rirdb/acceptance_test.go`](../cmd/rirdb/acceptance_test.go) (`TestAC013_RIRWorkflowDecoupledFromIntel`) |
| **AC-014** | Publication authorization gate (`PUBLICATION_ALLOWED` required for public builds) | [`pkg/manifest/manifest_test.go`](../pkg/manifest/manifest_test.go) (`TestAC014_PublicationAuthorizationEnforcement`) |
| **AC-015** | Immutable content-addressed intelligence editions (`intel-YYYY-MM-DD-<prefix>`) | [`pkg/manifest/manifest_test.go`](../pkg/manifest/manifest_test.go) (`TestAC015_ImmutableIntelEditions`) |
| **A-04 / A-05 / A-08** | Independent per-dimension confidence, address/routing separation, BYOIP confirmation | [`pkg/taxonomy/types_test.go`](../pkg/taxonomy/types_test.go) (`TestA04_A05_A08_TaxonomyInvariants`) |

Pinned test fixtures are stored in [`testdata/`](../testdata/).
