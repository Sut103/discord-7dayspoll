#!/usr/bin/env bash
set -uo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
notifier="$script_dir/discord-updates.sh"
workflow="$script_dir/../workflows/discord-updates.yml"
deploy_workflow="$script_dir/../workflows/deploy.yml"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

failures=0
total=0
out="$work/out"
err="$work/err"
status=0

repo_name="owner/repo"
webhook="https://discord.example/api/webhooks/123/SECRET-WEBHOOK-TOKEN"
fix="$work/fixture"
bin="$work/bin"
repo="$work/repo"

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

exit_is() { [ "$status" -eq "$1" ]; }
stdout_is() { [ "$(cat "$out")" = "$1" ]; }
stdout_empty() { [ ! -s "$out" ]; }
log_has() { grep -qF -- "$1" "$out" "$err"; }
summary_has() { grep -qF -- "$1" "$fix/summary"; }
posted_are() { [ "$(cat "$fix/posted" 2> /dev/null | tr '\n' ' ')" = "$1" ]; }
nothing_posted() { [ ! -s "$fix/posted" ]; }
labels_are() {
  [ "$(jq -c '[.labels[].name] | sort' "$fix/pulls/$1.json")" = "$2" ]
}
webhook_not_logged() {
  ! grep -qF "SECRET-WEBHOOK-TOKEN" "$out" "$err" "$fix/summary" "$fix/gh.log"
}
response_not_logged() {
  ! grep -qE "RAW-(BODY|HEADER)-MARKER" "$out" "$err" "$fix/summary" "$fix/gh.log"
}
sleeps_are() { [ "$(cat "$fix/sleeps" 2> /dev/null | tr '\n' ' ')" = "$1" ]; }
attempts_are() { [ "$(cat "$fix/attempts" 2> /dev/null | tr '\n' ' ')" = "$1" ]; }
webhook_was_target() {
  [ -s "$fix/curl-urls" ] && ! grep -qvxF "$webhook" "$fix/curl-urls"
}
gh_called() { grep -qF -- "$1" "$fix/gh.log"; }
json_true() { jq -e "$@" > /dev/null; }

mkdir -p "$bin"
cat > "$bin/gh" << 'STUB'
#!/usr/bin/env bash
set -uo pipefail
fix=$FIXTURE
repo=$FIXTURE_REPO
echo "$*" >> "$fix/gh.log"
[ "${1-}" = api ] || exit 99
shift
method=GET jqexpr="" input="" path=""
while [ "$#" -gt 0 ]; do
  case $1 in
    --method|-X) method=$2; shift 2 ;;
    --paginate) shift ;;
    --jq|-q) jqexpr=$2; shift 2 ;;
    --input) input=$2; shift 2 ;;
    -*) echo "unexpected flag $1" >&2; exit 97 ;;
    *) path=$1; shift ;;
  esac
done
body=""
if [ "$input" = "-" ]; then body=$(cat); elif [ -n "$input" ]; then body=$(cat "$input"); fi
key="$method ${path%%\?*}"
if [ -f "$fix/fail" ] && grep -qxF "$key" "$fix/fail"; then
  echo "gh: Server Error (HTTP 500)" >&2
  exit 1
