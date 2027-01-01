#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -lt 2 ] || [ "$#" -gt 3 ]; then
  echo "usage: $0 <english-file> <japanese-file> [changed-files-list]" >&2
  exit 2
fi

en=$1
ja=$2
changed_list=${3-}
site=https://sut103.github.io/discord-7dayspoll

if [ -n "$changed_list" ] && [ ! -f "$changed_list" ]; then
  echo "file not found: $changed_list" >&2
  exit 2
fi

warnings=0

warn() {
  echo "::warning file=$1::$2"
  warnings=$((warnings + 1))
}

heading_levels() {
  awk '
    /^[[:space:]]*(```|~~~)/ { in_fence = !in_fence; next }
    in_fence { next }
    match($0, /^#+/) && RLENGTH <= 6 && (length($0) == RLENGTH || substr($0, RLENGTH + 1, 1) ~ /[[:space:]]/) {
      print RLENGTH
    }
  ' "$1"
}

# Each version links to the published site pages in its own language.
urls() {
  { grep -oE "https?://[^][:space:])>\"'<\`]+" "$1" || true; } | sed -E "s,^${site//./\\.}/$2([/?#]|\$),$site/<lang>\1,"
}

if [ -n "$changed_list" ]; then
  en_changed=false
  ja_changed=false
  grep -qxF -- "$en" "$changed_list" && en_changed=true
  grep -qxF -- "$ja" "$changed_list" && ja_changed=true
  if [ "$en_changed" = true ] && [ "$ja_changed" = false ]; then
    warn "$ja" "$en changed but $ja did not. Sync both versions in the same PR."
  elif [ "$en_changed" = false ] && [ "$ja_changed" = true ]; then
    warn "$en" "$ja changed but $en did not. Sync both versions in the same PR."
  fi
fi

for f in "$en" "$ja"; do
  if [ ! -f "$f" ]; then
    warn "$f" "$f not found. Both language versions must exist."
    exit 0
  fi
done

en_levels=$(heading_levels "$en")
ja_levels=$(heading_levels "$ja")
if [ "$en_levels" != "$ja_levels" ]; then
  mismatch=$(paste -d' ' <(echo "$en_levels") <(echo "$ja_levels") | awk '
    { split($0, p, " "); if (p[1] != p[2]) { print NR; exit } }
  ')
  en_count=$(echo "$en_levels" | grep -c . || true)
  ja_count=$(echo "$ja_levels" | grep -c . || true)
  if [ -z "$mismatch" ]; then
    mismatch=$(( (en_count < ja_count ? en_count : ja_count) + 1 ))
  fi
  warn "$ja" "Heading structure differs from $en: first mismatch at heading #$mismatch ($en has $en_count headings, $ja has $ja_count)."
fi

if [ "$(urls "$en" en)" != "$(urls "$ja" ja)" ]; then
  warn "$ja" "URLs differ from $en. Keep the same URLs in the same order in both versions."
fi

if [ "$warnings" -eq 0 ]; then
  echo "$en and $ja are in sync."
fi
