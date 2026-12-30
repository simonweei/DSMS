[CmdletBinding()]
param(
    [Parameter(Mandatory)]
    [uri]$PlayerUrl,
    [switch]$Install
)

$ErrorActionPreference = 'Stop'

if (-not $PlayerUrl.IsAbsoluteUri -or
    ($PlayerUrl.Scheme -ne 'https' -and ($PlayerUrl.Scheme -ne 'http' -or -not $PlayerUrl.IsLoopback)) -or
    $PlayerUrl.AbsolutePath -cne '/player/' -or $PlayerUrl.UserInfo -or $PlayerUrl.Query -or $PlayerUrl.Fragment) {
    throw 'Use the full HTTPS player URL ending in /player/. HTTP is supported for loopback testing only.'
}

$chrome = @(
    (Join-Path $env:ProgramFiles 'Google\Chrome\Application\chrome.exe')
    (Join-Path ${env:ProgramFiles(x86)} 'Google\Chrome\Application\chrome.exe')
    (Join-Path $env:LOCALAPPDATA 'Google\Chrome\Application\chrome.exe')
) | Where-Object { Test-Path -LiteralPath $_ -PathType Leaf } | Select-Object -First 1
if (-not $chrome) { throw 'Install Google Chrome for the playback account.' }

$profile = Join-Path $env:LOCALAPPDATA 'SignagePlayer\ChromeProfile'
if ($Install) {
    $taskName = "Signage Player ($env:USERNAME)"
    $account = [Security.Principal.WindowsIdentity]::GetCurrent()
    $arguments = '-NoProfile -WindowStyle Hidden -File "{0}" -PlayerUrl "{1}"' -f $PSCommandPath, $PlayerUrl.AbsoluteUri
    $powershell = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
    $action = New-ScheduledTaskAction -Execute $powershell -Argument $arguments
    $trigger = New-ScheduledTaskTrigger -AtLogOn -User $account.Name
    $principal = New-ScheduledTaskPrincipal -UserId $account.Name -LogonType Interactive -RunLevel Limited
    $settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
    Register-ScheduledTask -TaskName $taskName -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null
    Write-Output "Logon task registered: $taskName"
    return
}

$browserArguments = @(
    ('--user-data-dir="{0}"' -f $profile)
    '--kiosk'
    '--no-first-run'
    '--hide-crash-restore-bubble'
    $PlayerUrl.AbsoluteUri
)
while ($true) {
    try {
        Start-Process -FilePath $chrome -ArgumentList $browserArguments -Wait
    } catch {
        Write-Warning "Chrome could not start. Retrying in five seconds. $($_.Exception.Message)"
    }
    Start-Sleep -Seconds 5
}
