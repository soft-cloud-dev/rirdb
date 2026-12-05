#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C
out="${1:-dist}"
mkdir -p "$out"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
rirs=(apnic arin lacnic afrinic ripencc)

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

download_rir() {
  local rir="$1"
  local dest="$tmp/$rir"
  local candidate="$tmp/$rir.candidate"
  local url mode mode_flag rc

  while IFS= read -r url; do
    for mode in default ipv4; do
      mode_flag=""
      if [ "$mode" = "ipv4" ]; then
        mode_flag="-4"
      fi

      printf 'Downloading %s (%s): %s\n' "$rir" "$mode" "$url" >&2
      rc=0
      curl ${mode_flag:+"$mode_flag"} --fail --location --silent --show-error \
        --retry 2 --retry-delay 2 --connect-timeout 15 --max-time 300 \
        "$url" -o "$candidate" || rc=$?

      if [ "$rc" -ne 0 ]; then
        printf 'Download failed for %s (%s) from %s (curl exit %d)\n' "$rir" "$mode" "$url" "$rc" >&2
        rm -f "$candidate"
        continue
      fi

      if validate_rir_file "$rir" "$candidate"; then
        mv "$candidate" "$dest"
        printf 'Downloaded and validated %s (%s) from %s\n' "$rir" "$mode" "$url" >&2
        return 0
      fi

      printf 'Validation failed for %s (%s) from %s\n' "$rir" "$mode" "$url" >&2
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
  done
} > "$merged"
gzip -n -9 -c "$merged" > "$merged.gz"
sha256sum "$merged" "$merged.gz" > "$out/SHA256SUMS"
awk -F '|' '$3 == "ipv4" {v4++} $3 == "ipv6" {v6++} $3 == "asn" {asn++} END {printf "ipv4=%d\nipv6=%d\nasn=%d\n",v4,v6,asn}' "$merged" > "$out/counts.txt"
