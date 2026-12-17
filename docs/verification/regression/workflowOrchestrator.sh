#!/usr/bin/env bash
set -uo pipefail
. "$(dirname "$0")/00-env.sh"

case_1124_delete_missing_version_404() {
  curl -sS -m 20 -X DELETE -H "$(auth)" "$K4_BASE/api/workflows/versions/999999"
}
case_1125_publish_missing_version_404() {
  curl -sS -m 20 -X POST -H "$(auth)" -H 'Content-Type: application/json' \
    -d '{"expected_revision":0}' "$K4_BASE/api/workflows/versions/999999/publish"
}
case_1126_archive_missing_version_404() {
  curl -sS -m 20 -X POST -H "$(auth)" "$K4_BASE/api/workflows/versions/999999/archive"
}

"$@"
