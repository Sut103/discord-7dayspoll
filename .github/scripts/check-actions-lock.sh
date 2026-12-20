#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

max_bytes=1048576
name_re='[A-Za-z0-9_.-]+'
key_re="^($name_re)/($name_re)((/$name_re)*)@([A-Za-z0-9_./+-]+)$"
workflow_re='^\.github/workflows/[A-Za-z0-9._/-]+\.ya?ml$'
version_re='^v[0-9]+(\.[0-9]+)*$'
ref_re='^[A-Za-z0-9_./+-]+$'
commit_re='^(sha1-[0-9a-f]{40}|sha256-[0-9a-f]{64})$'
id_re='^[1-9][0-9]{0,15}$'
single_quoted_re="^'([^'\"]*)'$"
double_quoted_re='^"([^"'"'"'\\]*)"$'
plain_re='^[^"'"'"'[:space:]]+$'

usage() {
  echo "usage: $0 <before-lock> <after-lock>" >&2
  exit 2
}

scalar() {
  if [[ $1 =~ $single_quoted_re ]] || [[ $1 =~ $double_quoted_re ]]; then
    value=${BASH_REMATCH[1]}
  elif [[ $1 =~ $plain_re ]]; then
    value=$1
  else
    return 1
  fi
}

dependency_key() {
  scalar "$1" || return 1
  [[ $value =~ $key_re ]] && [[ $value != *..* ]] || return 1
  local owner=${BASH_REMATCH[1]} repo=${BASH_REMATCH[2]}
  action="${owner,,}/${repo,,}"
  value="$action${BASH_REMATCH[3]}@${BASH_REMATCH[5]}"
}

