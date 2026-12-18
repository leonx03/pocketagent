# Pester 5 tests for pocketagent-firstlogon.ps1, the script a fresh Windows from the stick
# runs at its first sign-in. They use the real debloat list (debloat/pocketagent-debloat.ps1)
# and run anywhere; CI runs them on Linux.
#
#   pwsh -c 'Invoke-Pester setup/unattend/tests'

BeforeAll {
    $script:Root = Join-Path $PSScriptRoot '..' '..' '..'
    $script:Debloat = Join-Path $Root 'debloat' 'pocketagent-debloat.ps1'
    # The debloat script first, for Test-ProtectedPackage; then the script under test.
    . $Debloat
    . (Join-Path $PSScriptRoot '..' 'pocketagent-firstlogon.ps1')
    $script:Catalog = Get-CatalogFromScript $Debloat

    function New-ChoiceFile([hashtable] $Choice) {
        $p = Join-Path $TestDrive 'choices.json'
        $Choice | ConvertTo-Json | Set-Content -LiteralPath $p
        return $p
    }
}

Describe 'Get-FirstLogonItemId' {
    It 'takes the default items of the chosen groups from the debloat list' {
        $ids = Get-FirstLogonItemId $Catalog @('Ads')
        $want = @($Catalog | Where-Object { $_.Group -eq 'Ads' -and $_.Default } | ForEach-Object { $_.Id })
        $ids | Should -Be $want
        $ids.Count | Should -BeGreaterThan 0
    }

    It 'never takes an item that is off by default' {
        $ids = Get-FirstLogonItemId $Catalog @('Apps', 'Ads', 'Privacy')
        foreach ($item in $Catalog | Where-Object { -not $_.Default }) { $ids | Should -Not -Contain $item.Id }
    }

    It 'never takes an item that would touch a protected package (the Store and the basics)' {
        $ids = Get-FirstLogonItemId $Catalog @('Apps', 'Ads', 'Privacy')
        foreach ($item in $Catalog | Where-Object { $ids -contains $_.Id -and $_.Kind -eq 'Appx' }) {
            foreach ($p in $item.Packages) { Test-ProtectedPackage $p | Should -BeFalse -Because "$($item.Id) lists $p" }
        }
    }

    It 'covers every group the setup tool can choose' {
        foreach ($g in $KnownGroups) { @(Get-FirstLogonItemId $Catalog @($g)).Count | Should -BeGreaterThan 0 -Because "group $g" }
    }

    It 'takes nothing for no groups' {
        @(Get-FirstLogonItemId $Catalog @()).Count | Should -Be 0
    }
}

Describe 'Read-Choice' {
    It 'reads the choices the setup tool wrote' {
        $c = Read-Choice (New-ChoiceFile @{ groups = @('Apps', 'Privacy'); confirm = $true; localAccount = $true; accountName = 'sam' })
        @($c.groups) | Should -Be @('Apps', 'Privacy')
    }

    It 'refuses a group it does not know' {
        { Read-Choice (New-ChoiceFile @{ groups = @('Apps', 'Everything') }) } | Should -Throw '*unknown debloat group*'
    }

    It 'refuses a missing file' {
        { Read-Choice (Join-Path $TestDrive 'nothing.json') } | Should -Throw '*no choices file*'
    }
}

Describe 'Get-DebloatArgument' {
    It 'asks before changing when confirm is on: no -Yes' {
        $a = Get-DebloatArgument 'd.ps1' @('ads.start', 'apps.tips') $true 'log'
        $a | Should -Not -Contain '-Yes'
        $a[($a.IndexOf('-Only') + 1)] | Should -Be 'ads.start,apps.tips'
        $a | Should -Not -Contain '-NoRestorePoint'
    }

    It 'passes -Yes only when confirm is off, still with -Only' {
        $a = Get-DebloatArgument 'd.ps1' @('ads.start') $false 'log'
        $a | Should -Contain '-Yes'
        $a | Should -Contain '-Only'
    }
}

Describe 'Test-PasswordStepNeeded' {
    It 'asks once, only for the account the answer file made' {
        $c = [pscustomobject]@{ localAccount = $true; accountName = 'sam' }
        $m = Join-Path $TestDrive 'password-step.done'
        Test-PasswordStepNeeded $c 'sam' $m | Should -BeTrue
        Test-PasswordStepNeeded $c 'other' $m | Should -BeFalse
        Set-Content -LiteralPath $m -Value done
        Test-PasswordStepNeeded $c 'sam' $m | Should -BeFalse
    }

    It 'does not ask without a local account' {
        $c = [pscustomobject]@{ localAccount = $false; accountName = $null }
        Test-PasswordStepNeeded $c 'sam' (Join-Path $TestDrive 'none') | Should -BeFalse
    }
}
