#!/usr/bin/env bash
# Turns test results into requirement evidence (stdout, JSON).
#
#   scripts/evidence.sh [vitest.json|playwright.json ...] < test.json
#
# stdin is `go test -json` output. A Go test proves a requirement by logging
# "netmap-requirement: <KEY>", which req.Verifies(t, "<KEY>") does.
# Each argument is a Vitest or a Playwright JSON report. A Vitest test proves
# a requirement by listing its key in meta.requirements, which
# verifies(ctx, "<KEY>") from web/src/test/req.ts does. A Playwright test
# proves one with an annotation of type "netmap-requirement" whose
# description is the key. Either way its package is the test file, relative
# to the repository root.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
commit=${GITHUB_SHA:-local}
run="${GITHUB_SERVER_URL:-}/${GITHUB_REPOSITORY:-}/actions/runs/${GITHUB_RUN_ID:-}"

go=$(jq -s --arg commit "$commit" --arg run "$run" '
  map(select(.Test != null)) as $ev
  | ($ev | map(select(.Action == "pass" or .Action == "fail" or .Action == "skip"))
         | map({key: (.Package + " " + .Test), value: .Action}) | from_entries) as $result
  | [ $ev[] | select(.Action == "output")
      | (.Output | capture("netmap-requirement: (?<k>[A-Za-z0-9_-]+)")?) as $m
      | select($m != null)
      | {requirement: $m.k, package: .Package, test: .Test,
         result: $result[.Package + " " + .Test], commit: $commit, run: $run} ]')

web='[]'
if (($# > 0)); then
  web=$(jq -s --arg commit "$commit" --arg run "$run" --arg root "$root/" '
    {passed: "pass", failed: "fail", timedOut: "fail", interrupted: "fail"} as $status
    | [ .[] | select(has("testResults")) | .testResults[] | (.name | ltrimstr($root)) as $file
        | .assertionResults[] | . as $t
        | ($t.meta.requirements // [])[]
        | {requirement: ., package: $file, test: $t.fullName,
           result: ($status[$t.status] // "skip"), commit: $commit, run: $run} ]
    + [ .[] | select(has("suites")) | .config.rootDir as $dir
        | .. | objects | select(has("specs")) | .specs[] | . as $spec
        | .tests[] | . as $t
        | ([$t.annotations[]?, $t.results[]?.annotations[]?]
           | map(select(.type == "netmap-requirement") | .description) | unique)[]
        | {requirement: ., package: ($dir + "/" + $spec.file | ltrimstr($root)), test: $spec.title,
           result: ($status[$t.results[-1].status] // "skip"), commit: $commit, run: $run} ]' "$@")
fi

jq -n --argjson go "$go" --argjson web "$web" \
  '$go + $web | unique_by([.requirement, .package, .test])'