# Prints "<key> <owner/repo> <commit> <owner_id> <repo_id>" per dependency, or fails.
parse() {
  local file=$1 line rest indent level unit=0 section='' top='' entry='' field in_uses=0 workflow_open=0
  local value action key
  local -A seen_top=() workflows=() deps=() fields=() owner=() commit=() owner_id=() repo_id=()
  local -a referenced=()

  [ -f "$file" ] && [ ! -L "$file" ] || return 1
  [ "$(wc -c < "$file")" -le "$max_bytes" ] || return 1
  [ -z "$(tr -d '\n -~' < "$file" | head -c 1)" ] || return 1

  while IFS= read -r line || [ -n "$line" ]; do
    [ -n "$line" ] || continue
    [[ $line == '#'* ]] && continue
    [[ $line =~ ^(\ *)(.*)$ ]]
    indent=${#BASH_REMATCH[1]}
    rest=${BASH_REMATCH[2]}
    if [ "$indent" -eq 0 ]; then
      level=0
    else
      [ "$unit" -gt 0 ] || unit=$indent
      [ $((indent % unit)) -eq 0 ] || return 1
      level=$((indent / unit))
    fi

    case $level in
      0)
        [[ $rest =~ ^(version|workflows|dependencies):(\ (.*))?$ ]] || return 1
        top=${BASH_REMATCH[1]}
        [ -z "${seen_top[$top]-}" ] || return 1
        seen_top[$top]=1
        section=''
        entry=''
        case $top:${BASH_REMATCH[3]} in
          version:*) scalar "${BASH_REMATCH[3]}" && [[ $value =~ $version_re ]] || return 1 ;;
          workflows: | dependencies:) section=$top ;;
          'workflows:{}' | 'dependencies:{}') ;;
          *) return 1 ;;
        esac
        ;;
      1)
        if [ "$section" = workflows ] && [[ $rest =~ ^(.+):(\ \[\])?$ ]]; then
          workflow_open=1
          [ -z "${BASH_REMATCH[2]}" ] || workflow_open=0
          scalar "${BASH_REMATCH[1]}" && [[ $value =~ $workflow_re ]] && [[ $value != *..* ]] || return 1
          [ -z "${workflows[$value]-}" ] || return 1
          workflows[$value]=1
        elif [ "$section" = dependencies ] && [[ $rest =~ ^(.+):$ ]]; then
          dependency_key "${BASH_REMATCH[1]}" || return 1
          [ -z "${deps[$value]-}" ] || return 1
          entry=$value
          deps[$entry]=1
          owner[$entry]=$action
          in_uses=0
        else
          return 1
        fi
        ;;
      2)
        if [ "$section" = workflows ] && [ "$workflow_open" -eq 1 ] && [[ $rest =~ ^-\ (.+)$ ]]; then
          dependency_key "${BASH_REMATCH[1]}" || return 1
          referenced+=("$value")
        elif [ "$section" = dependencies ] && [ -n "$entry" ] && [[ $rest =~ ^(ref|commit|owner_id|repo_id|uses):(\ (.+))?$ ]]; then
          field=${BASH_REMATCH[1]}
          [ -z "${fields[$entry/$field]-}" ] || return 1
          fields[$entry/$field]=1
          in_uses=0
          case $field:${BASH_REMATCH[2]:+set} in
            uses:) in_uses=1 ;;
            ref:set) scalar "${BASH_REMATCH[3]}" && [[ $value =~ $ref_re ]] && [[ $value != *..* ]] || return 1 ;;
            commit:set) scalar "${BASH_REMATCH[3]}" && [[ $value =~ $commit_re ]] || return 1; commit[$entry]=$value ;;
            owner_id:set) scalar "${BASH_REMATCH[3]}" && [[ $value =~ $id_re ]] || return 1; owner_id[$entry]=$value ;;
            repo_id:set) scalar "${BASH_REMATCH[3]}" && [[ $value =~ $id_re ]] || return 1; repo_id[$entry]=$value ;;
            *) return 1 ;;
          esac
        else
          return 1
        fi
        ;;
      3)
        [ "$section" = dependencies ] && [ "$in_uses" -eq 1 ] && [[ $rest =~ ^-\ (.+)$ ]] || return 1
        dependency_key "${BASH_REMATCH[1]}" || return 1
        referenced+=("$value")
        ;;
      *)
        return 1
        ;;
    esac
  done < "$file"

  [ -n "${seen_top[version]-}" ] && [ -n "${seen_top[dependencies]-}" ] || return 1
  for key in "${referenced[@]}"; do
    [ -n "${deps[$key]-}" ] || return 1
  done
  for key in "${!deps[@]}"; do
    [ -n "${commit[$key]-}" ] && [ -n "${owner_id[$key]-}" ] && [ -n "${repo_id[$key]-}" ] || return 1
    printf '%s %s %s %s %s\n' "$key" "${owner[$key]}" "${commit[$key]}" "${owner_id[$key]}" "${repo_id[$key]}"
  done
}

compare() {
  local before after key action commit oid rid identity_changed=0 action_added=0 commit_changed=0
  local -A identity=() known=() before_commit=()

  before=$(parse "$1") && after=$(parse "$2") || {
    echo unverifiable
    return
  }

  while read -r key action commit oid rid; do
    [ -n "$key" ] || continue
    known[$action]=1
    before_commit[$key]=$commit
    if [ -n "${identity[$action]-}" ] && [ "${identity[$action]}" != "$oid $rid" ]; then
      identity_changed=1
    fi
    identity[$action]="$oid $rid"
  done <<< "$before"

  while read -r key action commit oid rid; do
    [ -n "$key" ] || continue
    [ -n "${known[$action]-}" ] || action_added=1
    if [ -n "${identity[$action]-}" ] && [ "${identity[$action]}" != "$oid $rid" ]; then
      identity_changed=1
    fi
    identity[$action]="$oid $rid"
    if [ -n "${before_commit[$key]-}" ] && [ "${before_commit[$key]}" != "$commit" ]; then
      commit_changed=1
    fi
  done <<< "$after"

  [ "$identity_changed" -eq 0 ] || echo identity_changed
  [ "$action_added" -eq 0 ] || echo action_added
  [ "$commit_changed" -eq 0 ] || echo commit_changed
  [ $((identity_changed + action_added + commit_changed)) -gt 0 ] || echo ok
}

[ "$#" -eq 2 ] || usage
compare "$1" "$2"
