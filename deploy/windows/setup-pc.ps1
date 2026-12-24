<#
.SYNOPSIS
Turns on Wake-on-LAN on the wired network card of a Windows PC and prints what the hub needs to wake it.

.DESCRIPTION
Run in an elevated PowerShell. Safe to run again. pcn-agent service install sets the agent up; this
script is only for waking.

With -Distro it also looks after an agent that you installed in a WSL2 distribution of your own: a
scheduled task keeps that distribution running from boot, and the desktop app finds the agent. systemd
must be enabled in it. The task runs as your Windows user whether or not you are signed in. It uses the
S4U logon, so no password is stored; WSL needs no network credentials of yours.

.PARAMETER Distro
The WSL2 distribution of your own that runs Docker and pcn-agent.

.PARAMETER Adapter
Name of the network adapter to wake on. Default: the wired adapter that is up.

.PARAMETER SkipTask
Do not create or update the boot task.
#>
[CmdletBinding()]
param(
    [string]$Distro = "",
    [string]$Adapter = "",
    [switch]$SkipTask
)
$ErrorActionPreference = "Stop"

$admin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole(
    [Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $admin) { throw "Run this in an elevated PowerShell (Run as administrator)." }

if ($Distro) {
    # 1. WSL2 and the distribution.
    $distros = (wsl.exe --list --quiet) -replace "`0", "" | Where-Object { $_.Trim() -ne "" } | ForEach-Object { $_.Trim() }
    if ($distros -notcontains $Distro) {
        throw "WSL distribution '$Distro' not found. Installed: $($distros -join ', '). Pass -Distro NAME."
    }
    $systemd = wsl.exe -d $Distro --exec sh -c "grep -Eqs '^[[:space:]]*systemd[[:space:]]*=[[:space:]]*true' /etc/wsl.conf && echo yes || echo no"
    if ($systemd.Trim() -ne "yes") {
        Write-Warning "systemd is not enabled in $Distro. Add to /etc/wsl.conf:`n  [boot]`n  systemd=true`nthen run: wsl --shutdown"
    }
    $agent = wsl.exe -d $Distro --exec sh -c "command -v pcn-agent >/dev/null && echo yes || echo no"
    if ($agent.Trim() -ne "yes") {
        Write-Warning "pcn-agent is not installed in $Distro yet; see deploy/linux/install-agent.sh."
    }

    # 2. Keep the distribution running from boot. A process that never ends keeps WSL from stopping
    #    the virtual machine; systemd inside it starts Docker and pcn-agent.
    $taskName = "pcn WSL at boot"
    if (-not $SkipTask) {
        # The account as Windows names it; USERDOMAIN reads WORKGROUP in an SSH session.
        $user = [Security.Principal.WindowsIdentity]::GetCurrent().Name
        $action = New-ScheduledTaskAction -Execute "$env:WINDIR\System32\wsl.exe" -Argument "-d $Distro --exec sleep infinity"
        # The second trigger starts it again when WSL has stopped; while it runs, it does nothing.
        $triggers = @(
            (New-ScheduledTaskTrigger -AtStartup),
            (New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes 5))
        )
        $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable `
            -MultipleInstances IgnoreNew -ExecutionTimeLimit ([TimeSpan]::Zero)
        $principal = New-ScheduledTaskPrincipal -UserId $user -LogonType S4U -RunLevel Limited
        Register-ScheduledTask -TaskName $taskName -Action $action -Trigger $triggers -Settings $settings `
            -Principal $principal -Force | Out-Null
        if ((Get-ScheduledTask -TaskName $taskName).State -ne "Running") { Start-ScheduledTask -TaskName $taskName }
        Write-Host "Task '$taskName' registered: starts $Distro at boot and keeps it running."
    }

    # 2b. The desktop app reads the agent's local API address and token from your Windows folder.
    #     The agent writes a copy there each time it starts; the systemd drop-in names the file and
    #     lets the otherwise read-only service write to that one folder.
    $appDir = Join-Path $env:LOCALAPPDATA "Private Compute Network\config"
    New-Item -ItemType Directory -Force -Path $appDir | Out-Null
    $wslDir = (wsl.exe -d $Distro --exec wslpath -u "$appDir").Trim()
    if ($wslDir -eq "") {
        Write-Warning "Could not translate $appDir into a WSL path; the desktop app will not find the agent."
    } else {
        $dropIn = "[Service]`nEnvironment=`"PCN_LOCAL_API_COPY=$wslDir/local-api.json`"`nReadWritePaths=`"-$wslDir`"`n"
        $b64 = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($dropIn))
        $dir = "/etc/systemd/system/pcn-agent.service.d"
        wsl.exe -d $Distro -u root --exec sh -c "mkdir -p $dir && echo $b64 | base64 -d > $dir/windows-app.conf && systemctl daemon-reload && systemctl try-restart pcn-agent.service"
        Write-Host "Desktop app connection: the agent writes $appDir\local-api.json when it starts."
    }
}

