#!/usr/bin/env bash
set -uo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
builder="$script_dir/build-discord-update.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

failures=0
total=0
out="$work/out"
err="$work/err"
status=0

pr_json() {
  jq -n --arg body "$1" '{title: "feat: sample", html_url: "https://example.com/pr/1", body: $body}'
}

build() {
  pr_json "$1" | "$builder" > "$out" 2> "$err"
  status=$?
}

check() {
  local name=$1
  shift
  total=$((total + 1))
  if "$@"; then
    echo "ok   $name"
  else
    echo "FAIL $name"
    failures=$((failures + 1))
  fi
}

out_jq() { jq -e "$@" "$out" > /dev/null 2>&1; }
exit_is() { [ "$status" -eq "$1" ]; }
stdout_empty() { [ ! -s "$out" ]; }
stderr_has() { grep -q -- "$1" "$err"; }
description_units() {
  local n
  n=$(jq -r '(.embeds[0].description // "") | explode | map(if . >= 65536 then 2 else 1 end) | add // 0' "$out" 2>/dev/null)
  echo "${n:-0}"
}

body_with_notice() {
  printf '## 目的\n\n目的本文\n\n## ユーザー影響\n\n影響本文\n\n## お知らせ\n\n%s\n\n## テスト結果\n\nok\n' "$1"
}

body_without_notice=$'## 目的\n\n目的本文\n\n## ユーザー影響\n\n影響本文\n\n## テスト結果\n\nok\n'

notice_body=$'<!-- 先頭コメント\n複数行 -->\n\n  \n投稿本文1行目\r\n投稿本文2行目 <!-- 行内コメント -->\n\n  '
build "$(body_with_notice "$notice_body")"
check "notice: exits 0" exit_is 0
check "notice: title and url" out_jq '.embeds[0].title == "feat: sample" and .embeds[0].url == "https://example.com/pr/1"'
check "notice: description is trimmed and comment-free" out_jq '.embeds[0].description == "投稿本文1行目\n投稿本文2行目"'
check "notice: no carriage return" out_jq '.embeds[0].description | contains("\r") | not'
check "notice: no fields" out_jq '.embeds[0] | has("fields") | not'
check "notice: mentions disabled" out_jq '.allowed_mentions == {"parse": []}'

crlf_body=$'## お知らせ\r\n\r\nCRLF本文\r\n続き\r\n\r\n## 目的\r\n\r\nx\r\n'
build "$crlf_body"
check "notice: CRLF body is normalized" out_jq '.embeds[0].description == "CRLF本文\n続き"'

build $'## 目的\n\nx\n\n## お知らせ\n\n末尾の本文\n'
check "notice: last section is extracted" out_jq '.embeds[0].description == "末尾の本文"'

build "$body_without_notice"
check "fallback: exits 0" exit_is 0
check "fallback: purpose and impact fields" out_jq '.embeds[0].fields == [{"name": "目的", "value": "目的本文"}, {"name": "ユーザー影響", "value": "影響本文"}]'
check "fallback: no description" out_jq '.embeds[0] | has("description") | not'
check "fallback: mentions disabled" out_jq '.allowed_mentions == {"parse": []}'

build $'## ユーザー影響\n\n影響本文\n'
check "fallback: missing purpose fails" exit_is 1
check "fallback: missing purpose reports section" stderr_has "目的"
check "fallback: missing purpose prints nothing" stdout_empty

build $'## 目的\n\n目的本文\n\n## ユーザー影響\n\n<!-- 空 -->\n'
check "fallback: empty impact fails" exit_is 1
check "fallback: empty impact reports section" stderr_has "ユーザー影響"

build $'## 目的\n\n目的本文\n\n## お知らせ\n\n\n\n## ユーザー影響\n\n影響本文\n'
check "empty notice: exits 1" exit_is 1
check "empty notice: stderr names the section" stderr_has "お知らせ"
check "empty notice: stdout is empty" stdout_empty

build $'## お知らせ\n\n<!-- コメントのみ\n複数行 -->\n\n## 目的\n\nx\n\n## ユーザー影響\n\ny\n'
check "comment-only notice: exits 1" exit_is 1
check "comment-only notice: stderr names the section" stderr_has "お知らせ"
check "comment-only notice: stdout is empty" stdout_empty

suffix='…（全文はPRを参照）'

exact=$(jq -nr '"a" * 4096')
build "$(printf '## お知らせ\n\n%s\n' "$exact")"
check "truncate: exactly 4096 units is kept" out_jq --arg v "$exact" '.embeds[0].description == $v'

long=$(jq -nr '"a" * 4097')
build "$(printf '## お知らせ\n\n%s\n' "$long")"
check "truncate: 4097 units gets suffix" out_jq --arg s "$suffix" '.embeds[0].description | endswith($s)'
total=$((total + 1))
if [ "$(description_units)" -ge 1 ] && [ "$(description_units)" -le 4096 ]; then
  echo "ok   truncate: 4097 units fits in 4096"
else
  echo "FAIL truncate: 4097 units fits in 4096"
  failures=$((failures + 1))
fi

check_emoji_boundary() {
  local label=$1 lead=$2 desc
  desc=$(jq -nr --argjson n "$lead" '("a" * $n) + "😀" + ("b" * 100)')
  build "$(printf '## お知らせ\n\n%s\n' "$desc")"
  check "$label: exits 0" exit_is 0
  check "$label: ends with suffix" out_jq --arg s "$suffix" '.embeds[0].description | endswith($s)'
  check "$label: no lone surrogate or replacement char" out_jq '.embeds[0].description | explode | all(. != 65533 and (. < 55296 or . > 57343))'
  check "$label: body is a prefix of the input" out_jq --arg d "$desc" --arg s "$suffix" '.embeds[0].description | .[:(length - ($s | length))] as $head | $d | startswith($head)'
  total=$((total + 1))
  if [ "$(description_units)" -ge 1 ] && [ "$(description_units)" -le 4096 ]; then
    echo "ok   $label: fits in 4096 units"
  else
    echo "FAIL $label: fits in 4096 units"
    failures=$((failures + 1))
  fi
}

check_emoji_boundary "emoji straddling the budget" 4084
check_emoji_boundary "emoji just inside the budget" 4083

echo
echo "$((total - failures))/$total passed"
[ "$failures" -eq 0 ]
