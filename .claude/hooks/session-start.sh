#!/usr/bin/env bash
source "$(dirname "$0")/lib.sh"
b=$(branch); k=$(issue_key)
if [[ -n $k ]]; then
  state="You are on branch $b for Armature issue $k. Check its state in armature and keep it current (comments, In Progress / In Review)."
else
  state="You are on branch ${b:-<none>}, which belongs to no issue. Code changes need a released requirement, a claimed Armature issue and a branch <ISSUE-KEY>-<slug>."
fi
context "$state Workflow: requirement (Exciter, Draft) -> released by a person -> Armature issue -> claim + In Progress -> PR with tests (req.Verifies) -> In Review -> merge -> evidence to Exciter. Use the suite skill." SessionStart
