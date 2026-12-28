#!/usr/bin/env bash
set -uo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
launcher="$script_dir/issue-implement-launch.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

failures=0
total=0
out="$work/out"
err="$work/err"
status=0

issue=42
fire_url="https://api.anthropic.com/v1/claude_code/routines/trig_01ABCdef_9/fire"
fire_token="sk-ant-oat01-SECRET_TOKEN_VALUE-xyz"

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
stdout_is() { [ "$(cat "$out")" = "$1" ]; }
decision_is() { out_jq --arg a "$1" --arg r "$2" '.action == $a and .reason == $r and (keys == ["action", "reason"])'; }
output_lacks() { ! grep -qF -- "$1" "$out" "$err"; }
body_has() { out_jq --arg s "$1" '.body | contains($s)'; }
body_lacks() { out_jq --arg s "$1" '(.body // "") | contains($s) | not'; }

state="$work/state.json"

set_state() {
  local typename=$1 state_value=$2 labels=$3 status_name=${4-}
  jq -n --arg t "$typename" --arg s "$state_value" --argjson labels "$labels" --argjson n "$issue" --arg status "$status_name" \
    '{data: {repository: {issueOrPullRequest: (
        {__typename: $t, number: $n, state: $s}
        + (if $t == "Issue"
           then {status: (if $status == "" then null else {name: $status} end),
                 labels: {totalCount: ($labels | length), nodes: [$labels[] | {name: .}]}}
           else {} end)
      )}}}' > "$state"
}

edit_state() {
  jq "$@" "$state" > "$state.tmp" && mv "$state.tmp" "$state"
}

decide() {
  local label=${1-ai:ready}
  ISSUE_NUMBER="$issue" LABEL_NAME="$label" "$launcher" decide "$state" > "$out" 2> "$err"
  status=$?
}

set_state Issue OPEN '["ai:ready", "type:feature", "area:dev"]'
decide
check "launch: ai:ready added to an open issue exits 0" exit_is 0
check "launch: ai:ready added to an open issue" decision_is launch ready

set_state Issue OPEN '["ai:ready"]'
decide
check "launch: only ai:ready" decision_is launch ready

set_state Issue OPEN '["ai:ready", "ai:blocked"]'
decide
check "launch: ai:blocked does not stop the launch" decision_is launch ready

for label in ai:in-progress ai:in-review ai:blocked type:feature area:dev user-facing discord:processed discord:failed 'AI:READY' 'ai:ready ' ''; do
  set_state Issue OPEN '["ai:ready", "ai:in-progress", "ai:in-review", "type:feature"]'
  decide "$label"
  check "skip: label '$label' added exits 0" exit_is 0
  check "skip: label '$label' added" decision_is skip label_not_ready
done

set_state PullRequest OPEN '[]'
decide
check "skip: pull request" decision_is skip pull_request

set_state PullRequest MERGED '[]'
decide
check "skip: merged pull request" decision_is skip pull_request

set_state Issue CLOSED '["ai:ready"]'
decide
check "skip: closed issue" decision_is skip closed

set_state Issue CLOSED '["ai:ready", "ai:in-review"]'
decide
check "skip: closed issue under review is not notified" decision_is skip closed

set_state Issue OPEN '["type:feature", "area:dev"]'
decide
check "skip: ai:ready already removed" decision_is skip not_ready

set_state Issue OPEN '["ai:in-progress"]'
decide
check "skip: ai:ready removed while in progress is not notified" decision_is skip not_ready

set_state Issue OPEN '["ai:ready"]' 'In progress'
decide
check "notify: status In progress exits 0" exit_is 0
check "notify: status In progress" decision_is notify busy

set_state Issue OPEN '["ai:ready"]' 'In review'
decide
check "notify: status In review" decision_is notify busy

for status_name in Backlog Todo '' Draft 'In progress (old)' 'Not In review'; do
  set_state Issue OPEN '["ai:ready"]' "$status_name"
  decide
  check "launch: status '${status_name:-none}'" decision_is launch ready
