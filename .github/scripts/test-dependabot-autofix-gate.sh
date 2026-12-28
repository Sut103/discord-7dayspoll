#!/usr/bin/env bash
set -uo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
gate="$script_dir/dependabot-autofix-gate.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

failures=0
total=0
out="$work/out"
err="$work/err"
status=0

repo="owner/repo"
pr=42
agent_login="agent-user"
agent_id=1001
comment_id=5000
sha="0123456789abcdef0123456789abcdef01234567"
other_sha="89abcdef0123456789abcdef0123456789abcdef"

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
action_is() { out_jq --arg a "$1" '.action == $a'; }
reason_has() { out_jq --arg r "$1" '.reasons | index($r) != null'; }
reasons_are() { out_jq --argjson r "$1" '.reasons == $r'; }
body_has() { out_jq --arg s "$1" '.body | contains($s)'; }
body_lacks() { out_jq --arg s "$1" '(.body // "") | contains($s) | not'; }

judgment_body() {
  printf '### Dependabot PR判定: %s\n\n対象head SHA: `%s`\n\n| 依存 | 版 | 判定 | 根拠 |\n|---|---|---|---|\n| `x` | `1` → `2` | %s | INJECTED_COMMENT_TEXT |\n' "$1" "$2" "$1"
}

reset_fixture() {
  dir="$work/case"
  rm -rf "$dir"
  mkdir -p "$dir"
  jq -n \
    --argjson id "$comment_id" --arg login "$agent_login" --argjson uid "$agent_id" \
    --arg url "https://api.github.com/repos/$repo/issues/$pr" \
    --arg body "$(judgment_body '修正後マージ可' "$sha")" \
    '{id: $id, issue_url: $url, user: {login: $login, id: $uid, type: "User"},
      performed_via_github_app: {id: 1236702, slug: "claude"},
      created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z", body: $body}' \
    > "$dir/comment.json"
  jq -n '[]' > "$dir/earlier.json"
  jq -n --arg repo "$repo" --arg sha "$sha" \
    '{state: "open", title: "INJECTED_PR_TITLE", body: "INJECTED_PR_BODY",
      user: {login: "dependabot[bot]", type: "Bot"},
      base: {ref: "main", repo: {full_name: $repo}},
      head: {ref: "dependabot/go_modules/app/x-2", sha: $sha, repo: {full_name: $repo}},
      commits: 1, changed_files: 2}' \
    > "$dir/pr.json"
  jq -n --arg sha "$sha" \
    '[{sha: $sha, author: {login: "dependabot[bot]", type: "Bot"},
       commit: {message: "INJECTED_COMMIT_MESSAGE", verification: {verified: true}}}]' \
    > "$dir/commits.json"
  jq -n '[{filename: "app/go.mod", status: "modified"}, {filename: "app/go.sum", status: "modified"}]' \
    > "$dir/files.json"
}

edit() {
  local file=$1
  shift
  jq "$@" "$dir/$file" > "$dir/$file.tmp" && mv "$dir/$file.tmp" "$dir/$file"
}

comments_with_earlier() {
  jq -s '.[0] + [.[1]] | sort_by(.id)' "$dir/earlier.json" "$dir/comment.json" > "$dir/comments.json"
}

decide() {
  comments_with_earlier
  REPOSITORY="$repo" PR_NUMBER="$pr" COMMENT_ID="$comment_id" \
    AGENT_LOGIN="$agent_login" AGENT_ID="$agent_id" \
    "$gate" decide "$dir" > "$out" 2> "$err"
  status=$?
}

add_earlier() {
  local id=$1 login=$2 uid=$3 app=$4 body=$5
  jq --argjson id "$id" --arg login "$login" --argjson uid "$uid" --argjson app "$app" --arg body "$body" \
    '. + [{id: $id, user: {login: $login, id: $uid, type: "User"}, performed_via_github_app: $app,
           created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z", body: $body}]' \
    "$dir/earlier.json" > "$dir/earlier.json.tmp" && mv "$dir/earlier.json.tmp" "$dir/earlier.json"
}

claude_app='{"id": 1236702, "slug": "claude"}'

reset_fixture
decide
check "launch: exits 0" exit_is 0
check "launch: action" action_is launch
check "launch: sha" out_jq --arg s "$sha" '.sha == $s'
check "launch: no reasons" reasons_are '[]'
check "launch: fire text names only PR and SHA" out_jq --arg t "pr=$pr sha=$sha" '.text == $t'
check "launch: no notice body" out_jq '.body == null'

