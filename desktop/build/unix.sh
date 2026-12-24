#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(node -p 'require("./build/versions.json").desktop')
url=$(node -p 'require("./build/versions.json").unix.source')
digest=$(node -p 'require("./build/versions.json").unix.sha256')
out="$PWD/build/out"
mkdir -p "$out"
stage=$(mktemp -d "$out/stage-XXXXXX")
case "$(uname -sm)" in
  "Linux x86_64") app="$stage/pkg/opt/linkradar" ;;
  "Darwin arm64"|"Darwin x86_64")
    arch=$(uname -m)
    export MACOSX_DEPLOYMENT_TARGET=14.0
    export CGO_CFLAGS="-O2 -g -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
    export CGO_LDFLAGS="-O2 -g -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
    app="$stage/LinkRadar.app/Contents/MacOS" ;;
  *) echo "Expected Ubuntu x86_64 or macOS arm64/x86_64" >&2; exit 1 ;;
esac
mkdir -p "$app"
curl -fLSs --retry 3 "$url" -o "$stage/source.tar.bz2"
echo "$digest  $stage/source.tar.bz2" | shasum -a 256 -c -
tar -xjf "$stage/source.tar.bz2" -C "$stage"
(
 cd "$stage"/postgresql-*
 ./configure --prefix="$app/pgsql" --without-icu --without-readline --disable-nls
 make -j4
 make install
 cp COPYRIGHT "$app/pgsql/"
)
if [[ "$(uname)" = Linux ]]; then
 bash build/relocate.sh "$app/pgsql"
else
 python3 build/relocate-macos.py "$app/pgsql"
fi
wails3 generate bindings -ts -i
(cd frontend && npm ci && npm run build)
go build -tags production -trimpath -ldflags '-s -w' -o "$app/LinkRadar" .
go build -trimpath -ldflags '-s -w' -o "$app/linkradar-agent" ./cmd/agent
cp ../LICENSE ../NOTICE.md "$app/"
LR_TEST_PG_BIN="$app/pgsql/bin" LR_TEST_BUNDLE="$app" go test -count=1 ./internal/pgmanager ./internal/client
if [[ "$(uname)" = Darwin ]]; then
 mkdir -p "$app/../Resources"
 cp build/LinkRadar.icns "$app/../Resources/"
 cp build/Info.plist "$app/../Info.plist"
 identity="-"
 # macOS ships Bash 3.2, where expanding an empty array trips nounset.
 signing=(--timestamp=none)
 channel=internal
 if [[ "${RELEASE:-0}" = 1 ]]; then
  identity="${MAC_SIGN_IDENTITY:?missing signing identity}"
  : "${NOTARY_PROFILE:?missing notary credentials}"
  signing=(--timestamp --options runtime)
  channel=signed
 fi
 while IFS= read -r -d '' path; do
   if file -b "$path" | grep -q Mach-O; then
    lipo "$path" -verify_arch "$arch"
    if otool -L "$path" | tail -n +2 | grep -E '(/opt/homebrew/|/usr/local/|/stage-)'; then exit 1; fi
    # Signing the host implicitly signs the enclosing app. Finish staging first.
    if [[ "$path" != "$app/LinkRadar" ]]; then
      codesign --force --sign "$identity" "${signing[@]}" "$path"
    fi
   fi
 done < <(find "$app" -type f -print0)
 # Only the host and helper executables belong in the signed code directory.
 mv "$app/pgsql" "$app/LICENSE" "$app/NOTICE.md" "$app/../Resources/"
 node build/manifest.mjs "$app"
 codesign --force --sign "$identity" "${signing[@]}" "$stage/LinkRadar.app"
 codesign --verify --strict --deep "$stage/LinkRadar.app"
 LR_TEST_PG_BIN="$app/../Resources/pgsql/bin" LR_TEST_BUNDLE="$app" go test -count=1 ./internal/pgmanager ./internal/client
 dmg="$out/LinkRadar-$version-$arch-$channel.dmg"
 mkdir "$stage/image"
 mv "$stage/LinkRadar.app" "$stage/image/"
 ln -s /Applications "$stage/image/Applications"
 hdiutil create -volname LinkRadar -srcfolder "$stage/image" -format UDZO "$dmg"
 hdiutil verify "$dmg"
 if [[ "$channel" = signed ]]; then
  codesign --sign "$identity" --timestamp "$dmg"
  xcrun notarytool submit "$dmg" --keychain-profile "$NOTARY_PROFILE" --wait
  xcrun stapler staple "$dmg"
  xcrun stapler validate "$dmg"
 fi
 shasum -a 256 "$dmg"
else
 node build/manifest.mjs "$app"
 node build/manifest.mjs "$app" verify
 mkdir -p "$stage/pkg/DEBIAN" "$stage/pkg/usr/share/applications" "$stage/pkg/usr/share/pixmaps"
 cp icon.png "$stage/pkg/usr/share/pixmaps/linkradar.png"
 cp build/linkradar.desktop "$stage/pkg/usr/share/applications/"
 cat > "$stage/pkg/DEBIAN/control" <<EOF
Package: linkradar-desktop
Version: $version
Architecture: amd64
Maintainer: LinkRadar developers
Depends: libgtk-4-1, libwebkitgtk-6.0-4, libsecret-1-0, libayatana-appindicator3-1, libglib2.0-0t64, libstdc++6, zlib1g
Description: LinkRadar desktop with private PostgreSQL runtime
EOF
 deb="$out/linkradar-desktop_${version}_amd64.deb"
 dpkg-deb --root-owner-group --build "$stage/pkg" "$deb"
 dpkg-deb --info "$deb"
 if [[ "${RELEASE:-0}" = 1 ]]; then
  gpg --local-user "${SIGN_KEY:?missing signing key}" --detach-sign "$deb"
  gpg --verify "$deb.sig" "$deb"
 fi
 sha256sum "$deb"
fi
