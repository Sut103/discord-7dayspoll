#!/usr/bin/env bash
set -uo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
notifier="$script_dir/discord-updates.sh"
builder="$script_dir/build-discord-update.sh"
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
flags_are() { [ "$(cat "$fix/flags" 2> /dev/null | tr '\n' ' ')" = "$1" ]; }
labels_are() {
  [ "$(jq -c '[.labels[].name] | sort' "$fix/pulls/$1.json")" = "$2" ]
}
labels_at_post_are() {
  [ "$(grep "^$1:" "$fix/labels-at-post" | head -n 1)" = "$1:$2" ]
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
gh_not_called() { ! grep -qF -- "$1" "$fix/gh.log"; }
json_true() { jq -e "$@" > /dev/null; }
messages_fit_discord_limits() {
  local m
  for m in "$fix"/message-*.json; do
    [ -f "$m" ] || return 1
    jq -e '
      def units: explode | map(if . >= 65536 then 2 else 1 end) | add // 0;
      (.embeds | length) as $n
      | ([.embeds[] | ((.title // "") | units) + ((.description // "") | units)
          + ([.fields[]? | (.name | units) + (.value | units)] | add // 0)] | add) as $u
      | $n >= 1 and $n <= 10 and $u <= 6000 and .allowed_mentions == {"parse": []}' "$m" > /dev/null || return 1
  done
}
embed_matches_builder() {
  local number=$1 message=$2 index=$3
  "$builder" < "$fix/pulls/$number.json" | jq -c '.embeds[0]' > "$work/expected-embed"
  [ "$(jq -c ".embeds[$index]" "$fix/message-$message.json")" = "$(cat "$work/expected-embed")" ]
}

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
  "GET repos/$repo/actions/workflows/"*/runs)
    wf=${key#"GET repos/$repo/actions/workflows/"}
    wf=${wf%/runs}
    if [ -f "$fix/workflow-runs-$wf.json" ]; then emit < "$fix/workflow-runs-$wf.json"; else echo '{"total_count": 0, "workflow_runs": []}' | emit; fi
    ;;
  "GET repos/$repo/actions/runs/"*/attempts/*/jobs)
    id=${key#"GET repos/$repo/actions/runs/"}
    id=${id%%/*}
    if [ -f "$fix/jobs-$id.json" ]; then emit < "$fix/jobs-$id.json"; else echo '{"total_count": 0, "jobs": []}' | emit; fi
    ;;
  "GET repos/$repo/actions/runs/"*)
    id=${key##*/}
    if [ ! -f "$fix/run-$id.json" ]; then echo "gh: Not Found (HTTP 404)" >&2; exit 1; fi
    emit < "$fix/run-$id.json"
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
listed_in() {
  [ -f "$1" ] && jq -r '.embeds[].title' "$data" | grep -qxF -f "$1"
}
echo "$url" >> "$fix/curl-urls"
titles=$(jq -r '[.embeds[].title] | join(",")' "$data")
echo "$titles" >> "$fix/attempts"
for n in $(jq -r '.embeds[].url | sub(".*/"; "")' "$data"); do
  echo "$n:$(jq -c '[.labels[].name] | sort' "$fix/pulls/$n.json")" >> "$fix/labels-at-post"
done
if [ -s "$fix/curl-429" ]; then
  IFS='|' read -r retry_after body < "$fix/curl-429"
  sed -i 1d "$fix/curl-429"
  extra=""
  [ -z "$retry_after" ] || extra=$(printf 'retry-after: %s\r\n' "$retry_after")
  respond 429 "$body" "$extra"
fi
if listed_in "$fix/curl-timeout"; then
  echo "curl: (28) Operation timed out" >&2
  exit 28
fi
if listed_in "$fix/curl-fail"; then
  respond 400 '{"message": "Invalid Form Body RAW-BODY-MARKER", "code": 50035}'
fi
echo "$titles" >> "$fix/posted"
jq -r '.flags // 0' "$data" >> "$fix/flags"
cp "$data" "$fix/message-$(grep -c . "$fix/posted").json"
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
c_bulk=()
for i in $(seq 0 13); do
  c_bulk+=("$(commit_as "pr $((30 + i))")")
done
missing_sha="ffffffffffffffffffffffffffffffffffffffff"

notice_body=$'## 目的\n\nx\n\n## ユーザー影響\n\ny\n\n## お知らせ\n\nお知らせ本文\n'
fallback_body=$'## 目的\n\n目的本文\n\n## ユーザー影響\n\n影響本文\n'
long_notice_body=$'## お知らせ\n\n'"$(jq -nr '"あ" * 2500')"$'\n'

add_pr() {
  local n=$1 sha=$2 merged_at=$3 labels=$4 body=${5-$notice_body} base=${6-main}
  jq -n --argjson n "$n" --arg sha "$sha" --arg merged_at "$merged_at" --argjson labels "$labels" \
    --arg body "$body" --arg base "$base" \
    '{number: $n, title: "PR \($n)", html_url: "https://github.com/owner/repo/pull/\($n)", body: $body,
      state: "closed", merged: ($merged_at != ""), merged_at: (if $merged_at == "" then null else $merged_at end),
      merge_commit_sha: $sha, base: {ref: $base}, labels: ($labels | map({name: .}))}' \
    > "$fix/pulls/$n.json"
}

deployed_annotation() {
  jq -n --arg sha "$1" \
    '[{annotation_level: "notice", title: "Deployed", message: "Commit \($sha) (ghcr.io/owner/repo:sha-\($sha[:7])@sha256:\("0" * 64)) via instance reset."}]'
}

# add_deploy_run <workflow file> <run id> <run updated_at> <deploy job completed_at> <deployed commit or ""> [deploy job conclusion] [event] [repository]
add_deploy_run() {
  local wf=$1 id=$2 updated=$3 completed=$4 commit=$5 conclusion=${6-success} event=${7-push} full_name=${8-$repo_name}
  local runs="$fix/workflow-runs-$wf.json"
  [ -f "$runs" ] || echo '{"total_count": 0, "workflow_runs": []}' > "$runs"
  jq --argjson id "$id" --arg updated "$updated" --arg event "$event" --arg full_name "$full_name" \
    '.workflow_runs += [{id: $id, run_attempt: 1, event: $event, head_branch: "main",
      head_repository: {full_name: $full_name}, created_at: $updated, updated_at: $updated}]
     | .total_count = (.workflow_runs | length)' "$runs" > "$runs.tmp" && mv "$runs.tmp" "$runs"
  jq -n --argjson id "$id" --arg completed "$completed" --arg conclusion "$conclusion" \
    '{total_count: 2, jobs: [
      {id: ($id * 10 + 1), name: "deploy / prepare", conclusion: "success", completed_at: $completed,
       check_run_url: "https://api.github.com/repos/owner/repo/check-runs/\($id * 10 + 1)"},
      {id: ($id * 10 + 2), name: "deploy / deploy", conclusion: $conclusion, completed_at: $completed,
       check_run_url: "https://api.github.com/repos/owner/repo/check-runs/\($id * 10 + 2)"}]}' > "$fix/jobs-$id.json"
  if [ -n "$commit" ]; then
    deployed_annotation "$commit" > "$fix/annotations-$((id * 10 + 2)).json"
  fi
}

