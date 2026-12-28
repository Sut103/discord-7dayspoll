#!/usr/bin/env bash
set -euo pipefail

usage() {
  echo "usage: $0 decide <input-dir> | notice <sha> <reason>..." >&2
  exit 2
}

fail() {
  echo "$1" >&2
  exit 2
}

notice_lib='
def reason_texts: {
  pr_not_open: "PRがオープン状態でない",
  pr_not_dependabot: "PRの作成者がDependabotでない",
  pr_base_not_main: "PRのbaseが本リポジトリの `main` でない",
  pr_head_not_internal: "PRのheadが本リポジトリ内のブランチでない",
  head_mismatch: "判定コメントの対象head SHAがPRの現在のheadと一致しない",
  commits_not_dependabot: "Dependabot以外のコミット、または署名を検証できないコミットを含む",
  files_not_dependency: "依存定義ファイル以外の変更を含む",
  actions_lock_not_paired: "`.github/workflows/actions.lock` の変更が、ワークフロー定義の変更を伴う更新でない",
  launch_not_configured: "修正用cloud scheduled taskの起動に要するシークレットが未登録である",
  launch_failed: "修正用cloud scheduled taskの起動要求が失敗した"
};
def notice($sha; $reasons): {
  action: "notify",
  sha: $sha,
  reasons: $reasons,
  body: ([
    "### Dependabot PR自動修正: 未実施",
    "",
    "対象head SHA: `\($sha)`",
    "",
    "次の理由により、修正用cloud scheduled taskを起動せず、自動修正を実施しなかった。",
    ""
  ] + [$reasons[] | "- " + reason_texts[.]] + [
    "",
    "この通知は起動前検証のワークフローが定型文で投稿した。"
  ] | join("\n"))
};
'

notice() {
  local sha=$1
  shift
  [[ "$sha" =~ ^[0-9a-f]{40}$ ]] || fail "invalid SHA"
  [ "$#" -ge 1 ] || fail "no reason given"
  jq -cn --arg sha "$sha" "$notice_lib"'
    $ARGS.positional as $r
    | if all($r[]; reason_texts[.] != null) then notice($sha; $r) else error("unknown reason") end
  ' --args "$@" 2> /dev/null || fail "unknown reason"
}

decide() {
  local dir=$1 f
  [[ "${REPOSITORY-}" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || fail "invalid REPOSITORY"
  [[ "${PR_NUMBER-}" =~ ^[1-9][0-9]{0,9}$ ]] || fail "invalid PR_NUMBER"
  [[ "${COMMENT_ID-}" =~ ^[1-9][0-9]{0,15}$ ]] || fail "invalid COMMENT_ID"
  for f in comment comments pr commits files; do
    jq -e . "$dir/$f.json" > /dev/null 2>&1 || fail "missing or invalid input: $f.json"
  done

  if ! [[ "${AGENT_LOGIN-}" =~ ^[A-Za-z0-9-]+$ ]] || ! [[ "${AGENT_ID-}" =~ ^[1-9][0-9]{0,15}$ ]]; then
    jq -cn '{action: "skip", reasons: ["agent_not_configured"]}'
    return
  fi

  jq -cn \
    --arg repo "$REPOSITORY" --arg pr "$PR_NUMBER" --argjson cid "$COMMENT_ID" \
    --arg login "$AGENT_LOGIN" --argjson uid "$AGENT_ID" \
    --slurpfile comment "$dir/comment.json" --slurpfile comments "$dir/comments.json" \
    --slurpfile pull "$dir/pr.json" --slurpfile commits "$dir/commits.json" --slurpfile files "$dir/files.json" \
    "$notice_lib"'
    def by_agent: .user.login == $login and .user.id == $uid and .user.type == "User";
    def via_claude: (.performed_via_github_app // {}) | .id == 1236702 and .slug == "claude";
    def judgment:
      ((.body // "") | gsub("\r"; "") | split("\n")) as $lines
      | [$lines[] | select(startswith("### Dependabot PR判定:"))] as $heads
      | [$lines[] | select(startswith("対象head SHA:"))] as $shas
      | if ($heads | length) == 1 and ($shas | length) == 1
           and ($shas[0] | test("^対象head SHA: `[0-9a-f]{40}`[ \t]*$"))
        then {
          verdict: ($heads[0] | capture("^### Dependabot PR判定: (?<v>.*?)[ \t]*$").v // null),
          sha: ($shas[0] | capture("`(?<s>[0-9a-f]{40})`").s)
        }
        else null end;
    def workflow_file: test("^\\.github/workflows/[A-Za-z0-9._-]+\\.ya?ml$");
    def lock_file: . == ".github/workflows/actions.lock";
    def dependency_file:
      workflow_file or lock_file
      or test("^(app/go\\.(mod|sum)|Dockerfile|\\.devcontainer/devcontainer\\.json)$");

    $comment[0] as $c
    | ($c | judgment) as $j
    | [
        (if $c.id != $cid or (($c.issue_url // "") | endswith("/repos/\($repo)/issues/\($pr)") | not)
         then "not_target_comment" else empty end),
        (if ($c | by_agent) then empty else "not_agent" end),
        (if ($c | via_claude) then empty else "not_via_claude_app" end),
        (if $c.created_at != null and $c.created_at == $c.updated_at then empty else "edited" end),
        (if $j == null then "not_judgment"
         elif $j.verdict != "修正後マージ可" then "not_fix_verdict"
         else empty end),
        (if $j != null and any($comments[0][];
              .id < $cid and by_agent and via_claude and ((judgment // {}).sha == $j.sha))
         then "duplicate" else empty end)
      ] as $skip
    | if ($skip | length) > 0 then {action: "skip", reasons: $skip}
      else
        $pull[0] as $p
        | $commits[0] as $cs
        | $files[0] as $fs
        | [
            (if $p.state == "open" then empty else "pr_not_open" end),
            (if $p.user.login == "dependabot[bot]" and $p.user.type == "Bot" then empty else "pr_not_dependabot" end),
            (if $p.base.ref == "main" and $p.base.repo.full_name == $repo then empty else "pr_base_not_main" end),
            (if (($p.head.repo // {}).full_name) == $repo then empty else "pr_head_not_internal" end),
            (if $p.head.sha == $j.sha then empty else "head_mismatch" end),
            (if ($cs | length) > 0 and ($cs | length) == $p.commits
                and ($cs[-1].sha == $p.head.sha)
                and all($cs[]; .author != null and .author.login == "dependabot[bot]" and .author.type == "Bot"
                               and .commit.verification.verified == true)
             then empty else "commits_not_dependabot" end),
            (if ($fs | length) > 0 and ($fs | length) == $p.changed_files
                and all($fs[]; (.filename | dependency_file) and .status != "renamed" and .previous_filename == null)
             then empty else "files_not_dependency" end),
            (if any($fs[]; (.filename | lock_file) and .status != "renamed")
                and (any($fs[]; (.filename | lock_file) and .status != "modified")
                     or all($fs[]; .filename | workflow_file | not))
             then "actions_lock_not_paired" else empty end)
          ] as $reasons
        | if ($reasons | length) == 0
          then {action: "launch", sha: $j.sha, reasons: [], text: "pr=\($pr) sha=\($j.sha)"}
          else notice($j.sha; $reasons) end
      end
  '
}

[ "$#" -ge 1 ] || usage
case $1 in
  decide)
    [ "$#" -eq 2 ] || usage
    decide "$2"
    ;;
  notice)
    [ "$#" -ge 2 ] || usage
    shift
    notice "$@"
    ;;
  *)
    usage
    ;;
esac
