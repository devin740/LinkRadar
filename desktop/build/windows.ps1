param([string]$Archive, [string]$MakeNSIS="makensis.exe", [switch]$Release, [switch]$AssetsReady)
$ErrorActionPreference='Stop'
$PSNativeCommandUseErrorActionPreference=$true
Set-Location (Split-Path $PSScriptRoot)
$version=Get-Content build/versions.json -Raw | ConvertFrom-Json
$channel="internal"
if ($Release) {
 if ($AssetsReady) { throw "Signed builds require fresh frontend assets" }
 if (!$env:LR_SIGN_CERT -or !$env:LR_TIMESTAMP_URL) { throw "Signing certificate and timestamp server required" }
 $channel="signed"
}
function Invoke-LinkRadarSign([string]$File) {
 if ($Release) {
  signtool.exe sign /sha1 $env:LR_SIGN_CERT /fd SHA256 /tr $env:LR_TIMESTAMP_URL /td SHA256 $File
  signtool.exe verify /pa $File
 }
}
if (!$AssetsReady) {
 wails3 generate bindings -ts -i
 Push-Location frontend
 try { npm.cmd ci; npm.cmd run build } finally { Pop-Location }
}
if (!$Archive) {
 $Archive="$PSScriptRoot/runtime/pg.zip"
 New-Item -ItemType Directory -Force build/runtime | Out-Null
 if (!(Test-Path -LiteralPath $Archive)) {curl.exe -fsSL $version.windows.source -o $Archive}
}
if ((Get-FileHash -LiteralPath $Archive).Hash -ne $version.windows.sha256) {throw "PostgreSQL archive hash mismatch"}
$out="$PSScriptRoot/out/windows"
New-Item -ItemType Directory -Force $out | Out-Null
tar.exe -xf $Archive -C $out pgsql/bin pgsql/lib pgsql/share pgsql/server_license.txt pgsql/commandlinetools_3rd_party_licenses.txt
wails3 generate syso -arch amd64 -manifest build/LinkRadar.exe.manifest -icon build/LinkRadar.ico -out brand_windows_amd64.syso
go build -trimpath -tags production -ldflags '-s -w -H windowsgui' -o "$out/LinkRadar.exe" .
go build -trimpath -ldflags '-s -w' -o "$out/linkradar-agent.exe" ./cmd/agent
Copy-Item -LiteralPath ../LICENSE,../NOTICE.md -Destination $out
Invoke-LinkRadarSign "$out/LinkRadar.exe"
Invoke-LinkRadarSign "$out/linkradar-agent.exe"
node build/manifest.mjs $out
node build/manifest.mjs $out verify
& "$PSScriptRoot/installer-art.ps1" -OutputFile "$PSScriptRoot/out/installer.bmp"
& $MakeNSIS "/INPUTCHARSET" "UTF8" "/DVERSION=$($version.desktop)" "/DCHANNEL=$channel" "$PSScriptRoot/windows.nsi"
$setup="$PSScriptRoot/out/LinkRadar-$($version.desktop)-$channel-Setup.exe"
Invoke-LinkRadarSign $setup
Get-FileHash $setup | Format-List Hash,Path
