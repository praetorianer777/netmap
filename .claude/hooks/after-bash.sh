#!/usr/bin/env bash
source "$(dirname "$0")/lib.sh"
in=$(cat)
cmd=$(jq -r '.tool_input.command // empty' <<<"$in")
dir_for_bash "$in"
k=$(issue_key)

if [[ $cmd =~ git[[:space:]]+(checkout[[:space:]]+-b|switch[[:space:]]+-c) && -n $k ]]; then
  context "New branch for $k: make sure the issue is assigned to you and in state In Progress in armature." PostToolUse
fi
if [[ $cmd =~ gh[[:space:]]+pr[[:space:]]+create && -n $k ]]; then
  context "PR opened for $k: link the PR on the issue in armature and move it to In Review." PostToolUse
fi
if [[ $cmd =~ git[[:space:]]+commit && -n $k ]]; then
  context "Committed on $k: add a short comment on the issue in armature saying what changed and what is next." PostToolUse
fi
exit 0
