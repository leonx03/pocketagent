<#
.SYNOPSIS
    Debloats an installed Windows 10 or 11: removes preinstalled apps, turns off ads and
    suggestions, and sets diagnostic data to the minimum. Shows the list first, asks, and
    makes a restore point before it changes anything.

.DESCRIPTION
    Runs inside Windows, from the stick's POCKETAGENT drive (Start-Debloat.cmd starts it).

    1. Checks every item in its list against this PC and shows what is still to do. Items
       that are done already, or that do not apply (an app that is not installed), are
       counted, not offered: running the script again changes nothing that is done.
    2. You switch items on or off by number, and can show exactly what any item changes
       (i N): every app package, registry value and service, with its value now.
    3. It shows the plan and waits until you type yes.
    4. It makes a System Restore point, and stops if that fails.
    5. It applies the items, checks each one again, and writes a log with every value
       before and after to %ProgramData%\pocketagent\debloat.

    The Microsoft Store, App Installer (winget), Windows Security, Notepad, Terminal,
    Calculator, Photos, Paint, Snipping Tool, Camera and the media codecs are never removed.

    Removed apps can be installed again from the Microsoft Store. The restore point brings
    back registry values and services; it does not bring back removed apps.

    Needs administrator rights and Windows PowerShell 5.1 (powershell.exe). Started without
    them, it asks for them (UAC) and continues in a new window.

.EXAMPLE
    Start-Debloat.cmd
    The normal way: double-click it on the POCKETAGENT drive.

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File pocketagent-debloat.ps1 -List
    Shows every item and its state on this PC, and changes nothing.

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File pocketagent-debloat.ps1 -Only ads.start,ads.lockscreen
    Offers only these two items, still with the list, the plan and the question.
