#!/usr/bin/env bash
set -euo pipefail
shopt -s inherit_errexit

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
builder="$script_dir/build-discord-update.sh"

notifier_path=".github/scripts/discord-updates.sh"
deploy_workflows=(build-push.yml deploy.yml)
user_facing_label="user-facing"
processed_label="discord:processed"
failed_label="discord:failed"
max_post_retries=3
max_retry_wait=30
default_retry_wait=5
max_embeds_per_message=10
max_units_per_message=6000
suppress_notifications_flag=4096
jst_offset_seconds=32400

ineligibility='def ineligibility:
  if .merged_at == null then "is not merged"
  elif .base.ref != "main" then "does not target main"
  elif (any(.labels[]; .name == $user_facing) | not) then "does not have the \($user_facing) label"
  else "" end;'

usage() {
  echo "usage: $0 scheduled-guard <run-id> | deployed-commit | send | resend <pr-numbers>" >&2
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

pr_list() {
  local list
  list=$(printf '#%s, ' "$@")
  if [ "$#" -eq 1 ]; then
    echo "PR ${list%, }"
  else
    echo "PRs ${list%, }"
  fi
}

scheduled_guard() {
  local run_id=$1 workflow_id earlier
  [[ "$run_id" =~ ^[1-9][0-9]{0,19}$ ]] || usage

  gh api "repos/$REPOSITORY/actions/runs/$run_id" > "$work/run.json"
  if ! jq -e '.event == "schedule"' "$work/run.json" > /dev/null; then
    echo "::error::Run $run_id is not a scheduled run." >&2
    exit 1
  fi
  workflow_id=$(jq -r '.workflow_id' "$work/run.json")
  if ! [[ "$workflow_id" =~ ^[1-9][0-9]{0,19}$ ]]; then
    echo "::error::Could not determine the workflow of run $run_id." >&2
    exit 1
  fi

  gh api "repos/$REPOSITORY/actions/workflows/$workflow_id/runs?event=schedule&per_page=100" > "$work/scheduled.json"
  earlier=$(jq -r --slurpfile run "$work/run.json" --argjson offset "$jst_offset_seconds" '
    def jst_day: fromdateiso8601 + $offset | strftime("%Y-%m-%d");
    $run[0] as $me
    | [.workflow_runs[]
       | select(.event == "schedule" and .id < $me.id and (.created_at | jst_day) == ($me.created_at | jst_day))
       | "\(.id)"]
    | join(", ")' "$work/scheduled.json")

  if [ -n "$earlier" ]; then
    echo "::notice title=Scheduled send skipped::Scheduled run $earlier already started on the same day in JST." >&2
    echo false
    return
  fi
  echo true
}

latest_deployed_commit() {
  local wf updated run_id attempt completed url messages commits best_time=0 best_commit=""

  : > "$work/deploy-runs.tsv"
  for wf in "${deploy_workflows[@]}"; do
    gh api "repos/$REPOSITORY/actions/workflows/$wf/runs?branch=main&per_page=100" > "$work/runs.json"
    jq -r --arg repo "$REPOSITORY" '.workflow_runs[]
      | select((.event == "push" or .event == "workflow_dispatch") and .head_branch == "main"
          and .head_repository.full_name == $repo)
      | [(.updated_at | fromdateiso8601), .id, .run_attempt] | @tsv' "$work/runs.json" >> "$work/deploy-runs.tsv"
  done
  sort -t $'\t' -k1,1nr "$work/deploy-runs.tsv" > "$work/deploy-runs-sorted.tsv"

  # Deploy jobs are serialized and finish their runs, so a run updated before
  # the latest deploy found so far cannot hold a later deploy.
  while IFS=$'\t' read -r -u 3 updated run_id attempt; do
    [[ "$updated" =~ ^[0-9]{1,12}$ ]] && [[ "$run_id" =~ ^[1-9][0-9]{0,19}$ ]] && [[ "$attempt" =~ ^[1-9][0-9]{0,4}$ ]] || continue
    [ "$updated" -gt "$best_time" ] || break

    gh api --paginate "repos/$REPOSITORY/actions/runs/$run_id/attempts/$attempt/jobs?per_page=100" > "$work/jobs.json"
    jq -r '.jobs[] | select(.conclusion == "success" and .completed_at != null)
      | [(.completed_at | fromdateiso8601), .check_run_url] | @tsv' "$work/jobs.json" > "$work/jobs.tsv"
    while IFS=$'\t' read -r -u 4 completed url; do
      if ! [[ "$completed" =~ ^[0-9]{1,12}$ ]] || ! [[ "$url" =~ /check-runs/([0-9]+)$ ]]; then
        echo "::error::Unexpected job of run $run_id." >&2
        exit 1
      fi
      gh api --paginate "repos/$REPOSITORY/check-runs/${BASH_REMATCH[1]}/annotations?per_page=100" \
        --jq '.[] | select(.annotation_level == "notice" and .title == "Deployed") | .message' > "$work/messages"
      messages=$(grep -c . "$work/messages" || true)
      [ "$messages" -gt 0 ] || continue
      commits=$(sed -nE 's/^Commit ([0-9a-f]{40}) \(.*$/\1/p' "$work/messages" | sort -u)
      if [ "$(grep -c . <<< "$commits" || true)" -ne 1 ] || [ "$(sed -nE '/^Commit [0-9a-f]{40} \(/p' "$work/messages" | wc -l)" -ne "$messages" ]; then
        echo "::error::Could not determine the deployed commit of run $run_id from its Deployed notices." >&2
        exit 1
      fi
      if [ "$completed" -gt "$best_time" ]; then
        best_time=$completed
        best_commit=$commits
      fi
    done 4< "$work/jobs.tsv"
  done 3< "$work/deploy-runs-sorted.tsv"

  if [ -z "$best_commit" ]; then
    echo "No successful deployment was found." >&2
    return
  fi
  echo "The last deployed commit is $best_commit." >&2
  echo "$best_commit"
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
      description="Discordへの更新通知を処理済み（手動の再送を含む投稿の試行、またはWebhook未設定で省略）"
    else
      color="D93F0B"
      description="Discordへの投稿に失敗、または成否不明。Discord updates を pr_numbers にPR番号を指定して手動実行し再送する"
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
  local what=$1 payload=$2 response="$work/response" headers="$work/headers" retry=0 wait
  http_code=""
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
      echo "Discord asked to wait $wait seconds before posting $what, which exceeds $max_retry_wait seconds."
      return 1
    fi
    retry=$((retry + 1))
    echo "Discord rate limited posting $what. Retrying in $wait seconds ($retry/$max_post_retries)."
    sleep "$wait"
  done
}

embed_units() {
  jq '
    def units: explode | map(if . >= 65536 then 2 else 1 end) | add // 0;
    ((.title // "") | units) + ((.description // "") | units)
      + ([.fields[]? | (.name | units) + (.value | units)] | add // 0)' "$1"
}

report() {
  local heading=$1
  shift
  if [ "$#" -gt 0 ]; then
    summary "- $heading: $(printf '#%s ' "$@")"
  fi
}

deliver() {
  local mode=$1 number reason pr status=0 first=true flags what message units count size
  shift
  local eligible=() valid=() excluded=() posted=() unposted=() messages=() labeled=() current=()

  : > "$work/eligible.tsv"
  for number in "$@"; do
    pr="$work/pr-$number.json"
    if ! gh api "repos/$REPOSITORY/pulls/$number" > "$pr"; then
      failed "Not posted: could not fetch PR #$number."
      status=1
      continue
    fi
    reason=$(jq -r --arg user_facing "$user_facing_label" "$ineligibility ineligibility" "$pr")
    if [ -n "$reason" ]; then
      if [ "$mode" = resend ]; then
        failed "Not posted: PR #$number $reason."
        status=1
      else
        echo "Skipped PR #$number: it $reason."
      fi
      continue
    fi
    if [ "$mode" = send ] && has_label "$pr" "$processed_label"; then
      echo "Skipped PR #$number: it is already labeled $processed_label."
      continue
    fi
    printf '%s\t%s\n' "$(jq -r '.merged_at' "$pr")" "$number" >> "$work/eligible.tsv"
  done
  mapfile -t eligible < <(LC_ALL=C sort "$work/eligible.tsv" | cut -f2)

  if [ -z "${WEBHOOK_URL-}" ]; then
    for number in "${eligible[@]}"; do
      if ! add_labels "$number" "$processed_label"; then
        failed "Could not label PR #$number as $processed_label."
        status=1
        continue
      fi
      echo "::notice::DISCORD_UPDATES_WEBHOOK_URL is not set. Skipped posting PR #$number."
      summary "- Skipped posting PR #$number: DISCORD_UPDATES_WEBHOOK_URL is not set."
    done
    return "$status"
  fi

  for number in "${eligible[@]}"; do
    if ! "$builder" < "$work/pr-$number.json" > "$work/payload-$number.json"; then
      failed "Excluded PR #$number: its body is missing required sections (see the log above). It stays unannounced until the body is fixed."
      excluded+=("$number")
      status=1
      continue
    fi
    if jq -e '.embeds[0] | has("fields")' "$work/payload-$number.json" > /dev/null; then
      echo "::notice::PR #$number has no 'お知らせ' section. Falling back to '目的' and 'ユーザー影響'."
    fi
    jq -c '.embeds[0]' "$work/payload-$number.json" > "$work/embed-$number.json"
    valid+=("$number")
  done

  count=0 units=0
  for number in "${valid[@]}"; do
    size=$(embed_units "$work/embed-$number.json")
    if [ "$count" -gt 0 ] && { [ "$count" -ge "$max_embeds_per_message" ] || [ $((units + size)) -gt "$max_units_per_message" ]; }; then
      messages+=("${current[*]}")
      current=()
      count=0 units=0
    fi
    current+=("$number")
    count=$((count + 1))
    units=$((units + size))
  done
  if [ "$count" -gt 0 ]; then
    messages+=("${current[*]}")
  fi

  for message in "${messages[@]}"; do
    labeled=()
    # Labeling as failed before posting keeps a PR visible for a manual resend
    # even if the run dies between posting and recording the result.
    for number in $message; do
      if add_labels "$number" "$processed_label" "$failed_label"; then
        labeled+=("$number")
      else
        failed "Not posted: could not label PR #$number."
        status=1
      fi
    done
    [ "${#labeled[@]}" -gt 0 ] || continue

    flags=0
    if [ "$first" = false ]; then
      flags=$suppress_notifications_flag
    fi
    first=false
    for number in "${labeled[@]}"; do
      cat "$work/embed-$number.json"
    done | jq -s --argjson flags "$flags" \
      '{embeds: ., allowed_mentions: {parse: []}} + (if $flags == 0 then {} else {flags: $flags} end)' > "$work/message.json"

    what=$(pr_list "${labeled[@]}")
    if ! post "$what" "$work/message.json"; then
      failed "Failed to post $what to Discord (HTTP ${http_code:-000})."
      unposted+=("${labeled[@]}")
      status=1
      continue
    fi
    echo "Posted $what to Discord."
    for number in "${labeled[@]}"; do
      posted+=("$number")
      if ! remove_label "$number" "$failed_label"; then
        failed "Posted PR #$number to Discord, but could not remove the $failed_label label."
        status=1
      fi
    done
  done

  report "Posted" "${posted[@]}"
  report "Failed (labeled $failed_label)" "${unposted[@]}"
  report "Excluded for missing sections (left unannounced)" "${excluded[@]}"
  if [ "${#unposted[@]}" -gt 0 ]; then
    summary "- To resend the failed PRs, run this workflow manually with pr_numbers: \`${unposted[*]}\`"
  fi
  return "$status"
}

send() {
  local deployed cutoff merged_at number sha
  local candidates=()

  summary "### Discord updates"
  deployed=$(latest_deployed_commit)
  if [ -z "$deployed" ]; then
    echo "Nothing has been deployed. No pull requests to announce."
    summary "No pull requests to announce: nothing has been deployed."
    return 0
  fi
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
  done < <(LC_ALL=C sort "$work/merged.tsv")

  summary "Deployed commit: \`$deployed\`"
  if [ "${#candidates[@]}" -eq 0 ]; then
    echo "No pull requests to announce for $deployed."
    summary "No pull requests to announce."
    return 0
  fi

  echo "Announcing PRs deployed in $deployed: ${candidates[*]/#/#}"
  deliver send "${candidates[@]}"
}

resend() {
  local raw=$1 number
  local parts=() numbers=()
  [[ "$raw" =~ ^[0-9,\ ]*$ ]] || usage
  read -r -a parts <<< "${raw//,/ }"
  for number in "${parts[@]}"; do
    [[ "$number" =~ ^[1-9][0-9]{0,9}$ ]] || usage
    [[ " ${numbers[*]} " == *" $number "* ]] || numbers+=("$number")
  done
  [ "${#numbers[@]}" -gt 0 ] || usage

  summary "### Discord update resend for $(pr_list "${numbers[@]}")"
  deliver resend "${numbers[@]}"
}

[ "$#" -ge 1 ] || usage
case $1 in
  scheduled-guard)
    [ "$#" -eq 2 ] || usage
    require_repository
    scheduled_guard "$2"
    ;;
  deployed-commit)
    [ "$#" -eq 1 ] || usage
    require_repository
    latest_deployed_commit
    ;;
  send)
    [ "$#" -eq 1 ] || usage
    require_repository
    send
    ;;
  resend)
    [ "$#" -eq 2 ] || usage
    require_repository
    resend "$2"
    ;;
  *)
    usage
    ;;
esac
