---
name: suite
description: Use whenever a task means filing a requirement, an issue, a decision, test evidence, updating an issue's state, or checking what is planned in the GopherVolt suite.
---
# Filing work in the suite

New feature:
1. exciter: search `NETMAP` for the topic. If nothing fits, create a requirement
   (type Functional, status Draft) with a statement a test can decide and a
   one-sentence rationale. Note its key. Stop here: a person releases it.
2. Only once the requirement is released: armature, create the issue in
   `NETMAP`, milestone as asked. First line:
   "Requirement: <KEY> (Exciter, <status>)". Sections: Goal, What it does,
   Done when (name the test). Link it to the requirement.
3. Report both keys and links.

Starting an issue: assign it to me, move it to In Progress, create the branch
`<ISSUE-KEY>-<short-slug>`.

During work: comment on the issue after each meaningful step (what changed,
what is next), through armature or with `<ISSUE-KEY> #comment <text>` in a
branch commit. When the pull request opens, its body carries
`<ISSUE-KEY> #done` and `Requirement: <KEY>`; link it on the issue and move the
issue to In Review. Then merge it with `gh pr merge <n> --auto --squash`;
GitHub waits for the required checks and merges only when they are green.
Never close it by hand and never put `#done` in a branch
commit: the squash merge carries it to `main` and Armature closes the issue.
Check once that the Armature workflow has a transition Done from In Review;
otherwise the command is only noted on the commit.

Evidence: after CI on `main` is green, read the `requirement-evidence` artifact
(`gh run download <run-id> -n requirement-evidence`) and attach each entry to
its requirement in exciter: test, result, commit, CI run link. Never change the
requirement's status.

Found during work: a gap, edge case or needed behaviour that no requirement
covers becomes a new Draft requirement first (step 1 of New feature); leave it
out of the current change and name it in the issue comment.

Bug: armature issue only, with steps, expected and actual result, and where seen.

Decision: stator page "Decisions" in `NETMAP`: date, decision, why, who decided.

What's planned: armature, issues of `NETMAP` in the current milestone,
grouped by state; say which have no requirement yet. Also list requirements in
exciter that are released but have no issue yet.