done

set_state Issue CLOSED '["ai:ready"]' 'In review'
decide
check "skip: closed issue with status In review is not notified" decision_is skip closed

set_state Issue OPEN '["type:feature"]' 'In progress'
decide
check "skip: ai:ready removed with status In progress is not notified" decision_is skip not_ready

# Transition from the label-based procedure.
for status_name in '' Backlog Todo; do
  set_state Issue OPEN '["ai:ready", "ai:in-progress"]' "$status_name"
  decide
  check "notify: legacy label in progress, status '${status_name:-none}'" decision_is notify busy

  set_state Issue OPEN '["ai:ready", "ai:in-review"]' "$status_name"
  decide
  check "notify: legacy label in review, status '${status_name:-none}'" decision_is notify busy
done

set_state Issue OPEN '["ai:ready", "ai:in-progress", "ai:in-review"]' 'In progress'
decide
check "notify: legacy labels and status" decision_is notify busy

set_state Issue OPEN '["ai:ready", "ai:in-progress-old", "x-ai:in-review"]'
decide
check "launch: similar label names do not count as busy" decision_is launch ready

set_state Issue OPEN '["ai:ready"]' 'INJECTED_STATUS_$(touch INJECTED_FILE)'
(cd "$work" && ISSUE_NUMBER="$issue" LABEL_NAME='ai:ready' "$launcher" decide "$state" > "$out" 2> "$err")
check "launch: status name is not executed" test ! -e "$work/INJECTED_FILE"
check "launch: status name is not printed" output_lacks "INJECTED_STATUS"

set_state Issue OPEN '["ai:ready", "INJECTED_LABEL_$(touch INJECTED_FILE)"]'
(cd "$work" && ISSUE_NUMBER="$issue" LABEL_NAME='ai:ready' "$launcher" decide "$state" > "$out" 2> "$err")
check "launch: label names are not executed" test ! -e "$work/INJECTED_FILE"
check "launch: label names are not printed" output_lacks "INJECTED_LABEL"

set_state Issue OPEN '["ai:ready"]'
(cd "$work" && ISSUE_NUMBER="$issue" LABEL_NAME='INJECTED_EVENT_LABEL$(touch INJECTED_FILE)' "$launcher" decide "$state" > "$out" 2> "$err")
check "skip: event label is not executed" test ! -e "$work/INJECTED_FILE"
check "skip: event label is not printed" output_lacks "INJECTED_EVENT_LABEL"

unavailable() {
  local name=$1
  decide
  check "fail: $name exits 0" exit_is 0
  check "fail: $name" decision_is fail state_unavailable
}

: > "$state"
unavailable "empty state"

printf 'not json' > "$state"
unavailable "invalid JSON"

rm -f "$state"
unavailable "missing state file"

set_state Issue OPEN '["ai:ready"]'
edit_state '.errors = [{message: "Something went wrong"}]'
unavailable "GraphQL errors"

set_state Issue OPEN '["ai:ready"]'
edit_state '.data.repository.issueOrPullRequest = null'
unavailable "issue not found"

set_state Issue OPEN '["ai:ready"]'
edit_state '.data.repository = null'
unavailable "repository not found"

set_state Issue OPEN '["ai:ready"]'
edit_state '.data.repository.issueOrPullRequest.number = 43'
unavailable "number differs from the event"

set_state Issue OPEN '["ai:ready"]'
edit_state '.data.repository.issueOrPullRequest.labels.totalCount = 101'
unavailable "labels truncated"

set_state Issue OPEN '["ai:ready"]'
edit_state 'del(.data.repository.issueOrPullRequest.labels)'
unavailable "labels missing"

set_state Issue OPEN '["ai:ready"]'
edit_state '.data.repository.issueOrPullRequest.labels.nodes[0].name = null'
unavailable "label name missing"

