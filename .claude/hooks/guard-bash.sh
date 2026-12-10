#!/usr/bin/env bash
source "$(dirname "$0")/lib.sh"
in=$(cat)
cmd=$(jq -r '.tool_input.command // empty' <<<"$in")
dir_for_bash "$in"
b=$(branch)

# Merging is allowed only through GitHub auto-merge, which waits for the
# required checks on main; squash keeps the PR body as the commit message.
if [[ $cmd =~ gh[[:space:]]+pr[[:space:]]+merge ]]; then
  [[ $cmd =~ --auto && $cmd =~ --squash && ! $cmd =~ --admin ]] ||
    deny "Merge only with 'gh pr merge <n> --auto --squash' so GitHub waits for green CI; never --admin."
fi
if [[ $cmd =~ git[[:space:]]+push ]]; then
  if [[ $cmd =~ (^|[[:space:]:+])(main|master)([[:space:]]|$) || $b == main || $b == master ]]; then
    deny "No pushes to main. Push the issue branch and open a pull request."
  fi
fi
if [[ $cmd =~ git[[:space:]]+commit ]]; then
  [[ -n $(issue_key) ]] || deny "Commit on an issue branch <ISSUE-KEY>-<slug>, not on '$b'."
  # Armature runs smart commands when a branch is pushed, so a closing
  # command here would close the issue before review.
  [[ $cmd =~ \#(done|close|closed|resolve|resolved) ]] &&
    deny "No closing smart command in branch commits; '#done' belongs only in the PR body, which becomes the squash commit on merge. '#comment' is fine."
fi
if [[ $cmd =~ gh[[:space:]]+pr[[:space:]]+create && ! $cmd =~ --body-file ]]; then
  [[ $cmd =~ $ISSUE_RE[[:space:]]+\#done && $cmd =~ Requirement: ]] ||
    deny "The PR body needs '<ISSUE-KEY> #done' (closes the issue when the squash merge lands) and 'Requirement: <KEY>'."
fi
exit 0
