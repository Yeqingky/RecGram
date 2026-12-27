#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
export DATA_DIR="${DATA_DIR:-$(mktemp -d "${TMPDIR:-/tmp}/recgram-e2e-XXXXXX")}"
export RECGRAM_ADMIN_PASSWORD="${RECGRAM_ADMIN_PASSWORD:-AbcDefGhi123456}"
exec go run .
