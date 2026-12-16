#!/usr/bin/env bash
# Scan the exact native build without executing it or publishing reports.
set -euo pipefail
umask 077

for tool in syft grype govulncheck go python3 readelf; do
    command -v "$tool" >/dev/null || { echo "Missing tool: $tool" >&2; exit 1; }
done

# Require the complete build, ignoring stale objects from deleted sources.
files=(loxilb-agent)
for src in gpu-ebpf/programs/*.bpf.c; do
    files+=("${src%.bpf.c}.o")
done
for file in "${files[@]}"; do
    [[ -s "$file" && -f "$file" && ! -L "$file" ]] || {
        echo "Missing or invalid artifact: $file" >&2
        exit 1
    }
done
export GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly CGO_ENABLED=1
revision=$(git rev-parse --verify HEAD)
report=$(mktemp -d "${TMPDIR:-/tmp}/agent-security.XXXXXXXX")
report=$(realpath "$report")
echo "Private reports: $report"
mkdir -p "$report/artifacts/gpu-ebpf/programs"
sha256sum "${files[@]}" > "$report/SHA256SUMS"
cp --parents "${files[@]}" "$report/artifacts/"
go version -m loxilb-agent > "$report/build.txt"
grep -q 'GOOS=linux$' "$report/build.txt"
grep -q 'GOARCH=amd64$' "$report/build.txt"
readelf -d loxilb-agent > "$report/dynamic.txt"

sha256sum go.mod go.sum > "$report/modules.sha256"
source_dir=$PWD
cd "$report"
(cd artifacts && sha256sum --quiet -c ../SHA256SUMS)
export SYFT_CHECK_FOR_APP_UPDATE=false GRYPE_CHECK_FOR_APP_UPDATE=false
syft version > syft.version
grype version > grype.version
govulncheck -version > govulncheck.version
grep -Eq '^Version: +1\.57\.2$' syft.version &&
    grep -Eq '^Version: +0\.122\.1$' grype.version &&
    grep -Fxq 'Scanner: govulncheck@v1.11.0' govulncheck.version || {
        echo "Use the scanner versions in RELEASE.md" >&2
        exit 1
    }

SYFT_FILE_METADATA_SELECTION=all syft scan dir:artifacts --source-name loxilb-agent \
    --source-version "$revision" -o spdx-json=agent.spdx.json 2>syft.log
python3 - <<'PY'
import json
from pathlib import Path

bom = json.loads(Path('agent.spdx.json').read_text())
hashes = {f['fileName']: c['checksumValue'] for f in bom['files']
          for c in f['checksums'] if c['algorithm'] == 'SHA256'}
for line in Path('SHA256SUMS').read_text().splitlines():
    digest, path = line.split('  ', 1)
    if hashes.get(path) != digest:
        raise SystemExit(f'SBOM missing or mismatched digest for {path}')
if 'stdlib' not in {p['name'] for p in bom['packages']}:
    raise SystemExit('No Go standard library found in SBOM')
PY

# Text mode preserves govulncheck's non-zero finding status.
go_rc=0
govulncheck -mode=binary artifacts/loxilb-agent > govulncheck.txt 2>govulncheck.log || go_rc=$?
source_rc=0
(cd "$source_dir" && govulncheck ./...) > source.txt 2>source.log || source_rc=$?
(cd "$source_dir" && sha256sum --quiet -c "$report/modules.sha256")
grype_rc=0
grype "sbom:agent.spdx.json" --fail-on high -o json > grype.json 2>grype.log || grype_rc=$?
printf 'binary=%d source=%d grype=%d\n' "$go_rc" "$source_rc" "$grype_rc" | tee status.txt
if (( (go_rc != 0 && go_rc != 3) ||
      (source_rc != 0 && source_rc != 3) || (grype_rc != 0 && grype_rc != 2) )); then
    echo 'Scan incomplete. Review private logs.' >&2
    exit 1
fi
grype db status > grype-db.txt
(cd artifacts && sha256sum --quiet -c ../SHA256SUMS)
if (( go_rc || source_rc || grype_rc )); then
    echo 'Findings require review before release.' >&2
    exit 2
fi
echo 'Security checks passed.'