fi
emit() { if [ -n "$jqexpr" ]; then jq -r "$jqexpr"; else cat; fi; }
case "$key" in
  "GET repos/$repo/actions/runs/"*/attempts/*/jobs)
    emit < "$fix/jobs.json"
    ;;
  "GET repos/$repo/check-runs/"*/annotations)
    id=${key#"GET repos/$repo/check-runs/"}
    id=${id%/annotations}
    if [ -f "$fix/annotations-$id.json" ]; then emit < "$fix/annotations-$id.json"; else echo '[]' | emit; fi
    ;;
  "GET repos/$repo/pulls")
    if [ -f "$fix/pulls-list.json" ]; then emit < "$fix/pulls-list.json"; else jq -s . "$fix"/pulls/*.json | emit; fi
    ;;
  "GET repos/$repo/pulls/"*)
    n=${key##*/}
    if [ ! -f "$fix/pulls/$n.json" ]; then echo "gh: Not Found (HTTP 404)" >&2; exit 1; fi
    emit < "$fix/pulls/$n.json"
    ;;
  "GET repos/$repo/labels")
    emit < "$fix/labels.json"
    ;;
  "POST repos/$repo/labels")
    jq --argjson l "$body" '. + [$l]' "$fix/labels.json" > "$fix/labels.tmp" && mv "$fix/labels.tmp" "$fix/labels.json"
    if [ -f "$fix/label-created-concurrently" ]; then
      echo "gh: Validation Failed (HTTP 422)" >&2
      exit 1
    fi
    echo "$body"
    ;;
  "POST repos/$repo/issues/"*/labels)
    n=${key#"POST repos/$repo/issues/"}
    n=${n%/labels}
    [ -f "$fix/pulls/$n.json" ] || { echo "gh: Not Found (HTTP 404)" >&2; exit 1; }
    names=$(jq -r '.labels[]' <<< "$body")
    while IFS= read -r l; do
      jq -e --arg l "$l" 'any(.[]; .name == $l)' "$fix/labels.json" > /dev/null || { echo "label $l missing" >&2; exit 1; }
    done <<< "$names"
    jq --argjson b "$body" '.labels = (.labels + ($b.labels | map({name: .})) | unique_by(.name))' "$fix/pulls/$n.json" > "$fix/pr.tmp" \
      && mv "$fix/pr.tmp" "$fix/pulls/$n.json"
    jq '.labels' "$fix/pulls/$n.json"
    ;;
  "DELETE repos/$repo/issues/"*/labels/*)
    rest=${key#"DELETE repos/$repo/issues/"}
    n=${rest%%/*}
    name=$(printf '%b' "${rest##*/labels/}" | sed 's/%3A/:/g')
    jq -e --arg l "$name" 'any(.labels[]; .name == $l)' "$fix/pulls/$n.json" > /dev/null || { echo "gh: Label does not exist (HTTP 404)" >&2; exit 1; }
    jq --arg l "$name" '.labels |= map(select(.name != $l))' "$fix/pulls/$n.json" > "$fix/pr.tmp" && mv "$fix/pr.tmp" "$fix/pulls/$n.json"
    jq '.labels' "$fix/pulls/$n.json"
    ;;
  *)
    echo "unexpected request: $key" >&2
    exit 98
    ;;
esac
STUB

cat > "$bin/curl" << 'STUB'
#!/usr/bin/env bash
fix=$FIXTURE
data="" output="" headers="" url="" fail=false
while [ "$#" -gt 0 ]; do
  case $1 in
    --data-binary) data=${2#@}; shift 2 ;;
    --output|-o) output=$2; shift 2 ;;
    --dump-header|-D) headers=$2; shift 2 ;;
    --write-out|-w|--max-time|--proto|--request|-X|--header|-H) shift 2 ;;
    --fail|-f) fail=true; shift ;;
    -*) shift ;;
    *) url=$1; shift ;;
  esac
done
respond() {
  local code=$1 body=$2 extra=${3-}
  printf '%s' "$body" > "$output"
  [ -z "$headers" ] || printf 'HTTP/2 %s\r\nx-raw-header: RAW-HEADER-MARKER\r\n%s\r\n' "$code" "$extra" > "$headers"
  printf '%s' "$code"
  if [ "$fail" = true ] && [ "$code" -ge 400 ]; then exit 22; fi
  exit 0
}
echo "$url" >> "$fix/curl-urls"
title=$(jq -r '.embeds[0].title' "$data")
echo "$title" >> "$fix/attempts"
if [ -s "$fix/curl-429" ]; then
  IFS='|' read -r retry_after body < "$fix/curl-429"
  sed -i 1d "$fix/curl-429"
  extra=""
  [ -z "$retry_after" ] || extra=$(printf 'retry-after: %s\r\n' "$retry_after")
  respond 429 "$body" "$extra"
