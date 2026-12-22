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
cp LICENSE "$stage/licenses/Veyra-LICENSE"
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
    go-winres simply --arch "$GOARCH" --manifest "$manifest" --icon internal/brand/assets/app-512.png --out cmd/veyra/veyra_brand
    test -s "$rsrc"
    go build -tags "$BUILD_TAGS" -trimpath -buildvcs=false -ldflags "$ldflags" -o "$stage/veyra.exe" ./cmd/veyra
    rm -f "$rsrc"
    # Verify the compiled executable contains a group icon resource, not just an
    # application window icon or a separate PNG next to the executable.
    go-winres extract --dir "$stage/resource-check" "$stage/veyra.exe"
    jq -e 'has("RT_GROUP_ICON")' "$stage/resource-check/winres.json" >/dev/null
    rm -rf "$stage/resource-check"
    # Compress-Archive is provided by the native Windows runner (including ARM64).
    # Git Bash paths are converted to native paths explicitly.
    src="$(cygpath -aw "$stage")"
    dst="$(cygpath -aw "dist/release/Veyra-$version-windows-$GOARCH.zip")"
    VEYRA_PACKAGE_SRC="$src" VEYRA_PACKAGE_DST="$dst" pwsh -NoProfile -NonInteractive -Command '
      $ErrorActionPreference = "Stop"
      Compress-Archive -Path (Join-Path $env:VEYRA_PACKAGE_SRC "*") -DestinationPath $env:VEYRA_PACKAGE_DST
      '
    ;;
  darwin)
    [[ "$GOARCH" == amd64 || "$GOARCH" == arm64 ]]
    bundle="$stage/Veyra.app"
    mkdir -p "$bundle/Contents/MacOS" "$bundle/Contents/Resources"
    iconset="$stage/Veyra.iconset"
    mkdir -p "$iconset"
    for size in 16 32 128 256 512; do
      sips -z "$size" "$size" internal/brand/assets/app.png --out "$iconset/icon_${size}x${size}.png" >/dev/null
      double=$((size * 2))
      sips -z "$double" "$double" internal/brand/assets/app.png --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
    done
    iconutil -c icns "$iconset" -o "$bundle/Contents/Resources/Veyra.icns"
    test -s "$bundle/Contents/Resources/Veyra.icns"
    rm -rf "$iconset"
    go build -tags "$BUILD_TAGS" -trimpath -buildvcs=false -ldflags "$ldflags" -o "$bundle/Contents/MacOS/veyra" ./cmd/veyra
    "$bundle/Contents/MacOS/veyra" --version | grep -F "veyra $version "
    # Use a valid numeric CFBundleShortVersionString for Apple's bundle metadata.
    # The executable itself still reports the complete prerelease string.
    bundle_version="${version%%-*}"
    if [[ ! "$bundle_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then bundle_version=0.0.0; fi
    cat > "$bundle/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleExecutable</key><string>veyra</string>
  <key>CFBundleIdentifier</key><string>io.github.rwerplus.veyra</string>
  <key>CFBundleName</key><string>Veyra</string>
  <key>CFBundleDisplayName</key><string>Veyra</string>
  <key>CFBundleIconFile</key><string>Veyra.icns</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleVersion</key><string>$bundle_version</string>
  <key>CFBundleShortVersionString</key><string>$bundle_version</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST
    plutil -lint "$bundle/Contents/Info.plist"
    codesign --force --sign - "$bundle"
    codesign --verify --strict "$bundle"
    ln -s /Applications "$stage/Applications"
    hdiutil create -volname Veyra -srcfolder "$stage" -format UDZO "dist/release/Veyra-$version-macos-$GOARCH.dmg"
    hdiutil verify "dist/release/Veyra-$version-macos-$GOARCH.dmg"
    ;;
  linux)
    [[ "$GOARCH" == amd64 || "$GOARCH" == arm64 ]]
    go build -tags "$BUILD_TAGS" -trimpath -buildvcs=false -ldflags "$ldflags" -o "$stage/veyra" ./cmd/veyra
    "$stage/veyra" --version | grep -F "veyra $version "
    cp internal/brand/assets/app-512.png "$stage/veyra.png"
    cp internal/brand/assets/app-fast.svg "$stage/veyra.svg"
    tar -C "$stage" -czf "dist/release/Veyra-$version-linux-$GOARCH.tar.gz" veyra licenses veyra.png veyra.svg
    tar -tzf "dist/release/Veyra-$version-linux-$GOARCH.tar.gz" | grep -Fx veyra

    # A standard Debian installer for applications; no postinst script, root
    # service, automatic proxy changes or privileged permissions.
    root="$stage/deb"
    mkdir -p "$root/DEBIAN" "$root/usr/bin" "$root/usr/share/applications" "$root/usr/share/doc/veyra"
    cp -R "$stage/licenses/." "$root/usr/share/doc/veyra/"
    install -m 755 "$stage/veyra" "$root/usr/bin/veyra"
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
Maintainer: Veyra maintainers
Depends: libxcb1, libxcb-cursor0, libxcb-render0, libxcb-xfixes0, libxcb-shape0, libxcb-sync1, libpango-1.0-0, libpangocairo-1.0-0, libpangoft2-1.0-0, libcairo2
Recommends: libvulkan1, fonts-noto-cjk
Description: Veyra native desktop network client
 Native GUI with an isolated embedded sing-box core.
CONTROL
    cat > "$root/usr/share/applications/io.github.rwerplus.veyra.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=Veyra
Exec=veyra
Icon=veyra
StartupWMClass=veyra
Terminal=false
Categories=Network;
DESKTOP
    dpkg-deb --root-owner-group --build "$root" "dist/release/Veyra-$version-linux-$GOARCH.deb"
    dpkg-deb --info "dist/release/Veyra-$version-linux-$GOARCH.deb"
    ;;
  *) echo "Unsupported target: $GOOS/$GOARCH" >&2; exit 1 ;;
esac
