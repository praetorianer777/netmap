#!/usr/bin/env bash
# Turns `go test -json` output (stdin) into requirement evidence (stdout, JSON).
# A test proves a requirement by logging "netmap-requirement: <KEY>",
# which req.Verifies(t, "<KEY>") does.
set -euo pipefail
jq -s --arg commit "${GITHUB_SHA:-local}" \
      --arg run "${GITHUB_SERVER_URL:-}/${GITHUB_REPOSITORY:-}/actions/runs/${GITHUB_RUN_ID:-}" '
  map(select(.Test != null)) as $ev
  | ($ev | map(select(.Action == "pass" or .Action == "fail" or .Action == "skip"))
         | map({key: (.Package + " " + .Test), value: .Action}) | from_entries) as $result
  | [ $ev[] | select(.Action == "output")
      | (.Output | capture("netmap-requirement: (?<k>[A-Za-z0-9_-]+)")?) as $m
      | select($m != null)
      | {requirement: $m.k, package: .Package, test: .Test,
         result: $result[.Package + " " + .Test], commit: $commit, run: $run} ]
  | unique_by([.requirement, .package, .test])'