fi
if [ -f "$fix/curl-fail" ] && grep -qxF "$title" "$fix/curl-fail"; then
  respond 400 '{"message": "Invalid Form Body RAW-BODY-MARKER", "code": 50035}'
fi
echo "$title" >> "$fix/posted"
cp "$data" "$fix/payload-${title// /-}.json"
respond 204 ""
STUB

cat > "$bin/sleep" << 'STUB'
#!/usr/bin/env bash
echo "$*" >> "$FIXTURE/sleeps"
STUB
chmod +x "$bin/gh" "$bin/curl" "$bin/sleep"

gitc() { git -C "$repo" -c user.name=test -c user.email=test@example.com -c commit.gpgsign=false "$@"; }
commit_as() {
  echo "$1" >> "$repo/history.txt"
  gitc add -A
  gitc commit -q -m "$1"
  gitc rev-parse HEAD
}

git init -q -b main "$repo"
c_base=$(commit_as "base")
c_pr1=$(commit_as "pr 1")
mkdir -p "$repo/.github/scripts"
echo "notifier" > "$repo/.github/scripts/discord-updates.sh"
c_pr10=$(commit_as "pr 10 adds the notifier")
c_pr11=$(commit_as "pr 11")
c_pr12=$(commit_as "pr 12")
c_pr13=$(commit_as "pr 13")
c_pr14=$(commit_as "pr 14")
c_pr15=$(commit_as "pr 15")
missing_sha="ffffffffffffffffffffffffffffffffffffffff"

notice_body=$'## 目的\n\nx\n\n## ユーザー影響\n\ny\n\n## お知らせ\n\nお知らせ本文\n'
fallback_body=$'## 目的\n\n目的本文\n\n## ユーザー影響\n\n影響本文\n'

add_pr() {
  local n=$1 sha=$2 merged_at=$3 labels=$4 body=${5-$notice_body} base=${6-main}
  jq -n --argjson n "$n" --arg sha "$sha" --arg merged_at "$merged_at" --argjson labels "$labels" \
    --arg body "$body" --arg base "$base" \
    '{number: $n, title: "PR \($n)", html_url: "https://github.com/owner/repo/pull/\($n)", body: $body,
      state: "closed", merged: ($merged_at != ""), merged_at: (if $merged_at == "" then null else $merged_at end),
      merge_commit_sha: $sha, base: {ref: $base}, labels: ($labels | map({name: .}))}' \
    > "$fix/pulls/$n.json"
}

reset_fixture() {
  rm -rf "$fix"
  mkdir -p "$fix/pulls"
  : > "$fix/gh.log"
  : > "$fix/summary"
  jq -n '[{name: "user-facing"}]' > "$fix/labels.json"
  add_pr 1 "$c_pr1" "2026-01-01T00:00:00Z" '["user-facing"]'
  add_pr 10 "$c_pr10" "2026-01-02T00:00:00Z" '[]'
  add_pr 11 "$c_pr11" "2026-01-03T00:00:00Z" '["user-facing"]'
  add_pr 12 "$c_pr12" "2026-01-04T00:00:00Z" '[]'
  add_pr 13 "$c_pr13" "2026-01-05T00:00:00Z" '["user-facing"]' "$fallback_body"
  add_pr 14 "$c_pr14" "2026-01-06T00:00:00Z" '["user-facing", "discord:processed"]'
  add_pr 15 "$c_pr15" "2026-01-07T00:00:00Z" '["user-facing"]'
  add_pr 16 "$missing_sha" "2026-01-05T12:00:00Z" '["user-facing"]'
  add_pr 17 "$c_pr13" "" '["user-facing"]'
  add_pr 18 "$c_pr13" "2026-01-05T06:00:00Z" '["user-facing"]' "$notice_body" "develop"
}

