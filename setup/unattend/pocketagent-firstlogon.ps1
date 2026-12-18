<#
.SYNOPSIS
    Finishes a fresh Windows installed from a pocketagent stick: runs the debloat script
    with the choices made at home, then asks for a password for the new local account.

.DESCRIPTION
    The answer file (autounattend.xml, written by "pocketagent-setup windows") puts this
    script, choices.json and pocketagent-debloat.ps1 in C:\Windows\Setup\Scripts\pocketagent,
    and opens this script in a window at the first sign-in. Nothing runs hidden.

    1. Shows what was chosen at home.
    2. Runs pocketagent-debloat.ps1 with the default items of the chosen groups (Apps,
       Ads, Privacy). With "confirm" on (the default), it shows its list with those items
       ticked and waits for "yes"; untick anything first. It makes a restore point first.
    3. When the answer file made a local account without a password, asks for a password,
       once. Leave it empty to keep no password (not advised).
    4. Writes a log to %ProgramData%\pocketagent\firstlogon.

    Running it again is safe: the debloat script only offers what is not done, and the
    password step is asked only once.

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File C:\Windows\Setup\Scripts\pocketagent\pocketagent-firstlogon.ps1
#>
[CmdletBinding()]
param(
    # The folder with choices.json and pocketagent-debloat.ps1. Default: this script's folder.
    [string] $ScriptDir,
    # Where the log goes. Default: %ProgramData%\pocketagent\firstlogon.
    [string] $LogDir,
    # Show what would run, change nothing (for tests).
    [switch] $DryRun
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'

# The groups of the debloat list this script may pass on; anything else in choices.json
# is refused.
$KnownGroups = @('Apps', 'Ads', 'Privacy')

function Read-Choice([string] $Path) {
    if (-not (Test-Path -LiteralPath $Path)) { throw "no choices file at $Path" }
    $c = Get-Content -LiteralPath $Path -Raw | ConvertFrom-Json
    foreach ($g in @($c.groups)) {
        if ($KnownGroups -notcontains $g) { throw "unknown debloat group '$g' in $Path" }
    }
    return $c
}

# The item ids to apply: the default items of the chosen groups, from the debloat
# script's own list (Get-DebloatCatalog), so the list lives in one place.
function Get-FirstLogonItemId([object[]] $Catalog, [string[]] $Group) {
    @($Catalog | Where-Object { ($Group -contains $_.Group) -and $_.Default } | ForEach-Object { $_.Id })
}

# The debloat script's catalogue, without running it (it does not run when dot-sourced).
function Get-CatalogFromScript([string] $Path) {
    . $Path
    return @(Get-DebloatCatalog)
}

# The arguments for the debloat script.
function Get-DebloatArgument([string] $DebloatPath, [string[]] $Id, [bool] $Confirm, [string] $LogDir) {
    $a = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $DebloatPath, '-Only', ($Id -join ','))
    if (-not $Confirm) { $a += '-Yes' }
    $a += @('-LogDir', $LogDir)
    return $a
}

function Test-IsAdmin {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    return (New-Object Security.Principal.WindowsPrincipal $id).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}