reset_fixture
edit comment.json '.body |= gsub("\n"; "\r\n")'
decide
check "launch: CRLF comment body" action_is launch

reset_fixture
edit comment.json '.body |= "<!-- note -->\n" + . + "\n_Model: x / Effort: y_\n"'
decide
check "launch: heading need not be the first line" action_is launch

for v in 'マージ可' '要判断' 'マージ非推奨' '修正後マージ可（参考）' ' 修正後マージ可'; do
  reset_fixture
  edit comment.json --arg b "$(judgment_body "$v" "$sha")" '.body = $b'
  decide
  check "skip: verdict '$v'" action_is skip
  check "skip: verdict '$v' reason" reason_has not_fix_verdict
done

reset_fixture
edit comment.json --arg login "someone-else" '.user.login = $login'
decide
check "skip: other login" action_is skip
check "skip: other login reason" reason_has not_agent

reset_fixture
edit comment.json '.user.id = 1002'
decide
check "skip: other user id" action_is skip

reset_fixture
edit comment.json '.user.type = "Bot"'
decide
check "skip: bot account" action_is skip

reset_fixture
edit comment.json '.performed_via_github_app = null'
decide
check "skip: direct comment without app" action_is skip
check "skip: direct comment reason" reason_has not_via_claude_app

reset_fixture
edit comment.json '.performed_via_github_app = {id: 999, slug: "claude"}'
decide
check "skip: other app id" action_is skip

reset_fixture
edit comment.json '.performed_via_github_app = {id: 1236702, slug: "other"}'
decide
check "skip: other app slug" action_is skip

reset_fixture
edit comment.json '.updated_at = "2026-01-01T00:00:05Z"'
decide
check "skip: edited comment" action_is skip
check "skip: edited comment reason" reason_has edited

reset_fixture
edit comment.json --arg url "https://api.github.com/repos/$repo/issues/43" '.issue_url = $url'
decide
check "skip: comment on another PR" action_is skip
check "skip: comment on another PR reason" reason_has not_target_comment

reset_fixture
edit comment.json --arg url "https://api.github.com/repos/other/repo/issues/$pr" '.issue_url = $url'
decide
check "skip: comment in another repository" action_is skip

reset_fixture
edit comment.json '.id = 5001'
decide
check "skip: comment id differs from the event" action_is skip

reset_fixture
edit comment.json --arg b "$(judgment_body '修正後マージ可' "$sha")"$'\n'"$(judgment_body '修正後マージ可' "$sha")" '.body = $b'
decide
check "skip: two heading lines" action_is skip
check "skip: two heading lines reason" reason_has not_judgment

reset_fixture
edit comment.json '.body |= sub("対象head SHA: `[0-9a-f]+`\n"; "")'
decide
check "skip: missing SHA line" action_is skip
check "skip: missing SHA line reason" reason_has not_judgment

reset_fixture
edit comment.json '.body |= sub("`[0-9a-f]+`"; "`0123ABCDEF`")'
decide
check "skip: malformed SHA" action_is skip

reset_fixture
edit comment.json --arg s "$other_sha" '.body += "\n対象head SHA: `" + $s + "`\n"'
decide
check "skip: two SHA lines" action_is skip

reset_fixture
edit comment.json '.body |= sub("### Dependabot"; "#### Dependabot")'
decide
check "skip: heading level differs" action_is skip

reset_fixture
add_earlier 4000 "$agent_login" "$agent_id" "$claude_app" "$(judgment_body '修正後マージ可' "$sha")"
decide
check "skip: earlier judgment for the same SHA" action_is skip
check "skip: earlier judgment reason" reason_has duplicate

reset_fixture
add_earlier 4000 "$agent_login" "$agent_id" "$claude_app" "$(judgment_body '要判断' "$sha")"
decide
check "skip: earlier judgment with another verdict for the same SHA" action_is skip

reset_fixture
add_earlier 4000 "$agent_login" "$agent_id" "$claude_app" "$(judgment_body '修正後マージ可' "$sha")"
jq '.[0].updated_at = "2026-01-02T00:00:00Z"' "$dir/earlier.json" > "$dir/e.tmp" && mv "$dir/e.tmp" "$dir/earlier.json"
decide
check "skip: earlier edited judgment still counts" action_is skip

reset_fixture
add_earlier 4000 "$agent_login" "$agent_id" "$claude_app" "$(judgment_body '修正後マージ可' "$other_sha")"
decide
check "launch: earlier judgment for another SHA" action_is launch

