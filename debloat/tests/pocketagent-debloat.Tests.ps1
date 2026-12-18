# Pester 5 tests for pocketagent-debloat.ps1. They run anywhere (CI runs them on Linux):
# every function that reads or writes Windows is replaced by an in-memory fake.
#
#   pwsh -c 'Invoke-Pester debloat/tests'

BeforeAll {
    . (Join-Path $PSScriptRoot '..' 'pocketagent-debloat.ps1')

    # A fake Windows: registry values, installed and provisioned packages, services.
    function Reset-FakeWindows {
        $script:Reg = @{}
        $script:Installed = [System.Collections.ArrayList] @(
            'Clipchamp.Clipchamp_3.0.0.0_neutral__yxz26nhyzhsrt'
            'Microsoft.BingNews_4.0.0.0_x64__8wekyb3d8bbwe'
            'Microsoft.WindowsStore_22000.0.0.0_x64__8wekyb3d8bbwe'
        )
        $script:Provisioned = [System.Collections.ArrayList] @(
            'Clipchamp.Clipchamp_3.0.0.0_neutral_~_yxz26nhyzhsrt'
            'Microsoft.WindowsStore_22000.0.0.0_neutral_~_8wekyb3d8bbwe'
        )
        $script:Services = @{ DiagTrack = 'Automatic' }
        $script:Calls = [System.Collections.ArrayList] @()
    }

    function Get-RegistryValue([string] $Path, [string] $Name) { $script:Reg["$Path\$Name"] }
    function Set-RegistryValue([string] $Path, [string] $Name, [object] $Value, [string] $Type) {
        [void] $script:Calls.Add("set $Path\$Name")
        $script:Reg["$Path\$Name"] = $Value
    }
    function Get-InstalledAppx([string] $Pattern) { @($script:Installed | Where-Object { ($_ -split '_')[0] -like $Pattern }) }
    function Get-ProvisionedAppx([string] $Pattern) { @($script:Provisioned | Where-Object { ($_ -split '_')[0] -like $Pattern }) }
    function Remove-InstalledAppx([string] $PackageFullName) {
        [void] $script:Calls.Add("remove $PackageFullName")
        $script:Installed.Remove($PackageFullName)
    }
    function Remove-ProvisionedAppx([string] $PackageName) {
        [void] $script:Calls.Add("unprovision $PackageName")
        $script:Provisioned.Remove($PackageName)
    }
    function Get-ServiceStartType([string] $Name) { $script:Services[$Name] }
    function Disable-ServiceNow([string] $Name) {
        [void] $script:Calls.Add("disable $Name")
        $script:Services[$Name] = 'Disabled'
    }

    $script:Catalog = @(Get-DebloatCatalog)
    function Get-CatalogItem([string] $Id) { $script:Catalog | Where-Object { $_.Id -eq $Id } }
}

Describe 'the catalog' {
    It 'has unique ids' {
        $ids = $Catalog | ForEach-Object { $_.Id }
        @($ids | Group-Object | Where-Object { $_.Count -gt 1 }).Count | Should -Be 0
    }

    It 'gives every item a group, a title, a default and something to do' {
        foreach ($item in $Catalog) {
            $item.Group | Should -Not -BeNullOrEmpty
            $item.Title | Should -Not -BeNullOrEmpty
            ($item.Default -is [bool]) | Should -BeTrue
            switch ($item.Kind) {
                'Appx' { @($item.Packages).Count | Should -BeGreaterThan 0 }
                'Registry' { @($item.Values).Count | Should -BeGreaterThan 0 }
                'Service' { @($item.Services).Count | Should -BeGreaterThan 0 }
                default { throw "unknown kind $($item.Kind)" }
            }
        }
    }

    It 'never removes a protected package (the Store, winget, Windows Security, ...)' {
        foreach ($item in ($Catalog | Where-Object { $_.Kind -eq 'Appx' })) {
            foreach ($p in $item.Packages) {
                foreach ($q in $ProtectedPackages) {
                    ($p -like $q) | Should -BeFalse -Because "$($item.Id) has $p, protected by $q"
                    ($q -like $p) | Should -BeFalse -Because "$($item.Id) has $p, which matches protected $q"
                }
            }
        }
    }

    It 'only writes DWORDs under HKCU or HKLM, with sane paths' {
        foreach ($item in ($Catalog | Where-Object { $_.Kind -eq 'Registry' })) {
            foreach ($v in $item.Values) {
                $v.Path | Should -Match '^HK(CU|LM):\\(Software|SOFTWARE)\\'
                $v.Name | Should -Not -BeNullOrEmpty
                $v.Type | Should -Be 'DWord'
            }
        }
    }

    It 'removes nothing of OneDrive, Edge or the Store' {
        $packages = ($Catalog | Where-Object { $_.Kind -eq 'Appx' } | ForEach-Object { $_.Packages }) -join ' '
        $packages | Should -Not -Match 'WindowsStore|OneDrive|MicrosoftEdge|DesktopAppInstaller'
    }

    It 'is plain ASCII, so Windows PowerShell 5.1 reads it right' {
        $bytes = [IO.File]::ReadAllBytes((Join-Path $PSScriptRoot '..' 'pocketagent-debloat.ps1'))
        @($bytes | Where-Object { $_ -gt 127 }).Count | Should -Be 0
    }
}

