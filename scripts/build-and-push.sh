#!/usr/bin/env bash
set -Eeuo pipefail

: "${PROJECT_ID:?PROJECT_ID is required}"
: "${IMAGE:?IMAGE is required}"

repository_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

gcloud builds submit \
  --project="$PROJECT_ID" \
  --tag="$IMAGE" \
  --quiet \
  "$repository_root"
