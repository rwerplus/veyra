#!/usr/bin/env bash
# Called only by remote CI. React builds embed the prevalidated frontend/dist.
set -euo pipefail

version="${1:?missing version}"
[[ "$version" =~ ^[0-9A-Za-z]+([.\-][0-9A-Za-z]+)*$ ]]
: "${GOOS:?GOOS must be specified}" "${GOARCH:?GOARCH must be specified}" "${BUILD_TAGS:?BUILD_TAGS must be specified}"

mkdir -p dist/release
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
ldflags="-s -w -X main.version=$version"
test -s LICENSE
mkdir -p "$stage/licenses"
cp LICENSE "$stage/licenses/Velora-LICENSE"
cp THIRD_PARTY_NOTICES.md "$stage/licenses/THIRD_PARTY_NOTICES.md"
# Ship the notices from the exact resolved module graph; module paths are
# sanitized only for directory names. No credentials or runtime config.
go mod download -json all | jq -r 'select(.Dir != null) | [.Path,.Version,.Dir] | @tsv' > "$stage/modules.tsv"
while IFS=$'\t' read -r mod version_dir dir; do
  [[ -n "$dir" ]] || continue
  if [[ "$GOOS" == windows ]]; then dir="$(cygpath -u "$dir")"; fi
  safe="$(printf '%s@%s' "$mod" "$version_dir" | tr '/:' '__')"
  dest="$stage/licenses/$safe"
  mkdir -p "$dest"
  find "$dir" -maxdepth 1 -type f \( -iname 'LICENSE*' -o -iname 'COPYING*' -o -iname 'NOTICE*' \) -exec cp '{}' "$dest/" \;
done < "$stage/modules.tsv"
rm "$stage/modules.tsv"

if [[ ",$BUILD_TAGS," == *,reactui,* ]]; then
  test -s frontend/dist/index.html
  node scripts/collect-frontend-licenses.mjs "$stage/licenses/frontend"
  cp frontend/SHADCN-LICENSE.txt "$stage/licenses/frontend/shadcn-ui-LICENSE.txt"
fi

# Package every original notice verbatim in one readable file rather than
# exposing hundreds of dependency directories beside the executable.
# Collect the complete file list before opening the output; find and cat
# errors are fatal. Keep module identity and original filenames for attribution.
source_sha="$(git rev-parse HEAD)"
[[ "$source_sha" =~ ^[0-9a-f]{40}$ ]]
notice_list="$stage/notice-paths.nul"
find "$stage/licenses" -type f -print0 > "$notice_list"
notice_count=0
{
  printf 'Velora %s — consolidated license and third-party notices\n' "$version"
  printf 'Exact source: https://github.com/rwerplus/veyra/tree/%s\n' "$source_sha"
  printf 'Original texts follow without removing copyright or NOTICE content.\n'
  while IFS= read -r -d '' notice; do
    relative="${notice#"$stage/licenses/"}"
    printf '\n================================================================\n'
    printf '%s\n' "$relative"
    printf '================================================================\n'
    cat "$notice"
    printf '\n'
    notice_count=$((notice_count + 1))
  done < "$notice_list"
  printf '\nConsolidated notice file count: %s\n' "$notice_count"
} > "$stage/LICENSES.txt"
[[ "$notice_count" -ge 3 ]]
test -s "$stage/LICENSES.txt"
grep -Fx 'Velora-LICENSE' "$stage/LICENSES.txt" >/dev/null
grep -Fx 'THIRD_PARTY_NOTICES.md' "$stage/LICENSES.txt" >/dev/null
if [[ ",$BUILD_TAGS," == *,reactui,* ]]; then
  grep -Fx 'frontend/shadcn-ui-LICENSE.txt' "$stage/LICENSES.txt" >/dev/null
  grep -Fx 'frontend/dependencies.json' "$stage/LICENSES.txt" >/dev/null
fi
rm "$notice_list"
# Only our private package staging directory is removed, never source notices.
rm -rf "$stage/licenses"

