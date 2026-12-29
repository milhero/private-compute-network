<#
.SYNOPSIS
    Writes THIRD_PARTY_LICENSES into the published app: the licenses of everything it contains.

.DESCRIPTION
    build.ps1 runs it after publishing. The texts come from the NuGet packages. It fails when a
    package brings none, so that a new one cannot go out without its license.
#>
[CmdletBinding()]
param(
    # The folder with the published app.
    [Parameter(Mandatory)] [string] $App
)

$ErrorActionPreference = 'Stop'

# These only take part in the build.
$notShipped = 'Microsoft.Windows.SDK.BuildTools', 'Microsoft.Windows.SDK.BuildTools.MSIX'

# These bring no license: a file from this folder, or from another package.
$elsewhere = @{
    'H.GeneratedIcons.System.Drawing' = @('H.NotifyIcon.txt')
    'H.NotifyIcon'                    = @('H.NotifyIcon.txt')
    'H.NotifyIcon.WinUI'              = @('H.NotifyIcon.txt')
    'Microsoft.Win32.SystemEvents'    = @('System.Drawing.Common/LICENSE.TXT')
    # It names https://aka.ms/WinSDKLicenseURL. The build tools have those terms as text.
    'Microsoft.Windows.SDK.NET.Ref'   = @('Microsoft.Windows.SDK.BuildTools.MSIX/sdk_license.txt', 'CsWinRT.txt')
}

$assets = Get-Content (Join-Path $PSScriptRoot '..\PCN.Tray\obj\project.assets.json') -Raw | ConvertFrom-Json
$deps = Get-Content (Join-Path $App 'PCN.Tray.deps.json') -Raw | ConvertFrom-Json
$stores = @($assets.packageFolders.PSObject.Properties.Name) + (Join-Path (Split-Path (Get-Command dotnet).Source) 'packs')

# Name and folder of every package, and of .NET itself, which only the published app names.
$packages = @{}
$names = @($assets.libraries.PSObject.Properties | Where-Object { $_.Value.type -eq 'package' } | ForEach-Object Name)
$names += $deps.libraries.PSObject.Properties | Where-Object { $_.Value.type -eq 'runtimepack' } |
    ForEach-Object { $_.Name -replace '^runtimepack\.' }
foreach ($name in $names) {
    $id, $version = $name -split '/'
    $folder = $stores | ForEach-Object { Join-Path $_ "$id\$version" } | Where-Object { Test-Path $_ } | Select-Object -First 1
    if (-not $folder) { throw "The package $name is in none of: $($stores -join ', ')" }
    $packages[$id] = @{ Name = "$id $version"; Folder = $folder }
}

# Many packages have the same text. It is there once, below the names of all of them.
$sections = [ordered]@{}
foreach ($id in $packages.Keys | Where-Object { $_ -notin $notShipped } | Sort-Object) {
    $files = @(Get-ChildItem $packages[$id].Folder -File | Where-Object Name -match 'licen[sc]e|notice' | Sort-Object Name)
    if (-not ($files.Name -match 'licen[sc]e')) {
        if (-not $elsewhere[$id]) { throw "$($packages[$id].Name) has no license file. Look its license up and name it in $PSCommandPath." }
        $files += foreach ($file in $elsewhere[$id]) {
            $from, $inPackage = $file -split '/'
            Get-Item $(if ($inPackage) { Join-Path $packages[$from].Folder $inPackage } else { Join-Path $PSScriptRoot $file })
        }
    }
    foreach ($file in $files) {
        $text = ([IO.File]::ReadAllText($file.FullName) -replace "`r`n", "`n").Trim()
        if (-not $text) { throw "$($file.FullName) is empty." }
        $sections[$text] = @($sections[$text]) + "$($packages[$id].Name), $($file.Name)" | Where-Object { $_ }
    }
}

$line = '=' * 80
$out = 'The app contains the software below, under these licenses. Those of the programs are in bin\THIRD_PARTY_LICENSES.' + "`n"
foreach ($text in $sections.Keys) { $out += "`n$line`n$($sections[$text] -join "`n")`n$line`n`n$text`n" }
[IO.File]::WriteAllText((Join-Path (Resolve-Path $App) 'THIRD_PARTY_LICENSES'), $out)