#>
[CmdletBinding()]
param(
    # Show every item and its state, change nothing.
    [switch] $List,
    # Select exactly these item ids (see -List) instead of the defaults.
    [string[]] $Only,
    # Apply the -Only items without the interactive questions. Only together with -Only:
    # the ids you typed on the command line are your consent.
    [switch] $Yes,
    # Do not make a restore point (for a test VM or a Windows Server without System
    # Restore). The plan says so before you confirm.
    [switch] $NoRestorePoint,
    # Where the log goes. Default: %ProgramData%\pocketagent\debloat.
    [string] $LogDir,
    # Wait for Enter before exiting. Set when the script restarts itself elevated.
    [switch] $Pause
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'

$ScriptVersion = '1'

# --------------------------------------------------------------------------------------
# The list. Every change the script can make is here, in plain sight.
#
#   Kind Appx      Packages: package names (wildcards allowed). Removed for every user
#                  and from the provisioned image, so new accounts do not get them.
#   Kind Registry  Values: Path, Name, Value, Type. Set as given.
#   Kind Service   Services: service names. Stopped and set to Disabled.
#
# Default: whether the item is switched on in the list before you change anything.
# --------------------------------------------------------------------------------------

# Never removed, whatever the list says. The tests check that no item matches these.
$ProtectedPackages = @(
    'Microsoft.WindowsStore'
    'Microsoft.StorePurchaseApp'
    'Microsoft.DesktopAppInstaller'
    'Microsoft.SecHealthUI'
    'Microsoft.WindowsNotepad'
    'Microsoft.WindowsTerminal'
    'Microsoft.WindowsCalculator'
    'Microsoft.Windows.Photos'
    'Microsoft.Paint'
    'Microsoft.ScreenSketch'
    'Microsoft.WindowsCamera'
    'Microsoft.XboxIdentityProvider'
    'Microsoft.VCLibs*'
    'Microsoft.UI.Xaml*'
    'Microsoft.NET.*'
    'Microsoft.WindowsAppRuntime*'
    'Microsoft.HEIFImageExtension'
    'Microsoft.HEVCVideoExtension'
    'Microsoft.VP9VideoExtensions'
    'Microsoft.WebMediaExtensions'
    'Microsoft.WebpImageExtension'
    'Microsoft.RawImageExtension'
    'Microsoft.AV1VideoExtension'
)

# Whether a package (name, or full name with version) is on the protected list. Checked
# again right before every removal, whatever the list above says.
function Test-ProtectedPackage([string] $Name) {
    $base = ($Name -split '_')[0]
    foreach ($q in $ProtectedPackages) { if ($base -like $q) { return $true } }
    return $false
}

function New-AppItem([string] $Id, [string] $Title, [bool] $Default, [string[]] $Packages, [string] $Note = '') {
    [pscustomobject]@{ Id = $Id; Group = 'Apps'; Title = $Title; Default = $Default; Kind = 'Appx'; Packages = $Packages; Note = $Note }
}

function New-RegItem([string] $Id, [string] $Group, [string] $Title, [bool] $Default, [object[]] $Values, [string] $Note = '') {
    [pscustomobject]@{ Id = $Id; Group = $Group; Title = $Title; Default = $Default; Kind = 'Registry'; Values = $Values; Note = $Note }
}

function New-RegValue([string] $Path, [string] $Name, [int] $Value) {
    [pscustomobject]@{ Path = $Path; Name = $Name; Value = $Value; Type = 'DWord' }
}

function Get-DebloatCatalog {
    $cdm = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager'
    $adv = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced'
    $pol = 'HKLM:\SOFTWARE\Policies\Microsoft\Windows'

    @(
        # Microsoft apps that come with Windows.
        New-AppItem 'apps.clipchamp' 'Clipchamp (video editor)' $true @('Clipchamp.Clipchamp')
        New-AppItem 'apps.news' 'Microsoft News' $true @('Microsoft.BingNews')
        New-AppItem 'apps.weather' 'Weather' $true @('Microsoft.BingWeather')
        New-AppItem 'apps.bing-search' 'Bing Search app' $true @('Microsoft.BingSearch')
        New-AppItem 'apps.solitaire' 'Solitaire Collection' $true @('Microsoft.MicrosoftSolitaireCollection')
        New-AppItem 'apps.tips' 'Tips' $true @('Microsoft.Getstarted')
        New-AppItem 'apps.office-hub' 'Microsoft 365 (Office) hub app' $true @('Microsoft.MicrosoftOfficeHub') 'Only the hub that advertises Microsoft 365. Installed Office apps stay.'
        New-AppItem 'apps.feedback-hub' 'Feedback Hub' $true @('Microsoft.WindowsFeedbackHub')
        New-AppItem 'apps.maps' 'Maps' $true @('Microsoft.WindowsMaps')
        New-AppItem 'apps.people' 'People' $true @('Microsoft.People')
        New-AppItem 'apps.power-automate' 'Power Automate' $true @('Microsoft.PowerAutomateDesktop')
        New-AppItem 'apps.family' 'Microsoft Family' $true @('MicrosoftCorporationII.MicrosoftFamily')
        New-AppItem 'apps.teams' 'Teams (personal)' $true @('MicrosoftTeams', 'MSTeams') 'Teams for work or school is installed separately and is not touched.'
        New-AppItem 'apps.copilot' 'Copilot app' $true @('Microsoft.Copilot') 'Copilot in the browser and in Microsoft 365 apps is not touched.'
        New-AppItem 'apps.dev-home' 'Dev Home' $true @('Microsoft.Windows.DevHome')
        New-AppItem 'apps.mail-calendar' 'Mail and Calendar (retired)' $true @('microsoft.windowscommunicationsapps')
        New-AppItem 'apps.films-tv' 'Films and TV' $true @('Microsoft.ZuneVideo')
        New-AppItem 'apps.cortana' 'Cortana' $true @('Microsoft.549981C3F5F10')
        New-AppItem 'apps.windows10-extras' 'Old Windows 10 extras: 3D Viewer, Paint 3D, Mixed Reality Portal, Skype, Messaging, Mobile Plans, Print 3D, Wallet' $true @(
            'Microsoft.Microsoft3DViewer', 'Microsoft.MSPaint', 'Microsoft.MixedReality.Portal', 'Microsoft.SkypeApp',
            'Microsoft.Messaging', 'Microsoft.OneConnect', 'Microsoft.Print3D', 'Microsoft.Wallet') 'Paint 3D is Microsoft.MSPaint; the normal Paint (Microsoft.Paint) stays.'
        New-AppItem 'apps.get-help' 'Get Help' $false @('Microsoft.GetHelp') 'Some troubleshooters open it.'
        New-AppItem 'apps.todo' 'Microsoft To Do' $false @('Microsoft.Todos')
        New-AppItem 'apps.outlook' 'Outlook (new)' $false @('Microsoft.OutlookForWindows')
        New-AppItem 'apps.media-player' 'Media Player' $false @('Microsoft.ZuneMusic') 'The default player for music and video files.'
        New-AppItem 'apps.phone-link' 'Phone Link' $false @('Microsoft.YourPhone')
        New-AppItem 'apps.xbox' 'Xbox app and Game Bar' $false @(
            'Microsoft.GamingApp', 'Microsoft.XboxApp', 'Microsoft.XboxGamingOverlay', 'Microsoft.XboxGameOverlay',
            'Microsoft.XboxSpeechToTextOverlay') 'Games from the Xbox app or Game Pass need it. The Xbox sign-in (identity provider) stays.'

        # Apps of other companies that Windows installs or pins as advertising.
        New-AppItem 'apps.promoted.spotify' 'Spotify (promoted)' $true @('SpotifyAB.SpotifyMusic') 'Switch it off if you use Spotify.'
        New-AppItem 'apps.promoted.disney' 'Disney+ (promoted)' $true @('Disney.37853FC22B2CE')
        New-AppItem 'apps.promoted.netflix' 'Netflix (promoted)' $true @('4DF9E0F8.Netflix')
        New-AppItem 'apps.promoted.prime-video' 'Prime Video (promoted)' $true @('AmazonVideo.PrimeVideo')
        New-AppItem 'apps.promoted.tiktok' 'TikTok (promoted)' $true @('BytedancePte.Ltd.TikTok')
        New-AppItem 'apps.promoted.facebook' 'Facebook, Messenger and Instagram (promoted)' $true @('Facebook.Facebook', 'FACEBOOK.317180B0BB486', 'Facebook.InstagramBeta')
        New-AppItem 'apps.promoted.linkedin' 'LinkedIn (promoted)' $true @('7EE7776C.LinkedInforWindows')
        New-AppItem 'apps.promoted.candy-crush' 'Candy Crush and other king.com games (promoted)' $true @('king.com.*')
        New-AppItem 'apps.promoted.mcafee' 'McAfee (promoted trial)' $true @('5A894077.McAfeeSecurity')
        New-AppItem 'apps.promoted.whatsapp' 'WhatsApp' $false @('5319275A.WhatsAppDesktop') 'Off by default: many people install it themselves.'

        # Ads and suggestions.
        New-RegItem 'ads.start' 'Ads' 'No suggested apps, tips or recommendations in Start and Settings' $true @(
            New-RegValue $adv 'Start_IrisRecommendations' 0
            New-RegValue $adv 'Start_AccountNotifications' 0
            New-RegValue $cdm 'SystemPaneSuggestionsEnabled' 0
            New-RegValue $cdm 'SubscribedContent-338388Enabled' 0
            New-RegValue $cdm 'SubscribedContent-338389Enabled' 0
            New-RegValue $cdm 'SubscribedContent-353694Enabled' 0
            New-RegValue $cdm 'SubscribedContent-353696Enabled' 0
            New-RegValue $cdm 'SoftLandingEnabled' 0
        ) 'For your account. Pinned apps and your own files in Start stay.'
        New-RegItem 'ads.silent-installs' 'Ads' 'No apps installed or pinned silently (Spotify, games and the like)' $true @(
            New-RegValue $cdm 'SilentInstalledAppsEnabled' 0
            New-RegValue $cdm 'PreInstalledAppsEnabled' 0
            New-RegValue $cdm 'OemPreInstalledAppsEnabled' 0
            New-RegValue "$pol\CloudContent" 'DisableWindowsConsumerFeatures' 1
        ) 'The CloudContent policy only works on Enterprise and Education; the other values work on Home and Pro.'
        New-RegItem 'ads.lockscreen' 'Ads' 'No fun facts, tips and ads on the lock screen' $true @(
            New-RegValue $cdm 'RotatingLockScreenOverlayEnabled' 0
            New-RegValue $cdm 'SubscribedContent-338387Enabled' 0
        ) 'Windows Spotlight pictures stay if you use them.'
        New-RegItem 'ads.welcome' 'Ads' 'No "Let us finish setting up your PC" screens and Windows welcome experience' $true @(
            New-RegValue 'HKCU:\Software\Microsoft\Windows\CurrentVersion\UserProfileEngagement' 'ScoobeSystemSettingEnabled' 0
            New-RegValue $cdm 'SubscribedContent-310093Enabled' 0
        )
        New-RegItem 'ads.explorer' 'Ads' 'No OneDrive and Microsoft 365 notices in File Explorer' $true @(
            New-RegValue $adv 'ShowSyncProviderNotifications' 0
        )
        New-RegItem 'ads.web-search' 'Ads' 'No Bing web results in Start search' $true @(
            New-RegValue 'HKCU:\Software\Policies\Microsoft\Windows\Explorer' 'DisableSearchBoxSuggestions' 1
            New-RegValue 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Search' 'BingSearchEnabled' 0
        ) 'Start search then finds apps, settings and files on this PC only.'
        New-RegItem 'ads.widgets' 'Ads' 'Widgets board off (news feed on the taskbar)' $true @(
            New-RegValue 'HKLM:\SOFTWARE\Policies\Microsoft\Dsh' 'AllowNewsAndInterests' 0
        ) 'For every user. The weather and news button on the taskbar goes away.'

        # Privacy and diagnostic data.
        New-RegItem 'privacy.diagnostic-data' 'Privacy' 'Diagnostic data: required only, no feedback questions' $true @(
            New-RegValue "$pol\DataCollection" 'AllowTelemetry' 1
            New-RegValue "$pol\DataCollection" 'DoNotShowFeedbackNotifications' 1
            New-RegValue 'HKCU:\Software\Microsoft\Siuf\Rules' 'NumberOfSIUFInPeriod' 0
        ) 'Required (1) is the lowest level Home and Pro allow. Windows Update keeps working.'
        New-RegItem 'privacy.tailored' 'Privacy' 'No tailored experiences from diagnostic data' $true @(
            New-RegValue 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Privacy' 'TailoredExperiencesWithDiagnosticDataEnabled' 0
        )
        New-RegItem 'privacy.advertising-id' 'Privacy' 'Advertising ID off' $true @(
            New-RegValue 'HKCU:\Software\Microsoft\Windows\CurrentVersion\AdvertisingInfo' 'Enabled' 0
            New-RegValue "$pol\AdvertisingInfo" 'DisabledByGroupPolicy' 1
        )
        New-RegItem 'privacy.activity-history' 'Privacy' 'Activity history not collected or uploaded' $true @(
            New-RegValue "$pol\System" 'PublishUserActivities' 0
            New-RegValue "$pol\System" 'UploadUserActivities' 0
        )
        New-RegItem 'privacy.typing' 'Privacy' 'Typing and inking data not sent to improve recognition' $true @(
            New-RegValue 'HKCU:\Software\Microsoft\Input\TIPC' 'Enabled' 0
        )
        New-RegItem 'privacy.recall' 'Privacy' 'Recall: no snapshots (Copilot+ PCs)' $false @(
            New-RegValue "$pol\WindowsAI" 'DisableAIDataAnalysis' 1
        ) 'Only Copilot+ PCs have Recall, and it is off until you turn it on.'

        [pscustomobject]@{
            Id = 'privacy.diagtrack-service'; Group = 'Privacy'; Default = $false; Kind = 'Service'
            Title = 'Stop the telemetry service (Connected User Experiences and Telemetry)'
            Services = @('DiagTrack')
            Note = 'Off by default: the policy above already limits the data, and some support tools expect the service.'
        }
    )
}

# --------------------------------------------------------------------------------------
# What the script reads and writes on Windows. Small wrappers, so the tests can replace
# them and run anywhere.
# --------------------------------------------------------------------------------------

$script:ProvisionedCache = $null

function Get-RegistryValue([string] $Path, [string] $Name) {
    if (-not (Test-Path -LiteralPath $Path)) { return $null }
    $item = Get-ItemProperty -LiteralPath $Path -Name $Name -ErrorAction SilentlyContinue
    if ($null -eq $item) { return $null }
    return $item.$Name
}

function Set-RegistryValue([string] $Path, [string] $Name, [object] $Value, [string] $Type) {
    if (-not (Test-Path -LiteralPath $Path)) { New-Item -Path $Path -Force | Out-Null }
    New-ItemProperty -LiteralPath $Path -Name $Name -Value $Value -PropertyType $Type -Force | Out-Null
}

function Remove-RegistryValue([string] $Path, [string] $Name) {
    if (Test-Path -LiteralPath $Path) { Remove-ItemProperty -LiteralPath $Path -Name $Name -ErrorAction SilentlyContinue }
}

# A flag of a package; older Windows 10 builds do not have every property.
function Test-PackageFlag([object] $Package, [string] $Name) {
    $prop = $Package.PSObject.Properties[$Name]
    return ($null -ne $prop -and [bool] $prop.Value)
}

# Installed packages, for every user. Frameworks and packages Windows marks as
# non-removable are left out: those are never ours to remove.
function Get-InstalledAppx([string] $Pattern) {
    @(Get-AppxPackage -AllUsers -Name $Pattern -ErrorAction SilentlyContinue |
            Where-Object { -not (Test-PackageFlag $_ 'IsFramework') -and -not (Test-PackageFlag $_ 'NonRemovable') } |
            Select-Object -ExpandProperty PackageFullName -Unique)
}

function Get-ProvisionedAppx([string] $Pattern) {
    if ($null -eq $script:ProvisionedCache) {
        $script:ProvisionedCache = @(Get-AppxProvisionedPackage -Online -ErrorAction SilentlyContinue)
    }
    @($script:ProvisionedCache | Where-Object { $_.DisplayName -like $Pattern } | Select-Object -ExpandProperty PackageName)
}

function Remove-InstalledAppx([string] $PackageFullName) {
    Remove-AppxPackage -Package $PackageFullName -AllUsers
}

function Remove-ProvisionedAppx([string] $PackageName) {
    Remove-AppxProvisionedPackage -Online -PackageName $PackageName | Out-Null
    $script:ProvisionedCache = $null
}

function Get-ServiceStartType([string] $Name) {
    $svc = Get-Service -Name $Name -ErrorAction SilentlyContinue
    if ($null -eq $svc) { return $null }
    return [string] $svc.StartType
}

function Disable-ServiceNow([string] $Name) {
    Stop-Service -Name $Name -Force -ErrorAction SilentlyContinue
    Set-Service -Name $Name -StartupType Disabled
}

# --------------------------------------------------------------------------------------
# State: what is still to do. 'todo', 'done' or 'absent' (nothing here to change).
# --------------------------------------------------------------------------------------

function Test-ValueMatch([object] $Current, [object] $Wanted) {
    if ($null -eq $Current) { return $false }
    return ([string] $Current) -eq ([string] $Wanted)
}

function Get-AppxPresence([pscustomobject] $Item) {
    $found = @()
    foreach ($p in $Item.Packages) {
        foreach ($full in (Get-InstalledAppx $p)) { $found += [pscustomobject]@{ Where = 'installed'; Name = $full } }
        foreach ($prov in (Get-ProvisionedAppx $p)) { $found += [pscustomobject]@{ Where = 'provisioned'; Name = $prov } }
    }
    return $found
}

function Get-DebloatItemState([pscustomobject] $Item) {
    switch ($Item.Kind) {
        'Appx' {
            if (@(Get-AppxPresence $Item).Count -gt 0) { return 'todo' }
            return 'absent'
        }
        'Registry' {
            foreach ($v in $Item.Values) {
                if (-not (Test-ValueMatch (Get-RegistryValue $v.Path $v.Name) $v.Value)) { return 'todo' }
            }
            return 'done'
        }
        'Service' {
            $any = $false
            foreach ($s in $Item.Services) {
                $start = Get-ServiceStartType $s
                if ($null -eq $start) { continue }
                $any = $true
                if ($start -ne 'Disabled') { return 'todo' }
            }
            if ($any) { return 'done' }
            return 'absent'
        }
        default { throw "unknown kind $($Item.Kind) in item $($Item.Id)" }
    }
}

# Every single change an item makes, with the value now: what 'i N' shows.
function Get-DebloatItemDetail([pscustomobject] $Item) {
    $lines = @()
    switch ($Item.Kind) {
        'Appx' {
            $presence = @(Get-AppxPresence $Item)
            foreach ($p in $Item.Packages) {
                $lines += "remove app package $p (for every user, and from the image for new accounts)"
            }
            if ($presence.Count -eq 0) { $lines += '  now: not on this PC' }
            foreach ($f in $presence) { $lines += "  now $($f.Where): $($f.Name)" }
        }
        'Registry' {
            foreach ($v in $Item.Values) {
                $now = Get-RegistryValue $v.Path $v.Name
                if ($null -eq $now) { $now = 'not set' }
                $lines += "set $($v.Path)\$($v.Name) = $($v.Value) ($($v.Type)); now: $now"
            }
        }
        'Service' {
            foreach ($s in $Item.Services) {
                $now = Get-ServiceStartType $s
                if ($null -eq $now) { $now = 'not on this PC' }
                $lines += "stop service $s and set its start type to Disabled; now: $now"
            }
        }
    }
    if ($Item.Note) { $lines += "note: $($Item.Note)" }
    return $lines
}

# --------------------------------------------------------------------------------------
# Applying an item. Each change is recorded with its value before and after.
# --------------------------------------------------------------------------------------

function Invoke-DebloatItem([pscustomobject] $Item) {
    $records = @()
    switch ($Item.Kind) {
        'Appx' {
            foreach ($p in $Item.Packages) {
                foreach ($prov in (Get-ProvisionedAppx $p)) {
                    $r = [pscustomobject]@{ Item = $Item.Id; Change = 'remove provisioned package'; Target = $prov; Before = 'provisioned'; After = ''; Error = '' }
                    if (Test-ProtectedPackage $prov) { $r.After = 'failed'; $r.Error = 'protected package, not removed'; $records += $r; continue }
                    try { Remove-ProvisionedAppx $prov; $r.After = 'removed' } catch { $r.After = 'failed'; $r.Error = $_.Exception.Message }
                    $records += $r
                }
                foreach ($full in (Get-InstalledAppx $p)) {
                    $r = [pscustomobject]@{ Item = $Item.Id; Change = 'remove installed package'; Target = $full; Before = 'installed'; After = ''; Error = '' }
                    if (Test-ProtectedPackage $full) { $r.After = 'failed'; $r.Error = 'protected package, not removed'; $records += $r; continue }
                    try { Remove-InstalledAppx $full; $r.After = 'removed' } catch { $r.After = 'failed'; $r.Error = $_.Exception.Message }
                    $records += $r
                }
            }
        }
        'Registry' {
            foreach ($v in $Item.Values) {
                $before = Get-RegistryValue $v.Path $v.Name
                if (Test-ValueMatch $before $v.Value) { continue }
                $r = [pscustomobject]@{ Item = $Item.Id; Change = 'set registry value'; Target = "$($v.Path)\$($v.Name)"; Before = $before; After = ''; Error = '' }
                if ($null -eq $before) { $r.Before = 'not set' }
                try { Set-RegistryValue $v.Path $v.Name $v.Value $v.Type; $r.After = $v.Value } catch { $r.After = 'failed'; $r.Error = $_.Exception.Message }
                $records += $r
            }
        }
        'Service' {
            foreach ($s in $Item.Services) {
                $before = Get-ServiceStartType $s
                if ($null -eq $before -or $before -eq 'Disabled') { continue }
                $r = [pscustomobject]@{ Item = $Item.Id; Change = 'disable service'; Target = $s; Before = $before; After = ''; Error = '' }
                try { Disable-ServiceNow $s; $r.After = 'Disabled' } catch { $r.After = 'failed'; $r.Error = $_.Exception.Message }
                $records += $r
            }
        }
    }
    return $records
}

# --------------------------------------------------------------------------------------
# Selection: which of the offered items are switched on.
# --------------------------------------------------------------------------------------

# The starting selection: the defaults, or exactly the -Only ids.
function Get-InitialSelection([object[]] $Catalog, [string[]] $Only) {
    $sel = @{}
    foreach ($item in $Catalog) {
        if ($Only) { $sel[$item.Id] = ($Only -contains $item.Id) } else { $sel[$item.Id] = [bool] $item.Default }
    }
    return $sel
}

# One line typed at the list. Returns 'go', 'quit', 'info N' or 'ok', or an error text
# starting with 'error:'. $Offered are the items shown, in order (number = index + 1).
function Update-Selection([hashtable] $Selection, [object[]] $Offered, [string] $Line) {
    $t = $Line.Trim().ToLowerInvariant()
    switch -Regex ($t) {
        '^(go|g)$' { return 'go' }
        '^(q|quit)$' { return 'quit' }
        '^(a|all)$' { foreach ($i in $Offered) { $Selection[$i.Id] = $true }; return 'ok' }
        '^(n|none)$' { foreach ($i in $Offered) { $Selection[$i.Id] = $false }; return 'ok' }
        '^i\s*(\d+)$' {
            $n = [int] $Matches[1]
            if ($n -lt 1 -or $n -gt $Offered.Count) { return "error: there is no item $n" }
            return "info $n"
        }
        '^[\d\s,\-]+$' {
            $nums = @()
            foreach ($part in ($t -split '[\s,]+' | Where-Object { $_ })) {
                if ($part -match '^(\d+)-(\d+)$') { $nums += [int] $Matches[1]..[int] $Matches[2] }
                elseif ($part -match '^\d+$') { $nums += [int] $part }
                else { return "error: cannot read '$part'" }
            }
            foreach ($n in $nums) {
                if ($n -lt 1 -or $n -gt $Offered.Count) { return "error: there is no item $n" }
            }
            foreach ($n in $nums) { $id = $Offered[$n - 1].Id; $Selection[$id] = -not $Selection[$id] }
            return 'ok'
        }
        default { return "error: type numbers, i N, a, n, go or q" }
    }
}

# The items that will be applied: offered (still to do) and switched on.
function Get-DebloatPlan([object[]] $Offered, [hashtable] $Selection) {
    @($Offered | Where-Object { $Selection[$_.Id] })
}

# --------------------------------------------------------------------------------------
# The restore point.
# --------------------------------------------------------------------------------------

function New-DebloatRestorePoint {
    $key = 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore'
    $freqName = 'SystemRestorePointCreationFrequency'
    $drive = "$env:SystemDrive\"
    $before = @(Get-ComputerRestorePoint -ErrorAction SilentlyContinue | ForEach-Object { $_.SequenceNumber } | Sort-Object)
    $last = 0
    if ($before.Count -gt 0) { $last = $before[-1] }

    # Windows' default; turning it on when it is already on changes nothing.
    Enable-ComputerRestore -Drive $drive
    # Windows makes at most one restore point per 24 hours and skips the rest without an
    # error. Lift that limit for this one call, and put it back.
    $oldFreq = Get-RegistryValue $key $freqName
    try {
        Set-RegistryValue $key $freqName 0 'DWord'
        Checkpoint-Computer -Description 'pocketagent debloat' -RestorePointType MODIFY_SETTINGS
    } finally {
        if ($null -eq $oldFreq) { Remove-RegistryValue $key $freqName } else { Set-RegistryValue $key $freqName $oldFreq 'DWord' }
    }
    $new = @(Get-ComputerRestorePoint -ErrorAction SilentlyContinue | Where-Object { $_.SequenceNumber -gt $last })
    if ($new.Count -eq 0) { throw 'Windows reported no new restore point.' }
    return $new[-1]
}

# --------------------------------------------------------------------------------------
# Screen output.
# --------------------------------------------------------------------------------------

function Write-ItemTable([object[]] $Items, [hashtable] $Selection, [hashtable] $States, [switch] $All) {
    $group = ''
    $n = 0
    foreach ($item in $Items) {
        $n++
        if ($item.Group -ne $group) { $group = $item.Group; Write-Host ''; Write-Host "  $group" -ForegroundColor Cyan }
        if ($All) {
            $state = $States[$item.Id]
            $mark = '    '
            if ($state -eq 'todo') { $mark = 'TODO' }
            elseif ($state -eq 'done') { $mark = 'done' }
            elseif ($state -eq 'absent') { $mark = ' -- ' }
            $default = ' '
            if ($item.Default) { $default = '*' }
            Write-Host ("  {0} {1} {2,-28} {3}" -f $mark, $default, $item.Id, $item.Title)
        } else {
            $box = '[ ]'
            if ($Selection[$item.Id]) { $box = '[x]' }
            Write-Host ("  {0,3}  {1}  {2}" -f $n, $box, $item.Title)
        }
    }
    Write-Host ''
}

function Write-Detail([pscustomobject] $Item) {
    Write-Host ''
    Write-Host "  $($Item.Title)  ($($Item.Id))" -ForegroundColor Cyan
    foreach ($l in (Get-DebloatItemDetail $Item)) { Write-Host "    $l" }
    Write-Host ''
}

function Read-Answer([string] $Prompt) {
    Write-Host -NoNewline "$Prompt "
    return [string] (Read-Host)
}

function Test-YesAnswer([string] $Answer) {
    $a = $Answer.Trim().ToLowerInvariant()
    return ($a -eq 'yes' -or $a -eq 'ja')
}

# --------------------------------------------------------------------------------------
# Start-up checks.
# --------------------------------------------------------------------------------------

function Test-IsWindows {
    return [Environment]::OSVersion.Platform -eq [PlatformID]::Win32NT
}

function Test-IsAdmin {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    return (New-Object Security.Principal.WindowsPrincipal $id).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

# The Appx and System Restore cmdlets need Windows PowerShell 5.1, and all of it needs
# administrator rights.
function Test-NeedsRestart {
    return ($PSVersionTable.PSEdition -eq 'Core' -or -not (Test-IsAdmin))
}

# Starts the script again in Windows PowerShell 5.1, elevated, with the same parameters.
function Restart-Elevated {
    $argList = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', "`"$PSCommandPath`"", '-Pause')
    if ($List) { $argList += '-List' }
    if ($Only) { $argList += '-Only'; $argList += ($Only -join ',') }
    if ($Yes) { $argList += '-Yes' }
    if ($NoRestorePoint) { $argList += '-NoRestorePoint' }
    if ($LogDir) { $argList += '-LogDir'; $argList += "`"$LogDir`"" }
    $exe = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
    Start-Process -FilePath $exe -ArgumentList $argList -Verb RunAs | Out-Null
}

function Get-RunningUser {
    return [Security.Principal.WindowsIdentity]::GetCurrent().Name
}

# The person signed in to Windows, when it is not the account this script runs as (a
# standard user who elevated with another account's password). Then the "your account"
# settings would land in that other account.
function Get-SignedInUserMismatch {
    try {
        $console = (Get-CimInstance -ClassName Win32_ComputerSystem).UserName
    } catch { return $null }
    $me = Get-RunningUser
    if ($console -and $console -ne $me) { return $console }
    return $null
}

# --------------------------------------------------------------------------------------
# The run.
# --------------------------------------------------------------------------------------

# -Only a,b through powershell.exe -File (or Start-Debloat.cmd) arrives as one string.
function Split-ItemId([string[]] $Ids) {
    @($Ids | ForEach-Object { $_ -split '[,\s]+' } | Where-Object { $_ } | ForEach-Object { $_.Trim() })
}

function Invoke-Main {
    if ($Only) { $script:Only = Split-ItemId $Only }
    if (-not $LogDir) { $script:LogDir = Join-Path $env:ProgramData 'pocketagent\debloat' }
    if (-not (Test-IsWindows)) {
        Write-Host 'pocketagent-debloat runs on Windows only. On the stick, open the POCKETAGENT drive from Windows.'
        return 1
    }
    if ($Yes -and -not $Only) {
        Write-Host '-Yes needs -Only with the item ids you want: run -List to see them.' -ForegroundColor Red
        return 1
    }
    if (Test-NeedsRestart) {
        Write-Host 'Asking for administrator rights; the script continues in a new Windows PowerShell window.'
        try { Restart-Elevated; return 0 } catch {
            Write-Host "Could not start it elevated: $($_.Exception.Message)" -ForegroundColor Red
            return 1
        }
    }

    $os = Get-CimInstance -ClassName Win32_OperatingSystem
    $display = Get-RegistryValue 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion' 'DisplayVersion'
    Write-Host ''
    Write-Host "pocketagent debloat $ScriptVersion" -ForegroundColor Cyan
    Write-Host ("  {0} {1}, build {2}" -f $os.Caption, $display, $os.BuildNumber).Replace(" ,", ",")
    Write-Host "  running as $(Get-RunningUser)"
    $other = Get-SignedInUserMismatch
    if ($other) {
        Write-Host "  Note: $other is signed in, but this runs as another account. Settings 'for your account'" -ForegroundColor Yellow
        Write-Host '  go to the account this runs as. Run it from an administrator account to set them for yourself.' -ForegroundColor Yellow
    }

    $catalog = @(Get-DebloatCatalog)
    if ($Only) {
        $unknown = @($Only | Where-Object { $id = $_; -not ($catalog | Where-Object { $_.Id -eq $id }) })
        if ($unknown.Count -gt 0) {
            Write-Host "Unknown item ids: $($unknown -join ', '). Run -List to see them." -ForegroundColor Red
            return 1
        }
    }

    Write-Host '  checking this PC...'
    $states = @{}
    foreach ($item in $catalog) { $states[$item.Id] = Get-DebloatItemState $item }

    if ($List) {
        Write-Host ''
        Write-Host '  TODO = still to do, done = done already, -- = not on this PC, * = on by default'
        Write-ItemTable $catalog @{} $states -All
        return 0
    }

    $selection = Get-InitialSelection $catalog $Only
    $offered = @($catalog | Where-Object { $states[$_.Id] -eq 'todo' })
    if ($Only) { $offered = @($offered | Where-Object { $Only -contains $_.Id }) }
    $skipped = $catalog.Count - @($catalog | Where-Object { $states[$_.Id] -eq 'todo' }).Count

    if ($offered.Count -eq 0) {
        Write-Host ''
        Write-Host 'Nothing to do: every item is done already or not on this PC (-List shows them).' -ForegroundColor Green
        return 0
    }

    if (-not $Yes) {
        while ($true) {
            Write-ItemTable $offered $selection $states
            Write-Host "  Done already or not on this PC: $skipped items (run with -List to see them)."
            Write-Host '  Type numbers to switch items on or off (3 7 12, or 3-9), i N for what item N changes,'
            Write-Host '  a for all, n for none, go to continue, q to quit.'
            $answer = Update-Selection $selection $offered (Read-Answer '>')
            if ($answer -eq 'go') { break }
            if ($answer -eq 'quit') { Write-Host 'Nothing was changed.'; return 0 }
            if ($answer -like 'info *') { Write-Detail $offered[[int] $answer.Substring(5) - 1]; [void] (Read-Answer 'Enter to go back.') }
            elseif ($answer -like 'error:*') { Write-Host "  $answer" -ForegroundColor Yellow }
        }
    }

    $plan = @(Get-DebloatPlan $offered $selection)
    if ($plan.Count -eq 0) { Write-Host 'Nothing selected. Nothing was changed.'; return 0 }

    Write-Host ''
    Write-Host 'The plan' -ForegroundColor Cyan
    if ($NoRestorePoint) {
        Write-Host '  - NO restore point (-NoRestorePoint).' -ForegroundColor Yellow
    } else {
        Write-Host "  - Turn on System Protection for $env:SystemDrive if it is off (the Windows default), and make a restore point."
    }
    foreach ($item in $plan) { Write-Host "  - $($item.Title)" }
    Write-Host "  - Write a log to $LogDir."
    Write-Host ''
    if (-not $Yes) {
        if (-not (Test-YesAnswer (Read-Answer "Type yes to apply these $($plan.Count) items:"))) {
            Write-Host 'Nothing was changed.'
            return 0
        }
    }

    New-Item -ItemType Directory -Path $LogDir -Force | Out-Null
    $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
    $logBase = Join-Path $LogDir "debloat-$stamp"
    Start-Transcript -Path "$logBase.log" | Out-Null
    try {
        if (-not $NoRestorePoint) {
            Write-Host 'Making a restore point (this can take a minute)...'
            try {
                $rp = New-DebloatRestorePoint
                Write-Host "  restore point $($rp.SequenceNumber): $($rp.Description)" -ForegroundColor Green
            } catch {
                Write-Host "No restore point: $($_.Exception.Message)" -ForegroundColor Red
                Write-Host 'Stopped before any change. Check System Protection (sysdm.cpl, tab System Protection) and run it again.' -ForegroundColor Red
                return 1
            }
        }

        $records = @()
        foreach ($item in $plan) {
            Write-Host "- $($item.Title)"
            $r = @(Invoke-DebloatItem $item)
            foreach ($x in $r) {
                if ($x.After -eq 'failed') { Write-Host "    failed: $($x.Target): $($x.Error)" -ForegroundColor Red }
                else { Write-Host "    $($x.Change): $($x.Target)" }
            }
            $records += $r
        }

        Write-Host ''
        Write-Host 'Checking again...'
        $results = @()
        foreach ($item in $plan) {
            $state = Get-DebloatItemState $item
            $ok = ($state -ne 'todo')
            $results += [pscustomobject]@{ Id = $item.Id; Title = $item.Title; State = $state; Ok = $ok }
            if ($ok) { Write-Host "  ok    $($item.Title)" -ForegroundColor Green }
            else { Write-Host "  NOT   $($item.Title)" -ForegroundColor Red }
        }

        [pscustomobject]@{
            Version = $ScriptVersion; Time = (Get-Date).ToString('o'); Windows = "$($os.Caption) $display $($os.BuildNumber)"
            RestorePoint = (-not $NoRestorePoint); Changes = $records; Results = $results
        } | ConvertTo-Json -Depth 5 | Set-Content -Path "$logBase.json" -Encoding UTF8

        Write-Host ''
        Write-Host "Log: $logBase.log and .json (every value before and after)."
        Write-Host 'Sign out and in again, or restart, for Start, the taskbar and Explorer to pick up the changes.'
        if (@($results | Where-Object { -not $_.Ok }).Count -gt 0) {
            Write-Host 'Some items did not apply; see above. Running the script again retries only those.' -ForegroundColor Yellow
            return 1
        }
        return 0
    } finally {
        Stop-Transcript | Out-Null
    }
}

# Run, unless the file is dot-sourced (the tests do that to reach the functions).
if ($MyInvocation.InvocationName -ne '.') {
    $code = 1
    try { $code = Invoke-Main } catch { Write-Host "Error: $($_.Exception.Message)" -ForegroundColor Red }
    if ($Pause) { [void] (Read-Host 'Press Enter to close') }
    exit $code
}