set_state Issue OPEN '["ai:ready"]'
edit_state '.data.repository.issueOrPullRequest.labels = "x"'
unavailable "labels not an object"

set_state Issue OPEN '["ai:ready"]'
edit_state '.data.repository.issueOrPullRequest.labels.nodes = [1]'
unavailable "label node not an object"

set_state Issue OPEN '["ai:ready"]'
edit_state '.data.repository.issueOrPullRequest.labels.nodes = "x"'
unavailable "label nodes not an array"

set_state Issue OPEN '["ai:ready"]'
edit_state 'del(.data.repository.issueOrPullRequest.status)'
unavailable "status missing"

for value in '"In progress"' 'false' '1' '[]' '{}' '{"name": null}' '{"name": 1}'; do
  set_state Issue OPEN '["ai:ready"]'
  edit_state --argjson v "$value" '.data.repository.issueOrPullRequest.status = $v'
  unavailable "status $value"
done

set_state Issue OPEN '["ai:ready"]'
edit_state '.data.repository.issueOrPullRequest = "x"'
unavailable "issue not an object"

set_state Issue OPEN '["ai:ready"]'
edit_state '.data = [1]'
unavailable "data not an object"

printf '[1]' > "$state"
unavailable "top level not an object"

set_state Issue OPEN '["ai:ready"]'
edit_state '.data.repository.issueOrPullRequest.state = "UNKNOWN"'
unavailable "unknown state"

set_state Issue OPEN '["ai:ready"]'
edit_state '.data.repository.issueOrPullRequest.__typename = "Discussion"'
unavailable "unknown type"

set_state Issue OPEN '["ai:ready"]'
for n in "" 0 01 4x "-1" "1 2" '$(touch INJECTED_FILE)' 12345678901; do
  (cd "$work" && ISSUE_NUMBER="$n" LABEL_NAME='ai:ready' "$launcher" decide "$state" > "$out" 2> "$err")
  status=$?
  check "error: decide with issue number '$n' exits 2" exit_is 2
  check "error: decide with issue number '$n' prints nothing" stdout_empty
done
check "error: issue number is not executed" test ! -e "$work/INJECTED_FILE"

notice() {
  "$launcher" notice "$@" > "$out" 2> "$err"
  status=$?
}

for reason in busy state_unavailable launch_not_configured launch_failed; do
  notice "$reason"
  check "notice $reason: exits 0" exit_is 0
  check "notice $reason: heading" out_jq '.body | startswith("### Issue自律実装の起動\n")'
  check "notice $reason: fixed footer" out_jq '.body | endswith("この通知は起動用のワークフローが定型文で投稿した。")'
  check "notice $reason: no mention" body_lacks "@"
  check "notice $reason: only body" out_jq 'keys == ["body"]'
done

notice busy
check "notice busy: states in progress or in review" body_has "実装中またはレビュー待ち"
check "notice busy: names the statuses" body_has "ステータスが In progress または In review"
check "notice busy: names the legacy labels" out_jq '.body | contains("旧ラベル `ai:in-progress`・`ai:in-review`")'
check "notice busy: tells how to resume" out_jq '.body | contains("cloud scheduled taskの実行一覧で実装セッションの状態を確認し、中断している場合に限り") and contains("`ai:ready` を付け直す")'
check "notice busy: changes the status before resuming" body_has "ステータスを In progress・In review 以外の open の値（例: Todo）へ変更し"
check "notice busy: removes remaining legacy labels" body_has '旧ラベル `ai:in-progress`・`ai:in-review` が残っていれば外した'

notice state_unavailable
check "notice state_unavailable: reason" body_has "Issueの状態を取得できなかったため、Issue自律実装のcloud scheduled taskを起動しなかった"
check "notice state_unavailable: tells how to retry" body_has '`ai:ready` を外してから付け直す'

notice launch_not_configured
check "notice launch_not_configured: reason" body_has "cloud scheduled taskの起動に要するシークレットが未登録、または形式が不正である"

