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
case $tool in
  mcp__exciter__*)
    status_is '^(approved|released)$' && deny "Only a person approves or releases a requirement." ;;
  mcp__armature__*)
    status_is '^(closed|done|resolved|won.?t ?fix)$' && deny "Issues are closed by the merge of their pull request, never by hand." ;;
  mcp__rotor__*)
    [[ $tool =~ (run|start|trigger|execute) ]] && ask "No Rotor workflow is cleared to start yet ($tool)." ;;
esac
exit 0
