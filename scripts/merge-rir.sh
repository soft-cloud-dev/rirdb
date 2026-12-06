#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C
out="${1:-dist}"
provenance_tsv="${PROVENANCE_TSV:-}"
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
policy_file="${SOURCES_POLICY_TSV:-$script_dir/../config/sources-policy.tsv}"
max_source_age_days="${MAX_SOURCE_AGE_DAYS:-3}"
mkdir -p "$out"
if [ -n "$provenance_tsv" ]; then
  mkdir -p "$(dirname "$provenance_tsv")"
fi
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
rirs=(apnic arin lacnic afrinic ripencc)

sha256_of_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

write_sha256sums() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$@"
  else
    shasum -a 256 "$@"
  fi
}

# Ordered per-RIR source URLs: primary registry first, then official RIR mirrors.
urls_for_rir() {
  case "$1" in
    apnic)
      printf '%s\n' \
        "https://ftp.apnic.net/apnic/stats/apnic/delegated-apnic-extended-latest" \
        "https://ftp.ripe.net/pub/stats/apnic/delegated-apnic-extended-latest" \
        "https://ftp.lacnic.net/pub/stats/apnic/delegated-apnic-extended-latest"
      ;;
    arin)
      printf '%s\n' \
        "https://ftp.arin.net/pub/stats/arin/delegated-arin-extended-latest" \
        "https://ftp.ripe.net/pub/stats/arin/delegated-arin-extended-latest" \
        "https://ftp.apnic.net/stats/arin/delegated-arin-extended-latest" \
        "https://ftp.lacnic.net/pub/stats/arin/delegated-arin-extended-latest"
      ;;
    lacnic)
      printf '%s\n' \
        "https://ftp.lacnic.net/pub/stats/lacnic/delegated-lacnic-extended-latest" \
        "https://ftp.ripe.net/pub/stats/lacnic/delegated-lacnic-extended-latest" \
        "https://ftp.apnic.net/stats/lacnic/delegated-lacnic-extended-latest"
      ;;
    afrinic)
      printf '%s\n' \
        "https://ftp.afrinic.net/pub/stats/afrinic/delegated-afrinic-extended-latest" \
        "https://ftp.ripe.net/pub/stats/afrinic/delegated-afrinic-extended-latest" \
        "https://ftp.apnic.net/stats/afrinic/delegated-afrinic-extended-latest" \
        "https://ftp.lacnic.net/pub/stats/afrinic/delegated-afrinic-extended-latest"
      ;;
    ripencc)
      printf '%s\n' \
        "https://ftp.ripe.net/pub/stats/ripencc/delegated-ripencc-extended-latest" \
        "https://ftp.lacnic.net/pub/stats/ripencc/delegated-ripencc-extended-latest"
      ;;
    *)
      echo "Unknown RIR: $1" >&2
      return 1
      ;;
  esac
}

validate_rir_file() {
  local rir="$1"
  local file="$2"
  awk -F '|' -v rir="$rir" '
    $1 == rir && ($3 == "ipv4" || $3 == "ipv6" || $3 == "asn") && NF >= 7 { count++ }
    END { if (count < 100) exit 1 }
  ' "$file"
}