reset_fixture
add_earlier 4000 "third-party" 2002 "$claude_app" "$(judgment_body '修正後マージ可' "$sha")"
decide
check "launch: earlier third-party comment is ignored" action_is launch

reset_fixture
add_earlier 4000 "$agent_login" "$agent_id" null "$(judgment_body '修正後マージ可' "$sha")"
decide
check "launch: earlier direct comment is ignored" action_is launch

reset_fixture
add_earlier 6000 "$agent_login" "$agent_id" "$claude_app" "$(judgment_body '修正後マージ可' "$sha")"
decide
check "launch: later judgment does not count" action_is launch

reset_fixture
add_earlier 4000 "$agent_login" "$agent_id" "$claude_app" "notes mentioning 対象head SHA: \`$sha\` without a heading"
decide
check "launch: earlier non-judgment comment is ignored" action_is launch

reset_fixture
add_earlier 4000 "$agent_login" "$agent_id" "$claude_app" "$(judgment_body '修正後マージ可' "$sha")"
edit comment.json '.updated_at = "2026-01-01T00:00:05Z"'
decide
check "skip: edited second comment is not notified" action_is skip

reset_fixture
add_earlier 4000 "$agent_login" "$agent_id" "$claude_app" "$(judgment_body '修正後マージ可' "$sha")"
edit pr.json '.state = "closed"'
decide
check "skip: second judgment is not notified even when conditions fail" action_is skip

reset_fixture
edit pr.json '.state = "closed"'
decide
check "notify: closed PR exits 0" exit_is 0
check "notify: closed PR" action_is notify
check "notify: closed PR reason" reasons_are '["pr_not_open"]'
check "notify: closed PR sha" out_jq --arg s "$sha" '.sha == $s'
check "notify: body names the SHA" body_has "$sha"
check "notify: body heading" out_jq '.body | startswith("### Dependabot PR自動修正: 未実施\n")'
check "notify: body states the reason" body_has "PRがオープン状態でない"
check "notify: body has no comment text" body_lacks "INJECTED_COMMENT_TEXT"
check "notify: body has no PR title" body_lacks "INJECTED_PR_TITLE"
check "notify: body has no PR body" body_lacks "INJECTED_PR_BODY"
check "notify: body has no mention" body_lacks "@"
check "notify: no fire text" out_jq '.text == null'

reset_fixture
edit pr.json '.user = {login: "someone", type: "User"}'
decide
check "notify: PR author is not Dependabot" reasons_are '["pr_not_dependabot"]'

reset_fixture
edit pr.json '.user.type = "User"'
decide
check "notify: PR author type is not Bot" reasons_are '["pr_not_dependabot"]'

reset_fixture
edit pr.json '.base.ref = "develop"'
decide
check "notify: base is not main" reasons_are '["pr_base_not_main"]'

reset_fixture
edit pr.json '.base.repo.full_name = "other/repo"'
decide
check "notify: base repository differs" reasons_are '["pr_base_not_main"]'

reset_fixture
edit pr.json '.head.repo.full_name = "fork/repo"'
decide
check "notify: head from a fork" reasons_are '["pr_head_not_internal"]'

reset_fixture
edit pr.json '.head.repo = null'
decide
check "notify: head repository deleted" reasons_are '["pr_head_not_internal"]'

reset_fixture
edit pr.json --arg s "$other_sha" '.head.sha = $s'
edit commits.json --arg s "$other_sha" '.[0].sha = $s'
decide
check "notify: head SHA mismatch" action_is notify
check "notify: head SHA mismatch reason" reasons_are '["head_mismatch"]'
check "notify: head SHA mismatch keeps the comment SHA" out_jq --arg s "$sha" '.sha == $s'

reset_fixture
edit commits.json --arg s "$other_sha" '[{sha: $s, author: {login: "dependabot[bot]", type: "Bot"}, commit: {verification: {verified: true}}}] + .'
edit pr.json '.commits = 2'
decide
check "launch: several Dependabot commits" action_is launch

reset_fixture
edit commits.json --arg s "$other_sha" '. + [{sha: $s, author: {login: "agent-user", type: "User"}, commit: {verification: {verified: true}}}]'
edit pr.json --arg s "$other_sha" '.commits = 2 | .head.sha = $s'
edit comment.json --arg b "$(judgment_body '修正後マージ可' "$other_sha")" '.body = $b'
decide
check "notify: non-Dependabot commit" reasons_are '["commits_not_dependabot"]'

reset_fixture
edit commits.json '.[0].author = null'
decide
check "notify: commit without a GitHub author" reasons_are '["commits_not_dependabot"]'