run_notifier() {
  (cd "$repo" && PATH="$bin:$PATH" FIXTURE="$fix" FIXTURE_REPO="$repo_name" REPOSITORY="$repo_name" \
    WEBHOOK_URL="${hook-$webhook}" GITHUB_STEP_SUMMARY="$fix/summary" "$notifier" "$@") > "$out" 2> "$err"
  status=$?
}

deployed_annotation() {
  jq -n --arg sha "$1" \
    '[{annotation_level: "notice", title: "Deployed", message: "Commit \($sha) (ghcr.io/owner/repo:sha-\($sha[:7])@sha256:\("0" * 64)) via instance reset."}]'
}

jobs_json() {
  jq -n --argjson conclusion "\"$1\"" \
    '{total_count: 2, jobs: [
      {id: 101, name: "deploy / prepare", conclusion: "success", check_run_url: "https://api.github.com/repos/owner/repo/check-runs/101"},
      {id: 102, name: "deploy / deploy", conclusion: $conclusion, check_run_url: "https://api.github.com/repos/owner/repo/check-runs/102"}]}'
}

# deployed-commit

reset_fixture
jobs_json success > "$fix/jobs.json"
deployed_annotation "$c_pr13" > "$fix/annotations-102.json"
run_notifier deployed-commit 555 1
check "deployed-commit: exits 0" exit_is 0
check "deployed-commit: prints the deployed commit" stdout_is "$c_pr13"
check "deployed-commit: reads the given attempt" gh_called "repos/$repo_name/actions/runs/555/attempts/1/jobs"

reset_fixture
jobs_json success > "$fix/jobs.json"
jq -n '[{annotation_level: "notice", title: "Deployment superseded", message: "main has moved; skipped."}]' > "$fix/annotations-102.json"
jq -n '[{annotation_level: "notice", title: "Deployment skipped", message: "deploy settings are incomplete."}]' > "$fix/annotations-101.json"
run_notifier deployed-commit 555 1
check "deployed-commit: superseded or skipped run exits 0" exit_is 0
check "deployed-commit: superseded or skipped run prints nothing" stdout_empty

reset_fixture
jobs_json failure > "$fix/jobs.json"
deployed_annotation "$c_pr13" > "$fix/annotations-102.json"
run_notifier deployed-commit 555 2
check "deployed-commit: failed deploy job exits 0" exit_is 0
check "deployed-commit: failed deploy job prints nothing" stdout_empty

reset_fixture
jobs_json success > "$fix/jobs.json"
jq -n '[{annotation_level: "notice", title: "Deployed", message: "Commit unknown via instance reset."}]' > "$fix/annotations-102.json"
run_notifier deployed-commit 555 1
check "deployed-commit: unparsable Deployed notice fails" exit_is 1
check "deployed-commit: unparsable Deployed notice prints nothing" stdout_empty

reset_fixture
jobs_json success > "$fix/jobs.json"
deployed_annotation "$c_pr13" > "$fix/annotations-102.json"
echo "GET repos/$repo_name/check-runs/102/annotations" > "$fix/fail"
run_notifier deployed-commit 555 1
check "deployed-commit: API failure fails" exit_is 1
check "deployed-commit: API failure prints nothing" stdout_empty

for args in "abc 1" "555 0" "555"; do
  reset_fixture
  # shellcheck disable=SC2086
  run_notifier deployed-commit $args
  check "deployed-commit: invalid arguments '$args' exit 2" exit_is 2
done

check "deploy.yml emits the Deployed notice that deployed-commit parses" \
  grep -qF '::notice title=Deployed::Commit $COMMIT (' "$deploy_workflow"

# auto

