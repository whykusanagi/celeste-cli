#!/usr/bin/env bash
# The OS vault is shared even across different USERPROFILE values. Only
# exercise it on a fresh hosted Windows account. No provider keys required.
set -euo pipefail
if [[ ${GITHUB_ACTIONS:-} != true || ${RUNNER_OS:-} != Windows || ${RUNNER_ENVIRONMENT:-} != github-hosted ]]; then
  echo 'Windows credential tests require a GitHub-hosted Windows runner.' >&2
  exit 1
fi
candidate="${1:?expected the Windows candidate executable}"
test -f "$candidate"
digest="$(sha256sum "$candidate")"
echo "$digest"
root="$(mktemp -d)"
trap 'rm -rf -- "$root"' EXIT

# Build the public 2.0.0 CLI outside this checkout, without a persona key.
# Never run the previous CLI against a migrated profile.
rollback=df2896d9462f14cc9f4f1697591bbf5b7188c1fc
(
  cd "$root"
  git init -q
  git fetch --quiet --no-tags --depth=1 https://github.com/whykusanagi/celeste-cli.git "$rollback"
  test "$(git rev-parse FETCH_HEAD)" = "$rollback"
  git -c core.autocrlf=false checkout -q --detach "$rollback"
  CGO_ENABLED=0 GOWORK=off go build -mod=readonly -trimpath -o rollback.exe ./cmd/celeste
)

# Pass only native paths. Keep raw output out of logs and artifacts, even
# if the canary leak detector fails. The Go harness checks its own cleanup.
current="$(cygpath -aw "$candidate")"
previous="$(cygpath -aw "$root/rollback.exe")"
log="$root/credentials.log"
if ! CELESTE_INTEGRATION_BIN="$current" CELESTE_ROLLBACK_BIN="$previous" \
    go test -tags keyring_integration -count=1 -timeout=3m -v ./cmd/celeste/internal/secretstore >"$log" 2>&1; then
  grep -Eo '^--- FAIL: Test[A-Za-z0-9_]+' "$log" || true
  echo '::error::Native credential tests failed. Raw output withheld.'
  exit 1
fi
for name in TestNativeCredentialCLI TestNativeKeyring; do
  grep -q "^--- PASS: $name (" "$log" || { echo "::error::Missing $name"; exit 1; }
done
for check in migration reload rotation deletion retention rollback; do
  grep -Fq "credential-check $check" "$log" || { echo "::error::Missing $check"; exit 1; }
  echo "Credential Manager $check passed"
done
echo 'Credential Manager cleanup passed'
bash scripts/ci-recovery.sh
# The upload must still contain the candidate that the native tests ran.
printf '%s\n' "$digest" | sha256sum --check -
