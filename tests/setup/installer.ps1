# Installs, updates and removes the app with the installer, as winget would:
#
#   installer.ps1 INSTALLER
param([Parameter(Mandatory)] [string] $Installer)
$ErrorActionPreference = 'Stop'
$app = Join-Path $env:LOCALAPPDATA 'Programs\Private Compute Network'
$bin = Join-Path $app 'bin'

function Assert([bool] $ok, [string] $what) {
    if (-not $ok) { throw "failed: $what" }
    Write-Host "ok: $what"
}
function Run([string] $file) {
    $log = Join-Path $env:TEMP 'installer.log'
    $p = Start-Process $file -ArgumentList '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', "/LOG=$log" -PassThru -Wait
    if ($p.ExitCode -ne 0) { Get-Content $log; throw "$file ended with $($p.ExitCode)" }
}
function UserPath { @([Environment]::GetEnvironmentVariable('Path', 'User') -split ';' | Where-Object { $_ }) }

$before = UserPath
Run $Installer
Assert ("$(& "$bin\pcn.exe" --version)" -match 'pcn') 'pcn runs'
Assert ("$(& "$bin\pcn-agent.exe" service install --dry-run)" -match 'pcn' -and (Test-Path "$bin\linux\pcn-agent")) 'the programs for Linux are there'
Assert (Test-Path "$app\PCN.Tray.pri") 'the app is complete'
$licenses = Get-Content "$app\THIRD_PARTY_LICENSES" -Raw
Assert (-not ('Microsoft.NETCore.App.Runtime', 'Microsoft.WindowsAppSDK', 'H.NotifyIcon.WinUI' | Where-Object { $licenses -notmatch "(?m)^$_" })) 'it has the licenses of what it contains'
Assert (Test-Path "$bin\THIRD_PARTY_LICENSES") 'so do the programs'
Assert ((UserPath) -contains $bin) 'pcn is a command'
Assert (Test-Path "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Private Compute Network.lnk") 'it is in the start menu'

# An update while a program and a hub of this PC run.
function Hub { Get-Process pcn-hub -ErrorAction SilentlyContinue }
& "$bin\pcn.exe" setup --new --for send --name box
if ($LASTEXITCODE) { throw 'pcn setup failed' }
$old = (Hub).Id
$demo = Start-Process "$bin\pcn.exe" -ArgumentList 'demo', '--no-browser' -PassThru -WindowStyle Hidden
Start-Sleep 2
Assert (-not $demo.HasExited) 'pcn demo runs'
Run $Installer
Assert (-not $demo.HasExited) 'it still does after the update'
Assert ("$(& "$bin\pcn.exe" --version)" -match 'pcn') 'the new pcn runs'
for ($i = 0; $i -lt 30 -and -not ((Hub) -and (Hub).Id -ne $old); $i++) { Start-Sleep 1 }
Assert ((Hub) -and (Hub).Id -ne $old) 'the hub started again'
& "$bin\pcn.exe" devices
Assert ($LASTEXITCODE -eq 0) 'it answers'
Assert (@(UserPath | Where-Object { $_ -eq $bin }).Count -eq 1) 'PATH has it once'
$demo | Stop-Process -Force
$demo | Wait-Process

Run "$app\unins000.exe"
# The uninstaller goes on for a moment as a copy of itself.
for ($i = 0; $i -lt 30 -and (Test-Path $app); $i++) { Start-Sleep 1 }
Assert (-not (Test-Path $app)) 'nothing is left of it'
Assert (-not (Get-ScheduledTask 'pcn hub' -ErrorAction SilentlyContinue)) 'the hub is off'
Assert (((UserPath) -join ';') -eq ($before -join ';')) 'PATH is as it was'