reset_fixture
run_notifier auto "$c_pr14"
check "auto: exits 0" exit_is 0
check "auto: posts eligible PRs in merge order" posted_are "PR 11 PR 13 "
check "auto: posted PR is labeled processed" labels_are 11 '["discord:processed","user-facing"]'
check "auto: fallback PR is labeled processed" labels_are 13 '["discord:processed","user-facing"]'
check "auto: PR merged before the notifier is untouched" labels_are 1 '["user-facing"]'
check "auto: PR without user-facing is untouched" labels_are 12 '[]'
check "auto: PR not in the deployed commit is untouched" labels_are 15 '["user-facing"]'
check "auto: PR whose merge commit is unknown is untouched" labels_are 16 '["user-facing"]'
check "auto: unmerged PR is untouched" labels_are 17 '["user-facing"]'
check "auto: PR into another base is untouched" labels_are 18 '["user-facing"]'
check "auto: creates the labels" json_true '[.[].name] | index("discord:processed") and index("discord:failed")' "$fix/labels.json"
check "auto: posts to the webhook" webhook_was_target
check "auto: webhook URL is not logged" webhook_not_logged
check "auto: payload is built by build-discord-update.sh" \
  json_true '.embeds[0].description == "お知らせ本文" and .embeds[0].url == "https://github.com/owner/repo/pull/11" and .allowed_mentions == {"parse": []}' "$fix/payload-PR-11.json"
check "auto: fallback payload keeps the fields" \
  json_true '.embeds[0].fields == [{"name": "目的", "value": "目的本文"}, {"name": "ユーザー影響", "value": "影響本文"}]' "$fix/payload-PR-13.json"
check "auto: summary lists posted PRs" summary_has "#11"

: > "$fix/posted"
run_notifier auto "$c_pr14"
check "auto again: exits 0" exit_is 0
check "auto again: does not repost processed PRs" nothing_posted

run_notifier auto "$c_pr15"
check "auto later deploy: exits 0" exit_is 0
check "auto later deploy: posts only the newly deployed PR" posted_are "PR 15 "

reset_fixture
run_notifier auto "$c_pr11"
check "auto earlier commit: posts only PRs in that commit" posted_are "PR 11 "
: > "$fix/posted"
run_notifier auto "$c_pr15"
check "auto skipped deploy: later deploy posts the PRs it skipped" posted_are "PR 13 PR 15 "

reset_fixture
run_notifier auto "$c_pr10"
check "auto deploying the notifier commit: exits 0" exit_is 0
check "auto deploying the notifier commit: posts nothing" nothing_posted

for c in "$c_base" "$c_pr1"; do
  reset_fixture
  run_notifier auto "$c"
  check "auto rollback before the notifier: exits 0" exit_is 0
  check "auto rollback before the notifier: posts nothing" nothing_posted
  check "auto rollback before the notifier: labels nothing" labels_are 1 '["user-facing"]'
done

reset_fixture
run_notifier auto "$c_pr14"
: > "$fix/posted"
run_notifier auto "$c_pr11"
check "auto rollback after notifying: exits 0" exit_is 0
check "auto rollback after notifying: posts nothing" nothing_posted

reset_fixture
echo "PR 11" > "$fix/curl-fail"
run_notifier auto "$c_pr14"
check "auto post failure: exits 1" exit_is 1
check "auto post failure: other PRs are still posted" posted_are "PR 13 "
check "auto post failure: failed PR is labeled processed and failed" labels_are 11 '["discord:failed","discord:processed","user-facing"]'
check "auto post failure: posted PR is not labeled failed" labels_are 13 '["discord:processed","user-facing"]'
check "auto post failure: error names the PR" log_has "::error::"
check "auto post failure: error names the failed PR" log_has "#11"
check "auto post failure: summary names the failed PR" summary_has "#11"
check "auto post failure: webhook URL is not logged" webhook_not_logged
check "auto post failure: response is not logged" response_not_logged
rm "$fix/curl-fail"
: > "$fix/posted"
run_notifier auto "$c_pr14"
check "auto after failure: does not retry automatically" nothing_posted
run_notifier manual 11
check "manual resend: exits 0" exit_is 0
check "manual resend: posts the failed PR" posted_are "PR 11 "
check "manual resend: clears the failed label" labels_are 11 '["discord:processed","user-facing"]'