reset_fixture
edit commits.json '.[0].commit.verification.verified = false'
decide
check "notify: unverified commit" reasons_are '["commits_not_dependabot"]'

reset_fixture
edit commits.json '[]'
edit pr.json '.commits = 0'
decide
check "notify: no commits" reasons_are '["commits_not_dependabot"]'

reset_fixture
edit pr.json '.commits = 2'
decide
check "notify: commit list is incomplete" reasons_are '["commits_not_dependabot"]'

reset_fixture
edit commits.json --arg s "$other_sha" '.[0].sha = $s'
decide
check "notify: last commit is not the head" reasons_are '["commits_not_dependabot"]'

for f in Dockerfile .devcontainer/devcontainer.json .github/workflows/test.yml .github/workflows/x.yaml; do
  reset_fixture
  edit files.json --arg f "$f" '[{filename: $f, status: "modified"}]'
  edit pr.json '.changed_files = 1'
  decide
  check "launch: dependency file $f" action_is launch
done

for f in app/main.go app/go.mod.bak sub/app/go.mod .github/scripts/x.sh .github/workflows/sub/x.yml .github/dependabot.yml infra/main.tf; do
  reset_fixture
  edit files.json --arg f "$f" '. + [{filename: $f, status: "modified"}]'
  edit pr.json '.changed_files = 3'
  decide
  check "notify: non-dependency file $f" reasons_are '["files_not_dependency"]'
done

lock=.github/workflows/actions.lock

use_files() {
  edit files.json --argjson f "$1" '$f'
  edit pr.json --argjson n "$(jq -n --argjson f "$1" '$f | length')" '.changed_files = $n'
}

reset_fixture
use_files '[{"filename": ".github/workflows/test.yml", "status": "modified"}, {"filename": ".github/workflows/actions.lock", "status": "modified"}]'
decide
check "launch: workflow with actions.lock" action_is launch

reset_fixture
use_files '[{"filename": ".github/workflows/actions.lock", "status": "modified"}, {"filename": ".github/workflows/build-push.yml", "status": "modified"}, {"filename": ".github/workflows/test.yaml", "status": "modified"}]'
decide
check "launch: several workflows with actions.lock" action_is launch

reset_fixture
use_files '[{"filename": ".github/workflows/test.yml", "status": "modified"}]'
decide
check "launch: workflow without actions.lock" action_is launch

reset_fixture
use_files '[{"filename": ".github/workflows/actions.lock", "status": "modified"}]'
decide
check "notify: actions.lock only" action_is notify
check "notify: actions.lock only reason" reasons_are '["actions_lock_not_paired"]'
check "notify: actions.lock only body" body_has "actions.lock"
check "notify: actions.lock only body has no mention" body_lacks "@"

reset_fixture
use_files '[{"filename": "app/go.mod", "status": "modified"}, {"filename": ".github/workflows/actions.lock", "status": "modified"}]'
decide
check "notify: actions.lock without a workflow" reasons_are '["actions_lock_not_paired"]'

for s in removed added; do
  reset_fixture
  use_files "[{\"filename\": \".github/workflows/test.yml\", \"status\": \"modified\"}, {\"filename\": \"$lock\", \"status\": \"$s\"}]"
  decide
  check "notify: actions.lock $s" reasons_are '["actions_lock_not_paired"]'
done

for f in .github/workflows/sub/actions.lock .github/workflows/other.lock .github/actions.lock actions.lock .github/workflows/actions.lock.bak .github/workflows/Actions.lock; do
  reset_fixture
  use_files "[{\"filename\": \".github/workflows/test.yml\", \"status\": \"modified\"}, {\"filename\": \"$f\", \"status\": \"modified\"}]"
  decide
  check "notify: lock-like file $f" reasons_are '["files_not_dependency"]'
done

reset_fixture
use_files "[{\"filename\": \".github/workflows/test.yml\", \"status\": \"modified\"}, {\"filename\": \"$lock\", \"previous_filename\": \".github/workflows/old.lock\", \"status\": \"renamed\"}]"
decide
check "notify: renamed into actions.lock" reasons_are '["files_not_dependency"]'

reset_fixture
use_files "[{\"filename\": \".github/workflows/test.yml\", \"status\": \"modified\"}, {\"filename\": \"$lock\", \"status\": \"modified\"}, {\"filename\": \"app/main.go\", \"status\": \"modified\"}]"
decide
check "notify: actions.lock with a non-dependency file" reasons_are '["files_not_dependency"]'

