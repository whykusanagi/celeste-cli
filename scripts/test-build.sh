#!/usr/bin/env bash
# Private, cumulative developer builds. Preserve the records of every checkpoint.
# Run from the repository root, e.g. scripts/test-build.sh 01-model-switch
set -euo pipefail
umask 077
[[ ${1:-} =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]*$ ]] || { echo "Expected a short task ID" >&2; exit 2; }
task="$1"
root=$(git rev-parse --show-toplevel)
cd "$root"
out="$root/dist/smoke-2.1"
mkdir -p "$out"
mkdir "$out/$task"
dir="$out/$task"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/src" "$work/home" "$work/project"
git ls-files -co --exclude-standard -z -- cmd go.mod go.sum | tar --null -T - -cf - | tar -C "$work/src" -xf -
rev=$(git rev-parse --short HEAD)
key=${PERSONA_KEY_FILE:-"$HOME/.celeste/persona.key"}
if [[ -e $key || -L $key ]]; then
    [[ $key = /* ]] || key="$root/$key"
    go build -mod=readonly -trimpath -o "$work/personaseal" ./scripts/personaseal
fi
cd "$work/src"
find cmd -type f -print0 | xargs -0 shasum -a 256 | LC_ALL=C sort > "$dir/source.sha256"
shasum -a 256 go.mod go.sum >> "$dir/source.sha256"
stamp="$rev-$(shasum -a 256 "$dir/source.sha256" | cut -c1-12)"
flags="-s -w -X main.Version=2.1.0-test.$task -X main.CommitSHA=$stamp"
build_cli() {
    if [[ -x "$work/personaseal" ]]; then
        CELESTE_PERSONA_KEY_FILE="$key" "$work/personaseal" build -ldflags "$flags" -out "$1"
    else
        go build -mod=readonly -trimpath -ldflags "$flags" -o "$1" ./cmd/celeste
    fi
}
if [[ -x "$work/personaseal" ]]; then
    echo "Private local build with persona" > "$dir/BUILD.txt"
else
    echo "Public persona" > "$dir/BUILD.txt"
fi
export GOWORK=off CGO_ENABLED=1
go version >> "$dir/BUILD.txt"
echo "$stamp" >> "$dir/BUILD.txt"
build_cli "$dir/celeste"
(
    cd "$work/project"
    export HOME="$work/home" USERPROFILE="$work/home" XDG_CONFIG_HOME="$work/home/.config"
    unset CELESTE_CONFIG CELESTE_API_ENDPOINT CELESTE_API_KEY OPENAI_API_KEY ANTHROPIC_API_KEY XAI_API_KEY CELESTE_LSP CELESTE_PERSONA_LORE_DIR
    bin="$dir/celeste"
    "$bin" version | grep -F "2.1.0-test.$task"
    "$bin" tui selfcheck --json > "$dir/tui.json"
    "$bin" index selfcheck
    "$bin" shell --json | grep -F '"state":"ready"'
    "$bin" --shell none shell --json | grep -F '"state":"disabled"'
    "$bin" skill bash --command 'printf celeste-smoke' | grep -F '"output":"celeste-smoke"'
    printf 'package example\nfunc Caller() { Callee() }\nfunc Callee() {}\n' > main.go
    "$bin" index >/dev/null
    "$bin" index status --json > "$dir/index.json"
    grep -q '"symbols":2' "$dir/index.json"
    "$bin" agent --access review --auto-approve --goal invalid --output jsonl > "$dir/rejected.jsonl" && exit 1
    grep -q '"outcome":"invalid_request"' "$dir/rejected.jsonl"
    "$bin" mcp list >/dev/null
    "$bin" mcp install --dry-run >/dev/null
    echo 'Native smoke passed'
) > "$dir/smoke.log" 2>&1
# No public upload or installation. Windows native execution remains separate.
if [[ -n ${WINDOWS_CC:-} ]]; then
    GOOS=windows GOARCH=amd64 CC="$WINDOWS_CC" CXX="${WINDOWS_CXX:-$WINDOWS_CC}" build_cli "$dir/celeste.exe"
    cp "$root/scripts/smoke-windows.ps1" "$dir/"
    file "$dir/celeste.exe" | grep -F 'PE32+' >> "$dir/BUILD.txt"
    echo "Windows amd64 CGO cross-build, pending Windows smoke" >> "$dir/BUILD.txt"
fi
cd "$dir"
shasum -a 256 celeste* > SHA256SUMS
shasum -a 256 -c SHA256SUMS
if ! python3 -I "$root/scripts/prune-test-builds.py" "$task"; then
    echo "Build verified. Local artifact cleanup did not finish." >&2
fi
echo "$dir"
