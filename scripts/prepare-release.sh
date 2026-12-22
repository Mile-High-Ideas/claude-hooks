#!/usr/bin/env bash
# Writes the changelog for a release: batches .changes/unreleased into
# .changes/<version>.md and regenerates CHANGELOG.md. Commits nothing.
#
#   scripts/prepare-release.sh v0.20261222.4
#
# The release workflow runs this on main's newest commit. Each fragment gets
# the number of the pull request that merged it. When nothing merged since the
# last release brought a fragment, the merged pull requests' titles (or the
# subjects of commits pushed straight to main) become the entries, so no
# release goes out without a changelog.
set -euo pipefail

version="${1:?usage: prepare-release.sh <version>}"
cd "$(git rev-parse --show-toplevel)"

if [ -e ".changes/$version.md" ]; then
  echo "prepare-release: .changes/$version.md already exists" >&2
  exit 1
fi

# Prints the pull request number in a merge or squash commit's subject.
pr_number() {
  sed -nE 's/^Merge pull request #([0-9]+) .*/\1/p; s/.* \(#([0-9]+)\)$/\1/p' <<<"$1" | head -1
}

# Adds the PR number to a fragment that has none.
number_fragment() {
  local fragment="$1" subject number
  grep -qE '^ +PR:' "$fragment" && return
  subject="$(git log --first-parent -m --diff-filter=A --format=%s -1 -- "$fragment")"
  number="$(pr_number "$subject")"
  [ -n "$number" ] || return 0
  printf 'custom:\n    PR: "%s"\n' "$number" >>"$fragment"
}

# Turns a conventional commit title into a fragment.
fragment_from_title() {
  local title="$1" number="$2" kind=Changed
  case "$title" in
    feat*) kind=Added ;;
    fix*) kind=Fixed ;;
  esac
  title="$(sed -E 's/^[a-z]+(\([^)]*\))?!?: //; s/ \(#[0-9]+\)$//' <<<"$title")"
  title="$(printf '%s' "${title:0:1}" | tr '[:lower:]' '[:upper:]')${title:1}"
  if [ -n "$number" ]; then
    changie new --interactive=false --kind "$kind" --body "$title" --custom "PR=$number"
  else
    changie new --interactive=false --kind "$kind" --body "$title"
  fi
}

fragments_from_history() {
  local last sha subject body
  last="$(git describe --tags --abbrev=0 --match 'v0.*')"
  echo "prepare-release: no fragments since $last, using merge titles" >&2
  while read -r sha; do
    subject="$(git log -1 --format=%s "$sha")"
    body="$(git log -1 --format=%b "$sha" | head -1)"
    case "$subject" in
      "Merge pull request #"*) fragment_from_title "${body:-$subject}" "$(pr_number "$subject")" ;;
      "Merge "*) ;;
      *) fragment_from_title "$subject" "$(pr_number "$subject")" ;;
    esac
  done < <(git rev-list --reverse --first-parent "$last..HEAD")
}

shopt -s nullglob
fragments=(.changes/unreleased/*.yaml)
if [ "${#fragments[@]}" -eq 0 ]; then
  fragments_from_history
else
  for fragment in "${fragments[@]}"; do
    number_fragment "$fragment"
  done
fi

changie batch "$version"
changie merge