next_deploy_id=500
deploy_minute=0
deploy_with() {
  local wf=$1 event=$2 commit=$3 at
  next_deploy_id=$((next_deploy_id + 1))
  deploy_minute=$((deploy_minute + 1))
  at=$(printf '2026-02-01T10:%02d:00Z' "$deploy_minute")
  add_deploy_run "$wf" "$next_deploy_id" "$at" "$at" "$commit" success "$event"
}
deploy() { deploy_with build-push.yml push "$1"; }
rollback() { deploy_with deploy.yml workflow_dispatch "$1"; }

reset_fixture() {
  rm -rf "$fix"
  mkdir -p "$fix/pulls"
  : > "$fix/gh.log"
  : > "$fix/summary"
  : > "$fix/labels-at-post"
  next_deploy_id=500
  deploy_minute=0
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

clear_posts() {
  rm -f "$fix/posted" "$fix/flags" "$fix/attempts" "$fix"/message-*.json
  : > "$fix/labels-at-post"
}

add_bulk_prs() {
  local count=$1 body=${2-$notice_body} i
  for i in $(seq 0 $((count - 1))); do
    add_pr $((30 + i)) "${c_bulk[$i]}" "$(printf '2026-01-20T00:%02d:00Z' "$i")" '["user-facing"]' "$body"
  done
}

run_notifier() {
  (cd "$repo" && PATH="$bin:$PATH" FIXTURE="$fix" FIXTURE_REPO="$repo_name" REPOSITORY="$repo_name" \
    WEBHOOK_URL="${hook-$webhook}" GITHUB_STEP_SUMMARY="$fix/summary" "$notifier" "$@") > "$out" 2> "$err"
  status=$?
}

# scheduled-guard

scheduled_run() {
  jq -n --argjson id "$1" --arg created "$2" --arg event "${3-schedule}" \
    '{id: $id, workflow_id: 777, event: $event, created_at: $created, updated_at: $created}'
}
set_scheduled_runs() {
  jq -s '{total_count: length, workflow_runs: .}' > "$fix/workflow-runs-777.json"
}

reset_fixture
scheduled_run 900 "2026-12-20T11:23:00Z" > "$fix/run-900.json"
{
  scheduled_run 900 "2026-12-20T11:23:00Z"
  scheduled_run 800 "2026-12-19T11:23:00Z"
} | set_scheduled_runs
run_notifier scheduled-guard 900
check "scheduled-guard: first scheduled run of the JST day exits 0" exit_is 0
check "scheduled-guard: first scheduled run of the JST day proceeds" stdout_is "true"
check "scheduled-guard: looks up scheduled runs of the same workflow" gh_called "repos/$repo_name/actions/workflows/777/runs?event=schedule"

reset_fixture
scheduled_run 901 "2026-12-20T11:40:00Z" > "$fix/run-901.json"
{
  scheduled_run 901 "2026-12-20T11:40:00Z"
  scheduled_run 900 "2026-12-20T11:23:00Z"
} | set_scheduled_runs
run_notifier scheduled-guard 901
check "scheduled-guard: duplicate scheduled run exits 0" exit_is 0
check "scheduled-guard: duplicate scheduled run does not proceed" stdout_is "false"
check "scheduled-guard: duplicate scheduled run names the earlier run" log_has "900"

reset_fixture
scheduled_run 902 "2026-12-20T16:00:00Z" > "$fix/run-902.json"
{
  scheduled_run 902 "2026-12-20T16:00:00Z"
  scheduled_run 900 "2026-12-20T14:30:00Z"
} | set_scheduled_runs
run_notifier scheduled-guard 902
check "scheduled-guard: run on the previous JST day does not count" stdout_is "true"

reset_fixture
scheduled_run 902 "2026-12-20T16:00:00Z" > "$fix/run-902.json"
{
  scheduled_run 902 "2026-12-20T16:00:00Z"
  scheduled_run 900 "2026-12-20T15:10:00Z"
} | set_scheduled_runs
run_notifier scheduled-guard 902
check "scheduled-guard: days are counted in JST, not UTC" stdout_is "false"

reset_fixture
scheduled_run 900 "2026-12-20T11:23:00Z" > "$fix/run-900.json"
{
  scheduled_run 905 "2026-12-20T11:50:00Z"
  scheduled_run 900 "2026-12-20T11:23:00Z"
  scheduled_run 899 "2026-12-20T11:10:00Z" workflow_dispatch
} | set_scheduled_runs
run_notifier scheduled-guard 900
check "scheduled-guard: later runs and manual runs do not count" stdout_is "true"

reset_fixture
scheduled_run 900 "2026-12-20T11:23:00Z" > "$fix/run-900.json"
echo "GET repos/$repo_name/actions/workflows/777/runs" > "$fix/fail"
run_notifier scheduled-guard 900
check "scheduled-guard: API failure fails" exit_is 1
check "scheduled-guard: API failure prints nothing" stdout_empty

reset_fixture
scheduled_run 900 "2026-12-20T11:23:00Z" workflow_dispatch > "$fix/run-900.json"
scheduled_run 900 "2026-12-20T11:23:00Z" workflow_dispatch | set_scheduled_runs
run_notifier scheduled-guard 900
check "scheduled-guard: non-scheduled run fails" exit_is 1
check "scheduled-guard: non-scheduled run prints nothing" stdout_empty

for args in "abc" "0" "" "900 1"; do
  reset_fixture
  # shellcheck disable=SC2086
  run_notifier scheduled-guard $args
  check "scheduled-guard: invalid arguments '$args' exit 2" exit_is 2
done

# deployed-commit

reset_fixture
deploy "$c_pr13"
run_notifier deployed-commit
check "deployed-commit: exits 0" exit_is 0
check "deployed-commit: prints the deployed commit" stdout_is "$c_pr13"
check "deployed-commit: looks up push deploys on main" gh_called "repos/$repo_name/actions/workflows/build-push.yml/runs?branch=main"
check "deployed-commit: looks up manual deploys on main" gh_called "repos/$repo_name/actions/workflows/deploy.yml/runs?branch=main"

reset_fixture
deploy "$c_pr13"
deploy "$c_pr15"
rollback "$c_pr11"
run_notifier deployed-commit
check "deployed-commit: a later rollback wins" stdout_is "$c_pr11"

reset_fixture
deploy "$c_pr13"
rollback "$c_pr11"
deploy "$c_pr15"
run_notifier deployed-commit
check "deployed-commit: a deploy after a rollback wins" stdout_is "$c_pr15"

reset_fixture
add_deploy_run build-push.yml 601 "2026-02-01T10:00:00Z" "2026-02-01T10:00:00Z" "$c_pr13"
add_deploy_run build-push.yml 602 "2026-02-01T11:00:00Z" "2026-02-01T11:00:00Z" "$c_pr15" failure
add_deploy_run deploy.yml 603 "2026-02-01T12:00:00Z" "2026-02-01T12:00:00Z" "" success workflow_dispatch
run_notifier deployed-commit
check "deployed-commit: failed or skipped later deploys are ignored" stdout_is "$c_pr13"

reset_fixture
add_deploy_run build-push.yml 601 "2026-02-01T12:00:00Z" "2026-02-01T10:00:00Z" "$c_pr13"
add_deploy_run deploy.yml 602 "2026-02-01T11:00:00Z" "2026-02-01T11:00:00Z" "$c_pr11" success workflow_dispatch
add_deploy_run deploy.yml 603 "2026-02-01T09:00:00Z" "2026-02-01T09:00:00Z" "$c_pr15" success workflow_dispatch
run_notifier deployed-commit
check "deployed-commit: picks the deploy that finished last" stdout_is "$c_pr11"
check "deployed-commit: stops at runs updated before the latest deploy" gh_not_called "actions/runs/603/"

reset_fixture
add_deploy_run build-push.yml 601 "2026-02-01T10:00:00Z" "2026-02-01T10:00:00Z" "$c_pr13"
add_deploy_run deploy.yml 602 "2026-02-01T11:00:00Z" "2026-02-01T11:00:00Z" "$c_pr11" success pull_request
add_deploy_run deploy.yml 603 "2026-02-01T12:00:00Z" "2026-02-01T12:00:00Z" "$c_pr11" success workflow_dispatch "fork/repo"
run_notifier deployed-commit
check "deployed-commit: ignores other events and repositories" stdout_is "$c_pr13"

reset_fixture
run_notifier deployed-commit
check "deployed-commit: no deploy exits 0" exit_is 0
check "deployed-commit: no deploy prints nothing" stdout_empty

reset_fixture
add_deploy_run build-push.yml 601 "2026-02-01T10:00:00Z" "2026-02-01T10:00:00Z" ""
jq -n '[{annotation_level: "notice", title: "Deployed", message: "Commit unknown via instance reset."}]' > "$fix/annotations-6012.json"
run_notifier deployed-commit
check "deployed-commit: unparsable Deployed notice fails" exit_is 1
check "deployed-commit: unparsable Deployed notice prints nothing" stdout_empty

reset_fixture
deploy "$c_pr13"
echo "GET repos/$repo_name/check-runs/5012/annotations" > "$fix/fail"
run_notifier deployed-commit
check "deployed-commit: annotation API failure fails" exit_is 1
check "deployed-commit: annotation API failure prints nothing" stdout_empty

reset_fixture
deploy "$c_pr13"
echo "GET repos/$repo_name/actions/workflows/deploy.yml/runs" > "$fix/fail"
run_notifier deployed-commit
check "deployed-commit: run listing failure fails" exit_is 1
check "deployed-commit: run listing failure prints nothing" stdout_empty

reset_fixture
run_notifier deployed-commit 555 1
check "deployed-commit: arguments exit 2" exit_is 2

check "deploy.yml emits the Deployed notice that deployed-commit parses" \
  grep -qF '::notice title=Deployed::Commit $COMMIT (' "$deploy_workflow"

# send

reset_fixture
deploy "$c_pr14"
run_notifier send
check "send: exits 0" exit_is 0
check "send: posts every pending PR in one message in merge order" posted_are "PR 11,PR 13 "
check "send: the only message notifies" flags_are "0 "
check "send: posted PR is labeled processed" labels_are 11 '["discord:processed","user-facing"]'
check "send: fallback PR is labeled processed" labels_are 13 '["discord:processed","user-facing"]'
check "send: PR merged before the notifier is untouched" labels_are 1 '["user-facing"]'
check "send: PR without user-facing is untouched" labels_are 12 '[]'
check "send: PR not in the deployed commit is untouched" labels_are 15 '["user-facing"]'
check "send: PR whose merge commit is unknown is untouched" labels_are 16 '["user-facing"]'
check "send: unmerged PR is untouched" labels_are 17 '["user-facing"]'
check "send: PR into another base is untouched" labels_are 18 '["user-facing"]'
check "send: already processed PR is not reposted" labels_are 14 '["discord:processed","user-facing"]'
check "send: creates the labels" json_true '[.[].name] | index("discord:processed") and index("discord:failed")' "$fix/labels.json"
check "send: PRs are labeled failed while being posted" labels_at_post_are 11 '["discord:failed","discord:processed","user-facing"]'
check "send: posts to the webhook" webhook_was_target
check "send: webhook URL is not logged" webhook_not_logged
check "send: message disables mentions" json_true '.allowed_mentions == {"parse": []}' "$fix/message-1.json"
check "send: notice embed is built by build-discord-update.sh" embed_matches_builder 11 1 0
check "send: fallback embed is built by build-discord-update.sh" embed_matches_builder 13 1 1
check "send: notice embed shows the notice" \
  json_true '.embeds[0].description == "お知らせ本文" and .embeds[0].url == "https://github.com/owner/repo/pull/11" and .embeds[0].title == "PR 11"' "$fix/message-1.json"
check "send: fallback embed keeps the fields" \
  json_true '.embeds[1].fields == [{"name": "目的", "value": "目的本文"}, {"name": "ユーザー影響", "value": "影響本文"}]' "$fix/message-1.json"
check "send: summary lists posted PRs" summary_has "#11"

clear_posts
run_notifier send
check "send again: exits 0" exit_is 0
check "send again: posts nothing when no PR is pending" nothing_posted
check "send again: summary says there is nothing to post" summary_has "No pull requests to announce"

deploy "$c_pr15"
run_notifier send
check "send after a later deploy: posts only the newly deployed PR" posted_are "PR 15 "

reset_fixture
deploy "$c_pr11"
run_notifier send
check "send with an earlier deploy: posts only PRs in that commit" posted_are "PR 11 "
clear_posts
deploy "$c_pr15"
run_notifier send
check "send with several deploys since the last send: posts them together" posted_are "PR 13,PR 15 "

reset_fixture
deploy "$c_pr15"
rollback "$c_pr11"
run_notifier send
check "send after a rollback: posts only PRs still deployed" posted_are "PR 11 "
check "send after a rollback: rolled back PR stays pending" labels_are 13 '["user-facing"]'
clear_posts
deploy "$c_pr15"
run_notifier send
check "send after redeploying: posts the PRs rolled back before" posted_are "PR 13,PR 15 "

reset_fixture
deploy "$c_pr15"
add_deploy_run build-push.yml 700 "2026-03-01T10:00:00Z" "2026-03-01T10:00:00Z" "" failure
run_notifier send
check "send with a failed latest deploy: uses the last successful deploy" posted_are "PR 11,PR 13,PR 15 "

reset_fixture
deploy "$c_pr10"
run_notifier send
check "send deploying the notifier commit: exits 0" exit_is 0
check "send deploying the notifier commit: posts nothing" nothing_posted

for c in "$c_base" "$c_pr1"; do
  reset_fixture
  rollback "$c"
  run_notifier send
  check "send rollback before the notifier: exits 0" exit_is 0
  check "send rollback before the notifier: posts nothing" nothing_posted
  check "send rollback before the notifier: labels nothing" labels_are 1 '["user-facing"]'
done

reset_fixture
run_notifier send
check "send without any deploy: exits 0" exit_is 0
check "send without any deploy: posts nothing" nothing_posted
check "send without any deploy: labels nothing" labels_are 11 '["user-facing"]'

reset_fixture
add_bulk_prs 12
deploy "${c_bulk[11]}"
run_notifier send
check "send over 10 PRs: exits 0" exit_is 0
check "send over 10 PRs: splits into messages of up to 10 embeds in merge order" \
  posted_are "PR 11,PR 13,PR 15,PR 30,PR 31,PR 32,PR 33,PR 34,PR 35,PR 36 PR 37,PR 38,PR 39,PR 40,PR 41 "
check "send over 10 PRs: only the first message notifies" flags_are "0 4096 "
check "send over 10 PRs: messages fit Discord limits" messages_fit_discord_limits
check "send over 10 PRs: split does not change an embed" embed_matches_builder 37 2 0
check "send over 10 PRs: every PR is processed" labels_are 41 '["discord:processed","user-facing"]'

reset_fixture
add_bulk_prs 5 "$long_notice_body"
deploy "${c_bulk[4]}"
run_notifier send
check "send over the character limit: exits 0" exit_is 0
check "send over the character limit: splits by the total length in merge order" \
  posted_are "PR 11,PR 13,PR 15,PR 30,PR 31 PR 32,PR 33 PR 34 "
check "send over the character limit: only the first message notifies" flags_are "0 4096 4096 "
check "send over the character limit: messages fit Discord limits" messages_fit_discord_limits
check "send over the character limit: split does not change an embed" embed_matches_builder 33 2 1

reset_fixture
add_bulk_prs 12
deploy "${c_bulk[11]}"
echo "PR 37" > "$fix/curl-fail"
run_notifier send
check "send with a failed message: exits 1" exit_is 1
check "send with a failed message: other messages are still posted" \
  posted_are "PR 11,PR 13,PR 15,PR 30,PR 31,PR 32,PR 33,PR 34,PR 35,PR 36 "
check "send with a failed message: every PR of the message is labeled failed" labels_are 41 '["discord:failed","discord:processed","user-facing"]'
check "send with a failed message: posted PRs are not labeled failed" labels_are 36 '["discord:processed","user-facing"]'
check "send with a failed message: error names the failed PRs" log_has "#37, #38, #39, #40, #41"
check "send with a failed message: summary names the failed PRs" summary_has "#37"
check "send with a failed message: summary names the posted PRs" summary_has "#36"
check "send with a failed message: response is not logged" response_not_logged
check "send with a failed message: webhook URL is not logged" webhook_not_logged

reset_fixture
add_bulk_prs 12
deploy "${c_bulk[11]}"
echo "PR 11" > "$fix/curl-fail"
run_notifier send
check "send with a failed first message: continues with the rest" posted_are "PR 37,PR 38,PR 39,PR 40,PR 41 "
check "send with a failed first message: later messages do not notify" flags_are "4096 "

reset_fixture
deploy "$c_pr14"
echo "PR 11" > "$fix/curl-fail"
run_notifier send
check "send post failure: exits 1" exit_is 1
check "send post failure: PRs are labeled processed and failed" labels_are 13 '["discord:failed","discord:processed","user-facing"]'
check "send post failure: error" log_has "::error::"
check "send post failure: error names the PRs" log_has "#11, #13"
rm "$fix/curl-fail"
clear_posts
run_notifier send
check "send after failure: does not retry automatically" nothing_posted
run_notifier resend "11 13"
check "resend failed PRs: exits 0" exit_is 0
check "resend failed PRs: posts them in one message" posted_are "PR 11,PR 13 "
check "resend failed PRs: clears the failed label" labels_are 11 '["discord:processed","user-facing"]'

reset_fixture
deploy "$c_pr14"
echo "PR 11" > "$fix/curl-timeout"
run_notifier send
check "send timeout: exits 1" exit_is 1
check "send timeout: PRs are labeled failed" labels_are 11 '["discord:failed","discord:processed","user-facing"]'
rm "$fix/curl-timeout"
clear_posts
run_notifier send
check "send after timeout: does not repost automatically" nothing_posted

reset_fixture
deploy "$c_pr14"
echo "DELETE repos/$repo_name/issues/11/labels/discord%3Afailed" > "$fix/fail"
run_notifier send
check "send interrupted after posting: exits 1" exit_is 1
check "send interrupted after posting: PR stays labeled failed" labels_are 11 '["discord:failed","discord:processed","user-facing"]'
rm "$fix/fail"
clear_posts
run_notifier send
check "send interrupted after posting: does not repost automatically" nothing_posted

reset_fixture
deploy "$c_pr14"
printf '%s|%s\n' "" '{"message": "You are being rate limited. RAW-BODY-MARKER", "retry_after": 1.2, "global": false}' > "$fix/curl-429"
run_notifier send
check "send rate limited: exits 0" exit_is 0
check "send rate limited: waits for retry_after rounded up" sleeps_are "2 "
check "send rate limited: retries and posts" posted_are "PR 11,PR 13 "
check "send rate limited: retried PR is not labeled failed" labels_are 11 '["discord:processed","user-facing"]'
check "send rate limited: response is not logged" response_not_logged
check "send rate limited: webhook URL is not logged" webhook_not_logged

reset_fixture
deploy "$c_pr14"
printf '%s|%s\n' "3" 'RAW-BODY-MARKER not json' > "$fix/curl-429"
run_notifier send
check "send rate limited without retry_after: waits for the Retry-After header" sleeps_are "3 "
check "send rate limited without retry_after: posts" posted_are "PR 11,PR 13 "
check "send rate limited without retry_after: response is not logged" response_not_logged

reset_fixture
deploy "$c_pr14"
printf '%s|%s\n' "RAW-HEADER-MARKER" '{"retry_after": "1; id"}' > "$fix/curl-429"
run_notifier send
check "send rate limited with invalid values: waits for the default" sleeps_are "5 "
check "send rate limited with invalid values: posts" posted_are "PR 11,PR 13 "
check "send rate limited with invalid values: response is not logged" response_not_logged

reset_fixture
deploy "$c_pr14"
printf '%s|%s\n' "" '{"retry_after": 120}' > "$fix/curl-429"
run_notifier send
check "send rate limited too long: exits 1" exit_is 1
check "send rate limited too long: does not wait" sleeps_are ""
check "send rate limited too long: PRs are labeled failed" labels_are 11 '["discord:failed","discord:processed","user-facing"]'
check "send rate limited too long: error names the PRs" log_has "#11, #13"

for retry_after in '{"retry_after": 1e30}' '{"retry_after": 12345678}'; do
  reset_fixture
  deploy "$c_pr14"
  printf '%s|%s\n' "" "$retry_after" > "$fix/curl-429"
  run_notifier send
  check "send rate limited for $retry_after: exits 1" exit_is 1
  check "send rate limited for $retry_after: does not wait" sleeps_are ""
done

reset_fixture
deploy "$c_pr14"
printf '%s|%s\n' "99999999" 'not json' > "$fix/curl-429"
run_notifier send
check "send rate limited by a long Retry-After header: does not wait" sleeps_are ""
check "send rate limited by a long Retry-After header: PRs are labeled failed" labels_are 11 '["discord:failed","discord:processed","user-facing"]'

reset_fixture
deploy "$c_pr14"
for _ in 1 2 3 4; do printf '%s|%s\n' "" '{"retry_after": 1}'; done > "$fix/curl-429"
run_notifier send
check "send rate limited repeatedly: exits 1" exit_is 1
check "send rate limited repeatedly: retries a bounded number of times" attempts_are "PR 11,PR 13 PR 11,PR 13 PR 11,PR 13 PR 11,PR 13 "
check "send rate limited repeatedly: waits between attempts" sleeps_are "1 1 1 "
check "send rate limited repeatedly: PRs are labeled failed" labels_are 11 '["discord:failed","discord:processed","user-facing"]'
check "send rate limited repeatedly: error reports HTTP 429" log_has "HTTP 429"

for body in $'## 目的\n\nx\n' $'## お知らせ\n\n<!-- 空 -->\n\n## 目的\n\nx\n\n## ユーザー影響\n\ny\n'; do
  reset_fixture
  deploy "$c_pr15"
  add_pr 11 "$c_pr11" "2026-01-03T00:00:00Z" '["user-facing"]' "$body"
  run_notifier send
  check "send invalid body: exits 1" exit_is 1
  check "send invalid body: other PRs are still posted" posted_are "PR 13,PR 15 "
  check "send invalid body: excluded PR stays unprocessed" labels_are 11 '["user-facing"]'
  check "send invalid body: error names the excluded PR" log_has "#11"
  check "send invalid body: summary names the excluded PR" summary_has "#11"
  add_pr 11 "$c_pr11" "2026-01-03T00:00:00Z" '["user-facing"]'
  clear_posts
  run_notifier send
  check "send after fixing the body: exits 0" exit_is 0
  check "send after fixing the body: posts the PR" posted_are "PR 11 "
done

reset_fixture
deploy "$c_pr14"
echo "POST repos/$repo_name/issues/11/labels" > "$fix/fail"
run_notifier send
check "send label failure: exits 1" exit_is 1
check "send label failure: PR is not posted without the label" posted_are "PR 13 "
check "send label failure: PR stays unprocessed" labels_are 11 '["user-facing"]'

reset_fixture
deploy "$c_pr14"
jq -s . "$fix"/pulls/*.json > "$fix/pulls-list.json"
add_pr 11 "$c_pr11" "2026-01-03T00:00:00Z" '["user-facing", "discord:processed"]'
run_notifier send
check "send stale list: exits 0" exit_is 0
check "send stale list: rechecks the label before posting" posted_are "PR 13 "

reset_fixture
deploy "$c_pr14"
jq -s . "$fix"/pulls/*.json > "$fix/pulls-list.json"
add_pr 13 "$c_pr13" "2026-01-05T00:00:00Z" '[]'
run_notifier send
check "send label removed after listing: not posted" posted_are "PR 11 "

reset_fixture
deploy "$c_pr14"
touch "$fix/label-created-concurrently"
run_notifier send
check "send labels created concurrently: exits 0" exit_is 0
check "send labels created concurrently: posts" posted_are "PR 11,PR 13 "
check "send labels created concurrently: labels the PRs" labels_are 11 '["discord:processed","user-facing"]'

reset_fixture
deploy "$c_pr15"
add_pr 13 "$c_pr13" "2026-01-05T00:00:00Z" '["user-facing"]' $'## 目的\n\nx\n'
hook="" run_notifier send
check "send without webhook: exits 0" exit_is 0
check "send without webhook: posts nothing" nothing_posted
check "send without webhook: marks PRs processed" labels_are 11 '["discord:processed","user-facing"]'
check "send without webhook: marks PRs with an invalid body processed" labels_are 13 '["discord:processed","user-facing"]'
check "send without webhook: does not label failed" labels_are 15 '["discord:processed","user-facing"]'
check "send without webhook: notice" log_has "DISCORD_UPDATES_WEBHOOK_URL is not set"
clear_posts
run_notifier send
check "send after registering the webhook: does not post past updates" nothing_posted

reset_fixture
deploy "$missing_sha"
run_notifier send
check "send unknown deployed commit: exits 1" exit_is 1
check "send unknown deployed commit: posts nothing" nothing_posted

reset_fixture
deploy "$c_pr14"
echo "GET repos/$repo_name/pulls" > "$fix/fail"
run_notifier send
check "send listing failure: exits 1" exit_is 1
check "send listing failure: posts nothing" nothing_posted

reset_fixture
deploy "$c_pr14"
echo "GET repos/$repo_name/actions/workflows/build-push.yml/runs" > "$fix/fail"
run_notifier send
check "send deploy lookup failure: exits 1" exit_is 1
check "send deploy lookup failure: posts nothing" nothing_posted

reset_fixture
run_notifier send "$c_pr14"
check "send: arguments exit 2" exit_is 2

# resend

reset_fixture
run_notifier resend "14"
check "resend processed PR: exits 0" exit_is 0
check "resend processed PR: posts regardless of processing" posted_are "PR 14 "
check "resend processed PR: notifies" flags_are "0 "

reset_fixture
run_notifier resend "15"
check "resend undeployed PR: exits 0" exit_is 0
check "resend undeployed PR: posts regardless of deployment" posted_are "PR 15 "
check "resend undeployed PR: marks the PR processed" labels_are 15 '["discord:processed","user-facing"]'
check "resend: PR is labeled failed while being posted" labels_at_post_are 15 '["discord:failed","discord:processed","user-facing"]'
clear_posts
deploy "$c_pr15"
run_notifier send
check "send after resend: does not repost" posted_are "PR 11,PR 13 "

reset_fixture
run_notifier resend "15, 11,13"
check "resend several PRs: exits 0" exit_is 0
check "resend several PRs: posts one message in merge order" posted_are "PR 11,PR 13,PR 15 "
check "resend several PRs: embeds are built by build-discord-update.sh" embed_matches_builder 13 1 1

reset_fixture
run_notifier resend "11 11"
check "resend duplicate numbers: posts once" posted_are "PR 11 "

reset_fixture
run_notifier resend "1"
check "resend PR merged before the notifier: posts" posted_are "PR 1 "

reset_fixture
add_bulk_prs 12
run_notifier resend "$(seq -s ' ' 30 41)"
check "resend over 10 PRs: exits 0" exit_is 0
check "resend over 10 PRs: splits in merge order" \
  posted_are "PR 30,PR 31,PR 32,PR 33,PR 34,PR 35,PR 36,PR 37,PR 38,PR 39 PR 40,PR 41 "
check "resend over 10 PRs: only the first message notifies" flags_are "0 4096 "
check "resend over 10 PRs: messages fit Discord limits" messages_fit_discord_limits

for n in 12 17 18 99; do
  reset_fixture
  run_notifier resend "$n"
  check "resend ineligible PR #$n: exits 1" exit_is 1
  check "resend ineligible PR #$n: posts nothing" nothing_posted
  check "resend ineligible PR #$n: error" log_has "::error::Not posted"
done

reset_fixture
run_notifier resend "12 11"
check "resend with an ineligible PR: exits 1" exit_is 1
check "resend with an ineligible PR: posts the others" posted_are "PR 11 "

reset_fixture
add_pr 11 "$c_pr11" "2026-01-03T00:00:00Z" '["user-facing"]' $'## 目的\n\nx\n'
run_notifier resend "11 13"
check "resend invalid body: exits 1" exit_is 1
check "resend invalid body: posts the others" posted_are "PR 13 "
check "resend invalid body: excluded PR is not labeled" labels_are 11 '["user-facing"]'
check "resend invalid body: error names the excluded PR" log_has "#11"

reset_fixture
echo "PR 11" > "$fix/curl-fail"
run_notifier resend "11"
check "resend post failure: exits 1" exit_is 1
check "resend post failure: labels failed" labels_are 11 '["discord:failed","discord:processed","user-facing"]'

reset_fixture
hook="" run_notifier resend "11"
check "resend without webhook: exits 0" exit_is 0
check "resend without webhook: posts nothing" nothing_posted
check "resend without webhook: notice" log_has "DISCORD_UPDATES_WEBHOOK_URL is not set"

for n in 0 abc "1;id" "" "  " "11,,x" "11 -1"; do
  reset_fixture
  run_notifier resend "$n"
  check "resend invalid numbers '$n': exits 2" exit_is 2
  check "resend invalid numbers '$n': posts nothing" nothing_posted
done

reset_fixture
run_notifier resend 11 13
check "resend: numbers must be one argument" exit_is 2

reset_fixture
run_notifier auto "$c_pr14"
check "usage: the per-deploy mode is gone" exit_is 2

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
not_triggered_by_deploys_or_merges() {
  ! grep -qE '^[[:space:]]*(workflow_run|push|pull_request(_target)?|workflow_call):' "$workflow"
}
scheduled_daily_around_20_jst() {
  local crons minute="" hour="" jst
  crons=$(grep -E '^[[:space:]]*- cron:' "$workflow")
  [ "$(grep -c . <<< "$crons")" -eq 1 ] || return 1
  read -r minute hour < <(sed -nE "s/^[[:space:]]*- cron: *['\"]?([0-9]+) ([0-9]+) \* \* \*['\"]? *$/\1 \2/p" <<< "$crons")
  [ -n "$hour" ] || return 1
  jst=$(( ((10#$hour + 9) % 24) * 60 + 10#$minute ))
  [ "$jst" -ge $((19 * 60 + 30)) ] && [ "$jst" -le $((20 * 60 + 30)) ]
}
dispatch_input_optional() {
  grep -qE '^[[:space:]]*workflow_dispatch:' "$workflow" \
    && grep -qE '^[[:space:]]*pr_numbers:' "$workflow" \
    && ! grep -A6 -E '^[[:space:]]*pr_numbers:' "$workflow" | grep -qE 'required: true'
}
job_running() {
  awk -v cmd="discord-updates.sh $1" '
    /^jobs:/ { injobs = 1; next }
    injobs && /^[^ #]/ { injobs = 0 }
    injobs && /^  [A-Za-z0-9_-]+:$/ { job = $1; sub(/:$/, "", job) }
    injobs && job != "" && index($0 " ", cmd " ") { print job }
  ' "$workflow" | sort -u
}
job_block() {
  awk -v job="  $1:" '
    $0 == job { injob = 1; print; next }
    injob && (/^  [^ ]/ || /^[^ ]/) { injob = 0 }
    injob { print }
  ' "$workflow"
}
sends_serialized() {
  local job
  job=$(job_running send)
  [ -n "$job" ] && [ "$(grep -c . <<< "$job")" -eq 1 ] \
    && job_block "$job" | grep -qE '^ +group: discord-updates$' \
    && job_block "$job" | grep -qE '^ +cancel-in-progress: false$'
}
scheduled_send_guarded() {
  local guard send
  guard=$(job_running scheduled-guard)
  send=$(job_running send)
  [ -n "$guard" ] && [ -n "$send" ] && [ "$guard" != "$send" ] \
    && job_block "$send" | grep -qE "^ +needs: \[?$guard\]?$" \
    && job_block "$guard" | grep -qF "github.event_name == 'schedule'" \
    && ! job_block "$guard" | grep -qE '^ +concurrency:'
}
resends_run_apart_from_sends() {
  local job
  job=$(job_running resend)
  [ -n "$job" ] && [ "$(grep -c . <<< "$job")" -eq 1 ] \
    && [ "$job" != "$(job_running send)" ] \
    && ! job_block "$job" | grep -qE '^ +concurrency:' \
    && ! grep -qE '^concurrency:' "$workflow"
}
deploy_workflow_does_not_mention_discord() { ! grep -qF 'discord' "$deploy_workflow"; }

check "workflow: no expressions inside run scripts" no_expression_in_run
check "workflow: no GCP credentials, environment or id-token" no_gcp_access
check "workflow: not triggered by deploys or merges" not_triggered_by_deploys_or_merges
check "workflow: scheduled once a day within 30 minutes of 20:00 JST" scheduled_daily_around_20_jst
check "workflow: manual runs take optional PR numbers" dispatch_input_optional
check "workflow: sends are serialized in their own job" sends_serialized
check "workflow: scheduled sends are guarded to once a JST day outside the queue" scheduled_send_guarded
check "workflow: resends neither cancel nor wait for sends" resends_run_apart_from_sends
check "workflow: deploy workflow does not run the notifier" deploy_workflow_does_not_mention_discord

echo
echo "$((total - failures))/$total passed"
[ "$failures" -eq 0 ]