reset_fixture
printf '%s|%s\n' "" '{"message": "You are being rate limited. RAW-BODY-MARKER", "retry_after": 1.2, "global": false}' > "$fix/curl-429"
run_notifier auto "$c_pr14"
check "auto rate limited: exits 0" exit_is 0
check "auto rate limited: waits for retry_after rounded up" sleeps_are "2 "
check "auto rate limited: retries and posts every PR" posted_are "PR 11 PR 13 "
check "auto rate limited: retried PR is not labeled failed" labels_are 11 '["discord:processed","user-facing"]'
check "auto rate limited: response is not logged" response_not_logged
check "auto rate limited: webhook URL is not logged" webhook_not_logged

reset_fixture
printf '%s|%s\n' "3" 'RAW-BODY-MARKER not json' > "$fix/curl-429"
run_notifier auto "$c_pr14"
check "auto rate limited without retry_after: waits for the Retry-After header" sleeps_are "3 "
check "auto rate limited without retry_after: posts every PR" posted_are "PR 11 PR 13 "
check "auto rate limited without retry_after: response is not logged" response_not_logged

reset_fixture
printf '%s|%s\n' "RAW-HEADER-MARKER" '{"retry_after": "1; id"}' > "$fix/curl-429"
run_notifier auto "$c_pr14"
check "auto rate limited with invalid values: waits for the default" sleeps_are "5 "
check "auto rate limited with invalid values: posts every PR" posted_are "PR 11 PR 13 "
check "auto rate limited with invalid values: response is not logged" response_not_logged

reset_fixture
printf '%s|%s\n' "" '{"retry_after": 120}' > "$fix/curl-429"
run_notifier auto "$c_pr14"
check "auto rate limited too long: exits 1" exit_is 1
check "auto rate limited too long: does not wait" sleeps_are ""
check "auto rate limited too long: other PRs are still posted" posted_are "PR 13 "
check "auto rate limited too long: PR is labeled failed" labels_are 11 '["discord:failed","discord:processed","user-facing"]'
check "auto rate limited too long: error names the PR" log_has "#11"

for retry_after in '{"retry_after": 1e30}' '{"retry_after": 12345678}'; do
  reset_fixture
  printf '%s|%s\n' "" "$retry_after" > "$fix/curl-429"
  run_notifier auto "$c_pr14"
  check "auto rate limited for $retry_after: exits 1" exit_is 1
  check "auto rate limited for $retry_after: does not wait" sleeps_are ""
done

reset_fixture
printf '%s|%s\n' "99999999" 'not json' > "$fix/curl-429"
run_notifier auto "$c_pr14"
check "auto rate limited by a long Retry-After header: does not wait" sleeps_are ""
check "auto rate limited by a long Retry-After header: PR is labeled failed" labels_are 11 '["discord:failed","discord:processed","user-facing"]'

reset_fixture
for _ in 1 2 3 4; do printf '%s|%s\n' "" '{"retry_after": 1}'; done > "$fix/curl-429"
run_notifier auto "$c_pr14"
check "auto rate limited repeatedly: exits 1" exit_is 1
check "auto rate limited repeatedly: retries a bounded number of times" attempts_are "PR 11 PR 11 PR 11 PR 11 PR 13 "
check "auto rate limited repeatedly: waits between attempts" sleeps_are "1 1 1 "
check "auto rate limited repeatedly: other PRs are still posted" posted_are "PR 13 "
check "auto rate limited repeatedly: PR is labeled failed" labels_are 11 '["discord:failed","discord:processed","user-facing"]'
check "auto rate limited repeatedly: error reports HTTP 429" log_has "HTTP 429"


