#!/usr/bin/env bash
# Internal Apple Silicon test image from a Linux build host. Use unix.sh on macOS for releases.
set -euo pipefail
cd "$(dirname "$0")/.."
[[ "$(uname -sm)" == "Linux x86_64" && "${RELEASE:-0}" == 0 ]] || exit 1
out="$PWD/build/out"
mkdir -p "$out"
work=$(mktemp -d "$out/macos-XXXXXX")
version=$(node -p 'require("./build/versions.json").desktop')
source=$(node -p 'require("./build/versions.json").macosInternal.source')
hash=$(node -p 'require("./build/versions.json").macosInternal.sha256')
archive=${MAC_PG_ARCHIVE:-$work/mac.zip}
if [[ ! -f "$archive" ]]; then curl -fsSL --retry 3 "$source" -o "$archive"; fi
echo "$hash  $archive" | sha256sum -c -
wails3 generate bindings -ts -i
(cd frontend && npm ci && npm run build)
app="$work/image/LinkRadar.app/Contents"
mac="$app/MacOS"
mkdir -p "$mac" "$app/Resources"
unzip -qo "$archive" 'pgsql/bin/*' 'pgsql/lib/*' 'pgsql/share/*' pgsql/server_license.txt pgsql/commandlinetools_3rd_party_licenses.txt -d "$mac"
# These optional modules require an external EDB language pack.
mkdir "$work/excluded"
for m in pltcl plperl plpython; do
 for f in "$mac"/pgsql/lib/postgresql/*"$m"* "$mac"/pgsql/share/postgresql/extension/*"$m"*; do
  if [[ -f "$f" ]]; then mv -- "$f" "$work/excluded/"; fi
 done
done
export GOOS=darwin GOARCH=arm64 CGO_ENABLED=0
go build -trimpath -tags production,purego -ldflags '-s -w' -o "$mac/LinkRadar" .
go build -trimpath -ldflags '-s -w' -o "$mac/linkradar-agent" ./cmd/agent
cp build/Info.plist "$app/"
cp build/LinkRadar.icns "$app/Resources/"
cp ../LICENSE ../NOTICE.md "$mac/"
python3 build/cross-check.py "$mac" darwin
python3 build/cross-check.py "$mac" darwin verify
ln -s /Applications "$work/image/Applications"
xorriso -as mkisofs -quiet -R -V LinkRadar -hfsplus -o "$work/disk.iso" "$work/image"
tool=${DMG_TOOL:-dmg}
"$tool" dmg "$work/disk.iso" "$work/check.dmg" >"$work/build.log"
"$tool" iso "$work/check.dmg" "$work/check.iso" >"$work/verify.log"
cmp "$work/disk.iso" "$work/check.iso"
xorriso -indev "$work/check.iso" -report_system_area plain > "$work/partitions.log" 2>&1
grep Apple_HFS "$work/partitions.log"
cp "$work/check.dmg" "$out/LinkRadar-$version-arm64-internal.dmg"
sha256sum "$out/LinkRadar-$version-arm64-internal.dmg"