notice launch_failed
check "notice launch_failed: reason" body_has "cloud scheduled taskの起動要求が失敗した、または成否を確認できなかった"
check "notice launch_failed: tells to check the runs first" body_has "cloud scheduled taskの実行一覧で確認し、起動していない場合に限り"

notice unknown_reason
check "notice: unknown reason exits 2" exit_is 2
check "notice: unknown reason prints nothing" stdout_empty

notice
check "notice: no reason exits 2" exit_is 2

notice busy launch_failed
check "notice: two reasons exit 2" exit_is 2

bin="$work/bin"
fix="$work/fire"
tmpdir="$work/tmpdir"
mkdir -p "$bin"
cat > "$bin/curl" << 'STUB'
#!/usr/bin/env bash
fix=$FIXTURE
printf '%s\n' "$@" > "$fix/args"
echo call >> "$fix/calls"
data="" output="" fail=false
headers=()
while [ "$#" -gt 0 ]; do
  case $1 in
    --data-binary) data=${2#@}; shift 2 ;;
    --output|-o) output=$2; shift 2 ;;
    --header|-H)
      if [[ $2 == @* ]]; then
        echo "${2#@}" >> "$fix/header-paths"
        if [ "$2" = "@-" ]; then cat >> "$fix/headers"; else cat "${2#@}" >> "$fix/headers"; fi
      else
        printf '%s\n' "$2" >> "$fix/headers"
      fi
      shift 2
      ;;
    --max-time|--proto|--request|-X|--write-out|-w) shift 2 ;;
    --fail|-f) fail=true; shift ;;
    -*) shift ;;
    *) echo "$1" > "$fix/url"; shift ;;
  esac
done
cp "$data" "$fix/request"
grep -rlF -f "$fix/token" "$TMPDIR" > "$fix/token-files" 2> /dev/null
mode=$(cat "$fix/mode")
case $mode in
  ok) printf '{"type": "routine_fire", "claude_code_session_id": "s", "claude_code_session_url": "https://claude.ai/code/s"}' > "$output" ;;
  http_error)
    printf '{"type": "error", "error": {"message": "RAW-ERROR-BODY"}}' > "$output"
    if [ "$fail" = true ]; then
      echo "curl: (22) The requested URL returned error: 401" >&2
      exit 22
    fi
    ;;
  other_type) printf '{"type": "error", "error": {"message": "RAW-ERROR-BODY"}}' > "$output" ;;
  not_json) printf 'RAW-ERROR-BODY' > "$output" ;;
  empty) : > "$output" ;;
  timeout)
    echo "curl: (28) Operation timed out" >&2
    exit 28
    ;;
esac
STUB
chmod +x "$bin/curl"

fire() {
  local mode=$1 number=${2-$issue} url=${3-$fire_url} token=${4-$fire_token}
  rm -rf "$fix"
  mkdir -p "$fix"
  echo "$mode" > "$fix/mode"
  printf '%s\n' "$token" > "$fix/token"
  rm -rf "$tmpdir"
  mkdir -p "$tmpdir"
  (cd "$work" && TMPDIR="$tmpdir" PATH="$bin:$PATH" FIXTURE="$fix" ISSUE_NUMBER="$number" FIRE_URL="$url" FIRE_TOKEN="$token" \
    "$launcher" fire > "$out" 2> "$err")
  status=$?
}

curl_calls() { [ "$(grep -c . "$fix/calls" 2> /dev/null || echo 0)" -eq "$1" ]; }
token_not_leaked() { ! grep -qsF -- "$fire_token" "$out" "$err" "$fix/args"; }
token_not_in_files() { [ -e "$fix/token-files" ] && [ ! -s "$fix/token-files" ] && ! grep -rqsF -- "$fire_token" "$tmpdir"; }
headers_from_stdin_only() { [ "$(cat "$fix/header-paths")" = "-" ]; }
request_is() { jq -e --arg t "$1" '. == {text: $t}' "$fix/request" > /dev/null; }

