# RIRDB Data Contract

## 1. Deterministic Compression & Sorting

- All text artifacts use UTF-8 encoding, LF (`\n`) line endings, and strict bytewise sorting (`LC_ALL=C`).
- All `.gz` artifacts use deterministic gzip headers (`ModTime = 0`, `Name = ""`, `OS = 255`, compression level 9, matching `gzip -n -9`).

## 2. Authoritative Release Artifacts (`rir-YYYY-MM-DD`)

| File | Format / Schema |
| --- | --- |
| `delegated-rir-extended.txt[.gz]` | `# registry\|cc\|type\|start\|value\|date\|status\|opaque-id` |
| `asn-names.txt[.gz]` | `# asn\|handle\|name\|cc` |
| `counts.txt` | `ipv4=<n>`, `ipv6=<n>`, `asn=<n>` |
| `changes.txt[.gz]` | Legacy full-line set diff (`-\|...` then `+\|...`) |
| `changes-semantic.txt[.gz]` | `# format=category\|operation\|registry\|type\|start\|value\|changed_fields\|prev_cc\|curr_cc\|prev_date\|curr_date\|prev_status\|curr_status\|prev_opaque_id\|curr_opaque_id` |
| `changes-counts.txt` | Legacy 8 keys followed by `allocation_*`, `metadata_*`, `identifier_*`, `coverage_*`, `*_repartition_only`, and `*_conflicts` |
| `manifest.json` | Conforms to [`schemas/manifest-v1.schema.json`](../schemas/manifest-v1.schema.json) |
| `SHA256SUMS` | Lowercase hex SHA-256 checksums for all published artifacts |

## 3. Provenance TSV Input Contract (`PROVENANCE_TSV`)

Ingestion scripts emit 17 tab-separated columns consumed by `rirdb manifest build --sources-tsv`:

```text
0:  source_id
1:  kind
2:  url
3:  acquisition_mode     (PRIMARY | MIRROR | CACHE)
4:  freshness            (CURRENT | STALE | UNKNOWN)
5:  validation           (VALID | INVALID | INCOMPLETE)
6:  observed_at          (RFC3339 UTC timestamp or YYYY-MM-DD)
7:  upstream_serial      (optional upstream serial)
8:  fetched_at           (RFC3339 UTC timestamp)
9:  sha256               (64-char lowercase hex of raw input)
10: record_count         (non-negative integer)
11: stale_reason         (required if STALE or CACHE)
12: original_snapshot_id (required if STALE or CACHE)
13: publication_status   (PUBLICATION_ALLOWED | PUBLICATION_RESTRICTED | PUBLICATION_UNREVIEWED)
14: license_terms
15: attribution_required (true | false)
16: attribution_notice   (required if attribution_required == true)
```

## 4. Classification Record Contract (`pkg/taxonomy`)

```json
{
  "ip": "192.0.2.10",
  "matched_prefix": "192.0.2.0/24",
  "address_type": "SPECIAL_PURPOSE",
  "routing_status": "UNKNOWN",
  "short_circuited": true,
  "special_purpose": {
    "category": "DOCUMENTATION",
    "name": "Documentation (TEST-NET-1)",
    "prefix": "192.0.2.0/24",
    "rfc": "RFC 5737",
    "globally_reachable": false
  },
  "infrastructure": { "value": "UNKNOWN", "confidence": null },
  "access_type": { "value": "UNKNOWN", "confidence": null },
  "operator_type": { "value": "UNKNOWN", "confidence": null },
  "endpoint_role": { "value": "UNKNOWN", "confidence": null },
  "attributes": [],
  "evidence": [
    {
      "source": "iana_special_purpose",
      "dimension": "address_type",
      "signal": "DOCUMENTATION",
      "weight": 100,
      "detail": "RFC 5737"
    }
  ],
  "ruleset_version": "0.1.0",
  "snapshot_id": "local"
}
```

## 5. Planned Intelligence Edition Artifacts (`intel-YYYY-MM-DD-<12-hex>`)

Intelligence editions are immutable and content-addressed (`edition_id` prefix). Planned artifacts:

| File | Purpose |
| --- | --- |
| `manifest.json` | Provenance, `base_rir_snapshot`, `ruleset_version`, `dataset_id`, `edition_id` |
| `bgp-prefixes.txt.gz` | Observed IPv4/IPv6 routing preserving MOAS order (`_`) and `AS_SET` (`,`) |
| `autonomous-systems.txt.gz` | ASN intelligence joined with snapshot-scoped RIR metadata |
| `provider-prefixes.txt.gz` | Authoritative cloud, CDN, relay, and Tor ranges with per-feed timestamps |
| `classified-prefixes.txt.gz` | Multidimensional prefix classifications with traceable evidence |
| `classified-changes.txt.gz` | Semantic classification diff against the preceding intelligence edition |
| `reverse-dns-patterns.txt.gz` | Versioned lexical patterns and TokenDB segmentation weights |
| `validation.json` | Stratified IPv4/IPv6 precision, recall, coverage, and freshness metrics |
| `SHA256SUMS` | Artifact integrity checksums |
