#!/usr/bin/env bash
set -euo pipefail

git_safe() {
  # Ignore global/system config, replace refs, grafts, commit-graph, hooks, and fsmonitor during checks.
  GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_NO_REPLACE_OBJECTS=1 GIT_GRAFT_FILE=/dev/null \
    git -c core.hooksPath=/dev/null -c core.fsmonitor= -c core.commitGraph=false "$@"
}

if [ "$#" -lt 3 ] || [ "$#" -gt 4 ]; then
  echo "usage: $0 <implement|investigate|review|writing> <model> <prompt-file> [conversation-id]" >&2
  exit 2
fi

role="$1"
model="$2"
prompt_file="$3"
conversation_id="${4:-}"

readonly_role=0
case "$role" in
  implement) ;;
  investigate|review|writing)
    readonly_role=1
    ;;
  *)
    echo "error: unsupported role: $role (expected implement, investigate, review, or writing)" >&2
    exit 2
    ;;
esac

case "$model" in
  gemini-4-*) ;;
  *)
    echo "error: model must start with gemini-4-: $model" >&2
    exit 2
    ;;
esac

if [ ! -f "$prompt_file" ] || [ ! -r "$prompt_file" ]; then
  echo "error: prompt file not readable: $prompt_file" >&2
  exit 2
fi

max_prompt_bytes=102400
prompt_bytes="$(wc -c <"$prompt_file" | tr -d '[:space:]')"
if [ "$prompt_bytes" -gt "$max_prompt_bytes" ]; then
  echo "error: prompt file exceeds 100KB limit (${prompt_bytes} bytes): $prompt_file" >&2
  exit 2
fi

prompt_text="$(cat -- "$prompt_file")"
if [[ ! "$prompt_text" =~ [^[:space:]] ]]; then
  echo "error: prompt file is empty: $prompt_file" >&2
  exit 2
fi

if [ -n "$conversation_id" ]; then
  case "$conversation_id" in
    -*)
      echo "error: invalid conversation_id: $conversation_id" >&2
      exit 2
      ;;
  esac
fi

agy_bin="/usr/local/bin/agy"
install_record="/usr/local/share/agy-install.txt"

if [ ! -f "$agy_bin" ] || [ ! -x "$agy_bin" ]; then
  echo "preflight_failed: $agy_bin not found or not executable" >&2
  exit 3
fi

if [ ! -f "$install_record" ] || [ ! -r "$install_record" ]; then
  echo "preflight_failed: install record not readable: $install_record" >&2
  exit 3
fi

if ! actual_bin_sha="$(sha256sum -- "$agy_bin" 2>/dev/null | awk '{print $1}')" || [ -z "$actual_bin_sha" ]; then
  echo "preflight_failed: failed to hash $agy_bin" >&2
  exit 3
fi
if ! actual_ver="$("$agy_bin" --version </dev/null 2>/dev/null)" || [ -z "$actual_ver" ]; then
  echo "preflight_failed: failed to run $agy_bin --version" >&2
  exit 3
fi
expected_record="$(cat -- "$install_record")"
actual_record="$(printf 'sha256=%s\nversion=%s' "$actual_bin_sha" "$actual_ver")"
if [ "$expected_record" != "$actual_record" ]; then
  echo "preflight_failed: $agy_bin does not match $install_record" >&2
  exit 3
fi

if ! command -v jq >/dev/null 2>&1; then
  echo "preflight_failed: jq command not found" >&2
  exit 3
fi

if [ -z "${GEMINI_API_KEY:-}" ]; then
  echo "preflight_failed: GEMINI_API_KEY is empty or unset" >&2
  exit 3
fi

if ! cfg_probe="$(GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 \
  GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/dev/null \
  git config --get core.hooksPath 2>/dev/null)" || [ "$cfg_probe" != "/dev/null" ]; then
  echo "preflight_failed: git does not honor GIT_CONFIG_COUNT" >&2
  exit 3
fi

# Read settings from the extracted copy rather than the mutable working tree.
script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
settings_file="$script_dir/settings-${role}.json"

if [ ! -f "$settings_file" ]; then
  echo "preflight_failed: settings file not found: $settings_file" >&2
  exit 3
fi

if ! repo_root="$(git_safe rev-parse --show-toplevel 2>/dev/null)" || [ -z "$repo_root" ]; then
  echo "error: current directory is not inside a git working tree" >&2
  exit 2
fi

cd -- "$repo_root"