Describe 'state and applying' {
    BeforeEach { Reset-FakeWindows }

    It 'sees an installed app as todo and a missing one as absent' {
        Get-DebloatItemState (Get-CatalogItem 'apps.clipchamp') | Should -Be 'todo'
        Get-DebloatItemState (Get-CatalogItem 'apps.solitaire') | Should -Be 'absent'
    }

    It 'removes an app for every user and from the image' {
        $records = Invoke-DebloatItem (Get-CatalogItem 'apps.clipchamp')
        @($records).Count | Should -Be 2
        @($records | Where-Object { $_.After -ne 'removed' }).Count | Should -Be 0
        $Calls | Should -Contain 'unprovision Clipchamp.Clipchamp_3.0.0.0_neutral_~_yxz26nhyzhsrt'
        $Calls | Should -Contain 'remove Clipchamp.Clipchamp_3.0.0.0_neutral__yxz26nhyzhsrt'
        Get-DebloatItemState (Get-CatalogItem 'apps.clipchamp') | Should -Be 'absent'
        $Installed | Should -Contain 'Microsoft.WindowsStore_22000.0.0.0_x64__8wekyb3d8bbwe'
    }

    It 'sets registry values and records the value before' {
        $item = Get-CatalogItem 'privacy.advertising-id'
        Get-DebloatItemState $item | Should -Be 'todo'
        $records = Invoke-DebloatItem $item
        @($records).Count | Should -Be 2
        $records[0].Before | Should -Be 'not set'
        Get-DebloatItemState $item | Should -Be 'done'
    }

    It 'leaves values that are right already alone' {
        $item = Get-CatalogItem 'privacy.advertising-id'
        $v = $item.Values[0]
        $Reg["$($v.Path)\$($v.Name)"] = $v.Value
        $records = Invoke-DebloatItem $item
        @($records).Count | Should -Be 1
        $records[0].Target | Should -Be "$($item.Values[1].Path)\$($item.Values[1].Name)"
    }

    It 'disables a service, and calls a missing service absent' {
        $item = Get-CatalogItem 'privacy.diagtrack-service'
        Get-DebloatItemState $item | Should -Be 'todo'
        [void] (Invoke-DebloatItem $item)
        Get-DebloatItemState $item | Should -Be 'done'
        $Services.Remove('DiagTrack')
        Get-DebloatItemState $item | Should -Be 'absent'
    }

    It 'is idempotent: a second run over every item changes nothing' {
        foreach ($item in $Catalog) { [void] (Invoke-DebloatItem $item) }
        $Calls.Clear()
        foreach ($item in $Catalog) {
            Get-DebloatItemState $item | Should -Not -Be 'todo' -Because $item.Id
            @(Invoke-DebloatItem $item).Count | Should -Be 0 -Because $item.Id
        }
        $Calls.Count | Should -Be 0
    }

    It 'refuses to remove a protected package, even when an item names it' {
        $bad = [pscustomobject]@{ Id = 'bad'; Group = 'Apps'; Title = 'bad'; Default = $true; Kind = 'Appx'; Packages = @('Microsoft.Windows*'); Note = '' }
        $records = @(Invoke-DebloatItem $bad)
        $records.Count | Should -Be 2
        @($records | Where-Object { $_.Error -ne 'protected package, not removed' }).Count | Should -Be 0
        $Installed | Should -Contain 'Microsoft.WindowsStore_22000.0.0.0_x64__8wekyb3d8bbwe'
        $Calls.Count | Should -Be 0
    }

    It 'records a failure and goes on' {
        function Set-RegistryValue { throw 'access denied' }
        $records = @(Invoke-DebloatItem (Get-CatalogItem 'ads.lockscreen'))
        $records.Count | Should -Be 2
        $records[0].After | Should -Be 'failed'
        $records[0].Error | Should -Be 'access denied'
    }

    It 'shows every change of an item with its value now' {
        $lines = Get-DebloatItemDetail (Get-CatalogItem 'ads.lockscreen')
        ($lines -join "`n") | Should -Match 'RotatingLockScreenOverlayEnabled = 0 \(DWord\); now: not set'
        $lines = Get-DebloatItemDetail (Get-CatalogItem 'apps.clipchamp')
        ($lines -join "`n") | Should -Match 'now installed: Clipchamp'
    }
}