fire ok
check "fire ok: exits 0" exit_is 0
check "fire ok: launched" stdout_is launched
check "fire ok: one request" curl_calls 1
check "fire ok: posts to the configured URL" test "$(cat "$fix/url")" = "$fire_url"
check "fire ok: sends only the issue number" request_is "issue=$issue"
check "fire ok: authorizes with the token" grep -qxF "Authorization: Bearer $fire_token" "$fix/headers"
check "fire ok: beta header" grep -qxF "anthropic-beta: experimental-cc-routine-2026-04-01" "$fix/headers"
check "fire ok: token not in arguments or output" token_not_leaked
check "fire ok: token not written to a file" token_not_in_files
check "fire ok: authorization header read from stdin" headers_from_stdin_only
check "fire ok: curl ignores its config file" test "$(head -n 1 "$fix/args")" = "--disable"
check "fire ok: no retry option" bash -c '! grep -q -- "--retry" "$1"' _ "$fix/args"
check "fire ok: bounded time" grep -qxF -- "--max-time" "$fix/args"
check "fire ok: https only" grep -qxF -- "=https" "$fix/args"

for mode in http_error other_type not_json empty timeout; do
  fire "$mode"
  check "fire $mode: exits 0" exit_is 0
  check "fire $mode: launch_failed" stdout_is launch_failed
  check "fire $mode: not retried" curl_calls 1
  check "fire $mode: token not leaked" token_not_leaked
  check "fire $mode: response body not printed" output_lacks "RAW-ERROR-BODY"
  check "fire $mode: token not written to a file" token_not_in_files
done

not_configured() {
  local name=$1
  check "fire not configured ($name): exits 0" exit_is 0
  check "fire not configured ($name): result" stdout_is launch_not_configured
  check "fire not configured ($name): no request" curl_calls 0
  check "fire not configured ($name): token not leaked" token_not_leaked
}

fire ok "$issue" "" "$fire_token"
not_configured "empty URL"
fire ok "$issue" "$fire_url" ""
not_configured "empty token"
fire ok "$issue" "" ""
not_configured "both empty"
for url in \
  "http://api.anthropic.com/v1/claude_code/routines/trig_01/fire" \
  "https://api.anthropic.com.example.com/v1/claude_code/routines/trig_01/fire" \
  "https://example.com/v1/claude_code/routines/trig_01/fire" \
  "https://api.anthropic.com/v1/claude_code/routines/trig_01/fire?x=1" \
  "https://api.anthropic.com/v1/claude_code/routines/../fire" \
  "https://api.anthropic.com/v1/claude_code/routines/trig_01/fire/extra" \
  "https://api.anthropic.com/v1/claude_code/routines/trig_01/fire"$'\n'; do
  fire ok "$issue" "$url" "$fire_token"
  not_configured "URL '${url//$'\n'/\\n}'"
done
for token in "has space" $'line\nInjected: header' "tab	token" 'quote"token'; do
  fire ok "$issue" "$fire_url" "$token"
  not_configured "token '${token//$'\n'/\\n}'"
done

for n in "" 0 01 4x "-1" "1 2" '$(touch INJECTED_FILE)' 12345678901; do
  fire ok "$n"
  check "fire: issue number '$n' exits 2" exit_is 2
  check "fire: issue number '$n' prints nothing" stdout_empty
  check "fire: issue number '$n' sends no request" curl_calls 0
done
check "fire: issue number is not executed" test ! -e "$work/INJECTED_FILE"

"$launcher" unknown > "$out" 2> "$err"
status=$?
check "usage: unknown subcommand exits 2" exit_is 2

"$launcher" > "$out" 2> "$err"
status=$?
check "usage: no subcommand exits 2" exit_is 2

echo
echo "$((total - failures))/$total passed"
[ "$failures" -eq 0 ]
