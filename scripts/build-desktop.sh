#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

version="${1:-dev}"
product_version="$version"
if [[ "$version" == dev ]]; then product_version=0.0.0; fi
if ! [[ "$product_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo 'Expected a version in MAJOR.MINOR.PATCH format or dev.' >&2
  exit 1
fi
ldflags="-s -w -X main.version=$version"
mkdir -p build/bin

case "$(go env GOOS)" in
  linux)
    CGO_ENABLED=1 go build -trimpath -tags production,gtk3 -ldflags "$ldflags" -o build/bin/degu .
    ;;
  darwin)
    min="${DEGU_MACOS_MIN_VERSION:-12.0}"
    export MACOSX_DEPLOYMENT_TARGET="$min"
    export CGO_CFLAGS="-mmacosx-version-min=$min"
    export CGO_LDFLAGS="-mmacosx-version-min=$min"
    app=build/bin/degu.app
    mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
    CGO_ENABLED=1 go build -trimpath -tags production -ldflags "$ldflags" -o "$app/Contents/MacOS/degu" .
    sed -e "s/@VERSION@/$product_version/g" -e "s/@MACOS_MIN@/$min/g" \
      build/darwin/Info.plist.in > "$app/Contents/Info.plist"
    wails3 generate icons -input build/appicon.png \
      -macfilename "$app/Contents/Resources/iconfile.icns" -windowsfilename build/bin/icon.ico
    plutil -lint "$app/Contents/Info.plist"
    xcrun vtool -show-build "$app/Contents/MacOS/degu" | awk -v want="$min" '
      $1 == "minos" && $2 == want { found = 1 }
      END { exit !found }
    '
    codesign --force --sign - "$app"
    codesign --verify --deep --strict --verbose=2 "$app"
    ;;
  windows)
    arch="$(go env GOARCH)"
    resource="degu_windows_$arch.syso"
    trap 'rm -f "$resource"' EXIT
    wails3 generate icons -input build/appicon.png \
      -macfilename build/bin/icon.icns -windowsfilename build/bin/icon.ico
    sed "s/@VERSION@/$product_version/g" build/windows/info.json.in > build/bin/info.json
    sed "s/@VERSION@/$product_version/g" build/windows/wails.exe.manifest.in > build/bin/degu.exe.manifest
    wails3 generate syso -arch "$arch" -icon build/bin/icon.ico \
      -manifest build/bin/degu.exe.manifest -info build/bin/info.json -out "$resource"
    CGO_ENABLED=0 go build -trimpath -tags production -ldflags "$ldflags -H windowsgui" -o build/bin/degu.exe .
    ;;
  *)
    echo 'Run this build on Linux, macOS, or Windows.' >&2
    exit 1
    ;;
esac