notice_reason_body() {
  "$gate" notice "$sha" "$1" > "$out" 2> "$err"
  status=$?
}
notice_reason_body actions_lock_not_paired
check "notice: actions.lock reason is known" exit_is 0
check "notice: actions.lock reason text" body_has "ワークフロー定義"

reset_fixture
edit files.json '.[0] = {filename: "app/go.mod", previous_filename: "app/main.go", status: "renamed"}'
decide
check "notify: renamed into a dependency file" reasons_are '["files_not_dependency"]'

reset_fixture
edit pr.json '.changed_files = 3'
decide
check "notify: file list is incomplete" reasons_are '["files_not_dependency"]'

reset_fixture
edit files.json '[]'
edit pr.json '.changed_files = 0'
decide
check "notify: no changed files" reasons_are '["files_not_dependency"]'

reset_fixture
edit pr.json '.state = "closed" | .base.ref = "develop"'
edit files.json '. + [{filename: "app/main.go", status: "modified"}]'
decide
check "notify: several reasons are listed" reasons_are '["pr_not_open", "pr_base_not_main", "files_not_dependency"]'
check "notify: body lists every reason" out_jq '.body | contains("PRがオープン状態でない") and contains("`main`") and contains("依存定義ファイル以外")'

reset_fixture
edit comment.json '.body += "\n$(touch INJECTED_FILE)`touch INJECTED_FILE`\n"'
edit pr.json '.state = "closed"'
(cd "$work" && decide)
check "notify: comment text is not executed" test ! -e "$work/INJECTED_FILE"
check "notify: comment text is not echoed" body_lacks "INJECTED_FILE"

reset_fixture
comments_with_earlier
REPOSITORY="$repo" PR_NUMBER="$pr" COMMENT_ID="$comment_id" AGENT_LOGIN="" AGENT_ID="" \
  "$gate" decide "$dir" > "$out" 2> "$err"
status=$?
check "skip: agent account not configured" action_is skip
check "skip: agent account not configured reason" reason_has agent_not_configured

reset_fixture
comments_with_earlier
REPOSITORY="$repo" PR_NUMBER="$pr" COMMENT_ID="$comment_id" AGENT_LOGIN="$agent_login" AGENT_ID="12x" \
  "$gate" decide "$dir" > "$out" 2> "$err"
status=$?
check "skip: non-numeric agent id" reason_has agent_not_configured

reset_fixture
comments_with_earlier
REPOSITORY="$repo" PR_NUMBER="4x" COMMENT_ID="$comment_id" AGENT_LOGIN="$agent_login" AGENT_ID="$agent_id" \
  "$gate" decide "$dir" > "$out" 2> "$err"
status=$?
check "error: invalid PR number exits 2" exit_is 2
check "error: invalid PR number prints nothing" stdout_empty

reset_fixture
rm "$dir/files.json"
comments_with_earlier
REPOSITORY="$repo" PR_NUMBER="$pr" COMMENT_ID="$comment_id" AGENT_LOGIN="$agent_login" AGENT_ID="$agent_id" \
  "$gate" decide "$dir" > "$out" 2> "$err"
status=$?
check "error: missing input exits 2" exit_is 2
check "error: missing input prints nothing" stdout_empty

notice() {
  "$gate" notice "$@" > "$out" 2> "$err"
  status=$?
}

notice "$sha" launch_failed
check "notice: exits 0" exit_is 0
check "notice: launch failure body" body_has "修正用cloud scheduled taskの起動要求が失敗した"
check "notice: launch failure sha" body_has "$sha"
check "notice: common sentence" body_has "次の理由により、修正用cloud scheduled taskを起動せず、自動修正を実施しなかった。"
check "notice: action" action_is notify

notice "$sha" launch_not_configured
check "notice: launch not configured body" body_has "修正用cloud scheduled taskの起動に要するシークレットが未登録である"

notice "$sha" launch_not_configured head_mismatch
check "notice: several reasons" out_jq '.body | contains("シークレット") and contains("一致しない")'

notice "$sha" unknown_reason
check "notice: unknown reason exits 2" exit_is 2
check "notice: unknown reason prints nothing" stdout_empty

notice "not-a-sha" launch_failed
check "notice: invalid SHA exits 2" exit_is 2

notice "$sha"
check "notice: no reason exits 2" exit_is 2

"$gate" unknown > "$out" 2> "$err"
status=$?
check "usage: unknown subcommand exits 2" exit_is 2

echo
echo "$((total - failures))/$total passed"
[ "$failures" -eq 0 ]
