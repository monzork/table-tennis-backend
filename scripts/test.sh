#!/usr/bin/env bash
# Runs the test suite on every core. Go already runs packages side by side, but
# the handler package is one long sequential run (its tests share an in-memory
# database, so they can't use t.Parallel). Here its tests are dealt out to
# SHARDS separate processes instead, each with its own database.
#
#   scripts/test.sh                 # plain run
#   scripts/test.sh -race           # any `go test` flags are passed through
#   SHARDS=4 scripts/test.sh -race
#   SHARDS=6 JOBS=3 JOB=1 scripts/test.sh -race   # CI: this runner takes shards 1 and 4
#
# No coverage here: profiles from separate processes would need merging. The
# coverage gate is `go test ./internal/... -covermode=atomic -coverprofile=...`.
set -uo pipefail
cd "$(dirname "$0")/.."

# Default to one shard per core, capped at 6: past that the handler package's
# per-process setup outweighs the gain.
cores=$(nproc)
shards=${SHARDS:-$(( cores < 6 ? cores : 6 ))}
handler=./internal/interfaces/http/handler
# Tests that dominate the handler package's runtime. They are dealt out first,
# one per shard, so two of them never queue behind each other in one process.
heavy=(TestChampionshipSimulation TestPagesSurviveDatabaseFailures)
log=$(mktemp -d)
trap 'rm -rf "$log"' EXIT

# Capture `go test -list` separately so a compile error or failure to list is
# not swallowed by the pipeline.
if ! listing=$(go test -list '^Test' "$handler" 2>"$log/list.err"); then
  echo "go test -list failed:" >&2
  cat "$log/list.err" >&2
  echo "$listing" >&2
  exit 1
fi
mapfile -t tests < <(grep '^Test' <<<"$listing")

declare -A is_heavy=()
for h in "${heavy[@]}"; do is_heavy[$h]=1; done
ordered=()
for h in "${heavy[@]}"; do
  for t in "${tests[@]}"; do [[ $t == "$h" ]] && ordered+=("$t"); done
done
for t in "${tests[@]}"; do [[ -z ${is_heavy[$t]:-} ]] && ordered+=("$t"); done

declare -a names
for i in "${!ordered[@]}"; do
  s=$((i % shards))
  names[$s]+="${names[$s]:+|}${ordered[$i]}"
done

# JOBS/JOB split the shards across CI runners: this one runs shard s when
# s % JOBS == JOB, and the non-handler packages only when JOB is 0.
jobs=${JOBS:-1}
job=${JOB:-0}
pids=()
: >"$log/rest"
if [ "$job" -eq 0 ]; then
  go test "$@" $(go list ./internal/... | grep -v "/handler$") >"$log/rest" 2>&1 &
  pids+=($!)
fi
for s in "${!names[@]}"; do
  [ $((s % jobs)) -eq "$job" ] || continue
  go test "$@" "$handler" -run "^(${names[$s]})\$" >"$log/shard$s" 2>&1 &
  pids+=($!)
done

status=0
for i in "${!pids[@]}"; do
  wait "${pids[$i]}" || status=1
done
grep -hv "no test files" "$log"/rest "$log"/shard* | grep -E "^(ok|FAIL|---|panic|WARNING: DATA RACE)"
if [ "$status" -ne 0 ]; then
  # Summary lines alone hide why a shard failed: show the full failing logs.
  for f in "$log"/rest "$log"/shard*; do
    if grep -qE "^(FAIL|panic|--- FAIL|WARNING: DATA RACE)" "$f"; then
      echo "===== failing output: $(basename "$f") =====" >&2
      cat "$f" >&2
    fi
  done
fi
exit $status
