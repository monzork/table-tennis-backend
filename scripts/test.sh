#!/usr/bin/env bash
# Runs the test suite on every core. Go already runs packages side by side, but
# the handler package is one long sequential run (its tests share an in-memory
# database, so they can't use t.Parallel). Here its tests are dealt out to
# SHARDS separate processes instead, each with its own database.
#
#   scripts/test.sh                 # plain run
#   scripts/test.sh -race           # any `go test` flags are passed through
#   SHARDS=4 scripts/test.sh -race
#
# No coverage here: profiles from separate processes would need merging. The
# coverage gate is `go test ./internal/... -covermode=atomic -coverprofile=...`.
set -uo pipefail
cd "$(dirname "$0")/.."

shards=${SHARDS:-$(nproc)}
handler=./internal/interfaces/http/handler
log=$(mktemp -d)
trap 'rm -rf "$log"' EXIT

mapfile -t tests < <(go test -list '^Test' "$handler" | grep '^Test')
declare -a names
for i in "${!tests[@]}"; do names[$((i % shards))]+="${names[$((i % shards))]:+|}${tests[$i]}"; done

pids=()
go test "$@" $(go list ./internal/... | grep -v "/handler$") >"$log/rest" 2>&1 &
pids+=($!)
for s in "${!names[@]}"; do
  go test "$@" "$handler" -run "^(${names[$s]})\$" >"$log/shard$s" 2>&1 &
  pids+=($!)
done

status=0
for p in "${pids[@]}"; do wait "$p" || status=1; done
grep -hv "no test files" "$log"/* | grep -E "^(ok|FAIL|---|panic|WARNING: DATA RACE)" 
exit $status