function Read-NewPassword {
    while ($true) {
        $p1 = Read-Host -AsSecureString 'New password (empty: keep no password)'
        if ($p1.Length -eq 0) { return $null }
        $p2 = Read-Host -AsSecureString 'Type it again'
        $b1 = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($p1)
        $b2 = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($p2)
        try {
            $same = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($b1) -ceq [Runtime.InteropServices.Marshal]::PtrToStringBSTR($b2)
        } finally {
            [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($b1)
            [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($b2)
        }
        if ($same) { return $p1 }
        Write-Host '  The two did not match. Again.' -ForegroundColor Yellow
    }
}

# Whether to ask for a password: only for the account the answer file made without one,
# and only once (the marker file says the step was done).
function Test-PasswordStepNeeded([object] $Choice, [string] $User, [string] $Marker) {
    if (-not $Choice.localAccount) { return $false }
    if ($User -ne $Choice.accountName) { return $false }
    return -not (Test-Path -LiteralPath $Marker)
}

function Invoke-PasswordStep([object] $Choice, [string] $Marker) {
    $user = $env:USERNAME
    if (-not (Test-PasswordStepNeeded $Choice $user $Marker)) { return }
    Write-Host ''
    Write-Host "The account $user has no password yet. Anyone at this PC can sign in." -ForegroundColor Cyan
    $pw = Read-NewPassword
    if ($null -eq $pw) {
        Write-Host '  No password set. Set one later in Settings, Accounts, Sign-in options.' -ForegroundColor Yellow
    } else {
        Set-LocalUser -Name $user -Password $pw
        Write-Host '  Password set. You can add a PIN or Windows Hello in Settings, Accounts, Sign-in options.' -ForegroundColor Green
    }
    Set-Content -LiteralPath $Marker -Value "password step done $(Get-Date -Format o)"
}

function Invoke-Main {
    if (-not $ScriptDir) { $script:ScriptDir = $PSScriptRoot }
    if (-not $LogDir) { $script:LogDir = Join-Path $env:ProgramData 'pocketagent\firstlogon' }

    if (-not $DryRun -and -not (Test-IsAdmin)) {
        Write-Host 'Asking for administrator rights (UAC); this continues in a new window.'
        $exe = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
        Start-Process -FilePath $exe -Verb RunAs -ArgumentList @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', "`"$PSCommandPath`"") | Out-Null
        return 0
    }

    $choice = Read-Choice (Join-Path $ScriptDir 'choices.json')
    Write-Host ''
    Write-Host 'pocketagent: finishing this new Windows' -ForegroundColor Cyan
    Write-Host '  Chosen at home (pocketagent-setup windows):'
    Write-Host ("    remove preinstalled apps:   {0}" -f $choice.removeApps)
    Write-Host ("    no ads and suggestions:     {0}" -f $choice.noAds)
    Write-Host ("    minimal diagnostic data:    {0}" -f $choice.minTelemetry)
    Write-Host ("    local account:              {0}" -f $choice.localAccount)
    Write-Host ("    ask before changing:        {0}" -f $choice.confirm)
    Write-Host '    the Microsoft Store:        always kept'

    if (-not $DryRun) {
        New-Item -ItemType Directory -Path $LogDir -Force | Out-Null
        Start-Transcript -Path (Join-Path $LogDir ("firstlogon-{0}.log" -f (Get-Date -Format 'yyyyMMdd-HHmmss'))) | Out-Null
    }
    $code = 0
    try {
        $groups = @($choice.groups)
        if ($groups.Count -gt 0) {
            $debloat = Join-Path $ScriptDir 'pocketagent-debloat.ps1'
            $ids = @(Get-FirstLogonItemId (Get-CatalogFromScript $debloat) $groups)
            $argList = Get-DebloatArgument $debloat $ids ([bool] $choice.confirm) (Join-Path (Split-Path $LogDir -Parent) 'debloat')
            Write-Host ''
            Write-Host "Debloat: $($ids.Count) items from the groups $($groups -join ', ')." -ForegroundColor Cyan
            if ($DryRun) {
                Write-Host "  would run: powershell.exe $($argList -join ' ')"
            } else {
                & (Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe') @argList
                $code = $LASTEXITCODE
                if ($code -ne 0) { Write-Host 'The debloat script did not finish everything; see above. Run this script again to retry.' -ForegroundColor Yellow }
            }
        }
        if (-not $DryRun) { Invoke-PasswordStep $choice (Join-Path $LogDir 'password-step.done') }
        Write-Host ''
        Write-Host "Done. Log: $LogDir. To run this again: $PSCommandPath"
        Write-Host 'Restart, or sign out and in, for Start and the taskbar to pick up every change.'
    } finally {
        if (-not $DryRun) { Stop-Transcript | Out-Null }
    }
    return $code
}

# Run, unless the file is dot-sourced (the tests do that to reach the functions).
if ($MyInvocation.InvocationName -ne '.') {
    $exit = 1
    try { $exit = Invoke-Main } catch { Write-Host "Error: $($_.Exception.Message)" -ForegroundColor Red }
    if (-not $DryRun) { [void] (Read-Host 'Press Enter to close') }
    exit $exit
}
