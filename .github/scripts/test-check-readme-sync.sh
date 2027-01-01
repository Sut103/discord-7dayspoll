#!/usr/bin/env bash
set -uo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
checker="$script_dir/check-readme-sync.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

failures=0
total=0
out="$work/out"
err="$work/err"
changed="$work/changed"
status=0
en=
ja=
site=https://sut103.github.io/discord-7dayspoll

check() {
  local name=$1
  shift
  total=$((total + 1))
  if "$@"; then
    echo "ok   $name"
  else
    echo "FAIL $name"
    sed 's/^/     /' "$out" "$err"
    failures=$((failures + 1))
  fi
}

run() {
  (cd "$work" && "$checker" "$@") > "$out" 2> "$err"
  status=$?
}

compare() { run "$en" "$ja"; }

compare_changed() {
  printf '%s\n' "$@" > "$changed"
  run "$en" "$ja" "$changed"
}

exit_is() { [ "$status" -eq "$1" ]; }
no_warnings() { exit_is 0 && ! grep -q '^::warning' "$out"; }
warns_only() { exit_is 0 && [ "$(grep -c '^::warning' "$out")" -eq 1 ] && grep -qF "::warning file=$1::$2" "$out"; }

doc() {
  printf '%s\n' '# Title' '' '## Section' '' "$@"
}

reset_docs() {
  mkdir -p "$(dirname "$work/$en")" "$(dirname "$work/$ja")"
  doc 'See https://example.com/a and https://example.com/b' > "$work/$en"
  doc '参照: https://example.com/a と https://example.com/b' > "$work/$ja"
}

urls_in_docs() {
  reset_docs
  doc "$1" > "$work/$en"
  doc "$2" > "$work/$ja"
  compare
}

for pair in README.md:README.ja.md docs/en/index.md:docs/ja/index.md DEVELOPMENT.md:DEVELOPMENT.ja.md; do
  en=${pair%:*}
  ja=${pair#*:}

  reset_docs
  compare
  check "$en: matching versions pass" no_warnings

  compare_changed "$en" "$ja"
  check "$en: both versions changed" no_warnings

  compare_changed unrelated.txt
  check "$en: neither version changed" no_warnings

  compare_changed "$en"
  check "$en: only the English version changed" warns_only "$ja" "$en changed but $ja did not."

  compare_changed "$ja"
  check "$en: only the Japanese version changed" warns_only "$en" "$ja changed but $en did not."

  printf '%s\n' '### Extra' >> "$work/$ja"
  compare
  check "$en: heading count differs" warns_only "$ja" "Heading structure differs from $en: first mismatch at heading #3"

  reset_docs
  printf '%s\n' '# Title' '### Section' 'https://example.com/a https://example.com/b' > "$work/$ja"
  compare
  check "$en: heading level differs" warns_only "$ja" "Heading structure differs from $en: first mismatch at heading #2"

  reset_docs
  doc 'https://example.com/a https://example.com/c' > "$work/$ja"
  compare
  check "$en: URL differs" warns_only "$ja" "URLs differ from $en."

  reset_docs
  rm "$work/$ja"
  compare
  check "$en: Japanese version is missing" warns_only "$ja" "$ja not found."
done

en=README.md
ja=README.ja.md

reset_docs
printf '%s\n' '```bash' '# not a heading' '```' >> "$work/$en"
compare
check "heading in a code block is ignored" no_warnings

urls_in_docs 'https://example.com/a https://example.com/b' 'https://example.com/b https://example.com/a'
check "URL order differs" warns_only "$ja" "URLs differ"

urls_in_docs "[Guide]($site/en/) $site/en/#bot-permissions <$site/en/page.html>" \
  "[ガイド]($site/ja/) $site/ja/#bot-permissions <$site/ja/page.html>"
check "site URLs of each language pass" no_warnings

urls_in_docs "$site/en $site/en#vote" "$site/ja $site/ja#vote"
check "site URLs without a trailing slash pass" no_warnings

urls_in_docs "$site/english/" "$site/japanese/"
check "site paths that only start with a language differ" warns_only "$ja" "URLs differ"

urls_in_docs "https://sut103xgithub.io/discord-7dayspoll/en/" "$site/ja/"
check "similar host name differs" warns_only "$ja" "URLs differ"

urls_in_docs "$site/ja/" "$site/ja/"
check "English version points to the Japanese page" warns_only "$ja" "URLs differ"

urls_in_docs "$site/en/" "$site/en/"
check "Japanese version points to the English page" warns_only "$ja" "URLs differ"

urls_in_docs "$site/ja/" "$site/en/"
check "site languages are swapped" warns_only "$ja" "URLs differ"

urls_in_docs "$site/en/#vote" "$site/ja/#faq"
check "site URLs point to different anchors" warns_only "$ja" "URLs differ"

urls_in_docs "$site/en/" "$site/"
check "site URL without a language differs" warns_only "$ja" "URLs differ"

urls_in_docs "$site/en/" '参照先なし'
check "site URL is missing on one side" warns_only "$ja" "URLs differ"

urls_in_docs "$site/en/ https://example.com/en/" "$site/ja/ https://example.com/ja/"
check "language paths outside the site still differ" warns_only "$ja" "URLs differ"

urls_in_docs 'https://sut103.github.io/other/en/' 'https://sut103.github.io/other/ja/'
check "language paths of another site still differ" warns_only "$ja" "URLs differ"

urls_in_docs "https://example.com/?u=$site/en/" "https://example.com/?u=$site/ja/"
check "site URL inside another URL still differs" warns_only "$ja" "URLs differ"

reset_docs
run "$en"
check "usage: one argument exits 2" exit_is 2

run "$en" "$ja" no-such-file
check "usage: missing changed files list exits 2" exit_is 2

echo
echo "$((total - failures))/$total passed"
[ "$failures" -eq 0 ]
