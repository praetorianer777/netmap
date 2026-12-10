#!/usr/bin/env bash
# Sourced by the other hooks.
ISSUE_RE='NETMAP-[0-9]+'

branch() { git -C "${CLAUDE_PROJECT_DIR:-.}" symbolic-ref --short HEAD 2>/dev/null; }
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
