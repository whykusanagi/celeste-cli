#!/usr/bin/env bash
# Provider fixtures use loopback or an in-memory backend. Require each named
# regression to pass: "no tests to run" and skipped cases aren't evidence.
set -euo pipefail
export CELESTE_NO_AUTO_UPGRADE=1
tests=(
  TestChatTextOverflow
  TestAnthropicCompactionAcrossChatResume
  TestTUIResumeCarriesToolHistory
  TestTUIHandoffStartsNewSession
  TestAgentCacheSurvivesCompaction
  TestPruneSpillsAndRecalls
  TestMergeSessionsKeepsParallelResultsBesideTheirCall
  TestSessionCodecRestrictsAnswersToOneExchange
  TestAnthropicSavedCompactionFallback
)
pattern="$(IFS='|'; echo "${tests[*]}")"
log="$(mktemp)"
trap 'rm -f -- "$log"' EXIT
go test -count=1 -timeout=5m -v -run "^($pattern)$" \
  ./cmd/celeste ./cmd/celeste/{agent,compact,config,llm,tui} | tee "$log"
if grep -Eq '^[[:space:]]*--- SKIP:' "$log"; then
  echo '::error::A recovery case was skipped'
  exit 1
fi
for name in "${tests[@]}"; do
  if ! grep -q "^--- PASS: $name (" "$log"; then
    echo "::error::Missing recovery check $name"
    exit 1
  fi
done
