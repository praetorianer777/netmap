#!/usr/bin/env bash
# Sourced by the other hooks.
ISSUE_RE='NETMAP-[0-9]+'

# Agents may work in their own git worktrees, so the branch is read from the
# checkout the tool call runs in (HOOK_DIR), not from the project root.
HOOK_DIR=
branch() { git -C "${HOOK_DIR:-${CLAUDE_PROJECT_DIR:-.}}" symbolic-ref --short HEAD 2>/dev/null; }

# dir_for_bash sets HOOK_DIR from a Bash hook's input: a leading
# "cd <dir> &&" in the command wins over the session's working directory.
dir_for_bash() {
  local cwd cmd
  cwd=$(jq -r '.cwd // empty' <<<"$1")
  cmd=$(jq -r '.tool_input.command // empty' <<<"$1")
  if [[ $cmd =~ ^[[:space:]]*cd[[:space:]]+([^[:space:];&|]+) ]]; then
    local d=${BASH_REMATCH[1]}
    [[ $d == /* ]] || d="$cwd/$d"
    [[ -d $d ]] && cwd=$d
  fi
  HOOK_DIR=$cwd
}

# dir_for_file sets HOOK_DIR to the nearest existing directory of path.
dir_for_file() {
  local d
  d=$(dirname -- "$1")
  while [[ -n $d && ! -d $d ]]; do d=$(dirname -- "$d"); done
  HOOK_DIR=$d
}
issue_key() { branch | grep -oE "^$ISSUE_RE" || true; }

deny() {
  jq -n --arg r "$1" --arg e "${2:-PreToolUse}" \
    '{hookSpecificOutput:{hookEventName:$e,permissionDecision:"deny",permissionDecisionReason:$r}}'
  exit 0
}
ask() {
  jq -n --arg r "$1" \
    '{hookSpecificOutput:{hookEventName:"PreToolUse",permissionDecision:"ask",permissionDecisionReason:$r}}'
  exit 0
}
context() {
  jq -n --arg c "$1" --arg e "$2" '{hookSpecificOutput:{hookEventName:$e,additionalContext:$c}}'
  exit 0
}
