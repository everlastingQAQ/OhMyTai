#!/usr/bin/env bash
# Fixed-input build of OhMyTai.exe from a single commit or an extracted source ZIP.
# The repository is only read.
#
#   build.sh repo <repo-dir> <commit> <out-dir>   assemble with git archive, write the source ZIP, build
#   build.sh src  <src-dir> <out-dir>             build an assembled tree (e.g. the extracted source ZIP)
#
# Needs: Go >= 1.26 with matching Unicode data (see BUILD.md), cmp, Node >= 22.18 with npm, python3,
# and either network access to the public Go proxy and npm registry or
# warm caches (GOMODCACHE, GOPROXY, npm_config_cache are honoured).
# Options (env): OHMYTAI_TEST=1 also runs native no-CGO Go tests for backend and desktop.
set -euo pipefail

VERSION=0.2.200
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ARCHIVE_DOCS=(LICENSE THIRD_PARTY_NOTICES.md docs/USER_GUIDE.md docs/time-rules.md docs/windows-collector.md)
py() { PYTHONDONTWRITEBYTECODE=1 python3 -I "$@"; }
log() { printf '== %s\n' "$*" >&2; }

assemble() {
  local repo="$1" commit="$2" out="$3"
  commit="$(git -C "$repo" rev-parse --verify "$commit^{commit}")"
  local bt ft dt
  bt="$(git -C "$repo" rev-parse "$commit:backend")"
  ft="$(git -C "$repo" rev-parse "$commit:frontend")"
  dt="$(git -C "$repo" rev-parse "$commit:desktop")"
  # every input must be a plain 100644 blob: tree ids are rechecked from contents alone
  local odd; odd="$(git -C "$repo" ls-tree -r "$commit" backend frontend desktop "${ARCHIVE_DOCS[@]}" | awk '$1 != "100644"')"
  [[ -z "$odd" ]] || { echo "inputs with other modes (exec bit or symlink):" >&2; echo "$odd" >&2; exit 1; }
  local before; before="$(git -C "$repo" status --porcelain --ignored | sha256sum)"
  mkdir "$out/src"
  log "git archive $commit backend frontend desktop ${ARCHIVE_DOCS[*]}"
  git -C "$repo" archive --format=tar "$commit" backend frontend desktop "${ARCHIVE_DOCS[@]}" | tar -x -C "$out/src"
  cp "$out/src/desktop/build/BUILD.md" "$out/src/BUILD.md"
  local ct; ct="$(git -C "$repo" show -s --format=%ct "$commit")"
  py "$HERE/manifest.py" sources "$out/src" "$out/src/SOURCES.json" \
    commit="$commit" backend_tree="$bt" frontend_tree="$ft" desktop_tree="$dt" \
    commit_time="$ct"
  local after; after="$(git -C "$repo" status --porcelain --ignored | sha256sum)"
  [[ "$before" == "$after" ]] || { echo "repository status changed during assembly" >&2; exit 1; }
  echo "$before" > "$out/repo-status.sha256"
  py "$HERE/manifest.py" zip "$out/src" "$out/OhMyTai-src.zip"
}

