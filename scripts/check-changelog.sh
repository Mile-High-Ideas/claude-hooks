#!/usr/bin/env bash
# Fails unless the changelog is complete and generated:
#
#   1. CHANGELOG.md is exactly what `changie merge` makes from .changes/.
#   2. The versions in .changes/ are exactly the release tags in HEAD's
#      history, from the oldest version file on (v0.20261015.4, the first
#      release with the commit queue dashboard).
#
# Needs changie and the repository's tags (fetch-depth: 0 in CI).
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
status=0

if ! diff -u CHANGELOG.md <(changie merge --dry-run); then
  echo "check-changelog: CHANGELOG.md is not what 'changie merge' generates; run it, and edit .changes/, not CHANGELOG.md" >&2
  status=1
fi

files="$(find .changes -maxdepth 1 -name 'v*.md' -exec basename {} .md \; | sort -V)"
first="$(head -1 <<<"$files")"
tags="$({ git tag --merged HEAD --list 'v0.*'; echo "$first"; } | sort -uV | sed -n "/^${first//./\\.}\$/,\$p")"
# The line added for $first above must be a real tag too.
git rev-parse -q --verify "refs/tags/$first" >/dev/null || tags="$(grep -vxF "$first" <<<"$tags" || true)"

if ! diff <(echo "$tags") <(echo "$files"); then
  echo "check-changelog: '<' is a release with no .changes file, '>' a .changes file with no release" >&2
  status=1
fi
[ "$status" -ne 0 ] || echo "check-changelog: $(wc -l <<<"$files" | tr -d ' ') versions match their tags; CHANGELOG.md is up to date"
exit "$status"
