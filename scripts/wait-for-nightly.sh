#!/usr/bin/env bash
#
# Waits until no Nightly run is queued or in progress. Nightly recreates the
# `nightly` release minutes after it starts, so its assets briefly 404.

set -euo pipefail

repo="${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is required}"
deadline=$((SECONDS + ${NIGHTLY_WAIT_SECONDS:-900}))

while :; do
    active=$(gh run list -R "$repo" --workflow nightly.yml --limit 20 \
        --json status --jq '[.[] | select(.status != "completed")] | length')
    if [ "$active" = 0 ]; then
        exit 0
    fi
    if [ "$SECONDS" -ge "$deadline" ]; then
        echo "::error::a Nightly run is still publishing after ${NIGHTLY_WAIT_SECONDS:-900}s"
        exit 1
    fi
    echo "Waiting for $active Nightly run(s) to finish publishing..."
    sleep 15
done
