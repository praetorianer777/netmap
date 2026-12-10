#!/usr/bin/env bash
source "$(dirname "$0")/lib.sh"
in=$(cat)
tool=$(jq -r '.tool_name' <<<"$in")
status_is() {
  jq -e --arg re "$1" '[.tool_input | .. | objects | to_entries[]
    | select(.key | test("status|state|transition"; "i")) | .value | strings]
    | any(test($re; "i"))' <<<"$in" >/dev/null
}

if [[ $tool =~ (delete|remove|archive|purge|destroy) ]]; then
  ask "Deleting in the suite needs your confirmation ($tool)."
fi
# Transitions arrive as bare ids, so a name check cannot see a closing or
# approving one; only ids listed as safe pass without asking.
if [[ $tool =~ ^mcp__armature__.*transition ]]; then
  ids=$(jq -r '[.tool_input | .. | objects | (.transitionId? // empty)] | .[]' <<<"$in")
  allowed="$(dirname "$0")/armature-transitions.allowed"
  for id in $ids; do
    grep -q "^$id" "$allowed" 2>/dev/null ||
      ask "Armature transition $id is not on the safe list (.claude/hooks/armature-transitions.allowed). Is it a closing one?"
  done
fi
if [[ $tool =~ ^mcp__exciter__.*transition ]]; then
  ask "Changing a requirement's status is for a person; confirm only if this is not approving or releasing ($tool)."
fi
case $tool in
  mcp__exciter__*)
    status_is '^(approved|released)$' && deny "Only a person approves or releases a requirement." ;;
  mcp__armature__*)
    status_is '^(closed|done|resolved|won.?t ?fix)$' && deny "Issues are closed by the merge of their pull request, never by hand." ;;
  mcp__rotor__*)
    [[ $tool =~ (run|start|trigger|execute) ]] && ask "No Rotor workflow is cleared to start yet ($tool)." ;;
esac
exit 0
