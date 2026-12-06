#!/usr/bin/env bash
set -euo pipefail

git_safe() {
  # Ignore global/system config, replace refs, hooks, and fsmonitor during checks.
  GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_NO_REPLACE_OBJECTS=1 \
    git -c core.hooksPath=/dev/null -c core.fsmonitor= "$@"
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

out_dir="$(mktemp -d "${TMPDIR:-/tmp}/gemini-worker.XXXXXX")"
json_file="$out_dir/result.json"
err_file="$out_dir/stderr.log"
: >"$json_file"
: >"$err_file"
changed_files=""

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
  echo "changed_files:"
  if [ -n "$changed_files" ]; then
    printf '%s\n' "$changed_files"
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

git_metadata_fingerprint_into() {
  local tmp_dir="$1"
  local buf="$tmp_dir/buf"
  local tmp="$tmp_dir/tmp"
  local sorted="$tmp_dir/sorted"
  local git_dir common_dir head_rev sym_ref sym_rc refs_hash ls_hash

  git_dir="$(git_safe rev-parse --git-dir 2>/dev/null)" || return 1
  [ -n "$git_dir" ] && [ -d "$git_dir" ] && [ -r "$git_dir" ] && [ -x "$git_dir" ] || return 1

  common_dir="$(git_safe rev-parse --git-common-dir 2>/dev/null)" || return 1
  [ -n "$common_dir" ] && [ -d "$common_dir" ] && [ -r "$common_dir" ] && [ -x "$common_dir" ] || return 1

  head_rev="$(git_safe rev-parse --verify HEAD 2>/dev/null)" || return 1
  printf 'head:%s\n' "$head_rev" >"$buf" || return 1

  if sym_ref="$(git_safe symbolic-ref -q HEAD 2>/dev/null)"; then
    printf 'symref:%s\n' "$sym_ref" >>"$buf" || return 1
  else
    sym_rc=$?
    if [ "$sym_rc" -eq 1 ]; then
      printf 'symref:(detached)\n' >>"$buf" || return 1
    else
      return 1
    fi
  fi

  git_safe for-each-ref >"$tmp" 2>/dev/null || return 1
  refs_hash="$(sha256_file "$tmp")" || return 1
  printf 'refs:%s\n' "$refs_hash" >>"$buf" || return 1

  git_safe ls-files -v >"$tmp" 2>/dev/null || return 1
  ls_hash="$(sha256_file "$tmp")" || return 1
  printf 'ls-files-v:%s\n' "$ls_hash" >>"$buf" || return 1

  if [ -f ".git" ] || [ -L ".git" ]; then
    record_path_state "$buf" "dotgit" ".git" "$tmp" "$sorted" || return 1
  fi
  record_path_state "$buf" "common-config" "$common_dir/config" "$tmp" "$sorted" || return 1
  record_path_state "$buf" "common-hooks" "$common_dir/hooks" "$tmp" "$sorted" || return 1
  if [ "$git_dir" != "$common_dir" ]; then
    record_path_state "$buf" "wt-config" "$git_dir/config" "$tmp" "$sorted" || return 1
    record_path_state "$buf" "wt-config-worktree" "$git_dir/config.worktree" "$tmp" "$sorted" || return 1
    record_path_state "$buf" "wt-hooks" "$git_dir/hooks" "$tmp" "$sorted" || return 1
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
  local status_hash diff_hash cached_hash ls_hash f link_target

  git_safe status --porcelain -uall --ignored -- "${protected_paths[@]}" >"$tmp" 2>/dev/null || return 1
  status_hash="$(sha256_file "$tmp")" || return 1

  git_safe diff --no-ext-diff --no-textconv --binary HEAD -- "${protected_paths[@]}" >"$tmp" 2>/dev/null || return 1
  diff_hash="$(sha256_file "$tmp")" || return 1

  git_safe diff --cached --no-ext-diff --no-textconv --binary HEAD -- "${protected_paths[@]}" >"$tmp" 2>/dev/null || return 1
  cached_hash="$(sha256_file "$tmp")" || return 1

  git_safe ls-files -v -- "${protected_paths[@]}" >"$tmp" 2>/dev/null || return 1
  ls_hash="$(sha256_file "$tmp")" || return 1

  printf 'status:%s\ndiff:%s\ncached:%s\nls-v:%s\nmeta:%s\n' \
    "$status_hash" "$diff_hash" "$cached_hash" "$ls_hash" "$meta" >"$buf" || return 1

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

before_meta=""
before_state=""
before_protected=""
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

if env -u GH_TOKEN -u GITHUB_TOKEN -u GIT_EXTERNAL_DIFF \
  GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_PAGER=cat PAGER=cat \
  "$agy_bin" "${agy_args[@]}" >"$json_file" 2>"$err_file"; then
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

after_meta=""
if [ -z "$integrity_fail_reason" ]; then
  if ! after_meta="$(git_metadata_fingerprint)"; then
    integrity_fail_reason="integrity_check_error"
  elif [ "$before_meta" != "$after_meta" ]; then
    integrity_fail_reason="git_metadata_changed"
  elif [ "$readonly_role" -eq 1 ]; then
    after_state=""
    if ! after_state="$(state_fingerprint "$after_meta")"; then
      integrity_fail_reason="integrity_check_error"
    elif [ "$before_state" != "$after_state" ]; then
      integrity_fail_reason="unexpected_changes"
    fi
  else
    after_protected=""
    if ! after_protected="$(protected_paths_fingerprint "$after_meta")"; then
      integrity_fail_reason="integrity_check_error"
    elif [ "$before_protected" != "$after_protected" ]; then
      integrity_fail_reason="protected_path_changed"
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
