#!/usr/bin/env bash
set -euo pipefail

base="${1:?usage: check-migrations.sh <base commit>}"
if ! git rev-parse --verify "${base}^{commit}" >/dev/null 2>&1; then
    printf 'Cannot check migrations: base commit is unavailable; fetch the comparison history.\n' >&2
    exit 1
fi

registry=database/migrations/migrations.go
changed="$(git diff --name-status --no-renames --diff-filter=a "$base" HEAD -- database/migrations ":(exclude)$registry")"
if [[ "$(git diff --numstat "$base" HEAD -- "$registry" | cut -f2)" =~ ^[1-9] ]]; then
    changed="${changed:+$changed$'\n'}$(git diff --name-status "$base" HEAD -- "$registry") (a registered migration was removed or changed)"
fi
if [[ -n "$changed" ]]; then
    printf '%s\n' "$changed" >&2
    printf 'Add a new migration instead: the migrations table records applied migrations by name, so production never reruns an edited, renamed or deleted one.\n' >&2
    exit 1
fi
