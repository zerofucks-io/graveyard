#!/usr/bin/env bash
# Builds every download into dist/. Usage: scripts/build.sh <version>
set -euo pipefail
version=${1:?usage: scripts/build.sh <version>}
cd "$(dirname "$0")/.."
rm -rf dist
mkdir dist
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

build() {
  local os=$1 arch=$2 name=$3
  local dir="$stage/$name" exe=graveyard
  [ "$os" = windows ] && exe=graveyard.exe
  mkdir -p "$dir/licenses"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$dir/$exe" .
  cp README.md LICENSE "$dir/"
  cp internal/share/fonts/*-OFL.txt "$dir/licenses/"
  cp "$(go env GOROOT)/LICENSE" "$dir/licenses/go.txt"
  # The notices of every library compiled into this binary.
  GOOS=$os GOARCH=$arch go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' . | sort -u |
    while read -r path src; do
      [ -n "$path" ] || continue
      find "$src" -maxdepth 1 -type f -iname 'LICENSE*' -exec cp {} "$dir/licenses/${path//\//-}.txt" \;
      [ -f "$dir/licenses/${path//\//-}.txt" ] || { echo "no license found for $path" >&2; exit 1; }
    done
  chmod -R u+w "$dir"
  if [ "$os" = windows ]; then
    (cd "$stage" && zip -qr - "$name") > "dist/$name.zip"
  else
    tar -C "$stage" -czf "dist/$name.tar.gz" "$name"
  fi
}

for target in linux/amd64/linux-x64 linux/arm64/linux-arm64 darwin/arm64/macos-apple-silicon \
  darwin/amd64/macos-intel windows/amd64/windows-x64 windows/arm64/windows-arm64; do
  IFS=/ read -r os arch label <<< "$target"
  build "$os" "$arch" "graveyard-$label"
done
(cd dist && sha256sum graveyard-* > SHA256SUMS.txt)
