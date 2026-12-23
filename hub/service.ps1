# How the hub starts with Windows: a scheduled task that runs as the user, without a window and whether or
# not somebody is signed in. S4U means that Windows needs no password for that. pcn-hub service passes
# this text to PowerShell, so it has no double quotes.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$name = 'pcn hub'
$wsl = 'pcn hub from WSL'

function Install-Hub {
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
    # The agent of this computer comes from WSL, a network Windows calls public.
    New-NetFirewallRule -Name $wsl -DisplayName $wsl -Direction Inbound -Action Allow -Program $env:PCN_HUB -InterfaceAlias 'vEthernet (WSL*' | Out-Null
    Start-ScheduledTask -TaskName $name
}

function Uninstall-Hub {
    if (-not (Get-ScheduledTask -TaskName $name -ErrorAction SilentlyContinue)) { throw 'the hub is not installed as a service' }
    Stop-ScheduledTask -TaskName $name
    Unregister-ScheduledTask -TaskName $name -Confirm:$false
    Get-NetFirewallRule -Name $name, $wsl -ErrorAction SilentlyContinue | Remove-NetFirewallRule
}
