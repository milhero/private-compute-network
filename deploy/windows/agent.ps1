# How the agent starts with Windows: a scheduled task that keeps the WSL distribution pcn running, without a
# window and whether or not somebody is signed in. S4U means that Windows needs no password for that.
# pcn-agent service passes this text to PowerShell, so it has no double quotes.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$name = 'pcn agent'

function Install-Agent {
    $action = New-ScheduledTaskAction -Execute ($env:SystemRoot + '\System32\wsl.exe') -Argument '--distribution pcn --user root --exec sleep infinity'
    # The second trigger starts it again after wsl --shutdown; while it runs, it does nothing.
    $triggers = @(
        (New-ScheduledTaskTrigger -AtStartup),
        (New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes 5))
    )
    $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable -MultipleInstances IgnoreNew -ExecutionTimeLimit ([TimeSpan]::Zero) -Priority 5
    $principal = New-ScheduledTaskPrincipal -UserId $env:PCN_USER -LogonType S4U -RunLevel Limited
    Register-ScheduledTask -TaskName $name -Description 'Runs jobs of your pcn network' -Action $action -Trigger $triggers -Settings $settings -Principal $principal -Force | Out-Null
    Start-ScheduledTask -TaskName $name
}

function Uninstall-Agent {
    if (Get-ScheduledTask -TaskName $name -ErrorAction SilentlyContinue) {
        Stop-ScheduledTask -TaskName $name
        Unregister-ScheduledTask -TaskName $name -Confirm:$false
    }
}
