#!/usr/bin/env bash
# Commits the changelog prepare-release.sh wrote, tags that commit and pushes
# both to main in one atomic push, so main never lists a version that has no
# tag, or the other way round.
#
#   scripts/push-release.sh v0.20261222.4
#
# The tag goes on the changelog commit, whose files are exactly what the
# release was built from. When main has moved on meanwhile, the commit is
# merged into it, never rebased, so the tag stays in main's history.
set -euo pipefail

version="${1:?usage: push-release.sh <version>}"
cd "$(git rev-parse --show-toplevel)"

git add -A .changes CHANGELOG.md
git commit -q -m "chore(release): $version"
git tag "$version"
release="$(git rev-parse HEAD)"

for attempt in 1 2 3; do
  git fetch -q origin "+refs/heads/main:refs/remotes/origin/main"
  if git merge-base --is-ancestor origin/main "$release"; then
    git checkout -q --detach "$release"
  else
    git checkout -q --detach origin/main
    git merge -q --no-edit -m "chore(release): merge $version into main" "$release"
  fi
  if git push -q --atomic origin "HEAD:refs/heads/main" "refs/tags/$version"; then
    echo "push-release: $version is $release"
    exit 0
  fi
  echo "push-release: attempt $attempt failed" >&2
done
exit 1