# 3. Wake-on-LAN on the wired adapter.
if ($Adapter -eq "") {
    $nic = Get-NetAdapter -Physical | Where-Object { $_.Status -eq "Up" -and $_.MediaType -eq "802.3" } | Select-Object -First 1
} else {
    $nic = Get-NetAdapter -Name $Adapter
}
if (-not $nic) { throw "No wired network adapter that is up. Pass -Adapter NAME." }
try {
    Set-NetAdapterPowerManagement -Name $nic.Name -WakeOnMagicPacket Enabled -ErrorAction Stop
} catch {
    Write-Warning "Could not enable wake on magic packet through Windows: $($_.Exception.Message)"
}
foreach ($prop in Get-NetAdapterAdvancedProperty -Name $nic.Name) {
    if ($prop.DisplayName -match "Magic Packet|Wake.?on.?LAN|Shutdown Wake") {
        $on = $prop.ValidDisplayValues | Where-Object { $_ -match "^(Enabled|Aktiviert|On|Ein)$" } | Select-Object -First 1
        if ($on -and $prop.DisplayValue -ne $on) {
            Set-NetAdapterAdvancedProperty -Name $nic.Name -DisplayName $prop.DisplayName -DisplayValue $on
            Write-Host "Set '$($prop.DisplayName)' to $on on $($nic.Name)."
        }
    }
}

# 4. What the hub needs.
$ip = Get-NetIPAddress -InterfaceIndex $nic.ifIndex -AddressFamily IPv4 | Where-Object { $_.PrefixOrigin -ne "WellKnown" } | Select-Object -First 1
$mac = $nic.MacAddress -replace "-", ":"
$broadcast = ""
if ($ip) {
    $bytes = $ip.IPAddress.Split(".") | ForEach-Object { [int]$_ }
    $addr = ($bytes[0] -shl 24) -bor ($bytes[1] -shl 16) -bor ($bytes[2] -shl 8) -bor $bytes[3]
    $mask = if ($ip.PrefixLength -eq 0) { 0 } else { (-bnot 0) -shl (32 - $ip.PrefixLength) }
    $b = ($addr -bor (-bnot $mask)) -band 0xFFFFFFFF
    $broadcast = "{0}.{1}.{2}.{3}" -f (($b -shr 24) -band 255), (($b -shr 16) -band 255), (($b -shr 8) -band 255), ($b -band 255)
}
Write-Host ""
Write-Host "Adapter:   $($nic.Name) ($($nic.InterfaceDescription))"
Write-Host "MAC:       $mac"
if ($broadcast) { Write-Host "Broadcast: $broadcast" }
Write-Host ""
Write-Host "On a machine with the admin client, tell the hub how to wake this PC:"
Write-Host "  pcn wake <device name> --mac $mac $(if ($broadcast) { "--broadcast $broadcast" })"
Write-Host "Check the BIOS setting for Wake-on-LAN (often 'Power On By PCI-E') if waking does not work."
