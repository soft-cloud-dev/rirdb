#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

out="${1:-dist}"
provenance_tsv="${PROVENANCE_TSV:-}"
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
policy_file="${SOURCES_POLICY_TSV:-$script_dir/../config/sources-policy.tsv}"
max_source_age_days="${MAX_SOURCE_AGE_DAYS:-7}"
mkdir -p "$out"
if [ -n "$provenance_tsv" ]; then
  mkdir -p "$(dirname "$provenance_tsv")"
fi
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

sha256_of_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

parse_last_modified_iso() {
  local headers_file="$1"
  python3 - "$headers_file" <<'PY'
import email.utils
import sys
from datetime import timezone

headers_path = sys.argv[1]
last_mod = ""
with open(headers_path, "r", encoding="utf-8", errors="replace") as f:
    for line in f:
        if line.lower().startswith("last-modified:"):
            last_mod = line.split(":", 1)[1].strip()

if last_mod:
    try:
        dt = email.utils.parsedate_to_datetime(last_mod)
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=timezone.utc)
        print(dt.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"))
        sys.exit(0)
    except Exception:
        pass
print("")
PY
}

sources=(
  "ripe|https://ftp.ripe.net/ripe/asnames/asn.txt"
  "apnic|https://thyme.apnic.net/current/data-used-autnums"
  "potaroo|https://bgp.potaroo.net/cidr/autnums.html"
)

normalize_asn_names() {
  local raw_file="$1"
  local dest_file="$2"

  python3 - "$raw_file" "$dest_file" <<'PY'
import html
import re
import sys

raw_path, dest_path = sys.argv[1], sys.argv[2]

TAG_RE = re.compile(r"<[^>]+>")
LINE_RE = re.compile(r"^\s*(?:AS)?(\d+)\s+(.*?)(?:,\s*([A-Z]{2}))?\s*$")
HANDLE_RE = re.compile(r"^(AS[A-Z0-9_-]+|[A-Z0-9]*[-_][A-Z0-9_-]+|[A-Z]+[0-9]+[A-Z0-9]*)$")

def split_desc(desc: str) -> tuple[str, str]:
    desc = desc.strip()
    if not desc or desc in ("-", "-Reserved AS-"):
        return "", ""
    if " - " in desc:
        handle, name = desc.split(" - ", 1)
        return handle.strip(), name.strip()
    parts = desc.split(None, 1)
    if len(parts) == 1:
        return "", parts[0]
    tok, rest = parts[0], parts[1].strip()
    if HANDLE_RE.match(tok):
        return tok, rest
    return "", desc

def clean_field(value: str) -> str:
    return value.replace("|", "/").replace("\r", " ").replace("\n", " ").strip()

records: dict[int, tuple[str, str, str]] = {}
with open(raw_path, "r", encoding="utf-8", errors="replace") as f:
    for line in f:
        if "<" in line and ">" in line:
            line = html.unescape(TAG_RE.sub("", line))
        m = LINE_RE.match(line)
        if not m:
            continue
        asn = int(m.group(1))
        if asn in records:
            continue
        handle, name = split_desc(m.group(2))
        name = name.rstrip(",").strip()
        if not name:
            continue
        cc = m.group(3) or ""
        records[asn] = (clean_field(handle), clean_field(name), cc)

if len(records) < 50000:
    sys.stderr.write(f"Validation failed: only {len(records)} ASN name records parsed\n")
    sys.exit(1)

with open(dest_path, "w", encoding="utf-8", newline="\n") as out_f:
    out_f.write("# asn|handle|name|cc\n")
    for asn in sorted(records):
        handle, name, cc = records[asn]
        out_f.write(f"{asn}|{handle}|{name}|{cc}\n")
PY
}

candidate="$tmp/raw"
headers="$tmp/headers"
normalized="$tmp/asn-names.txt"

src_idx=0
for entry in "${sources[@]}"; do
  name="${entry%%|*}"
  url="${entry#*|}"
  if [ "$src_idx" -eq 0 ]; then
    acq_mode="PRIMARY"
  else
    acq_mode="MIRROR"
  fi
  src_idx=$((src_idx + 1))

  for mode in default ipv4; do
    mode_flag=""
    if [ "$mode" = "ipv4" ]; then
      mode_flag="-4"
    fi

    printf 'Downloading asn-names (%s, %s, %s): %s\n' "$name" "$acq_mode" "$mode" "$url" >&2
    rc=0
    curl ${mode_flag:+"$mode_flag"} --fail --location --silent --show-error \
      --retry 2 --retry-delay 2 --connect-timeout 15 --max-time 300 \
      -D "$headers" "$url" -o "$candidate" || rc=$?

    if [ "$rc" -ne 0 ]; then
      printf 'Download failed for asn-names (%s, %s, %s) from %s (curl exit %d)\n' "$name" "$acq_mode" "$mode" "$url" "$rc" >&2
      rm -f "$candidate" "$headers"
      continue
    fi

    if normalize_asn_names "$candidate" "$normalized"; then
      fetched_at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
      if [ -n "$provenance_tsv" ]; then
        raw_sha="$(sha256_of_file "$candidate")"
        observed_at="$(parse_last_modified_iso "$headers")"
        rec_count="$(awk '!/^#/ {c++} END {print c+0}' "$normalized")"
        python3 - "$provenance_tsv" "$policy_file" "$max_source_age_days" \
          "asn_names_${name}" "asn_names" "$url" "$acq_mode" "$observed_at" "$fetched_at" "$raw_sha" "$rec_count" <<'PY'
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
    fetched_at,
    sha,
    count,
) = sys.argv[1:12]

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
    "",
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
      fi

      mv "$normalized" "$out/asn-names.txt"
      gzip -n -9 -c "$out/asn-names.txt" > "$out/asn-names.txt.gz"
      printf 'Downloaded and validated asn-names (%s, %s, %s) from %s\n' "$name" "$acq_mode" "$mode" "$url" >&2
      exit 0
    fi

    printf 'Validation failed for asn-names (%s, %s, %s) from %s\n' "$name" "$acq_mode" "$mode" "$url" >&2
    rm -f "$candidate" "$headers" "$normalized"
  done
done

echo "Invalid or unreachable AS names dataset" >&2
exit 1
