# RIRDB Architecture

This document defines the locked architectural principles governing RIRDB's authoritative allocation releases (`rir-*`) and derived network intelligence releases (`intel-*`).

## 1. Decoupled Release Streams

RIRDB publishes two strictly decoupled release streams:

1. **Authoritative Allocation Releases (`rir-YYYY-MM-DD`)**:
   - Built by [`.github/workflows/daily-release.yml`](../.github/workflows/daily-release.yml) from the five Regional Internet Registries (APNIC, ARIN, LACNIC, AFRINIC, RIPE NCC) and public AS name tables.
   - An outage or failure in any downstream intelligence source (BGP, PeeringDB, cloud feeds, RDAP) **never blocks** publication of `rir-*`.
2. **Immutable Intelligence Editions (`intel-YYYY-MM-DD-<12-hex-edition-id>`)**:
   - Consumes a pinned `rir-*` snapshot alongside versioned routing, ASN, provider, and lexical inputs.
   - Same-day rebuilds with different pinned inputs yield a distinct `edition_id` and therefore a new immutable edition tag rather than replacing historical releases (**A-07**).
   - Published on GitHub Releases with `--latest=false` so `releases/latest` continues to resolve to the latest authoritative `rir-*` release.

## 2. Deterministic Content Identity vs. Execution Metadata (A-01)

Execution metadata (`execution.build_id`, `execution.generated_at`, per-source `fetched_at`, and mirror URL selection) is strictly separated from dataset content identity:

- `dataset_id = SHA256(canonical_input_manifest)` — hashes sorted pinned source identities (`source_id`, `kind`, `observed_at`, `upstream_serial`, `sha256`, `record_count`, `freshness`, `validation`, `publication_status`), `release_type`, `ruleset_version`, and `base_rir_snapshot`.
- `edition_id = SHA256(canonical_artifact_manifest)` — hashes `dataset_id`, `release_type`, `ruleset_version`, and sorted output artifact `(name, sha256, bytes)` entries.
- Identical pinned inputs, implementation version, and ruleset produce byte-identical data artifacts and identical `dataset_id` / `edition_id` values regardless of when or from which identical mirror the build executed.

## 3. Snapshot-Scoped Holder Identity & Resource Semantics (A-02)

Per the NRO extended delegated statistics specification, `opaque-id` is not guaranteed to remain stable across snapshot versions.

- **Composite holder identity**: `registry:source_snapshot_id:opaque_id`.
- Holder identities from different snapshots never compare equal.
- Empty or missing `opaque-id` values are never grouped into a common resource holder.
- **Record changes vs. address-space coverage**:
  - Record-level diffs classify changes into `ALLOCATION_CHANGE`, `METADATA_CHANGE`, and `IDENTIFIER_CHANGE`.
  - Address-space coverage deltas compute exact 128-bit closed-interval set differences (`IPv4`, `IPv6`, `ASN`), so splitting one `/24` into two `/25`s is detected as a record repartition with zero net coverage change rather than a false transfer.
  - Duplicate lines, conflicting resource keys, and overlapping intervals within a snapshot are explicitly detected and reported (`pkg/allocation.DetectConflicts`).

## 4. Source Freshness, Acquisition & Publication Gate (A-03, A-06)

Each input source independently tracks:

| Field | Allowed Values |
| --- | --- |
| `acquisition_mode` | `PRIMARY`, `MIRROR`, `CACHE` |
| `freshness` | `CURRENT`, `STALE`, `UNKNOWN` |
| `validation` | `VALID`, `INVALID`, `INCOMPLETE` |
| `publication_status` | `PUBLICATION_ALLOWED`, `PUBLICATION_RESTRICTED`, `PUBLICATION_UNREVIEWED` |

- Fetching an up-to-date file from an official mirror is recorded as `acquisition_mode=MIRROR`, `freshness=CURRENT` (not stale).
- Any `CACHE` or `STALE` source must declare `stale_reason` and `original_snapshot_id` and sets `has_stale_source=true` (zero silent stale-source substitution).
- Public release verification (`rirdb manifest verify --public`) rejects any source whose `publication_status` is not `PUBLICATION_ALLOWED` or whose `attribution_required=true` lacks an `attribution_notice`.

## 5. Multidimensional Classification & Address / Routing Separation (A-04, A-05, A-08)

- **Independent per-dimension confidence (A-04)**: `infrastructure`, `access_type`, `operator_type`, and `endpoint_role` each carry their own `{ value, confidence }` pair, with `confidence: null` whenever `value == "UNKNOWN"`.
- **Address type & routing status (A-05)**: `address_type` (`UNICAST`, `MULTICAST`, `SPECIAL_PURPOSE`) and `routing_status` (`OBSERVED`, `NOT_OBSERVED`, `UNKNOWN`) are modeled independently of classification. Short-circuiting special-purpose or multicast addresses is controlled by an explicit `ShortCircuitPolicy` rather than assuming all RFC 6890 prefixes are unroutable.
- **BGP semantics (Phase 1+)**: CAIDA `prefix2as` underscore `_` (observation-frequency-ordered MOAS) and comma `,` (`AS_SET`) delimiters are preserved without flattening; legitimate IPv4 prefixes longer than `/24` are retained; anycast is never inferred solely from BGP visibility; customer cones require an explicit AS-relationship dataset.
- **BYOIP verification (A-08)**: Holder/origin mismatch and RPKI ROAs (RFC 9582) yield `POSSIBLE_BYOIP` only. Confirmed `BYOIP` requires explicit provider or resource-holder attestation.
- **Live RDAP discovery (Phase 7)**: Follows RFC 9224.

## 6. Related Documents

- [Data Contract](DATA-CONTRACT.md) — flat-file, TSV, and JSON schemas
- [Acceptance Criteria](ACCEPTANCE.md) — Phase 0 `AC-001`–`AC-015` verification matrix
- [Manifest Schema](../schemas/manifest-v1.schema.json) — machine-readable `manifest-v1` schema
