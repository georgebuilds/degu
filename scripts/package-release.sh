#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

version="${1:?usage: bash scripts/package-release.sh VERSION}"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
tag="v$version"
platform="$(go env GOOS)"
arch="$(go env GOARCH)"
mkdir -p release

build_cli() {
  local target_arch="$1" suffix="${2:-}"
  CGO_ENABLED=0 GOARCH="$target_arch" go build -trimpath \
    -ldflags "-s -w -X main.version=$version" \
    -o "release/degu-cli-$tag-$platform-$target_arch$suffix" ./cmd/degu
}

case "$platform/$arch" in
  linux/amd64)
    gui="degu-$tag-linux-amd64.tar.gz"
    tar -C build/bin -czf "release/$gui" degu
    build_cli amd64
    build_cli arm64
    ;;
  darwin/arm64)
    gui="degu-$tag-darwin-arm64.zip"
    ditto -c -k --keepParent --sequesterRsrc build/bin/degu.app "release/$gui"
    build_cli arm64
    codesign --force --sign - "release/degu-cli-$tag-darwin-arm64"
    codesign --verify --strict --verbose=2 "release/degu-cli-$tag-darwin-arm64"
    ;;
  windows/amd64)
    gui="degu-$tag-windows-amd64.zip"
    rm -f "release/$gui"
    (cd build/bin && 7z a "../../release/$gui" degu.exe)
    build_cli amd64 .exe
    ;;
  *)
    echo "Unsupported release platform $platform/$arch" >&2
    exit 1
    ;;
esac

cd release
for file in "$gui" degu-cli-"$tag"-"$platform"-"$arch"*; do
  [[ "$file" == *.sha256 ]] && continue
  if [[ "$platform" == darwin ]]; then
    shasum -a 256 "$file" > "$file.sha256"
  else
    sha256sum "$file" > "$file.sha256"
  fi
done
if [[ "$platform" == linux ]]; then
  file="degu-cli-$tag-linux-arm64"
  sha256sum "$file" > "$file.sha256"
fi
