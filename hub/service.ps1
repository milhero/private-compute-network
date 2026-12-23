# How the hub starts with Windows: a scheduled task that runs as the user, without a window and whether or
# not somebody is signed in. S4U means that Windows needs no password for that. pcn-hub service passes
# this text to PowerShell, so it has no double quotes.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$name = 'pcn hub'
$wsl = 'pcn hub from WSL'

# Without a hub it does nothing. The hub ends a moment after it was stopped, and until then Windows takes a
# start for a second one and ignores it.
function Stop-Hub {
    if (-not (Get-ScheduledTask -TaskName $name -ErrorAction SilentlyContinue)) { return }
    Stop-ScheduledTask -TaskName $name
    foreach ($i in 1..100) {
        if ((Get-ScheduledTask -TaskName $name).State -ne 'Running') { return }
        Start-Sleep -Milliseconds 100
    }
    throw 'the hub does not stop'
}

function Install-Hub {
    Stop-Hub
    $action = New-ScheduledTaskAction -Execute $env:PCN_HUB -Argument $env:PCN_HUB_ARGS
    # The second trigger starts it again should it ever end; while it runs, it does nothing.
    $triggers = @(
        (New-ScheduledTaskTrigger -AtStartup),
        (New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes 5))
    )
    $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable -MultipleInstances IgnoreNew -ExecutionTimeLimit ([TimeSpan]::Zero) -Priority 5
    $principal = New-ScheduledTaskPrincipal -UserId $env:PCN_HUB_USER -LogonType S4U -RunLevel Limited
    Register-ScheduledTask -TaskName $name -Description 'Queue and scheduler of your pcn network' -Action $action -Trigger $triggers -Settings $settings -Principal $principal -Force | Out-Null
    Get-NetFirewallRule -Name $name, $wsl -ErrorAction SilentlyContinue | Remove-NetFirewallRule
    New-NetFirewallRule -Name $name -DisplayName $name -Direction Inbound -Action Allow -Program $env:PCN_HUB -Profile Private, Domain | Out-Null
    # The agent of this computer comes from WSL, a network Windows calls public. Its adapter is not there before
    # WSL runs and is another one after every restart, so the rule names the addresses WSL takes instead. The
    # adapter counts as wired, which keeps the rule from opening the hub to a public Wi-Fi with such addresses.
    New-NetFirewallRule -Name $wsl -DisplayName $wsl -Direction Inbound -Action Allow -Program $env:PCN_HUB -Protocol TCP -RemoteAddress 172.16.0.0/12 -InterfaceType Wired | Out-Null
    Start-ScheduledTask -TaskName $name
}

function Uninstall-Hub {
    if (-not (Get-ScheduledTask -TaskName $name -ErrorAction SilentlyContinue)) { throw 'the hub is not installed as a service' }
    Stop-Hub
    Unregister-ScheduledTask -TaskName $name -Confirm:$false
    Get-NetFirewallRule -Name $name, $wsl -ErrorAction SilentlyContinue | Remove-NetFirewallRule
}