build() {
  local src="$1" out="$2"
  src="$(cd "$src" && pwd)"; mkdir -p "$out"; out="$(cd "$out" && pwd)"
  py "$src/desktop/build/manifest.py" verify "$src"
  # Build in a copy so the input tree stays as archived.
  local w="$out/work"
  mkdir "$w"
  cp -a "$src/." "$w/"
  local commit ct
  commit="$(py -c 'import json,sys;print(json.load(open(sys.argv[1]))["commit"])' "$w/SOURCES.json")"
  ct="$(py -c 'import json,sys;print(json.load(open(sys.argv[1])).get("commitTime",0))' "$w/SOURCES.json")"
  local build_id="${VERSION}+${commit:0:12}"

  log "check the settings UI against the host Unicode rules"
  ( cd "$w/desktop"
    GOWORK=off GOTOOLCHAIN=local go run -mod=readonly -buildvcs=false ./tools/genapptext >"$out/app-text.generated.ts" )
  cmp "$out/app-text.generated.ts" "$w/frontend/src/desktop/app-text.generated.ts" ||
    { echo 'Host Unicode data differ from the checked-in settings UI. See BUILD.md.' >&2; exit 1; }

  log "frontend: npm ci, typecheck, test, build"
  ( cd "$w/frontend"
    npm ci --ignore-scripts --no-audit --no-fund >"$out/npm-ci.log" 2>&1
    npm run typecheck >"$out/frontend-typecheck.log" 2>&1
    npm test >"$out/frontend-test.log" 2>&1
    npm run build >"$out/frontend-build.log" 2>&1 )
  local dist="$w/desktop/internal/ui/dist"
  find "$dist" -mindepth 1 ! -name .keep -exec rm -rf {} +
  cp -a "$w/frontend/dist/." "$dist/"
  ( cd "$dist" && find . -type f ! -name .keep | LC_ALL=C sort | xargs sha256sum ) > "$out/assets.sha256"

  log "go: resources, vet, build (GOOS=windows GOARCH=amd64 CGO_ENABLED=0)"
  export GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly
  if [[ "${OHMYTAI_TEST:-0}" == 1 ]]; then
    ( cd "$w/backend" && CGO_ENABLED=0 go test -count=1 ./... >"$out/backend-go-test.log" 2>&1 )
  fi
  ( cd "$w/desktop"
    # module zips are checked against go.sum (-mod=readonly) and the checksum database on download
    go mod download -json > "$out/go-mod-download.json"
    go run ./tools/mkres -o cmd/ohmytai/rsrc_windows_amd64.syso -version "$VERSION" -build "$build_id" -time "$ct"
    # the helper the browser starts goes inside OhMyTai.exe, so it is built first.
    # It is a console program on purpose: the browser starts it through cmd.exe,
    # which is sure to wait only for such a one, and the helper is let in only
    # while cmd.exe links it to the browser. It shows no window: it takes over
    # the console the browser started hidden.
    GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -buildvcs=false -tags production -ldflags "-s -w" \
      -o internal/browsersetup/payload/browserhost.exe ./cmd/browserhost
    py "$w/desktop/build/pecheck.py" internal/browsersetup/payload/browserhost.exe > "$out/pecheck-browserhost.json"
    grep -q '"subsystem": "WINDOWS_CUI"' "$out/pecheck-browserhost.json" || { echo "the helper is not a console program" >&2; exit 1; }
    GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet -tags production ./... >"$out/go-vet-windows.log" 2>&1
    if [[ "${OHMYTAI_TEST:-0}" == 1 ]]; then
      CGO_ENABLED=0 go test -count=1 ./... >"$out/go-test.log" 2>&1
    fi
    local flags=(-trimpath -buildvcs=false -tags production)
    local x="-X ohmytai/desktop/internal/launch.Build=$build_id"
    GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build "${flags[@]}" -ldflags "-H windowsgui -s -w $x" -o "$out/OhMyTai.exe" ./cmd/ohmytai
    # unstripped twin, only to list package init functions (not shipped)
    GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build "${flags[@]}" -ldflags "-H windowsgui $x" -o "$w/analysis.exe" ./cmd/ohmytai
    go tool nm "$w/analysis.exe" | awk '$2=="T" && $3 ~ /\.init(\.[0-9]+)?$/ && $3 !~ /\(/ {sub(/\.init(\.[0-9]+)?$/,"",$3); sub(/\.map$/,"",$3); print $3}' | LC_ALL=C sort -u > "$out/init-packages.txt"
    # go version prints its argument in the first line of the shipped manifest.
    (cd "$out" && go version -m OhMyTai.exe) > "$out/go-version-m.txt"
    go list -m all > "$out/go-list-m-all.txt"
    GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go list -tags production -deps ./internal/ui |
      awk '/^ohmytai\/backend\/|^modernc\.org\/sqlite|^ohmytai\/desktop\/internal\/(bg|supervisor|hostapi)$/' > "$out/ui-forbidden-deps.txt"
    GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go list -tags production -deps ./internal/bg |
      awk '/^github\.com\/wailsapp\//' > "$out/bg-wails-deps.txt"
  )
  [[ ! -s "$out/ui-forbidden-deps.txt" ]] || { echo "ui links the store" >&2; exit 1; }
  [[ ! -s "$out/bg-wails-deps.txt" ]] || { echo "background links Wails" >&2; exit 1; }
  # the backend's own requirements must be selected unchanged
  ( cd "$w/backend" && GOWORK=off go list -m all ) > "$out/backend-list-m-all.txt"
  py - "$out/backend-list-m-all.txt" "$out/go-list-m-all.txt" > "$out/backend-deps-check.txt" <<'EOF'
import sys
b = dict(l.split()[:2] for l in open(sys.argv[1]) if len(l.split()) >= 2)
d = dict(l.split()[:2] for l in open(sys.argv[2]) if len(l.split()) >= 2)
bad = [f"{m} backend={v} desktop={d.get(m)}" for m, v in b.items() if d.get(m) != v]
print("\n".join(bad) if bad else "unchanged: every backend module is selected at the backend's version")
sys.exit(1 if bad else 0)
EOF

  log "checks: PE, imports, resources"
  py "$w/desktop/build/pecheck.py" "$out/OhMyTai.exe" --expect > "$out/pecheck.json"
  file "$out/OhMyTai.exe" > "$out/file.txt" 2>/dev/null || true

  local gov nodev npmv
  gov="$(go version)"; nodev="$(node --version)"; npmv="$(npm --version)"
  py "$w/desktop/build/manifest.py" manifest "$out/build-manifest.json" \
    product=OhMyTai version="$VERSION" build="$build_id" goos=windows goarch=amd64 cgo=0 \
    go="$gov" node="$nodev" npm="$npmv" wails=v3.1.0 tags=production \
    ldflags="-H windowsgui -s -w -X ohmytai/desktop/internal/launch.Build=$build_id" \
    file=sources:"$w/SOURCES.json" file=pe:"$out/pecheck.json" \
    lines=initPackages:"$out/init-packages.txt" lines=modules:"$out/go-version-m.txt" \
    lines=assets:"$out/assets.sha256" lines=backendDeps:"$out/backend-deps-check.txt" \
    sha256=exe:"$out/OhMyTai.exe" sha256=browserhost:"$w/desktop/internal/browsersetup/payload/browserhost.exe"
  cp "$w/LICENSE" "$out/LICENSE"
  cp "$w/THIRD_PARTY_NOTICES.md" "$out/THIRD_PARTY_NOTICES.md"
  cp "$w/docs/USER_GUIDE.md" "$out/USER_GUIDE.md"
  local sums=("$out/OhMyTai.exe" "$out/build-manifest.json" "$out/LICENSE" "$out/THIRD_PARTY_NOTICES.md" "$out/USER_GUIDE.md")
  [[ -f "$out/OhMyTai-src.zip" ]] && sums+=("$out/OhMyTai-src.zip")
  py "$w/desktop/build/manifest.py" sums "$out/SHA256SUMS" "${sums[@]}"
  rm -f "$w/analysis.exe"
  log "done: $out/OhMyTai.exe"
  cat "$out/SHA256SUMS"
}

case "${1:-}" in
  repo) [[ $# == 4 ]] || { sed -n '2,15p' "$0"; exit 2; }
        mkdir -p "$4"; out="$(cd "$4" && pwd)"
        assemble "$2" "$3" "$out"
        build "$out/src" "$out" ;;
  src)  [[ $# == 3 ]] || { sed -n '2,15p' "$0"; exit 2; }
        build "$2" "$3" ;;
  *)    sed -n '2,15p' "$0"; exit 2 ;;
esac
