<#
.SYNOPSIS
    Builds the Private Compute Network tray app for Windows.

.DESCRIPTION
    Runs the tests, then publishes PCN.Tray as a self-contained, unpackaged app: a folder with
    PCN.Tray.exe and everything it needs, including .NET and the Windows App SDK. Nothing has to
    be installed on the PC to run it.

    With -Install the folder is copied to %LOCALAPPDATA%\Programs\Private Compute Network and a
    Start menu entry is added. A copy that is running from there is stopped first.

.EXAMPLE
    .\build.ps1
    Tests and publishes to publish\win-x64.

.EXAMPLE
    .\build.ps1 -Install
    Tests, publishes, installs for the current user and starts the app.

.EXAMPLE
    .\build.ps1 -Runtime win-arm64 -SkipTests
    Publishes for ARM64 PCs without running the tests.
#>
[CmdletBinding()]
param(
    [ValidateSet('win-x64', 'win-arm64')]
    [string] $Runtime = 'win-x64',

    [ValidateSet('Release', 'Debug')]
    [string] $Configuration = 'Release',

    # The version shown under Settings, About. Default: the last version tag, such as v0.3.0, and
    # the commits since, as the agent and pcn show it. Name it when the sources come without git.
    [string] $Version,

    # Where the published app goes. Default: publish\<runtime> next to this script.
    [string] $Output,

    [switch] $SkipTests,

    # Copy the app to %LOCALAPPDATA%\Programs\Private Compute Network and add a Start menu entry.
    [switch] $Install
)

$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$appName = 'Private Compute Network'
if (-not $Version -and (Get-Command git -ErrorAction SilentlyContinue)) {
    # A copy of the sources without the repository has no commit to name.
    $Version = try { & git -C $root describe --tags --match "v[0-9]*" --always --dirty 2>$null } catch { $null }
}
if (-not $Version) { $Version = 'dev' }
$Version = $Version -replace '^v(?=\d)', ''
if (-not $Output) { $Output = Join-Path $root "publish\$Runtime" }

if (-not (Get-Command dotnet -ErrorAction SilentlyContinue)) {
    throw 'The .NET SDK (10 or later) is needed: https://dotnet.microsoft.com/download'
}

function Invoke-Dotnet {
    & dotnet @args
    if ($LASTEXITCODE -ne 0) { throw "dotnet $($args[0]) failed (exit code $LASTEXITCODE)." }
}

if (-not $SkipTests) {
    Write-Host '==> Running tests'
    Invoke-Dotnet test --project (Join-Path $root 'PCN.Core.Tests\PCN.Core.Tests.csproj') -c $Configuration
}

Write-Host "==> Publishing PCN.Tray $Version ($Runtime, $Configuration) to $Output"
if (Test-Path $Output) {
    # Only ever clear a folder that holds an earlier build, never some other folder by mistake.
    $earlier = Test-Path (Join-Path $Output 'PCN.Tray.exe')
    $empty = -not (Get-ChildItem $Output -Force | Select-Object -First 1)
    if (-not ($earlier -or $empty)) { throw "$Output is not empty and holds no earlier build. Pick another -Output." }
    # A running copy keeps its files open: clearing the folder would stop halfway and leave an app that cannot start.
    $folder = (Resolve-Path $Output).Path.TrimEnd('\') + '\'
    $open = Get-Process -Name 'PCN.Tray' -ErrorAction SilentlyContinue |
        Where-Object { $_.Path -and $_.Path.StartsWith($folder, [StringComparison]::OrdinalIgnoreCase) }
    if ($open) { throw "The app is running from $Output. Quit it and build again." }
    Remove-Item $Output -Recurse -Force
}
Invoke-Dotnet publish (Join-Path $root 'PCN.Tray\PCN.Tray.csproj') `
    -c $Configuration -r $Runtime --self-contained -o $Output "-p:InformationalVersion=$Version"

$exe = Join-Path $Output 'PCN.Tray.exe'
if (-not (Test-Path $exe)) { throw "The build did not produce $exe." }
# The app's strings and its compiled App.xaml live in this file; without it the app cannot start.
if (-not (Test-Path (Join-Path $Output 'PCN.Tray.pri'))) { throw "The build left out PCN.Tray.pri." }
& (Join-Path $root 'licenses\write.ps1') -App $Output
Write-Host "    $exe"

if (-not $Install) {
    Write-Host ''
    Write-Host "Start it with: & '$exe'"
    Write-Host 'Or run .\build.ps1 -Install to install it for this user with a Start menu entry.'
    return
}

$target = Join-Path $env:LOCALAPPDATA "Programs\$appName"
Write-Host "==> Installing to $target"

# A running copy keeps its files open; stop it before replacing them.
$running = Get-Process -Name 'PCN.Tray' -ErrorAction SilentlyContinue |
    Where-Object { $_.Path -and $_.Path.StartsWith($target, [StringComparison]::OrdinalIgnoreCase) }
if ($running) {
    Write-Host '    Stopping the running app'
    $running | Stop-Process -Force
    $running | Wait-Process -Timeout 10 -ErrorAction SilentlyContinue
}

# What the installer put there beside the app: the programs, which the hub and the agent run, and its uninstaller.
$kept = 'bin', 'unins000.exe', 'unins000.dat'
# Windows releases the files of a stopped process a moment after it has exited.
for ($try = 1; Test-Path $target; $try++) {
    try {
        Get-ChildItem $target -Force | Where-Object Name -notin $kept | Remove-Item -Recurse -Force -ErrorAction Stop
        break
    } catch {
        if ($try -ge 10) { throw }
        Start-Sleep -Milliseconds 500
    }
}
New-Item -ItemType Directory -Path $target -Force | Out-Null
Copy-Item -Path (Join-Path $Output '*') -Destination $target -Recurse -Force
$installedExe = Join-Path $target 'PCN.Tray.exe'

$shortcut = Join-Path ([Environment]::GetFolderPath('Programs')) "$appName.lnk"
$shell = New-Object -ComObject WScript.Shell
$link = $shell.CreateShortcut($shortcut)
$link.TargetPath = $installedExe
$link.WorkingDirectory = $target
$link.IconLocation = "$installedExe,0"
$link.Description = 'Shows what the compute network is doing.'
$link.Save()
Write-Host "    Start menu entry: $shortcut"

if ((Get-Process -Id $PID).SessionId -eq 0) {
    # Over SSH or in a service there is no desktop to show the app on.
    Write-Host '==> Not starting the app: this session has no desktop. Start it from the Start menu.'
} else {
    Write-Host '==> Starting the app'
    Start-Process -FilePath $installedExe
}
