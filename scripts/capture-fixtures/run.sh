#!/usr/bin/env bash
# Records what each Sentry SDK sends into testdata/sentry. Run from the repository root:
#
#   PYTHON=/path/to/venv/bin/python        # with sentry-sdk 2.x or later
#   PYTHON_V1=/path/to/venv1/bin/python    # with sentry-sdk 1.x, which posts errors to /store/
#   NODE_PATH=/path/to/node_modules        # with @sentry/node
#   scripts/capture-fixtures/run.sh
#
# SDKs are installed only for capturing; Tracelet itself never depends on them.
set -euo pipefail

dir=$(cd "$(dirname "$0")" && pwd)
out=testdata/sentry
addr=127.0.0.1:9123
export SENTRY_DSN="http://0123456789abcdef0123456789abcdef@$addr/42"
export TZ=UTC

go build -o "$dir/.recorder" "$dir"
(cd "$dir/gosdk" && go build -o "$dir/.gosdk" .)
trap 'rm -f "$dir/.recorder" "$dir/.gosdk"' EXIT

record() {
  local prefix=$1
  shift
  rm -f "$out/$prefix"-*
  "$dir/.recorder" -addr "$addr" -out "$out" -prefix "$prefix" &
  local pid=$!
  sleep 1
  local status=0
  "$@" || status=$?
  sleep 1
  kill "$pid"
  wait "$pid" 2>/dev/null || true
  if [ "$status" -ne 0 ]; then
    echo "$prefix: SDK script failed with status $status" >&2
    exit "$status"
  fi
}

record python "${PYTHON:?}" "$dir/python_sdk.py"
record python-v1 "${PYTHON_V1:?}" "$dir/python_sdk.py"
record node node "$dir/node_sdk.cjs"
record go "$dir/.gosdk"
