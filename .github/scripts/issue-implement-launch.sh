#!/usr/bin/env bash
set -euo pipefail

usage() {
  echo "usage: $0 decide <state-json> | fire | notice <reason>" >&2
  exit 2
}

fail() {
  echo "$1" >&2
  exit 2
}

require_issue_number() {
  [[ "${ISSUE_NUMBER-}" =~ ^[1-9][0-9]{0,9}$ ]] || fail "invalid ISSUE_NUMBER"
}

decide() {
  local state=$1
  require_issue_number
  if [ "${LABEL_NAME-}" != "ai:ready" ]; then
    jq -cn '{action: "skip", reason: "label_not_ready"}'
    return
  fi
  if ! jq -e . "$state" > /dev/null 2>&1; then
    jq -cn '{action: "fail", reason: "state_unavailable"}'
    return
  fi
  jq -c --argjson number "$ISSUE_NUMBER" '
    def result($action; $reason): {action: $action, reason: $reason};
    def known_labels:
      (.labels // null) as $l
      | $l != null and ($l.nodes | type) == "array"
        and $l.totalCount == ($l.nodes | length)
        and all($l.nodes[]; (.name | type) == "string");
    # A null status means the issue has none, while a missing key means it was not fetched.
    def known_status:
      has("status") and (.status == null or (.status.name | type) == "string");
    try (
      (try (if .errors == null then .data.repository.issueOrPullRequest else null end) catch null) as $t
      | if ($t | type) != "object" or $t.number != $number then result("fail"; "state_unavailable")
        elif $t.__typename == "PullRequest" then result("skip"; "pull_request")
        elif $t.__typename != "Issue" or ($t.state | IN("OPEN", "CLOSED") | not)
            or ($t | known_status and known_labels | not)
          then result("fail"; "state_unavailable")
        else
          [$t.labels.nodes[].name] as $names
          | if $t.state == "CLOSED" then result("skip"; "closed")
            elif ($names | index("ai:ready")) == null then result("skip"; "not_ready")
            elif ($t.status.name | IN("In progress", "In review"))
              # Work started before the move to statuses is marked only by these labels.
              or any($names[]; IN("ai:in-progress", "ai:in-review"))
              then result("notify"; "busy")
            else result("launch"; "ready") end
        end
    ) catch result("fail"; "state_unavailable")
  ' "$state"
}

fire() {
  require_issue_number
  local url_pattern='^https://api\.anthropic\.com/v1/claude_code/routines/[A-Za-z0-9_]+/fire$'
  local token_pattern='^[A-Za-z0-9._~+/=-]+$'
  if ! [[ "${FIRE_URL-}" =~ $url_pattern ]] || ! [[ "${FIRE_TOKEN-}" =~ $token_pattern ]]; then
    echo launch_not_configured
    return
  fi

  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  jq -cn --arg text "issue=$ISSUE_NUMBER" '{text: $text}' > "$tmp/request"

  # /fire has no idempotency key, so a retried request may start a second session.
  if printf 'Authorization: Bearer %s\n' "$FIRE_TOKEN" | curl --disable --silent --fail --proto '=https' --max-time 30 \
      --request POST \
      --header @- \
      --header 'anthropic-beta: experimental-cc-routine-2026-04-01' \
      --header 'anthropic-version: 2023-06-01' \
      --header 'Content-Type: application/json' \
      --data-binary "@$tmp/request" \
      --output "$tmp/response" \
      "$FIRE_URL" 2> /dev/null \
    && jq -e '.type == "routine_fire"' "$tmp/response" > /dev/null 2>&1; then
    echo launched
  else
    echo launch_failed
  fi
}

notice() {
  local reason=$1
  jq -cn --arg reason "$reason" '
    {
      busy: [
        "実装中またはレビュー待ち（ステータスが In progress または In review、もしくは旧ラベル `ai:in-progress`・`ai:in-review` が付与済み）のため、Issue自律実装のcloud scheduled taskを起動しなかった。",
        "再開する場合は、cloud scheduled taskの実行一覧で実装セッションの状態を確認し、中断している場合に限り、Issueのステータスを In progress・In review 以外の open の値（例: Todo）へ変更し、旧ラベル `ai:in-progress`・`ai:in-review` が残っていれば外したうえで、`ai:ready` を付け直す。"
      ],
      state_unavailable: [
        "起動の可否の判定に要するIssueの状態を取得できなかったため、Issue自律実装のcloud scheduled taskを起動しなかった。",
        "ワークフローの実行結果を確認し、原因を解消した後、`ai:ready` を外してから付け直す。"
      ],
      launch_not_configured: [
        "Issue自律実装のcloud scheduled taskの起動に要するシークレットが未登録、または形式が不正であるため、起動しなかった。",
        "シークレットを登録・修正した後、`ai:ready` を外してから付け直す。"
      ],
      launch_failed: [
        "Issue自律実装のcloud scheduled taskの起動要求が失敗した、または成否を確認できなかった。",
        "起動の有無をcloud scheduled taskの実行一覧で確認し、起動していない場合に限り、`ai:ready` を外してから付け直す。"
      ]
    }[$reason] as $text
    | if $text == null then error("unknown reason") else
        {body: ([
          "### Issue自律実装の起動",
          "",
          $text[0],
          "",
          $text[1],
          "",
          "この通知は起動用のワークフローが定型文で投稿した。"
        ] | join("\n"))}
      end
  ' 2> /dev/null || fail "unknown reason"
}

[ "$#" -ge 1 ] || usage
case $1 in
  decide)
    [ "$#" -eq 2 ] || usage
    decide "$2"
    ;;
  fire)
    [ "$#" -eq 1 ] || usage
    fire
    ;;
  notice)
    [ "$#" -eq 2 ] || usage
    notice "$2"
    ;;
  *)
    usage
    ;;
esac
