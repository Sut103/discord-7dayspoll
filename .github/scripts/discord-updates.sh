#!/usr/bin/env bash
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
builder="$script_dir/build-discord-update.sh"

notifier_path=".github/scripts/discord-updates.sh"
user_facing_label="user-facing"
processed_label="discord:processed"
failed_label="discord:failed"
max_post_retries=3
max_retry_wait=30
default_retry_wait=5

ineligibility='def ineligibility:
  if .merged_at == null then "is not merged"
  elif .base.ref != "main" then "does not target main"
  elif (any(.labels[]; .name == $user_facing) | not) then "does not have the \($user_facing) label"
  else "" end;'

usage() {
  echo "usage: $0 deployed-commit <run-id> <run-attempt> | auto <deployed-commit> | manual <pr-number>" >&2
  exit 2
}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

summary() {
  if [ -n "${GITHUB_STEP_SUMMARY-}" ]; then
    echo "$1" >> "$GITHUB_STEP_SUMMARY"
  fi
}

require_repository() {
  [[ "${REPOSITORY-}" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || {
    echo "invalid REPOSITORY" >&2
    exit 2
  }
}

uri() {
  jq -rn --arg s "$1" '$s | @uri'
}

deployed_commit() {
  local run_id=$1 attempt=$2 url messages commits
  [[ "$run_id" =~ ^[1-9][0-9]{0,19}$ ]] && [[ "$attempt" =~ ^[1-9][0-9]{0,4}$ ]] || usage

  gh api --paginate "repos/$REPOSITORY/actions/runs/$run_id/attempts/$attempt/jobs?per_page=100" \
    --jq '.jobs[] | select(.conclusion == "success") | .check_run_url' > "$work/check-runs"
  : > "$work/messages"
  while IFS= read -r url; do
    [[ "$url" =~ /check-runs/([0-9]+)$ ]] || {
      echo "::error::Unexpected check run URL of run $run_id." >&2
      exit 1
    }
    gh api --paginate "repos/$REPOSITORY/check-runs/${BASH_REMATCH[1]}/annotations?per_page=100" \
      --jq '.[] | select(.annotation_level == "notice" and .title == "Deployed") | .message' >> "$work/messages"
  done < "$work/check-runs"

  messages=$(grep -c . "$work/messages" || true)
  if [ "$messages" -eq 0 ]; then
    echo "Run $run_id (attempt $attempt) did not deploy." >&2
    return
  fi
  commits=$(sed -nE 's/^Commit ([0-9a-f]{40}) \(.*$/\1/p' "$work/messages" | sort -u)
  if [ "$(grep -c . <<< "$commits" || true)" -ne 1 ] || [ "$(sed -nE '/^Commit [0-9a-f]{40} \(/p' "$work/messages" | wc -l)" -ne "$messages" ]; then
    echo "::error::Could not determine the deployed commit of run $run_id from its Deployed notices." >&2
    exit 1
  fi
  echo "Run $run_id (attempt $attempt) deployed $commits." >&2
  echo "$commits"
}

labels_ready=false

ensure_labels() {
  local existing name color description
  if [ "$labels_ready" = true ]; then
    return 0
  fi
  existing=$(gh api --paginate "repos/$REPOSITORY/labels?per_page=100" --jq '.[].name') || return 1
  for name in "$processed_label" "$failed_label"; do
    if grep -qxF -- "$name" <<< "$existing"; then
      continue
    fi
    if [ "$name" = "$processed_label" ]; then
      color="5865F2"
      description="Discordへの更新通知を処理済み（投稿を試行、またはWebhook未設定で省略）"
    else
      color="D93F0B"
      description="Discordへの更新通知の投稿に失敗。Discord updates を手動実行して再送する"
    fi
    jq -n --arg name "$name" --arg color "$color" --arg description "$description" \
      '{name: $name, color: $color, description: $description}' \
      | gh api --method POST "repos/$REPOSITORY/labels" --input - > /dev/null \
      || gh api --paginate "repos/$REPOSITORY/labels?per_page=100" --jq '.[].name' | grep -qxF -- "$name" \
      || return 1
  done
  labels_ready=true
}

add_labels() {
  local number=$1
  shift
  ensure_labels || return 1
  jq -n '{labels: $ARGS.positional}' --args "$@" \
    | gh api --method POST "repos/$REPOSITORY/issues/$number/labels" --input - > /dev/null
}

remove_label() {
  gh api --method DELETE "repos/$REPOSITORY/issues/$1/labels/$(uri "$2")" > /dev/null
}

has_label() {
  jq -e --arg l "$2" 'any(.labels[]; .name == $l)' "$1" > /dev/null
}

failed() {
  echo "::error::$1"
  summary "- $1"
}

seconds() {
  [[ "$1" =~ ^([0-9]+)(\.([0-9]+))?$ ]] || return 1
  local whole=${BASH_REMATCH[1]} fraction=${BASH_REMATCH[3]}
  if [ "${#whole}" -gt 6 ]; then
    echo 999999
    return
  fi
  whole=$((10#$whole))
  if [[ "$fraction" =~ [1-9] ]] || [ "$whole" -eq 0 ]; then
    whole=$((whole + 1))
  fi
  echo "$whole"
}

retry_wait() {
  local response=$1 headers=$2 value
  value=$(jq -r 'if type == "object" and (.retry_after | type) == "number" and .retry_after >= 0
    then [(.retry_after | ceil), 999999] | min else empty end' "$response" 2> /dev/null) || value=""
  if seconds "$value"; then
    return
  fi
  value=$(tr -d '\r' < "$headers" | sed -nE 's/^[Rr][Ee][Tt][Rr][Yy]-[Aa][Ff][Tt][Ee][Rr]:[[:space:]]*//p' | tail -n 1)
  seconds "$value" || echo "$default_retry_wait"
}

http_code=""

post() {
  local number=$1 payload=$2 response=$3 headers=$4 retry=0 wait
  while :; do
    http_code=$(curl --silent --show-error --proto '=https' --max-time 30 \
      --request POST \
      --header 'Content-Type: application/json' \
      --data-binary "@$payload" \
      --dump-header "$headers" \
      --output "$response" \
      --write-out '%{http_code}' \
      "$WEBHOOK_URL") || return 1
    case $http_code in
      2??) return 0 ;;
      429) ;;
      *) return 1 ;;
    esac
    if [ "$retry" -ge "$max_post_retries" ]; then
      return 1
    fi
    wait=$(retry_wait "$response" "$headers")
    if [ "$wait" -gt "$max_retry_wait" ]; then
      echo "Discord asked to wait $wait seconds before posting PR #$number, which exceeds $max_retry_wait seconds."
      return 1
    fi
    retry=$((retry + 1))
    echo "Discord rate limited posting PR #$number. Retrying in $wait seconds ($retry/$max_post_retries)."
    sleep "$wait"
  done
}

announce() {
  local mode=$1 number=$2
  local pr="$work/pr-$number.json" payload="$work/payload-$number.json"
  local response="$work/response-$number" headers="$work/headers-$number"
  local reason

  if ! gh api "repos/$REPOSITORY/pulls/$number" > "$pr"; then
    failed "Not posted: could not fetch PR #$number."
    return 1
  fi

  reason=$(jq -r --arg user_facing "$user_facing_label" "$ineligibility ineligibility" "$pr")
  if [ -n "$reason" ]; then
    if [ "$mode" = manual ]; then
      failed "Not posted: PR #$number $reason."
      return 1
    fi
    echo "Skipped PR #$number: it $reason."
    return 0
  fi
  if [ "$mode" = auto ] && has_label "$pr" "$processed_label"; then
    echo "Skipped PR #$number: it is already labeled $processed_label."
    return 0
  fi

  if [ -z "${WEBHOOK_URL-}" ]; then
    if ! add_labels "$number" "$processed_label"; then
      failed "Could not label PR #$number as $processed_label."
      return 1
    fi
    echo "::notice::DISCORD_UPDATES_WEBHOOK_URL is not set. Skipped posting PR #$number."
    summary "- Skipped posting PR #$number: DISCORD_UPDATES_WEBHOOK_URL is not set."
    return 0
  fi

  # Labeling as failed before posting keeps a PR visible for a manual resend
  # even if the run dies between posting and recording the result.
  if ! add_labels "$number" "$processed_label" "$failed_label"; then
    failed "Not posted: could not label PR #$number."
    return 1
  fi

  if ! "$builder" < "$pr" > "$payload"; then
    failed "Not posted: PR #$number body is missing required sections (see the log above)."
    return 1
  fi
  if jq -e '.embeds[0] | has("fields")' "$payload" > /dev/null; then
    echo "::notice::PR #$number has no 'お知らせ' section. Falling back to '目的' and 'ユーザー影響'."
  fi

  if ! post "$number" "$payload" "$response" "$headers"; then
    failed "Failed to post PR #$number to Discord (HTTP ${http_code:-000}). Resend it by running this workflow manually."
    return 1
  fi

  if ! remove_label "$number" "$failed_label"; then
    failed "Posted PR #$number to Discord, but could not remove the $failed_label label."
    return 1
  fi
  echo "Posted PR #$number to Discord."
  summary "- Posted PR #$number."
}

auto() {
  local deployed=$1 cutoff merged_at number sha status=0
  local candidates=()
  [[ "$deployed" =~ ^[0-9a-f]{40}$ ]] || usage

  if ! git cat-file -e "$deployed^{commit}" 2> /dev/null; then
    echo "::error::Deployed commit $deployed is not in the checked-out history."
    exit 1
  fi
  cutoff=$(git log --first-parent --diff-filter=A --format=%H HEAD -- "$notifier_path" | tail -n 1)
  if ! [[ "$cutoff" =~ ^[0-9a-f]{40}$ ]]; then
    echo "::error::Could not find the commit that introduced $notifier_path."
    exit 1
  fi

  gh api --paginate "repos/$REPOSITORY/pulls?state=closed&base=main&per_page=100" > "$work/pulls.json"
  jq -r --arg user_facing "$user_facing_label" --arg processed "$processed_label" "$ineligibility"'
    .[]
    | select(ineligibility == "" and (any(.labels[]; .name == $processed) | not))
    | [.merged_at, .number, .merge_commit_sha] | @tsv' "$work/pulls.json" > "$work/merged.tsv"

  while IFS=$'\t' read -r merged_at number sha; do
    [[ "$number" =~ ^[1-9][0-9]*$ ]] && [[ "$sha" =~ ^[0-9a-f]{40}$ ]] || continue
    git cat-file -e "$sha^{commit}" 2> /dev/null || continue
    git merge-base --is-ancestor "$cutoff" "$sha" 2> /dev/null || continue
    git merge-base --is-ancestor "$sha" "$deployed" 2> /dev/null || continue
    candidates+=("$number")
  done < <(sort "$work/merged.tsv")

  summary "### Discord updates for $deployed"
  if [ "${#candidates[@]}" -eq 0 ]; then
    echo "No pull requests to announce for $deployed."
    summary "No pull requests to announce."
    return 0
  fi

  echo "Announcing PRs for $deployed: ${candidates[*]/#/#}"
  for number in "${candidates[@]}"; do
    announce auto "$number" || status=1
  done
  return "$status"
}

manual() {
  local number=$1
  [[ "$number" =~ ^[1-9][0-9]{0,9}$ ]] || usage
  summary "### Discord update for PR #$number"
  announce manual "$number"
}

[ "$#" -ge 1 ] || usage
case $1 in
  deployed-commit)
    [ "$#" -eq 3 ] || usage
    require_repository
    deployed_commit "$2" "$3"
    ;;
  auto)
    [ "$#" -eq 2 ] || usage
    require_repository
    auto "${2,,}"
    ;;
  manual)
    [ "$#" -eq 2 ] || usage
    require_repository
    manual "$2"
    ;;
  *)
    usage
    ;;
esac
