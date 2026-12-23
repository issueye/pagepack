#!/usr/bin/env bash
# Cross-compile PagePack single binaries for Windows/macOS/Linux.
# Usage: scripts/build.sh
# Output: dist/pagepack-<os>-<arch>[.exe]
set -euo pipefail
cd "$(dirname "$0")/.."

mkdir -p dist
# Windows exe icon: generate .syso resources (pure Go, tools/genicon)
# into the main package for the windows builds, remove afterwards.
cleanup_syso() { rm -f pagepack_windows_*.syso; }
trap cleanup_syso EXIT
for arch in amd64 arm64; do
  go run ./tools/genicon -syso "$arch" -o "pagepack_windows_${arch}.syso"
done

for target in windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 linux/amd64 linux/arm64; do
  os="${target%/*}"; arch="${target#*/}"
  out="dist/pagepack-${os}-${arch}"
  ldflags="-s -w"
  if [ "$os" = "windows" ]; then out="${out}.exe"; ldflags="-s -w -H windowsgui"; fi
  echo "building ${out}"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "$ldflags" -o "$out" .
done
echo "done: dist/"
ls -lh dist/
