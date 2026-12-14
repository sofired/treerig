#!/bin/sh
# ci-changes.sh: whether a CI run's change reaches code, for go.yml's
# `changes` job. It writes `code=true` or `code=false` to $GITHUB_OUTPUT (to
# stdout when that is unset, for a local try).
#
# `code=false` only when the event is a pull request or a merge group and
# every file the change touches is Markdown (*.md) outside internal/ and
# .github/. Markdown under internal/ is test data, and .github/ steers CI and
# the review bot, so both count as code. Every other event (a push to main,
# the nightly run, a manual run) is `code=true`, and so is anything this
# script cannot decide: no base commit, a failed diff, an empty diff.
#
# The docs job that a `code=false` run gets instead runs every test that
# reads Markdown: internal/style, internal/config's TestExamplesAreToml10 and
# internal/commands' TestDoctorIDsAreTheDocumentedSet and internal/cli's
# TestReferenceNamesEveryCommand. A new test that reads
# a Markdown file joins that job's list (CONTRIBUTING.md, "CI").
#
# Environment: EVENT is github.event_name; BASE is the commit the change is
# compared against (the pull request's base, or the merge group's base_sha).
set -eu

answer() {
  if [ -n "${GITHUB_OUTPUT:-}" ]; then
    echo "code=$1" >>"$GITHUB_OUTPUT"
  fi
  echo "code=$1${2:+ ($2)}"
  exit 0
}

case "${EVENT:-}" in
  pull_request | merge_group) ;;
  *) answer true "a ${EVENT:-missing} event always runs in full" ;;
esac

[ -n "${BASE:-}" ] || answer true "no base commit to compare with"

# --no-renames: a file moved out of internal/ or .github/ shows its old path too.
if ! files=$(git diff --no-renames --name-only "$BASE...HEAD"); then
  answer true "git diff against $BASE failed"
fi
[ -n "$files" ] || answer true "the change touches no file"

# The first file that counts as code, if any.
first=$(printf '%s\n' "$files" | awk '/^(internal|\.github)\// || !/\.md$/ { print; exit }')
[ -z "$first" ] || answer true "$first is not Markdown outside internal/ and .github/"
answer false "Markdown only"