reset_fixture
add_pr 11 "$c_pr11" "2026-01-03T00:00:00Z" '["user-facing"]' $'## 目的\n\nx\n'
run_notifier auto "$c_pr14"
check "auto invalid body: exits 1" exit_is 1
check "auto invalid body: other PRs are still posted" posted_are "PR 13 "
check "auto invalid body: PR is labeled processed and failed" labels_are 11 '["discord:failed","discord:processed","user-facing"]'

reset_fixture
echo "POST repos/$repo_name/issues/11/labels" > "$fix/fail"
run_notifier auto "$c_pr14"
check "auto label failure: exits 1" exit_is 1
check "auto label failure: PR is not posted without the label" posted_are "PR 13 "
check "auto label failure: PR stays unprocessed" labels_are 11 '["user-facing"]'

reset_fixture
jq -s . "$fix"/pulls/*.json > "$fix/pulls-list.json"
add_pr 11 "$c_pr11" "2026-01-03T00:00:00Z" '["user-facing", "discord:processed"]'
run_notifier auto "$c_pr14"
check "auto stale list: exits 0" exit_is 0
check "auto stale list: rechecks the label before posting" posted_are "PR 13 "

reset_fixture
jq -s . "$fix"/pulls/*.json > "$fix/pulls-list.json"
add_pr 13 "$c_pr13" "2026-01-05T00:00:00Z" '[]'
run_notifier auto "$c_pr14"
check "auto label removed after listing: not posted" posted_are "PR 11 "

reset_fixture
touch "$fix/label-created-concurrently"
run_notifier auto "$c_pr14"
check "auto labels created concurrently: exits 0" exit_is 0
check "auto labels created concurrently: posts every PR" posted_are "PR 11 PR 13 "
check "auto labels created concurrently: labels the PRs" labels_are 11 '["discord:processed","user-facing"]'

reset_fixture
hook="" run_notifier auto "$c_pr14"
check "auto without webhook: exits 0" exit_is 0
check "auto without webhook: posts nothing" nothing_posted
check "auto without webhook: marks PRs processed" labels_are 11 '["discord:processed","user-facing"]'
check "auto without webhook: notice" log_has "DISCORD_UPDATES_WEBHOOK_URL is not set"
: > "$fix/posted"
run_notifier auto "$c_pr14"
check "auto after skipped posting: does not post later" nothing_posted

reset_fixture
run_notifier auto "$missing_sha"
check "auto unknown deployed commit: exits 1" exit_is 1
check "auto unknown deployed commit: posts nothing" nothing_posted

reset_fixture
echo "GET repos/$repo_name/pulls" > "$fix/fail"
run_notifier auto "$c_pr14"
check "auto listing failure: exits 1" exit_is 1
check "auto listing failure: posts nothing" nothing_posted

for args in "not-a-sha" "${c_pr14:0:7}" ""; do
  reset_fixture
  run_notifier auto $args
  check "auto: invalid commit '$args' exits 2" exit_is 2
done

# manual

reset_fixture
run_notifier manual 14
check "manual processed PR: exits 0" exit_is 0
check "manual processed PR: posts regardless of processing" posted_are "PR 14 "

reset_fixture
run_notifier manual 15
check "manual undeployed PR: exits 0" exit_is 0
check "manual undeployed PR: posts regardless of deployment" posted_are "PR 15 "
check "manual undeployed PR: marks the PR processed" labels_are 15 '["discord:processed","user-facing"]'
: > "$fix/posted"
run_notifier auto "$c_pr15"
check "auto after manual: does not repost" posted_are "PR 11 PR 13 "

reset_fixture
run_notifier manual 1
check "manual PR merged before the notifier: posts" posted_are "PR 1 "

for n in 12 17 18; do
  reset_fixture
  run_notifier manual "$n"
  check "manual ineligible PR #$n: exits 1" exit_is 1
  check "manual ineligible PR #$n: posts nothing" nothing_posted
  check "manual ineligible PR #$n: error" log_has "::error::Not posted"
done

reset_fixture
echo "PR 11" > "$fix/curl-fail"
run_notifier manual 11
check "manual post failure: exits 1" exit_is 1
check "manual post failure: labels failed" labels_are 11 '["discord:failed","discord:processed","user-facing"]'

reset_fixture
hook="" run_notifier manual 11
check "manual without webhook: exits 0" exit_is 0
check "manual without webhook: posts nothing" nothing_posted
check "manual without webhook: notice" log_has "DISCORD_UPDATES_WEBHOOK_URL is not set"

for n in 0 abc "1;id" ""; do
  reset_fixture
  run_notifier manual "$n"
  check "manual invalid number '$n': exits 2" exit_is 2
  check "manual invalid number '$n': posts nothing" nothing_posted
done

reset_fixture
run_notifier unknown
check "usage: unknown subcommand exits 2" exit_is 2

# workflow

run_lines() {
  awk '
    /^[[:space:]]*(- )?run: *[|>]/ { match($0, /^[[:space:]]*/); indent = RLENGTH; inrun = 1; next }
    inrun {
      if ($0 ~ /^[[:space:]]*$/) next
      match($0, /^[[:space:]]*/)
      if (RLENGTH <= indent) inrun = 0; else { print; next }
    }
    /^[[:space:]]*(- )?run: / { print }
  ' "$workflow"
}
no_expression_in_run() { ! run_lines | grep -qF '${{'; }
no_gcp_access() { ! grep -qE 'id-token|environment:|google-github-actions|gce-dev|GCP_|GCE_' "$workflow"; }
triggered_by_deploys() {
  grep -qF 'workflow_run:' "$workflow" \
    && grep -qF 'Create and publish a Docker image' "$workflow" \
    && grep -qF 'Deploy to GCE' "$workflow" \
    && ! grep -qE 'pull_request(_target)?:' "$workflow"
}
job_running() {
  awk -v cmd="discord-updates.sh $1 " '
    /^jobs:/ { injobs = 1; next }
    injobs && /^[^ #]/ { injobs = 0 }
    injobs && /^  [A-Za-z0-9_-]+:$/ { job = $1; sub(/:$/, "", job) }
    injobs && job != "" && index($0 " ", cmd) { print job }
  ' "$workflow" | sort -u
}
job_block() {
  awk -v job="  $1:" '
    $0 == job { injob = 1; print; next }
    injob && (/^  [^ ]/ || /^[^ ]/) { injob = 0 }
    injob { print }
  ' "$workflow"
}
auto_runs_serialized() {
  local job
  job=$(job_running auto)
  [ -n "$job" ] && [ "$(grep -c . <<< "$job")" -eq 1 ] \
    && job_block "$job" | grep -qE '^ +group: discord-updates$' \
    && job_block "$job" | grep -qE '^ +cancel-in-progress: false$'
}
manual_runs_apart_from_auto() {
  local job
  job=$(job_running manual)
  [ -n "$job" ] && [ "$(grep -c . <<< "$job")" -eq 1 ] \
    && [ "$job" != "$(job_running auto)" ] \
    && ! job_block "$job" | grep -qE '^ +concurrency:' \
    && ! grep -qE '^concurrency:' "$workflow"
}
deploy_workflow_does_not_mention_discord() { ! grep -qF 'discord' "$deploy_workflow"; }

check "workflow: no expressions inside run scripts" no_expression_in_run
check "workflow: no GCP credentials, environment or id-token" no_gcp_access
check "workflow: runs after deploy workflows instead of on merge" triggered_by_deploys
check "workflow: automatic notifications are serialized in their own job" auto_runs_serialized
check "workflow: manual resends neither cancel nor wait for automatic notifications" manual_runs_apart_from_auto
check "workflow: deploy workflow does not run the notifier" deploy_workflow_does_not_mention_discord

echo
echo "$((total - failures))/$total passed"
[ "$failures" -eq 0 ]
