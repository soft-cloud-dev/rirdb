# RIRDB

**Open Internet Number Resource Database**

[![Daily RIR release](https://github.com/soft-cloud-dev/rirdb/actions/workflows/daily-release.yml/badge.svg)](https://github.com/soft-cloud-dev/rirdb/actions/workflows/daily-release.yml)

Daily IPv4, IPv6 and ASN delegation data from all five Regional Internet Registries (RIRs), merged into one dataset with change history, checksums and source provenance.

[Quick start](#quick-start) · [Data format](#data-format) · [Releases](#releases) · [Change detection](#change-detection) · [CLI](#command-line) · [Build locally](#build-locally) · [How it works](#how-it-works) · [Roadmap](#roadmap)

| You get | Details |
| --- | --- |
| **One global dataset** | AFRINIC, APNIC, ARIN, LACNIC and RIPE NCC in delegated-extended format |
| **AS names** | Normalized handle, name and country code per ASN |
| **Daily changes** | Raw, semantic and address-space coverage differences |
| **Verifiable releases** | `manifest.json` provenance and SHA-256 checksums |
| **Tools** | Go CLI and a browser-based explorer with no dependencies |

> [!NOTE]
> RIRDB describes how number resources are **allocated**. On its own it is not a geolocation database, a routing database or a way to identify users.

## Quick start

Download the latest dataset and verify it:

```sh
base=https://github.com/soft-cloud-dev/rirdb/releases/latest/download
curl -fLO "$base/delegated-rir-extended.txt.gz"
curl -fLO "$base/asn-names.txt.gz"
curl -fLO "$base/SHA256SUMS"

sha256sum --ignore-missing -c SHA256SUMS
# macOS: shasum -a 256 --ignore-missing -c SHA256SUMS
```

Query it with standard tools:

```sh
# First records
gzip -dc delegated-rir-extended.txt.gz | head

# All IPv4 records, in any status
gzip -dc delegated-rir-extended.txt.gz | awk -F '|' '$3 == "ipv4"'

# IPv4 allocated or assigned with country code PL
gzip -dc delegated-rir-extended.txt.gz |
  awk -F '|' '$2 == "PL" && $3 == "ipv4" && ($7 == "allocated" || $7 == "assigned")'

# Name of one ASN
gzip -dc asn-names.txt.gz | awk -F '|' '$1 == 14618'
```

## Data format

### Allocation records

```text
registry|cc|type|start|value|date|status|opaque-id
```

```text
ripencc|PL|ipv4|91.198.90.0|256|20100115|allocated|...
apnic|JP|ipv6|2001:200::|32|20020701|allocated|...
arin|US|asn|14618|1|20051104|allocated|...
```

| `type` | `start` | `value` |
| --- | --- | --- |
| `ipv4` | First address | **Number of addresses** |
| `ipv6` | First address | **Prefix length** |
| `asn` | First ASN | **Number of ASNs** |

### AS names

```text
asn|handle|name|cc
```

### Read before interpreting

- **IPv4 `value` is a count, not a prefix length.** A range may not map to a single CIDR block.
- **The dataset includes more than allocations.** Filter on `status` if you only want `allocated` and `assigned` records.
- **`cc` is a registry country code.** It does not necessarily show where a resource is used.
- **Allocated does not mean announced** in BGP, or in use.
- **`opaque-id` is not a permanent organization ID.** Holder identity is valid only within one snapshot, as `registry:source_snapshot_id:opaque_id`. Never group records with an empty identifier.
- **A changed record is not proof of a transfer.**

## Releases

A new snapshot is built daily at `03:17 UTC`, and can also be started manually. Tags use the UTC date, for example `rir-2026-12-05`.

> [!IMPORTANT]
> A date tag is not immutable. Running the build again on the same day replaces that day's assets, and the diff is then taken against the earlier build of the same day. To pin exact content, record `dataset_id` and `edition_id` from `manifest.json`.

| Artifact | Contents |
| --- | --- |
| `delegated-rir-extended.txt` `.gz` | Global allocation dataset |
| `asn-names.txt` `.gz` | ASN and organization names |
| `counts.txt` | Record counts by resource type |
| `changes.txt` `.gz` | Full-line differences |
| `changes-semantic.txt` `.gz` | Categorized resource differences |
| `changes-counts.txt` | Change, coverage and conflict statistics |
| `manifest.json` | Provenance and content identity |
| `SHA256SUMS` | Checksums for the files above |

Rows marked `.gz` are published both plain and compressed. Compressed files carry no variable gzip timestamp.

[Browse all releases](https://github.com/soft-cloud-dev/rirdb/releases)

## Change detection

RIRDB answers three different questions about what changed.

| View | Question | Artifact |
| --- | --- | --- |
| **Raw** | Which lines appeared or disappeared? | `changes.txt` |
| **Semantic** | What kind of change happened to a resource? | `changes-semantic.txt` |
| **Coverage** | Did the covered address or ASN space change? | `changes-counts.txt` |

**Raw** differences compare sets of full lines, so upstream reordering produces no changes.

**Semantic** differences match records on `registry|type|start|value`:

| Category | Meaning |
| --- | --- |
| `ALLOCATION_CHANGE` | A record with this key appeared or disappeared |
| `METADATA_CHANGE` | The resource stayed, and its metadata changed |
| `IDENTIFIER_CHANGE` | Only `opaque-id` changed |

**Coverage** uses exact interval differences over `allocated` and `assigned` records. Splitting a `/24` into two `/25` records changes the records but not the space:

```text
coverage_ipv4_added=0
coverage_ipv4_removed=0
ipv4_repartition_only=true
```

## Command line

Requires Go 1.24 or later.

```sh
go build -o bin/rirdb ./cmd/rirdb
```

| Command | Purpose |
| --- | --- |
| `rirdb diff` | Raw, semantic and coverage differences |
| `rirdb manifest build` | Generate a provenance manifest |
| `rirdb manifest verify` | Check provenance and artifact integrity |
| `rirdb special` | Inspect special-purpose and multicast addresses |

```sh
# Compare two snapshots (.txt or .txt.gz)
./bin/rirdb diff --prev previous.txt.gz --curr current.txt.gz --out-dir dist

# Inspect addresses (JSON output)
./bin/rirdb special 127.0.0.1 192.0.2.1 ::1
```

To verify a complete release, download all of its assets first:

```sh
gh release download rir-2026-12-05 --repo soft-cloud-dev/rirdb --dir release
./bin/rirdb manifest verify --public --reject-stale release/manifest.json
```

The module path is `github.com/soft-cloud-dev/rirdb`.

## Build locally

Requires `bash`, `curl`, `awk`, `gzip` and `python3`.

```sh
git clone https://github.com/soft-cloud-dev/rirdb.git
cd rirdb

# Fetch and merge. Writes the dataset, counts.txt and asn-names.txt to dist/
bash scripts/merge-rir.sh dist
bash scripts/fetch-asn-names.sh dist
```

To record per-source provenance, set `PROVENANCE_TSV` for both scripts. They append to the file, so remove any old copy first:

```sh
rm -f provenance/sources.tsv
export PROVENANCE_TSV=provenance/sources.tsv
bash scripts/merge-rir.sh dist
bash scripts/fetch-asn-names.sh dist
```

Compare two snapshots. This uses `$RIRDB_BIN` if set, otherwise `go run`:

```sh
bash scripts/diff-rir.sh previous.txt current.txt dist previous-label current-label
```

### Web explorer

Search by IP address, ASN or name, and filter by country code, status or snapshot-scoped holder. Processing happens in your browser, and you can import local plain or gzip files.

After building the datasets above:

```sh
bash scripts/build-site.sh \
  dist/delegated-rir-extended.txt.gz \
  dist/counts.txt \
  local \
  "$(date -u +%Y-%m-%d)" \
  _site
python3 -m http.server --directory _site 8080
```

Open <http://localhost:8080>.

## How it works

```mermaid
flowchart TD
    A[Five RIRs] --> B[Acquire and validate]
    N[AS name tables] --> B
    B --> C[Merged snapshot]
    C --> D[Diff and coverage]
    C --> E[Provenance manifest]
    D --> E
    E --> F{Publication gate}
    F -->|pass| G[rir-YYYY-MM-DD release]
    G --> H[Go CLI]
    G --> I[Web explorer]
    G -.-> J[Intelligence layer, planned]
```

Allocation releases are independent of the planned intelligence layer: a failure in an intelligence source must not block them.

### Sources

| Registry | Primary | Mirrors, in order |
| --- | --- | --- |
| AFRINIC | `ftp.afrinic.net` | RIPE NCC, APNIC, LACNIC |
| APNIC | `ftp.apnic.net` | RIPE NCC, LACNIC |
| ARIN | `ftp.arin.net` | RIPE NCC, APNIC, LACNIC |
| LACNIC | `ftp.lacnic.net` | RIPE NCC, APNIC |
| RIPE NCC | `ftp.ripe.net` | LACNIC |

AS names come from the first of these that downloads and validates: `ftp.ripe.net`, `thyme.apnic.net`, `bgp.potaroo.net`.

Each URL is tried with default connectivity and then IPv4 only, with a 15-second connection timeout, a 300-second transfer limit and up to two retries for transient errors.

### Failure behaviour

The pipeline fails closed. If any of the five registry datasets or the AS names cannot be acquired and validated, or the publication gate fails, no new release is published and earlier releases stay available. See the [workflow runs](https://github.com/soft-cloud-dev/rirdb/actions) for source selection and errors.

### Provenance

`manifest.json` follows [`manifest-v1.schema.json`](schemas/manifest-v1.schema.json).

| Identifier | Identifies |
| --- | --- |
| `dataset_id` | The pinned inputs |
| `edition_id` | The inputs and output artifacts |

Execution timestamps and build IDs do not affect either one.

| Per-source dimension | Values |
| --- | --- |
| Acquisition | `PRIMARY`, `MIRROR`, `CACHE` |
| Freshness | `CURRENT`, `STALE`, `UNKNOWN` |
| Validation | `VALID`, `INVALID`, `INCOMPLETE` |
| Publication | `PUBLICATION_ALLOWED`, `PUBLICATION_RESTRICTED`, `PUBLICATION_UNREVIEWED` |

The publication gate rejects invalid manifests, sources not marked `PUBLICATION_ALLOWED`, stale or cached sources, and artifacts whose size or hash does not match.

> [!NOTE]
> Freshness is evaluated by comparing upstream observation timestamps (`enddate`/`serial` or HTTP `Last-Modified`) against `MAX_SOURCE_AGE_DAYS` (default `3` days for RIR files, `7` days for AS names), and publication authorization is read from [`config/sources-policy.tsv`](config/sources-policy.tsv) (defaulting to `PUBLICATION_UNREVIEWED` for any unreviewed source).

<details>
<summary><strong>Daily build steps</strong></summary>

1. Build the CLI and set the UTC snapshot date.
2. Retrieve the previous published snapshot.
3. Acquire, validate and merge the five RIR datasets.
4. Acquire and normalize AS names.
5. Compute differences and coverage changes.
6. Build and verify the provenance manifest.
7. Write checksums and publish the GitHub release.
8. Deploy the web explorer.

Defined in [`daily-release.yml`](.github/workflows/daily-release.yml).

</details>

## Roadmap

> [!NOTE]
> The intelligence layer is **planned**. No `intel-*` releases are produced by the current workflows.

It will add observed routing and evidence-based infrastructure classification on top of allocation data, published separately as immutable `intel-YYYY-MM-DD-<12-hex>` editions. The aim is to describe network infrastructure, not to identify individual users.

<details>
<summary><strong>Planned sources and classifications</strong></summary>

| Source | Information |
| --- | --- |
| RIRDB | Resource allocations |
| BGP | Observed prefixes and origin ASNs |
| PeeringDB | Network operator characteristics |
| RDAP | Registration metadata |
| Provider feeds | Cloud, hosting, CDN and relay infrastructure |
| Reverse DNS | Endpoint and network naming patterns |
| TokenDB | Hostname segmentation and classification |

| Dimension | Values |
| --- | --- |
| Infrastructure | `DATACENTER`, `ACCESS`, `BACKBONE`, `UNKNOWN` |
| Access type | `RESIDENTIAL`, `MOBILE`, `BUSINESS`, `UNKNOWN` |
| Operator type | `ISP`, `HOSTING`, `ENTERPRISE`, `EDUCATION`, `GOVERNMENT`, `UNKNOWN` |
| Endpoint role | `SERVER`, `SUBSCRIBER`, `ROUTER`, `RELAY`, `UNKNOWN` |
| Attributes | `CLOUD`, `CDN`, `VPN`, `PROXY`, `TOR`, `ANYCAST`, `SHARED`, `POSSIBLE_BYOIP`, `BYOIP` |

Each dimension carries its own evidence and confidence. Derived data must keep its provenance, observation time and uncertainty.

</details>

## Development

```sh
go test -race ./...
```

| Document | Covers |
| --- | --- |
| [Architecture](docs/ARCHITECTURE.md) | Design principles and decisions |
| [Data contract](docs/DATA-CONTRACT.md) | File formats and provenance |
| [Acceptance criteria](docs/ACCEPTANCE.md) | Phase 0 verification matrix |
| [Manifest schema](schemas/manifest-v1.schema.json) | Machine-readable `manifest-v1` |

## Project and data terms

RIRDB is part of the [Software Cloud](https://softcloud.dev/) open Internet infrastructure research ecosystem.

Upstream datasets remain subject to their own licensing, attribution and redistribution terms.
