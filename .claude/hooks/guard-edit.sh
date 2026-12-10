#!/usr/bin/env bash
source "$(dirname "$0")/lib.sh"
in=$(cat)
f=$(jq -r '.tool_input.file_path // .tool_input.notebook_path // empty' <<<"$in")
rel=${f#"${CLAUDE_PROJECT_DIR:-}"/}
case $rel in .claude/*|.github/*|*.md|.mcp.json) exit 0 ;; esac
[[ $rel =~ \.(go|ts|tsx|js|jsx|css|sql|proto)$|^go\.(mod|sum)$|package(-lock)?\.json$ ]] || exit 0
git -C "${CLAUDE_PROJECT_DIR:-.}" rev-parse 2>/dev/null || exit 0
[[ -n $(issue_key) ]] || deny "Code changes need a claimed Armature issue: assign it, move it to In Progress and switch to a branch named <ISSUE-KEY>-<slug> (current branch: $(branch))."
