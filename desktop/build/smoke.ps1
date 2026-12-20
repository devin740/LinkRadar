# Exercise the packaged agent in a new test directory without shell integration or a real user's library.
param([Parameter(Mandatory)][string]$Setup, [switch]$Live, [string]$UpgradeFrom)
$ErrorActionPreference="Stop"
$PSNativeCommandUseErrorActionPreference=$true
$Setup=(Resolve-Path -LiteralPath $Setup).Path
$root=Join-Path ([IO.Path]::GetTempPath()) ("LinkRadar-smoke-"+[guid]::NewGuid().ToString("N"))
if (Test-Path -LiteralPath $root) { throw "Test path already exists" }
$install=Start-Process -FilePath $Setup -ArgumentList "/S /ISOLATED /D=$root" -WindowStyle Hidden -PassThru -Wait
if ($install.ExitCode -ne 0 -or !(Test-Path -LiteralPath "$root/.isolated")) { throw "Install failed" }
Set-Location (Split-Path $PSScriptRoot)
node build/manifest.mjs $root installed
# Test the upgrader while the isolated agent file is still locked.
$handle=[IO.File]::Open("$root/linkradar-agent.exe","Open","Read","Read")
try {
 $busy=Start-Process -FilePath $Setup -ArgumentList "/S /ISOLATED /D=$root" -WindowStyle Hidden -PassThru -Wait
 if ($busy.ExitCode -ne 2) { throw "The upgrade guard did not detect the active agent" }
} finally { $handle.Dispose() }
node build/manifest.mjs $root installed
# Verification launches the bundled tools. Check that the guard targets
# are writable again before testing an unlocked upgrade. Post-install scans
# can briefly open the EXEs too. Do not terminate processes to release them.
foreach ($binary in "LinkRadar.exe","linkradar-agent.exe","pgsql/bin/postgres.exe") {
 $deadline = [DateTime]::UtcNow.AddSeconds(120)
 while ($true) {
  try {
   [IO.File]::Open("$root/$binary","Open","ReadWrite","Read").Dispose()
   break
  } catch [IO.IOException] {
   if ([DateTime]::UtcNow -gt $deadline) { throw }
   Start-Sleep -Milliseconds 250
  }
 }
}
$upgrade=Start-Process -FilePath $Setup -ArgumentList "/S /ISOLATED /D=$root" -WindowStyle Hidden -PassThru -Wait
if ($upgrade.ExitCode -ne 0) { throw "Failed to upgrade after release of file lock, exit $($upgrade.ExitCode)" }
node build/manifest.mjs $root installed
Write-Output "Upgrade guard and retry passed."
$env:LR_TEST_BUNDLE=$root
go test -count=1 -v -run TestAgentRestart ./internal/client
if ($Live) {
 $env:LR_LIVE_BUNDLE=$root
 $env:LR_UPGRADE_FROM=$UpgradeFrom
 go test -count=1 -v -run '^TestLiveCollection$' ./internal/client
}
if ((Resolve-Path -LiteralPath $root).Path -ne $root -or !(Test-Path -LiteralPath "$root/.isolated")) { throw "Wrong test directory" }
$remove=Start-Process -FilePath "$root/Uninstall.exe" -ArgumentList "/S" -WindowStyle Hidden -PassThru -Wait
for ($i=0; $i -lt 100 -and (Test-Path -LiteralPath $root); $i++) { Start-Sleep -Milliseconds 200 }
if ($remove.ExitCode -ne 0 -or (Test-Path -LiteralPath $root)) { throw "Uninstall incomplete in $root" }
Write-Output "Isolated installation, manifest, agent and uninstall checks passed."
