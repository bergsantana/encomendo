#!/usr/bin/env bash
# Mutation testing over internal/domain (docs/operations/mutation-testing.md).
#
# Usage: scripts/mutation.sh            (run from anywhere; it moves to backend/)
#
# It installs a pinned gremlins into backend/bin/tools if missing (gremlins is
# a tool, never a module dependency: ADR 0034), runs `gremlins unleash` over the
# domain packages, prints the summary and exits non-zero when efficacy is below
# the floor. Settings, and the committed floor, live in backend/.gremlins.yaml.
#
# Environment:
#   MUTATION_FLOOR     overrides the floor in .gremlins.yaml for one run, in percent.
#   GREMLINS_VERSION   pinned gremlins release.
#   MUTATION_REPORT    where the JSON report is written (default bin/mutation.json).
#
# gremlins v0.6.0 ignores --threshold-efficacy (only the config file's
# threshold is enforced), so an override is written into a copy of the config.
#
# Never run this on pull requests: a run takes a long time. The nightly workflow
# .github/workflows/mutation.yml is the only caller besides a developer.
set -euo pipefail

: "${GREMLINS_VERSION:=v0.6.0}"

cd "$(dirname "$0")/.."

tools_dir="$PWD/bin/tools/gremlins-${GREMLINS_VERSION}"
report="${MUTATION_REPORT:-bin/mutation.json}"
gremlins="${tools_dir}/gremlins"
config=".gremlins.yaml"

if [[ ! -x "$gremlins" ]]; then
  echo "Installing gremlins ${GREMLINS_VERSION} into ${tools_dir}"
  mkdir -p "$tools_dir"
  GOBIN="$tools_dir" go install "github.com/go-gremlins/gremlins/cmd/gremlins@${GREMLINS_VERSION}"
fi

mkdir -p "$(dirname "$report")"

if [[ -n "${MUTATION_FLOOR:-}" ]]; then
  if [[ ! "$MUTATION_FLOOR" =~ ^[0-9]+(\.[0-9]+)?$ ]]; then
    echo "MUTATION_FLOOR must be a number, got '${MUTATION_FLOOR}'" >&2
    exit 2
  fi
  config="$(mktemp)"
  trap 'rm -f "$config"' EXIT
  sed -E "s/^(    efficacy:).*/\1 ${MUTATION_FLOOR}/" .gremlins.yaml >"$config"
fi

floor="$(sed -nE 's/^    efficacy: *([0-9.]+).*/\1/p' "$config")"
echo "Mutation floor: ${floor}% efficacy over ./internal/domain"
start=$SECONDS
status=0
# gremlins takes a directory, not a ./... pattern: it walks the packages below it.
"$gremlins" unleash --config "$config" --output "$report" ./internal/domain || status=$?
echo "Mutation run took $((SECONDS - start))s; report: ${report}"

if [[ $status -ne 0 ]]; then
  echo "Mutation testing failed (exit ${status}): efficacy is below ${floor}% or gremlins errored." >&2
fi
exit "$status"
