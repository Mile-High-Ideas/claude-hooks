#!/usr/bin/env bash
# Lists the packages that have a newer version: the dashboard's (web/, with
# bun) and the Go modules our code is built from. Exits 1 when there are any.
#
# A Go module that only a dependency's own tests use is left out: it is in the
# module graph, but in none of our builds.
#
# To update: `bun update --latest` in web/, or `go get <module>@latest` and
# `go mod tidy`.
set -euo pipefail
cd "$(dirname "$0")/.."
status=0

echo "→ web (bun outdated)"
web="$(cd web && bun outdated --recursive)"
if grep -q '^| Package' <<<"$web"; then
  grep '^|' <<<"$web"
  status=1
else
  echo "  up to date"
fi

echo "→ Go modules (go list -m -u)"
built="$(go list -deps -test -f '{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}' ./... | sort -u)"
newer=""
if [ -n "$built" ]; then
  newer="$(xargs go list -m -u -f '{{with .Update}}  {{$.Path}} {{$.Version}} → {{.Version}}{{end}}' <<<"$built" | sed '/^$/d')"
fi
if [ -n "$newer" ]; then
  echo "$newer"
  status=1
else
  echo "  up to date"
fi
exit "$status"