expected_author_name=""
expected_author_email=""
expected_committer_name=""
expected_committer_email=""
ident_re='^(.*) <([^<>]*)> [0-9]+ [-+][0-9]{4}$'
if [ "$readonly_role" -eq 0 ]; then
  if ! pre_symref="$(git_safe symbolic-ref -q HEAD 2>/dev/null)" || [[ "$pre_symref" != refs/heads/* ]]; then
    echo "error: HEAD must be on a local branch before implement" >&2
    exit 2
  fi
  if ! git_safe rev-parse --verify HEAD >/dev/null 2>&1; then
    echo "error: HEAD does not resolve to a valid commit" >&2
    exit 2
  fi
fi

if raw_author="$(GIT_NO_REPLACE_OBJECTS=1 GIT_GRAFT_FILE=/dev/null GIT_PAGER=cat PAGER=cat git -c core.hooksPath=/dev/null -c core.fsmonitor= -c core.commitGraph=false var GIT_AUTHOR_IDENT 2>/dev/null)" \
  && [[ "$raw_author" =~ $ident_re ]] \
  && [ -n "${BASH_REMATCH[1]}" ] && [ -n "${BASH_REMATCH[2]}" ]; then
  expected_author_name="${BASH_REMATCH[1]}"
  expected_author_email="${BASH_REMATCH[2]}"
elif [ "$readonly_role" -eq 0 ]; then
  echo "error: git author identity is not configured before implement" >&2
  exit 2
fi

if raw_committer="$(GIT_NO_REPLACE_OBJECTS=1 GIT_GRAFT_FILE=/dev/null GIT_PAGER=cat PAGER=cat git -c core.hooksPath=/dev/null -c core.fsmonitor= -c core.commitGraph=false var GIT_COMMITTER_IDENT 2>/dev/null)" \
  && [[ "$raw_committer" =~ $ident_re ]] \
  && [ -n "${BASH_REMATCH[1]}" ] && [ -n "${BASH_REMATCH[2]}" ]; then
  expected_committer_name="${BASH_REMATCH[1]}"
  expected_committer_email="${BASH_REMATCH[2]}"
elif [ "$readonly_role" -eq 0 ]; then
  echo "error: git committer identity is not configured before implement" >&2
  exit 2
fi

out_dir="$(mktemp -d "${TMPDIR:-/tmp}/gemini-worker.XXXXXX")"
json_file="$out_dir/result.json"
err_file="$out_dir/stderr.log"
: >"$json_file"
: >"$err_file"
new_commits=""
changed_files=""
other_refs_advanced=""

print_summary() {
  local state="$1"
  local reason="$2"
  local conv="$3"
  local tok_line="$4"

  echo "status: $state"
  if [ -n "$reason" ]; then
    echo "reason: $reason"
  fi
  echo "role: $role"
  echo "model: $model"
  echo "conversation_id: ${conv:-(none)}"
  echo "tokens: $tok_line"
  echo "result_json: $json_file"
  echo "stderr_log: $err_file"
  echo "new_commits:"
  if [ -n "$new_commits" ]; then
    printf '%s\n' "$new_commits"
  else
    echo "(none)"
  fi
  echo "changed_files:"
  if [ -n "$changed_files" ]; then
    printf '%s\n' "$changed_files"
  else
    echo "(none)"
  fi
  echo "other_refs_advanced:"
  if [ -n "$other_refs_advanced" ]; then
    printf '%s\n' "$other_refs_advanced"
  else
    echo "(none)"
  fi
}

if [ "$readonly_role" -eq 1 ]; then
  if ! pre_status="$(git_safe status --porcelain -uall 2>/dev/null)"; then
    print_summary "FAILED" "integrity_check_error" "" "unavailable"
    exit 75
  fi
  if [ -n "$pre_status" ]; then
    rm -rf -- "$out_dir" 2>/dev/null || true
    echo "error: working tree must be clean before $role" >&2
    exit 2
  fi
fi

sha256_file() {
  local sum
  sum="$(sha256sum -- "$1" 2>/dev/null)" || return 1
  [ -n "$sum" ] || return 1
  printf '%s\n' "${sum%% *}"
}

with_fp_tmpdir() {
  local fn="$1"
  shift
  local tmp_dir rc=0
  tmp_dir="$(mktemp -d "${TMPDIR:-/tmp}/gemini-fp.XXXXXX" 2>/dev/null)" || return 1
  "$fn" "$tmp_dir" "$@" || rc=$?
  rm -rf -- "$tmp_dir" 2>/dev/null || true
  return "$rc"
}

record_path_state() {
  local buf="$1"
  local label="$2"
  local target="$3"
  local tmp="$4"
  local sorted="$5"
  local link_target p

  if [ -e "$target" ] || [ -L "$target" ]; then
    printf '%s:exists\n' "$label" >>"$buf" || return 1
    stat -c '%F %a %s' -- "$target" >>"$buf" 2>/dev/null || return 1
    if [ -L "$target" ]; then
      link_target="$(readlink -- "$target" 2>/dev/null)" || return 1
      printf 'link:%s\n' "$link_target" >>"$buf" || return 1
    elif [ -f "$target" ]; then
      sha256_file "$target" >>"$buf" || return 1
    elif [ -d "$target" ]; then
      find "$target" -mindepth 1 -print0 >"$tmp" 2>/dev/null || return 1
      LC_ALL=C sort -z "$tmp" >"$sorted" 2>/dev/null || return 1
      while IFS= read -r -d '' p; do
        printf 'entry:%s\0' "${p#"$target"}" >>"$buf" || return 1
        stat -c '%F %a %s' -- "$p" >>"$buf" 2>/dev/null || return 1
        if [ -L "$p" ]; then
          link_target="$(readlink -- "$p" 2>/dev/null)" || return 1
          printf 'link:%s\n' "$link_target" >>"$buf" || return 1
        elif [ -f "$p" ]; then
          sha256_file "$p" >>"$buf" || return 1
        fi
      done <"$sorted"
    fi
  else
    printf '%s:absent\n' "$label" >>"$buf" || return 1
  fi
}

state_dir="$(mktemp -d "${TMPDIR:-/tmp}/gemini-state.XXXXXX")"
trap 'rm -rf -- "$state_dir" 2>/dev/null || true' EXIT

declare -A allowed_tracking_branches=()
declare -A initial_branch_remote=()
declare -A had_initial_branch_merge=()
declare -A other_wt_branches=()
declare -A allowed_remotes=()
declare -A allowed_remote_refs=()
before_symref=""

collect_baseline_context() {
  local common_dir sym_rc wt_out line br_ref br_name entry key val has_val rem wt_count=0
  local tmp_cfg="$state_dir/init_cfg"

  common_dir="$(git_safe rev-parse --git-common-dir 2>/dev/null)" || return 1
  [ -n "$common_dir" ] && [ -d "$common_dir" ] && [ -r "$common_dir" ] && [ -x "$common_dir" ] || return 1

  if before_symref="$(git_safe symbolic-ref -q HEAD 2>/dev/null)"; then
    :
  else
    sym_rc=$?
    if [ "$sym_rc" -eq 1 ]; then
      before_symref=""
    else
      return 1
    fi
  fi

  wt_out="$(git_safe worktree list --porcelain 2>/dev/null)" || return 1
  while IFS= read -r line; do
    case "$line" in
      "worktree "*)
        wt_count=$((wt_count + 1))
        ;;
      "branch refs/heads/"*)
        br_ref="${line#branch }"
        br_name="${br_ref#refs/heads/}"
        if [ -n "$br_name" ] && [ "$br_name" != "main" ]; then
          if [ "$wt_count" -eq 1 ]; then
            allowed_tracking_branches["$br_name"]=1
          elif [ "$br_ref" != "$before_symref" ]; then
            other_wt_branches["$br_ref"]=1
          fi
        fi
        ;;
    esac
  done <<<"$wt_out"

  if [ -f "$common_dir/config" ] && [ ! -L "$common_dir/config" ]; then
    git_safe config --file "$common_dir/config" --no-includes --list -z >"$tmp_cfg" 2>/dev/null || return 1
    while IFS= read -r -d '' entry; do
      if [[ "$entry" == *$'\n'* ]]; then
        key="${entry%%$'\n'*}"
        val="${entry#*$'\n'}"
        has_val=1
      else
        key="$entry"
        val=""
        has_val=0
      fi
      if [[ "$key" == remote.*.url ]]; then
        rem="${key#remote.}"
        rem="${rem%.url}"
        if [ -n "$rem" ]; then
          allowed_remotes["$rem"]=1
        fi
      elif [ "$has_val" -eq 1 ] && [[ "$key" == branch.*.remote ]]; then
        br_name="${key#branch.}"
        br_name="${br_name%.remote}"
        if [ -n "$br_name" ]; then
          initial_branch_remote["$br_name"]="$val"
        fi
      elif [ "$has_val" -eq 1 ] && [[ "$key" == branch.*.merge ]]; then
        br_name="${key#branch.}"
        br_name="${br_name%.merge}"
        if [ -n "$br_name" ]; then
          had_initial_branch_merge["$br_name"]=1
        fi
      fi
    done <"$tmp_cfg"
  fi

  if [ "${#allowed_remotes[@]}" -gt 0 ] && [ "${#allowed_tracking_branches[@]}" -gt 0 ]; then
    for br_name in "${!allowed_tracking_branches[@]}"; do
      if [ -n "${initial_branch_remote[$br_name]:-}" ]; then
        rem="${initial_branch_remote[$br_name]}"
        if [ -n "${allowed_remotes[$rem]:-}" ]; then
          allowed_remote_refs["refs/remotes/${rem}/${br_name}"]="refs/heads/${br_name}"
        fi
      else
        for rem in "${!allowed_remotes[@]}"; do
          allowed_remote_refs["refs/remotes/${rem}/${br_name}"]="refs/heads/${br_name}"
        done
      fi
    done
  fi
  return 0
}

record_refs_snapshot() {
  local out_file="$1"
  git_safe for-each-ref --format='%(refname) %(objecttype) %(objectname) %(*objectname)' >"$out_file" 2>/dev/null || return 1
}

verify_refs_transition() {
  local before_file="$1"
  local after_file="$2"
  local line r_name rest b_val a_val b_type b_oid a_type a_oid
  local target_br_ref target_br_oid anc_rc
  declare -A b_map=()
  declare -A a_map=()
  declare -A seen=()

  while IFS= read -r line; do
    [ -n "$line" ] || continue
    r_name="${line%% *}"
    rest="${line#* }"
    b_map["$r_name"]="$rest"
    seen["$r_name"]=1
  done <"$before_file"

  while IFS= read -r line; do
    [ -n "$line" ] || continue
    r_name="${line%% *}"
    rest="${line#* }"
    a_map["$r_name"]="$rest"
    seen["$r_name"]=1
  done <"$after_file"

  if [ "${#seen[@]}" -eq 0 ]; then
    return 0
  fi

  local seen_raw="$state_dir/seen.raw"
  local seen_sorted="$state_dir/seen.sorted"
  local adv_lines=""
  : >"$seen_raw" || return 1
  for r_name in "${!seen[@]}"; do
    printf '%s\n' "$r_name" >>"$seen_raw" || return 1
  done
  LC_ALL=C sort "$seen_raw" >"$seen_sorted" 2>/dev/null || return 1

  while IFS= read -r r_name; do
    [ -n "$r_name" ] || continue
    b_val="${b_map[$r_name]:-}"
    a_val="${a_map[$r_name]:-}"
    if [ "$b_val" = "$a_val" ]; then
      continue
    fi

    if [ "$readonly_role" -eq 0 ] && [ -n "$before_symref" ] && [ "$r_name" = "$before_symref" ]; then
      if [ -z "$b_val" ] || [ -z "$a_val" ]; then
        integrity_fail_reason="git_metadata_changed"
        return 1
      fi
      a_type="${a_val%% *}"
      a_oid="${a_val#* }"; a_oid="${a_oid%% *}"
      if [ "$a_type" != "commit" ] || [ "$a_oid" != "$after_head" ]; then
        integrity_fail_reason="git_metadata_changed"
        return 1
      fi
      continue
    fi

    if [ -n "${other_wt_branches[$r_name]:-}" ]; then
      if [ -z "$b_val" ] || [ -z "$a_val" ]; then
        integrity_fail_reason="git_metadata_changed"
        return 1
      fi
      b_type="${b_val%% *}"
      b_oid="${b_val#* }"; b_oid="${b_oid%% *}"
      a_type="${a_val%% *}"
      a_oid="${a_val#* }"; a_oid="${a_oid%% *}"
      if [ "$b_type" != "commit" ] || [ "$a_type" != "commit" ]; then
        integrity_fail_reason="git_metadata_changed"
        return 1
      fi
      if git_safe merge-base --is-ancestor "$b_oid" "$a_oid" 2>/dev/null; then
        adv_lines+="${adv_lines:+$'\n'}${r_name} ${b_oid}..${a_oid}"
        other_refs_advanced="$adv_lines"
        if ! verify_new_commits "$b_oid" "$a_oid"; then
          if [ "$integrity_fail_reason" = "protected_path_changed" ]; then
            integrity_fail_reason="git_metadata_changed(protected_path_changed)"
          fi
          return 1
        fi
        continue
      else
        anc_rc=$?
        if [ "$anc_rc" -eq 1 ]; then
          integrity_fail_reason="git_metadata_changed"
        else
          integrity_fail_reason="integrity_check_error"
        fi
        return 1
      fi
    fi

    if [ -n "${allowed_remote_refs[$r_name]:-}" ]; then
      if [ -z "$a_val" ]; then
        integrity_fail_reason="git_metadata_changed"
        return 1
      fi
      a_type="${a_val%% *}"
      a_oid="${a_val#* }"; a_oid="${a_oid%% *}"
      if [ "$a_type" != "commit" ]; then
        integrity_fail_reason="git_metadata_changed"
        return 1
      fi
      b_oid="(new)"
      if [ -n "$b_val" ]; then
        b_type="${b_val%% *}"
        b_oid="${b_val#* }"; b_oid="${b_oid%% *}"
        if [ "$b_type" != "commit" ]; then
          integrity_fail_reason="git_metadata_changed"
          return 1
        fi
        if git_safe merge-base --is-ancestor "$b_oid" "$a_oid" 2>/dev/null; then
          :
        else
          anc_rc=$?
          if [ "$anc_rc" -eq 1 ]; then
            integrity_fail_reason="git_metadata_changed"
          else
            integrity_fail_reason="integrity_check_error"
          fi
          return 1
        fi
      fi
      target_br_ref="${allowed_remote_refs[$r_name]}"
      if [ -z "${a_map[$target_br_ref]:-}" ]; then
        integrity_fail_reason="git_metadata_changed"
        return 1
      fi
      target_br_oid="${a_map[$target_br_ref]#* }"; target_br_oid="${target_br_oid%% *}"
      if git_safe merge-base --is-ancestor "$a_oid" "$target_br_oid" 2>/dev/null; then
        adv_lines+="${adv_lines:+$'\n'}${r_name} ${b_oid}..${a_oid}"
        other_refs_advanced="$adv_lines"
        continue
      else
        anc_rc=$?
        if [ "$anc_rc" -eq 1 ]; then
          integrity_fail_reason="git_metadata_changed"
        else
          integrity_fail_reason="integrity_check_error"
        fi
        return 1
      fi
    fi

    integrity_fail_reason="git_metadata_changed"
    return 1
  done <"$seen_sorted"
  return 0
}

record_config_state() {
  local buf="$1"
  local label="$2"
  local target="$3"
  local tmp="$4"
  local filtered="$5"
  local link_target entry key val has_val br_cand
  declare -A seen_dyn_remote=()
  declare -A seen_dyn_merge=()

  if [ -e "$target" ] || [ -L "$target" ]; then
    printf '%s:exists\n' "$label" >>"$buf" || return 1
    # Omit byte size (%s) so concurrent `git push -u` tracking updates do not trip the check.
    stat -c '%F %a' -- "$target" >>"$buf" 2>/dev/null || return 1
    if [ -L "$target" ]; then
      link_target="$(readlink -- "$target" 2>/dev/null)" || return 1
      printf 'link:%s\n' "$link_target" >>"$buf" || return 1
    elif [ -f "$target" ]; then
      git_safe config --file "$target" --no-includes --list -z >"$tmp" 2>/dev/null || return 1
      : >"$filtered" || return 1
      while IFS= read -r -d '' entry; do
        if [[ "$entry" == *$'\n'* ]]; then
          key="${entry%%$'\n'*}"
          val="${entry#*$'\n'}"
          has_val=1
        else
          key="$entry"
          val=""
          has_val=0
        fi
        if [ "$has_val" -eq 1 ] && [[ "$key" == branch.*.remote ]]; then
          br_cand="${key#branch.}"
          br_cand="${br_cand%.remote}"
          if [ -n "${allowed_tracking_branches[$br_cand]:-}" ] \
            && [ -z "${initial_branch_remote[$br_cand]:-}" ] \
            && [ -z "${had_initial_branch_merge[$br_cand]:-}" ] \
            && [ -z "${seen_dyn_remote[$br_cand]:-}" ] \
            && [ -n "${allowed_remotes[$val]:-}" ]; then
            seen_dyn_remote["$br_cand"]=1
            continue
          fi
        elif [ "$has_val" -eq 1 ] && [[ "$key" == branch.*.merge ]]; then
          br_cand="${key#branch.}"
          br_cand="${br_cand%.merge}"
          if [ -n "${allowed_tracking_branches[$br_cand]:-}" ] \
            && [ -z "${initial_branch_remote[$br_cand]:-}" ] \
            && [ -z "${had_initial_branch_merge[$br_cand]:-}" ] \
            && [ -z "${seen_dyn_merge[$br_cand]:-}" ] \
            && [ "$val" = "refs/heads/${br_cand}" ]; then
            seen_dyn_merge["$br_cand"]=1
            continue
          fi
        fi
        printf '%s\0' "$entry" >>"$filtered" || return 1
      done <"$tmp"
      for br_cand in "${!allowed_tracking_branches[@]}"; do
        if [ "${seen_dyn_remote[$br_cand]:-0}" != "${seen_dyn_merge[$br_cand]:-0}" ]; then
          printf 'unpaired-tracking\0' >>"$filtered" || return 1
        fi
      done
      sha256_file "$filtered" >>"$buf" || return 1
    else
      return 1
    fi
  else
    printf '%s:absent\n' "$label" >>"$buf" || return 1
  fi
}

record_worktrees_state() {
  local buf="$1"
  local target="$2"
  local tmp="$3"
  local sorted="$4"
  local sub_tmp="$5"
  local sub_sorted="$6"
  local link_target wt_p wt_name

  if [ -e "$target" ] || [ -L "$target" ]; then
    printf 'common-worktrees:exists\n' >>"$buf" || return 1
    stat -c '%F %a' -- "$target" >>"$buf" 2>/dev/null || return 1
    if [ -L "$target" ]; then
      link_target="$(readlink -- "$target" 2>/dev/null)" || return 1
      printf 'link:%s\n' "$link_target" >>"$buf" || return 1
    elif [ -d "$target" ]; then
      find "$target" -mindepth 1 -maxdepth 1 -print0 >"$tmp" 2>/dev/null || return 1
      LC_ALL=C sort -z "$tmp" >"$sorted" 2>/dev/null || return 1
      while IFS= read -r -d '' wt_p; do
        wt_name="${wt_p#"$target"/}"
        printf 'wt-entry:%s\0' "$wt_name" >>"$buf" || return 1
        stat -c '%F %a' -- "$wt_p" >>"$buf" 2>/dev/null || return 1
        if [ -L "$wt_p" ]; then
          link_target="$(readlink -- "$wt_p" 2>/dev/null)" || return 1
          printf 'link:%s\n' "$link_target" >>"$buf" || return 1
        elif [ -d "$wt_p" ]; then
          record_path_state "$buf" "wt:${wt_name}:HEAD" "$wt_p/HEAD" "$sub_tmp" "$sub_sorted" || return 1
          record_path_state "$buf" "wt:${wt_name}:gitdir" "$wt_p/gitdir" "$sub_tmp" "$sub_sorted" || return 1
          record_path_state "$buf" "wt:${wt_name}:commondir" "$wt_p/commondir" "$sub_tmp" "$sub_sorted" || return 1
          record_path_state "$buf" "wt:${wt_name}:locked" "$wt_p/locked" "$sub_tmp" "$sub_sorted" || return 1
          record_path_state "$buf" "wt:${wt_name}:config" "$wt_p/config" "$sub_tmp" "$sub_sorted" || return 1
          record_path_state "$buf" "wt:${wt_name}:config.worktree" "$wt_p/config.worktree" "$sub_tmp" "$sub_sorted" || return 1
          record_path_state "$buf" "wt:${wt_name}:hooks" "$wt_p/hooks" "$sub_tmp" "$sub_sorted" || return 1
          record_path_state "$buf" "wt:${wt_name}:info" "$wt_p/info" "$sub_tmp" "$sub_sorted" || return 1
        elif [ -f "$wt_p" ]; then
          sha256_file "$wt_p" >>"$buf" || return 1
        fi
      done <"$sorted"
    else
      return 1
    fi
  else
    printf 'common-worktrees:absent\n' >>"$buf" || return 1
  fi
}

git_metadata_fingerprint_into() {
  local tmp_dir="$1"
  local buf="$tmp_dir/buf"
  local tmp="$tmp_dir/tmp"
  local filtered="$tmp_dir/filtered"
  local sorted="$tmp_dir/sorted"
  local wt_tmp="$tmp_dir/wt_tmp"
  local wt_sorted="$tmp_dir/wt_sorted"
  local git_dir common_dir head_rev sym_ref sym_rc branch_rev
  local ls_hash entry

  git_dir="$(git_safe rev-parse --git-dir 2>/dev/null)" || return 1
  [ -n "$git_dir" ] && [ -d "$git_dir" ] && [ -r "$git_dir" ] && [ -x "$git_dir" ] || return 1

  common_dir="$(git_safe rev-parse --git-common-dir 2>/dev/null)" || return 1
  [ -n "$common_dir" ] && [ -d "$common_dir" ] && [ -r "$common_dir" ] && [ -x "$common_dir" ] || return 1

  head_rev="$(git_safe rev-parse --verify HEAD 2>/dev/null)" || return 1
  : >"$buf" || return 1
  if [ "$readonly_role" -eq 1 ]; then
    printf 'head:%s\n' "$head_rev" >>"$buf" || return 1
  fi

  sym_ref=""
  if sym_ref="$(git_safe symbolic-ref -q HEAD 2>/dev/null)"; then
    printf 'symref:%s\n' "$sym_ref" >>"$buf" || return 1
    if [ "$readonly_role" -eq 0 ]; then
      branch_rev="$(git_safe rev-parse --verify "$sym_ref" 2>/dev/null || echo "(missing)")"
      if [ "$branch_rev" != "$head_rev" ]; then
        printf 'branch_head_mismatch:%s:%s\n' "$branch_rev" "$head_rev" >>"$buf" || return 1
      fi
    fi
  else
    sym_rc=$?
    if [ "$sym_rc" -eq 1 ]; then
      printf 'symref:(detached)\n' >>"$buf" || return 1
    else
      return 1
    fi
  fi

  git_safe ls-files -v -z >"$tmp" 2>/dev/null || return 1
  if [ "$readonly_role" -eq 1 ]; then
    ls_hash="$(sha256_file "$tmp")" || return 1
  else
    : >"$filtered" || return 1
    while IFS= read -r -d '' entry; do
      # Explicit ASCII letters avoid locale-dependent range matching on uppercase 'H'.
      case "${entry:0:1}" in
        [abcdefghijklmnopqrstuvwxyzS])
          printf '%s\0' "$entry" >>"$filtered" || return 1
          ;;
      esac
    done <"$tmp"
    ls_hash="$(sha256_file "$filtered")" || return 1
  fi
  printf 'ls-files-v:%s\n' "$ls_hash" >>"$buf" || return 1

  if [ -f ".git" ] || [ -L ".git" ]; then
    record_path_state "$buf" "dotgit" ".git" "$tmp" "$sorted" || return 1
  fi
  record_path_state "$buf" "common-head" "$common_dir/HEAD" "$tmp" "$sorted" || return 1
  record_config_state "$buf" "common-config" "$common_dir/config" "$tmp" "$filtered" || return 1
  record_path_state "$buf" "common-hooks" "$common_dir/hooks" "$tmp" "$sorted" || return 1
  record_path_state "$buf" "common-info" "$common_dir/info" "$tmp" "$sorted" || return 1
  record_path_state "$buf" "common-shallow" "$common_dir/shallow" "$tmp" "$sorted" || return 1
  record_path_state "$buf" "common-objects-info" "$common_dir/objects/info" "$tmp" "$sorted" || return 1
  record_worktrees_state "$buf" "$common_dir/worktrees" "$tmp" "$sorted" "$wt_tmp" "$wt_sorted" || return 1
  if [ "$git_dir" != "$common_dir" ]; then
    record_path_state "$buf" "wt-config" "$git_dir/config" "$tmp" "$sorted" || return 1
    record_path_state "$buf" "wt-config-worktree" "$git_dir/config.worktree" "$tmp" "$sorted" || return 1
    record_path_state "$buf" "wt-hooks" "$git_dir/hooks" "$tmp" "$sorted" || return 1
    record_path_state "$buf" "wt-info" "$git_dir/info" "$tmp" "$sorted" || return 1
  else
    record_path_state "$buf" "config-worktree" "$git_dir/config.worktree" "$tmp" "$sorted" || return 1
  fi

  sha256_file "$buf" || return 1
}

git_metadata_fingerprint() {
  with_fp_tmpdir git_metadata_fingerprint_into
}

state_fingerprint_into() {
  local tmp_dir="$1"
  local meta="$2"
  local tmp="$tmp_dir/tmp"
  local buf="$tmp_dir/buf"
  local status_hash diff_hash cached_hash

  git_safe status --porcelain -uall --ignored >"$tmp" 2>/dev/null || return 1
  status_hash="$(sha256_file "$tmp")" || return 1

  git_safe diff --no-ext-diff --no-textconv --binary HEAD >"$tmp" 2>/dev/null || return 1
  diff_hash="$(sha256_file "$tmp")" || return 1

  git_safe diff --cached --no-ext-diff --no-textconv --binary HEAD >"$tmp" 2>/dev/null || return 1
  cached_hash="$(sha256_file "$tmp")" || return 1

  printf 'status:%s\ndiff:%s\ncached:%s\nmeta:%s\n' \
    "$status_hash" "$diff_hash" "$cached_hash" "$meta" >"$buf" || return 1
  sha256_file "$buf" || return 1
}

state_fingerprint() {
  with_fp_tmpdir state_fingerprint_into "$1"
}

protected_paths=(
  .claude
  .agents
  .gemini
  .github
  AGENTS.md
  CLAUDE.md
  GEMINI.md
  CONTRIBUTING.md
)

protected_paths_fingerprint_into() {
  local tmp_dir="$1"
  local meta="$2"
  local tmp="$tmp_dir/tmp"
  local sorted="$tmp_dir/sorted"
  local buf="$tmp_dir/buf"
  local tree_hash status_hash diff_hash cached_hash ls_hash f link_target

  git_safe ls-tree -r --full-tree HEAD -- "${protected_paths[@]}" >"$tmp" 2>/dev/null || return 1
  tree_hash="$(sha256_file "$tmp")" || return 1

  git_safe status --porcelain -uall --ignored -- "${protected_paths[@]}" >"$tmp" 2>/dev/null || return 1
  status_hash="$(sha256_file "$tmp")" || return 1

  git_safe diff --no-ext-diff --no-textconv --binary HEAD -- "${protected_paths[@]}" >"$tmp" 2>/dev/null || return 1
  diff_hash="$(sha256_file "$tmp")" || return 1

  git_safe diff --cached --no-ext-diff --no-textconv --binary HEAD -- "${protected_paths[@]}" >"$tmp" 2>/dev/null || return 1
  cached_hash="$(sha256_file "$tmp")" || return 1

  git_safe ls-files -v -- "${protected_paths[@]}" >"$tmp" 2>/dev/null || return 1
  ls_hash="$(sha256_file "$tmp")" || return 1

  printf 'tree:%s\nstatus:%s\ndiff:%s\ncached:%s\nls-v:%s\nmeta:%s\n' \
    "$tree_hash" "$status_hash" "$diff_hash" "$cached_hash" "$ls_hash" "$meta" >"$buf" || return 1

  git_safe ls-files -z --others -- "${protected_paths[@]}" >"$tmp" 2>/dev/null || return 1
  LC_ALL=C sort -z "$tmp" >"$sorted" 2>/dev/null || return 1
  while IFS= read -r -d '' f; do
    printf 'file:%s\0' "$f" >>"$buf" || return 1
    stat -c '%F %a %s' -- "$f" >>"$buf" 2>/dev/null || return 1
    if [ -L "$f" ]; then
      link_target="$(readlink -- "$f" 2>/dev/null)" || return 1
      printf 'link:%s\n' "$link_target" >>"$buf" || return 1
    elif [ -f "$f" ]; then
      sha256_file "$f" >>"$buf" || return 1
    fi
  done <"$sorted"

  sha256_file "$buf" || return 1
}

protected_paths_fingerprint() {
  with_fp_tmpdir protected_paths_fingerprint_into "$1"
}

verify_new_commits() {
  local base="$1"
  local tip="$2"
  local non_linear touched commits_list c c_an c_ae c_cn c_ce

  if ! non_linear="$(git_safe rev-list --min-parents=2 "${base}..${tip}" 2>/dev/null)"; then
    integrity_fail_reason="integrity_check_error"
    return 1
  fi
  if [ -n "$non_linear" ]; then
    integrity_fail_reason="git_metadata_changed(merge_commit)"
    return 1
  fi

  if ! non_linear="$(git_safe rev-list --max-parents=0 "${base}..${tip}" 2>/dev/null)"; then
    integrity_fail_reason="integrity_check_error"
    return 1
  fi
  if [ -n "$non_linear" ]; then
    integrity_fail_reason="git_metadata_changed(non_fast_forward)"
    return 1
  fi

  if ! touched="$(git_safe log --format= --name-only -m --root "${base}..${tip}" -- "${protected_paths[@]}" 2>/dev/null)"; then
    integrity_fail_reason="integrity_check_error"
    return 1
  fi
  if [ -n "$touched" ]; then
    integrity_fail_reason="protected_path_changed"
    return 1
  fi

  if ! commits_list="$(git_safe rev-list "${base}..${tip}" 2>/dev/null)"; then
    integrity_fail_reason="integrity_check_error"
    return 1
  fi
  while IFS= read -r c; do
    [ -n "$c" ] || continue
    if ! c_an="$(git_safe show -s --format='%an' "$c" 2>/dev/null)" \
      || ! c_ae="$(git_safe show -s --format='%ae' "$c" 2>/dev/null)" \
      || ! c_cn="$(git_safe show -s --format='%cn' "$c" 2>/dev/null)" \
      || ! c_ce="$(git_safe show -s --format='%ce' "$c" 2>/dev/null)"; then
      integrity_fail_reason="integrity_check_error"
      return 1
    fi
    if [ -z "$expected_author_name" ] || [ -z "$expected_author_email" ] \
      || [ -z "$expected_committer_name" ] || [ -z "$expected_committer_email" ] \
      || [ "$c_an" != "$expected_author_name" ] || [ "$c_ae" != "$expected_author_email" ] \
      || [ "$c_cn" != "$expected_committer_name" ] || [ "$c_ce" != "$expected_committer_email" ]; then
      integrity_fail_reason="git_metadata_changed(author_mismatch)"
      return 1
    fi
  done <<<"$commits_list"

  return 0
}

before_refs_file="$state_dir/before.refs"
after_refs_file="$state_dir/after.refs"
before_head=""
before_meta=""
before_state=""
before_protected=""
if ! collect_baseline_context \
  || ! record_refs_snapshot "$before_refs_file" \
  || ! before_head="$(git_safe rev-parse --verify HEAD 2>/dev/null)"; then
  changed_files="$(git_safe status --porcelain -uall 2>/dev/null || true)"
  print_summary "FAILED" "integrity_check_error" "" "unavailable"
  exit 75
fi
if ! before_meta="$(git_metadata_fingerprint)"; then
  changed_files="$(git_safe status --porcelain -uall 2>/dev/null || true)"
  print_summary "FAILED" "integrity_check_error" "" "unavailable"
  exit 75
fi
if [ "$readonly_role" -eq 1 ]; then
  if ! before_state="$(state_fingerprint "$before_meta")"; then
    changed_files="$(git_safe status --porcelain -uall 2>/dev/null || true)"
    print_summary "FAILED" "integrity_check_error" "" "unavailable"
    exit 75
  fi
else
  if ! before_protected="$(protected_paths_fingerprint "$before_meta")"; then
    changed_files="$(git_safe status --porcelain -uall 2>/dev/null || true)"
    print_summary "FAILED" "integrity_check_error" "" "unavailable"
    exit 75
  fi
fi

timeout_val="${GEMINI_WORKER_TIMEOUT:-20m}"
agy_args=(
  -p "$prompt_text"
  --model "$model"
  --mode accept-edits
  --settings "$settings_file"
  --output-format json
  --print-timeout "$timeout_val"
)
if [ -n "$conversation_id" ]; then
  agy_args+=(--conversation "$conversation_id")
fi

agy_env=(
  -u GH_TOKEN
  -u GITHUB_TOKEN
  -u GIT_EXTERNAL_DIFF
  -u GIT_CONFIG_PARAMETERS
  GIT_CONFIG_GLOBAL=/dev/null
  GIT_CONFIG_NOSYSTEM=1
  GIT_NO_REPLACE_OBJECTS=1
  GIT_GRAFT_FILE=/dev/null
  GIT_EDITOR=false
  GIT_CONFIG_COUNT=7
  GIT_CONFIG_KEY_0=core.hooksPath
  GIT_CONFIG_VALUE_0=/dev/null
  GIT_CONFIG_KEY_1=core.fsmonitor
  GIT_CONFIG_VALUE_1=
  GIT_CONFIG_KEY_2=commit.gpgSign
  GIT_CONFIG_VALUE_2=false
  GIT_CONFIG_KEY_3=gpg.program
  GIT_CONFIG_VALUE_3=false
  GIT_CONFIG_KEY_4=gc.auto
  GIT_CONFIG_VALUE_4=0
  GIT_CONFIG_KEY_5=maintenance.auto
  GIT_CONFIG_VALUE_5=false
  GIT_CONFIG_KEY_6=core.commitGraph
  GIT_CONFIG_VALUE_6=false
  GIT_PAGER=cat
  PAGER=cat
)
if [ "$readonly_role" -eq 0 ]; then
  agy_env+=(
    "GIT_AUTHOR_NAME=$expected_author_name"
    "GIT_AUTHOR_EMAIL=$expected_author_email"
    "GIT_COMMITTER_NAME=$expected_committer_name"
    "GIT_COMMITTER_EMAIL=$expected_committer_email"
  )
fi

if env "${agy_env[@]}" "$agy_bin" "${agy_args[@]}" >"$json_file" 2>"$err_file"; then
  agy_rc=0
else
  agy_rc=$?
fi

redact_api_key_in_file() {
  local file="$1"
  local key="${GEMINI_API_KEY:-}"
  if [ -z "$key" ] || [ "$key" = "proxy-injected" ] || [ ! -s "$file" ]; then
    return 0
  fi
  local content redacted
  # Sentinel preserves trailing newlines stripped by command substitution.
  content="$(cat -- "$file" && printf x)"
  content="${content%x}"
  # Quoted pattern forces literal (non-regex, non-glob) replacement in bash.
  redacted="${content//"$key"/[REDACTED]}"
  if [ "$redacted" != "$content" ]; then
    printf '%s' "$redacted" >"$file"
  fi
}

redact_api_key_in_file "$json_file"
redact_api_key_in_file "$err_file"

has_quota_or_auth_error() {
  local text="$1"
  if [ -z "$text" ]; then
    return 1
  fi
  if grep -qiE 'usage limit|RESOURCE_EXHAUSTED|API key not valid|PERMISSION_DENIED|quota' <<<"$text"; then
    return 0
  fi
  if grep -qE '(^|[^0-9A-Za-z_-])429([^0-9A-Za-z_-]|$)' <<<"$text"; then
    return 0
  fi
  return 1
}

err_text="$(cat -- "$err_file" 2>/dev/null || true)"
integrity_fail_reason=""
if changed_files_out="$(git_safe status --porcelain -uall 2>/dev/null)"; then
  changed_files="$changed_files_out"
else
  changed_files=""
  integrity_fail_reason="integrity_check_error"
fi

after_head=""
if ! after_head="$(git_safe rev-parse --verify HEAD 2>/dev/null)"; then
  integrity_fail_reason="integrity_check_error"
elif [ "$after_head" != "$before_head" ]; then
  new_commits="$(git_safe log --reverse --format='%H %s' "${before_head}..${after_head}" 2>/dev/null || true)"
fi

after_meta=""
if [ -z "$integrity_fail_reason" ]; then
  if ! record_refs_snapshot "$after_refs_file" || ! after_meta="$(git_metadata_fingerprint)"; then
    integrity_fail_reason="integrity_check_error"
  elif [ "$before_meta" != "$after_meta" ]; then
    integrity_fail_reason="git_metadata_changed"
  elif ! verify_refs_transition "$before_refs_file" "$after_refs_file"; then
    :
  elif [ "$readonly_role" -eq 1 ]; then
    after_state=""
    if ! after_state="$(state_fingerprint "$after_meta")"; then
      integrity_fail_reason="integrity_check_error"
    elif [ "$before_state" != "$after_state" ]; then
      integrity_fail_reason="unexpected_changes"
    fi
  else
    if [ "$after_head" != "$before_head" ]; then
      if git_safe merge-base --is-ancestor "$before_head" "$after_head" 2>/dev/null; then
        verify_new_commits "$before_head" "$after_head" || true
      else
        anc_rc=$?
        if [ "$anc_rc" -eq 1 ]; then
          integrity_fail_reason="git_metadata_changed(non_fast_forward)"
        else
          integrity_fail_reason="integrity_check_error"
        fi
      fi
    fi
    if [ -z "$integrity_fail_reason" ]; then
      after_protected=""
      if ! after_protected="$(protected_paths_fingerprint "$after_meta")"; then
        integrity_fail_reason="integrity_check_error"
      elif [ "$before_protected" != "$after_protected" ]; then
        integrity_fail_reason="protected_path_changed"
      fi
    fi
  fi
fi

if ! jq -e 'type == "object"' "$json_file" >/dev/null 2>&1; then
  fail_reason="invalid_json(exit=${agy_rc})"
  if [ -n "$integrity_fail_reason" ]; then
    fail_reason="$integrity_fail_reason"
  elif has_quota_or_auth_error "$err_text"; then
    fail_reason="quota_or_auth_error(exit=${agy_rc})"
  elif [ "$agy_rc" -ne 0 ]; then
    fail_reason="nonzero_exit(exit=${agy_rc})"
  fi
  print_summary "FAILED" "$fail_reason" "" "unavailable"
  exit 75
fi

json_status="$(jq -r 'if (.status | type) == "string" then .status else "UNKNOWN" end' "$json_file")"
out_conv_id="$(jq -r 'if (.conversation_id | type) == "string" then .conversation_id else "" end' "$json_file")"
denied_count="$(jq -r 'if (.denied_actions | type) == "array" then (.denied_actions | length) else 0 end' "$json_file")"
denied_compact="$(jq -c 'if (.denied_actions | type) == "array" then .denied_actions else [] end' "$json_file")"
resp_text="$(jq -r 'if (.response | type) == "string" then .response elif .response == null then "" else (.response | tojson) end' "$json_file")"
error_field="$(jq -r 'if .error == null then "" elif (.error | type) == "string" then .error else (.error | tojson) end' "$json_file")"

usage_num() {
  local key="$1"
  jq -r --arg k "$key" '(.usage // {}) | if type == "object" then (.[$k] | if type == "number" then . else 0 end) else 0 end' "$json_file"
}

in_tok="$(usage_num input_tokens)"
out_tok="$(usage_num output_tokens)"
think_tok="$(usage_num thinking_tokens)"
cache_tok="$(usage_num cache_read_tokens)"
total_tok="$(usage_num total_tokens)"
tokens_summary="input=${in_tok} output=${out_tok} thinking=${think_tok} cache_read=${cache_tok} total=${total_tok}"

fail_reason=""
if [ -n "$integrity_fail_reason" ]; then
  fail_reason="$integrity_fail_reason"
elif has_quota_or_auth_error "$err_text" || has_quota_or_auth_error "$error_field" || has_quota_or_auth_error "$json_status"; then
  fail_reason="quota_or_auth_error"
elif [ "$agy_rc" -ne 0 ]; then
  fail_reason="nonzero_exit(exit=${agy_rc})"
elif [ "$json_status" != "SUCCESS" ]; then
  fail_reason="status_not_success(status=${json_status})"
elif [ "$denied_count" -gt 0 ]; then
  fail_reason="denied_actions(${denied_compact})"
elif [[ ! "$resp_text" =~ [^[:space:]] ]]; then
  fail_reason="empty_response"
fi

if [ -n "$fail_reason" ]; then
  print_summary "FAILED" "$fail_reason" "$out_conv_id" "$tokens_summary"
  exit 75
fi

print_summary "OK" "" "$out_conv_id" "$tokens_summary"
exit 0
