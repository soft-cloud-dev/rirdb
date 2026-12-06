#!/usr/bin/env bash
set -euo pipefail

dataset_gz="${1:?delegated-rir-extended.txt.gz path required}"
counts_txt="${2:?counts.txt path required}"
tag="${3:?release tag required}"
day="${4:?UTC date required}"
out="${5:-_site}"
asn_names_gz="${6:-$(dirname "$dataset_gz")/asn-names.txt.gz}"

rm -rf "$out"
mkdir -p "$out"

cp site/index.html site/styles.css site/app.js site/worker.js "$out/"
cp "$dataset_gz" "$out/delegated-rir-extended.txt.gz"
if [ -f "$asn_names_gz" ]; then
  cp "$asn_names_gz" "$out/asn-names.txt.gz"
fi
touch "$out/.nojekyll"

ipv4="$(awk -F '=' '$1 == "ipv4" { print $2 }' "$counts_txt")"
ipv6="$(awk -F '=' '$1 == "ipv6" { print $2 }' "$counts_txt")"
asn="$(awk -F '=' '$1 == "asn" { print $2 }' "$counts_txt")"

printf '{"tag":"%s","day":"%s","counts":{"ipv4":%d,"ipv6":%d,"asn":%d}}\n' \
  "$tag" "$day" "${ipv4:-0}" "${ipv6:-0}" "${asn:-0}" > "$out/meta.json"