record_rir_provenance() {
  local rir="$1"
  local url="$2"
  local acq_mode="$3"
  local file="$4"
  local fetched_at="$5"
  if [ -z "$provenance_tsv" ]; then
    return 0
  fi

  local sha count header serial enddate observed_at
  sha="$(sha256_of_file "$file")"
  count="$(awk -F '|' -v rir="$rir" '$1 == rir && ($3 == "ipv4" || $3 == "ipv6" || $3 == "asn") && NF >= 7 { c++ } END { print c+0 }' "$file")"
  header="$(awk -F '|' '!/^#/ && NF >= 7 && $1 ~ /^2(\.|$)/ { print $0; exit }' "$file")"
  serial=""
  enddate=""
  if [ -n "$header" ]; then
    serial="$(printf '%s\n' "$header" | awk -F '|' '{print $3}')"
    enddate="$(printf '%s\n' "$header" | awk -F '|' '{print $6}')"
  fi

  observed_at=""
  if printf '%s' "$enddate" | grep -Eq '^[0-9]{8}$'; then
    observed_at="${enddate:0:4}-${enddate:4:2}-${enddate:6:2}T00:00:00Z"
  elif printf '%s' "$serial" | grep -Eq '^[0-9]{8}'; then
    observed_at="${serial:0:4}-${serial:4:2}-${serial:6:2}T00:00:00Z"
  fi

  python3 - "$provenance_tsv" "$policy_file" "$max_source_age_days" \
    "rir_${rir}" "rir_delegated" "$url" "$acq_mode" "$observed_at" "$serial" "$fetched_at" "$sha" "$count" <<'PY'
import os
import sys
from datetime import datetime, timezone

(
    prov_path,
    policy_path,
    max_age_raw,
    source_id,
    kind,
    url,
    acq_mode,
    observed_at,
    serial,
    fetched_at,
    sha,
    count,
) = sys.argv[1:13]

max_age_days = float(max_age_raw)
pub_status = "PUBLICATION_UNREVIEWED"
license_terms = ""
attr_req = "false"
attr_notice = ""

if os.path.isfile(policy_path):
    with open(policy_path, "r", encoding="utf-8") as pf:
        for line in pf:
            line = line.rstrip("\r\n")
            if not line or line.startswith("#"):
                continue
            cols = line.split("\t")
            if cols[0] == source_id:
                if len(cols) > 1 and cols[1]:
                    pub_status = cols[1]
                if len(cols) > 2:
                    license_terms = cols[2]
                if len(cols) > 3 and cols[3]:
                    attr_req = cols[3]
                if len(cols) > 4:
                    attr_notice = cols[4]
                break

stale_reason = ""
orig_snapshot = ""
if not observed_at:
    observed_at = "unknown"
    freshness = "UNKNOWN"
else:
    obs_dt = datetime.strptime(observed_at, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc)
    fet_dt = datetime.strptime(fetched_at, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc)
    if (fet_dt - obs_dt).total_seconds() > max_age_days * 86400.0:
        freshness = "STALE"
        stale_reason = f"upstream observation older than {max_age_raw} days"
        orig_snapshot = f"upstream-{observed_at[:10]}"
    else:
        freshness = "CURRENT"

fields = [
    source_id,
    kind,
    url,
    acq_mode,
    freshness,
    "VALID",
    observed_at,
    serial,
    fetched_at,
    sha,
    count,
    stale_reason,
    orig_snapshot,
    pub_status,
    license_terms,
    attr_req,
    attr_notice,
]
with open(prov_path, "a", encoding="utf-8", newline="\n") as out_f:
    out_f.write("\t".join(fields) + "\n")
PY
}

download_rir() {
  local rir="$1"
  local dest="$tmp/$rir"
  local candidate="$tmp/$rir.candidate"
  local url mode mode_flag rc fetched_at url_idx acq_mode

  url_idx=0
  while IFS= read -r url; do
    if [ "$url_idx" -eq 0 ]; then
      acq_mode="PRIMARY"
    else
      acq_mode="MIRROR"
    fi
    url_idx=$((url_idx + 1))

    for mode in default ipv4; do
      mode_flag=""
      if [ "$mode" = "ipv4" ]; then
        mode_flag="-4"
      fi

      printf 'Downloading %s (%s, %s): %s\n' "$rir" "$acq_mode" "$mode" "$url" >&2
      rc=0
      curl ${mode_flag:+"$mode_flag"} --fail --location --silent --show-error \
        --retry 2 --retry-delay 2 --connect-timeout 15 --max-time 300 \
        "$url" -o "$candidate" || rc=$?

      if [ "$rc" -ne 0 ]; then
        printf 'Download failed for %s (%s, %s) from %s (curl exit %d)\n' "$rir" "$acq_mode" "$mode" "$url" "$rc" >&2
        rm -f "$candidate"
        continue
      fi

      if validate_rir_file "$rir" "$candidate"; then
        fetched_at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
        mv "$candidate" "$dest"
        record_rir_provenance "$rir" "$url" "$acq_mode" "$dest" "$fetched_at"
        printf 'Downloaded and validated %s (%s, %s) from %s\n' "$rir" "$acq_mode" "$mode" "$url" >&2
        return 0
      fi

      printf 'Validation failed for %s (%s, %s) from %s\n' "$rir" "$acq_mode" "$mode" "$url" >&2
      rm -f "$candidate"
    done
  done < <(urls_for_rir "$rir")

  echo "Invalid or unreachable dataset: $rir" >&2
  return 1
}

for rir in "${rirs[@]}"; do
  download_rir "$rir"
done
merged="$out/delegated-rir-extended.txt"
{
  printf '# registry|cc|type|start|value|date|status|opaque-id\n'
  for rir in "${rirs[@]}"; do
    awk -F '|' -v rir="$rir" '$1 == rir && ($3 == "ipv4" || $3 == "ipv6" || $3 == "asn") && NF >= 7' "$tmp/$rir"
  done | LC_ALL=C sort -u
} > "$merged"
gzip -n -9 -c "$merged" > "$merged.gz"
write_sha256sums "$merged" "$merged.gz" > "$out/SHA256SUMS"
awk -F '|' '$3 == "ipv4" {v4++} $3 == "ipv6" {v6++} $3 == "asn" {asn++} END {printf "ipv4=%d\nipv6=%d\nasn=%d\n",v4,v6,asn}' "$merged" > "$out/counts.txt"