case "$GOOS" in
  windows)
    ldflags="$ldflags -H=windowsgui"
    [[ "$GOARCH" == amd64 || "$GOARCH" == arm64 ]]
    # Embed the real Explorer/shortcut icon in the PE resource table.
    # Pin the official build-only resource tool; it is not a client dependency.
    go install github.com/tc-hib/go-winres@v0.3.3
    rsrc="cmd/veyra/veyra_brand_windows_$GOARCH.syso"
    test ! -e "$rsrc"
    trap 'rm -f "$rsrc"; rm -rf "$stage"' EXIT
    manifest=none
    if [[ ",$BUILD_TAGS," == *,reactui,* ]]; then manifest=gui; fi
    # GUI manifest: per-monitor DPI v2, common controls, as-invoker (no UAC elevation).
    go run ./cmd/velora-icon "$stage/velora.ico"
    go-winres simply --arch "$GOARCH" --manifest "$manifest" --icon "$stage/velora.ico" --out cmd/veyra/veyra_brand
    rm -f "$stage/velora.ico"
    test -s "$rsrc"
    go build -tags "$BUILD_TAGS" -trimpath -buildvcs=false -ldflags "$ldflags" -o "$stage/velora.exe" ./cmd/veyra
    rm -f "$rsrc"
    # Verify the compiled executable contains a group icon resource, not just an
    # application window icon or a separate PNG next to the executable.
    go-winres extract --dir "$stage/resource-check" "$stage/velora.exe"
    jq -e 'has("RT_GROUP_ICON")' "$stage/resource-check/winres.json" >/dev/null
    rm -rf "$stage/resource-check"
    # Compress-Archive is provided by the native Windows runner (including ARM64).
    # Git Bash paths are converted to native paths explicitly.
    src="$(cygpath -aw "$stage")"
    dst="$(cygpath -aw "dist/release/Velora-$version-windows-$GOARCH.zip")"
    VEYRA_PACKAGE_SRC="$src" VEYRA_PACKAGE_DST="$dst" pwsh -NoProfile -NonInteractive -Command '
      $ErrorActionPreference = "Stop"
      Compress-Archive -Path (Join-Path $env:VEYRA_PACKAGE_SRC "*") -DestinationPath $env:VEYRA_PACKAGE_DST
      '
    ;;
  darwin)
    [[ "$GOARCH" == amd64 || "$GOARCH" == arm64 ]]
    bundle="$stage/Velora.app"
    mkdir -p "$bundle/Contents/MacOS" "$bundle/Contents/Resources"
    iconset="$stage/Velora.iconset"
    mkdir -p "$iconset"
    for size in 16 32 128 256 512; do
      sips -z "$size" "$size" internal/brand/assets/app.png --out "$iconset/icon_${size}x${size}.png" >/dev/null
      double=$((size * 2))
      sips -z "$double" "$double" internal/brand/assets/app.png --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
    done
    iconutil -c icns "$iconset" -o "$bundle/Contents/Resources/Velora.icns"
    test -s "$bundle/Contents/Resources/Velora.icns"
    rm -rf "$iconset"
    go build -tags "$BUILD_TAGS" -trimpath -buildvcs=false -ldflags "$ldflags" -o "$bundle/Contents/MacOS/velora" ./cmd/veyra
    "$bundle/Contents/MacOS/velora" --version | grep -F "velora $version "
    # Use a valid numeric CFBundleShortVersionString for Apple's bundle metadata.
    # The executable itself still reports the complete prerelease string.
    bundle_version="${version%%-*}"
    if [[ ! "$bundle_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then bundle_version=0.0.0; fi
    cat > "$bundle/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleExecutable</key><string>velora</string>
  <key>CFBundleIdentifier</key><string>io.github.rwerplus.veyra</string>
  <key>CFBundleName</key><string>Velora</string>
  <key>CFBundleDisplayName</key><string>Velora</string>
  <key>CFBundleIconFile</key><string>Velora.icns</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleVersion</key><string>$bundle_version</string>
  <key>CFBundleShortVersionString</key><string>$bundle_version</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST
    plutil -lint "$bundle/Contents/Info.plist"
    mv "$stage/LICENSES.txt" "$bundle/Contents/Resources/LICENSES.txt"
    test -s "$bundle/Contents/Resources/LICENSES.txt"
    codesign --force --sign - "$bundle"
    codesign --verify --strict "$bundle"
    ln -s /Applications "$stage/Applications"
    hdiutil create -volname Velora -srcfolder "$stage" -format UDZO "dist/release/Velora-$version-macos-$GOARCH.dmg"
    hdiutil verify "dist/release/Velora-$version-macos-$GOARCH.dmg"
    ;;
  linux)
    [[ "$GOARCH" == amd64 || "$GOARCH" == arm64 ]]
    go build -tags "$BUILD_TAGS" -trimpath -buildvcs=false -ldflags "$ldflags" -o "$stage/velora" ./cmd/veyra
    "$stage/velora" --version | grep -F "velora $version "
    cp internal/brand/assets/app-512.png "$stage/veyra.png"
    cp internal/brand/assets/app-fast.svg "$stage/veyra.svg"
    tar -C "$stage" -czf "dist/release/Velora-$version-linux-$GOARCH.tar.gz" velora LICENSES.txt veyra.png veyra.svg
    tar -tzf "dist/release/Velora-$version-linux-$GOARCH.tar.gz" | grep -Fx velora
    tar -tzf "dist/release/Velora-$version-linux-$GOARCH.tar.gz" | grep -Fx LICENSES.txt

    # A standard Debian installer for applications; no postinst script, root
    # service, automatic proxy changes or privileged permissions.
    root="$stage/deb"
    mkdir -p "$root/DEBIAN" "$root/usr/bin" "$root/usr/share/applications" "$root/usr/share/doc/veyra"
    install -m 644 "$stage/LICENSES.txt" "$root/usr/share/doc/veyra/LICENSES.txt"
    install -m 755 "$stage/velora" "$root/usr/bin/velora"
    install -D -m 644 "$stage/veyra.png" "$root/usr/share/icons/hicolor/512x512/apps/veyra.png"
    install -D -m 644 "$stage/veyra.svg" "$root/usr/share/icons/hicolor/scalable/apps/veyra.svg"
    # Debian prereleases sort before their future stable release. Construct the
    # literal tilde instead of using Bash replacement (which expands it to HOME).
    deb_version="$version"
    if [[ "$version" == dev-* ]]; then
      deb_version="0.0.0~dev.${version#dev-}"
    elif [[ "$version" == *-* ]]; then
      deb_version="${version%%-*}~${version#*-}"
    fi
    dpkg --validate-version "$deb_version"
    cat > "$root/DEBIAN/control" <<CONTROL
Package: veyra
Version: $deb_version
Section: net
Priority: optional
Architecture: $GOARCH
Maintainer: Velora maintainers
Depends: libxcb1, libxcb-cursor0, libxcb-render0, libxcb-xfixes0, libxcb-shape0, libxcb-sync1, libpango-1.0-0, libpangocairo-1.0-0, libpangoft2-1.0-0, libcairo2
Recommends: libvulkan1, fonts-noto-cjk
Description: Velora native desktop network client
 Native GUI with an isolated embedded sing-box core.
CONTROL
    cat > "$root/usr/share/applications/io.github.rwerplus.veyra.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=Velora
Exec=velora
Icon=veyra
StartupWMClass=velora
Terminal=false
Categories=Network;
DESKTOP
    dpkg-deb --root-owner-group --build "$root" "dist/release/Velora-$version-linux-$GOARCH.deb"
    dpkg-deb --info "dist/release/Velora-$version-linux-$GOARCH.deb"
    ;;
  *) echo "Unsupported target: $GOOS/$GOARCH" >&2; exit 1 ;;
esac