Describe 'selection' {
    BeforeAll {
        $script:Offered = @(Get-CatalogItem 'apps.clipchamp'; Get-CatalogItem 'apps.todo'; Get-CatalogItem 'ads.start')
    }

    It 'starts from the defaults' {
        $sel = Get-InitialSelection $Catalog @()
        $sel['apps.clipchamp'] | Should -BeTrue
        $sel['apps.todo'] | Should -BeFalse
    }

    It 'starts from exactly the -Only ids' {
        $sel = Get-InitialSelection $Catalog @('apps.todo')
        $sel['apps.todo'] | Should -BeTrue
        $sel['apps.clipchamp'] | Should -BeFalse
    }

    It 'splits -Only ids that arrive as one string' {
        Split-ItemId @('ads.start,apps.todo', ' privacy.tailored ') | Should -Be @('ads.start', 'apps.todo', 'privacy.tailored')
    }

    It 'toggles by number and by range' {
        $sel = Get-InitialSelection $Catalog @()
        Update-Selection $sel $Offered '1 2' | Should -Be 'ok'
        $sel['apps.clipchamp'] | Should -BeFalse
        $sel['apps.todo'] | Should -BeTrue
        Update-Selection $sel $Offered '1-3' | Should -Be 'ok'
        $sel['apps.clipchamp'] | Should -BeTrue
        $sel['ads.start'] | Should -BeFalse
    }

    It 'changes nothing when one number is wrong' {
        $sel = Get-InitialSelection $Catalog @()
        Update-Selection $sel $Offered '1 9' | Should -Match '^error:'
        $sel['apps.clipchamp'] | Should -BeTrue
    }

    It 'knows all, none, info, go and quit' {
        $sel = Get-InitialSelection $Catalog @()
        Update-Selection $sel $Offered 'n' | Should -Be 'ok'
        @(Get-DebloatPlan $Offered $sel).Count | Should -Be 0
        Update-Selection $sel $Offered 'a' | Should -Be 'ok'
        @(Get-DebloatPlan $Offered $sel).Count | Should -Be 3
        Update-Selection $sel $Offered 'i 2' | Should -Be 'info 2'
        Update-Selection $sel $Offered 'i 7' | Should -Match '^error:'
        Update-Selection $sel $Offered ' GO ' | Should -Be 'go'
        Update-Selection $sel $Offered 'q' | Should -Be 'quit'
        Update-Selection $sel $Offered 'rm -rf' | Should -Match '^error:'
    }

    It 'takes only yes or ja as consent' {
        Test-YesAnswer 'yes' | Should -BeTrue
        Test-YesAnswer ' Ja ' | Should -BeTrue
        Test-YesAnswer 'y' | Should -BeFalse
        Test-YesAnswer '' | Should -BeFalse
    }
}
