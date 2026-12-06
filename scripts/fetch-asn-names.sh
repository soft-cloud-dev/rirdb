#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

out="${1:-dist}"
mkdir -p "$out"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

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
normalized="$tmp/asn-names.txt"

for entry in "${sources[@]}"; do
  name="${entry%%|*}"
  url="${entry#*|}"

  for mode in default ipv4; do
    mode_flag=""
    if [ "$mode" = "ipv4" ]; then
      mode_flag="-4"
    fi

    printf 'Downloading asn-names (%s, %s): %s\n' "$name" "$mode" "$url" >&2
    rc=0
    curl ${mode_flag:+"$mode_flag"} --fail --location --silent --show-error \
      --retry 2 --retry-delay 2 --connect-timeout 15 --max-time 300 \
      "$url" -o "$candidate" || rc=$?

    if [ "$rc" -ne 0 ]; then
      printf 'Download failed for asn-names (%s, %s) from %s (curl exit %d)\n' "$name" "$mode" "$url" "$rc" >&2
      rm -f "$candidate"
      continue
    fi

    if normalize_asn_names "$candidate" "$normalized"; then
      mv "$normalized" "$out/asn-names.txt"
      gzip -n -9 -c "$out/asn-names.txt" > "$out/asn-names.txt.gz"
      printf 'Downloaded and validated asn-names (%s, %s) from %s\n' "$name" "$mode" "$url" >&2
      exit 0
    fi

    printf 'Validation failed for asn-names (%s, %s) from %s\n' "$name" "$mode" "$url" >&2
    rm -f "$candidate" "$normalized"
  done
done

echo "Invalid or unreachable AS names dataset" >&2
exit 1
