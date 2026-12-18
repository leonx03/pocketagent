<#
.SYNOPSIS
    Writes a pocketagent image to a USB stick on Windows, and checks the result.

.DESCRIPTION
    Erases the whole stick and writes the image to it as is, like dd on Linux or Rufus in
    DD image mode. Safeguards:

    - The image is checked against its .sha256 file first, when there is one.
    - Only USB disks are offered, never a disk Windows runs from, and none larger than
      300 GB (external hard disks) unless you pass -AllowLarge.
    - Nothing is written until you type the disk number.
    - The stick is read back and compared with the image.

    Needs administrator rights. Started without them, it asks for them (UAC) and continues
    in a new window.

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\write-stick.ps1 -Image pocketagent-0.1.0-amd64.iso
#>
[CmdletBinding()]
param(
    # The image to write.
    [Parameter(Mandatory = $true)] [string] $Image,
    # The disk number, as listed by this script or Get-Disk. Asked for when left out.
    [int] $Disk = -1,
    # Also keep a transcript of the run in this file.
    [string] $Log,
    # Also offer USB disks larger than 300 GB.
    [switch] $AllowLarge,
    # Wait for Enter before exiting. Set when the script restarts itself elevated.
    [switch] $Pause
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'

$MaxStickSize = 300GB
# The start of the image is written last: until then the stick has no partition table, so
# Windows mounts nothing on it while the rest is being written.
$Hold = 64KB
$Chunk = 4MB

function Read-Block([IO.Stream] $Stream, [byte[]] $Buffer, [int] $Count) {
    $total = 0
    while ($total -lt $Count) {
        $n = $Stream.Read($Buffer, $total, $Count - $total)
        if ($n -eq 0) { break }
        $total += $n
    }
    return $total
}

function Get-StickCandidates {
    @(Get-Disk | Where-Object {
            $_.BusType -eq 'USB' -and -not $_.IsBoot -and -not $_.IsSystem -and
            ($AllowLarge -or $_.Size -le $MaxStickSize)
        } | Sort-Object Number)
}

function Show-Disk($D) {
    Write-Host ('  Disk {0}: {1}, {2:N1} GB, serial {3}' -f $D.Number, "$($D.FriendlyName)".Trim(),
        ($D.Size / 1GB), "$($D.SerialNumber)".Trim())
    $parts = @(Get-Partition -DiskNumber $D.Number -ErrorAction SilentlyContinue)
    if ($parts.Count -eq 0) { Write-Host '    (no partitions)' }
    foreach ($p in $parts) {
        $vol = $null
        try { $vol = $p | Get-Volume -ErrorAction Stop } catch { $vol = $null }
        $what = "$($p.Type)"
        if ($vol -and $vol.FileSystem) { $what = $vol.FileSystem }
        if ($vol -and $vol.FileSystemLabel) { $what = "$what '$($vol.FileSystemLabel)'" }
        if ("$($p.DriveLetter)" -match '^[A-Z]$') { $what = "$($p.DriveLetter): $what" }
        Write-Host ('    partition {0}: {1}, {2:N1} GB' -f $p.PartitionNumber, $what, ($p.Size / 1GB))
    }
}

function Open-RawDisk([int] $Number) {
    if (-not ('PocketagentRawDisk' -as [type])) {
        Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
using Microsoft.Win32.SafeHandles;
public static class PocketagentRawDisk {
    [DllImport("kernel32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    public static extern SafeFileHandle CreateFile(string fileName, uint access, uint share,
        IntPtr security, uint creation, uint flags, IntPtr template);
}
'@
    }
    # GENERIC_READ | GENERIC_WRITE, FILE_SHARE_READ | FILE_SHARE_WRITE, OPEN_EXISTING,
    # FILE_FLAG_WRITE_THROUGH. Windows PowerShell's FileStream refuses \\.\ paths itself.
    $handle = [PocketagentRawDisk]::CreateFile("\\.\PhysicalDrive$Number", [uint32]3221225472,
        [uint32]3, [IntPtr]::Zero, [uint32]3, [uint32]2147483648, [IntPtr]::Zero)
    if ($handle.IsInvalid) {
        $err = [Runtime.InteropServices.Marshal]::GetLastWin32Error()
        throw ('cannot open disk {0}: {1}' -f $Number, (New-Object ComponentModel.Win32Exception $err).Message)
    }
    # Buffer size 1: every read and write goes straight to the disk.
    return [IO.FileStream]::new($handle, [IO.FileAccess]::ReadWrite, 1)
}

function Invoke-WriteStick {
    $name = Split-Path -Leaf $Image
    $length = (Get-Item -LiteralPath $Image).Length
    if ($length -le $Hold) { throw "$name is too small to be a pocketagent image" }

    Write-Host ('Image: {0} ({1:N0} MB)' -f $Image, ($length / 1MB))
    Write-Host 'Checking the image ...'
    $hash = (Get-FileHash -LiteralPath $Image -Algorithm SHA256).Hash.ToLowerInvariant()
    $sumFile = "$Image.sha256"
    $sumName = Split-Path -Leaf $sumFile
    if (Test-Path -LiteralPath $sumFile) {
        $expected = ("$(Get-Content -LiteralPath $sumFile -TotalCount 1)".Trim() -split '\s+')[0].ToLowerInvariant()
        if ($expected -ne $hash) { throw "$name does not match $sumName`: download it again" }
        Write-Host "  matches $sumName"
    } else {
        Write-Host "  no $sumName next to it, so the download itself was not checked" -ForegroundColor Yellow
    }
    Write-Host "  SHA-256 $hash"

    $candidates = @(Get-StickCandidates)
    if ($candidates.Count -eq 0) { throw 'no USB stick found: plug one in and run this again' }
    Write-Host ''
    Write-Host 'USB disks:'
    foreach ($c in $candidates) { Show-Disk $c }

    $number = $Disk
    if ($number -lt 0) {
        Write-Host ''
        $answer = "$(Read-Host 'Disk number to write to (Enter to stop)')".Trim()
        if ($answer -notmatch '^\d+$') { throw 'stopped; nothing was written' }
        $number = [int]$answer
    }
    $d = $candidates | Where-Object { $_.Number -eq $number } | Select-Object -First 1
    if (-not $d) { throw "disk $number is not in the list above: only USB disks that Windows does not run from" }
    if ($d.IsReadOnly) { throw "disk $number is read-only (a write-protect switch on the stick?)" }
    if ($d.Size -lt $length) { throw "disk $number is smaller than the image" }
    $sector = [int]$d.LogicalSectorSize
    if ($sector -le 0 -or ($Hold % $sector) -or ($Chunk % $sector)) { throw "disk $number has an unsupported sector size ($sector)" }

    Write-Host ''
    Write-Host 'Chosen disk:'
    Show-Disk $d
    Write-Host ''
    Write-Host "Everything on disk $number will be erased. This cannot be undone." -ForegroundColor Yellow
    $answer = "$(Read-Host "Type $number to erase it and write $name, or press Enter to stop")".Trim()
    if ($answer -ne "$number") { throw 'stopped; nothing was written' }

    $started = Get-Date
    if ("$($d.PartitionStyle)" -ne 'RAW') {
        Write-Host 'Removing the partitions on the stick ...'
        Clear-Disk -Number $number -RemoveData -RemoveOEM -Confirm:$false
    }

    $src = $null
    $dst = $null
    try {
        $src = [IO.File]::OpenRead($Image)
        $dst = Open-RawDisk $number
        $buffer = New-Object byte[] $Chunk
        $total = $length - $Hold

        $dst.Position = 0
        $dst.Write($buffer, 0, $Hold)  # zeros, until the end

        Write-Host 'Writing ...'
        $sha = [Security.Cryptography.SHA256]::Create()
        $src.Position = $Hold
        $dst.Position = $Hold
        $done = [long]0
        $watch = [Diagnostics.Stopwatch]::StartNew()
        while ($true) {
            $read = Read-Block $src $buffer $Chunk
            if ($read -eq 0) { break }
            [void]$sha.TransformBlock($buffer, 0, $read, $null, 0)
            $size = $read
            if ($size % $sector) {
                $pad = $sector - ($size % $sector)
                [Array]::Clear($buffer, $size, $pad)
                $size += $pad
            }
            $dst.Write($buffer, 0, $size)
            $done += $read
            Write-Progress -Activity "Writing $name to disk $number" -PercentComplete ([int](100 * $done / $total)) `
                -Status ('{0:N0} of {1:N0} MB' -f ($done / 1MB), ($total / 1MB))
        }
        $dst.Flush($true)
        [void]$sha.TransformFinalBlock((New-Object byte[] 0), 0, 0)
        $written = [BitConverter]::ToString($sha.Hash)
        $seconds = [math]::Max(1, $watch.Elapsed.TotalSeconds)
        Write-Host ('  {0:N0} MB in {1:N0} s ({2:N0} MB/s)' -f ($total / 1MB), $seconds, ($total / 1MB / $seconds))

        Write-Host 'Reading it back ...'
        $sha = [Security.Cryptography.SHA256]::Create()
        $dst.Position = $Hold
        $left = $total
        while ($left -gt 0) {
            $want = [int][math]::Min([long]$Chunk, $left)
            $size = $want
            if ($size % $sector) { $size += $sector - ($size % $sector) }
            if ((Read-Block $dst $buffer $size) -ne $size) { throw 'the stick returned less data than was written' }
            [void]$sha.TransformBlock($buffer, 0, $want, $null, 0)
            $left -= $want
            Write-Progress -Activity "Reading disk $number back" -PercentComplete ([int](100 * ($total - $left) / $total)) `
                -Status ('{0:N0} of {1:N0} MB' -f (($total - $left) / 1MB), ($total / 1MB))
        }
        [void]$sha.TransformFinalBlock((New-Object byte[] 0), 0, 0)
        if ([BitConverter]::ToString($sha.Hash) -ne $written) {
            throw 'what the stick returned differs from the image: try again, or another stick'
        }
        Write-Host '  same as the image'

        # Last: the start of the image, with the partition table.
        $head = New-Object byte[] $Hold
        $src.Position = 0
        if ((Read-Block $src $head $Hold) -ne $Hold) { throw 'cannot read the start of the image' }
        $dst.Position = 0
        $dst.Write($head, 0, $Hold)
        $dst.Flush($true)
        $check = New-Object byte[] $Hold
        $dst.Position = 0
        if ((Read-Block $dst $check $Hold) -ne $Hold -or
            [Convert]::ToBase64String($check) -ne [Convert]::ToBase64String($head)) {
            throw 'the start of the stick differs from the image: try again, or another stick'
        }
    } finally {
        if ($dst) { $dst.Dispose() }
        if ($src) { $src.Dispose() }
        Write-Progress -Activity 'write-stick' -Completed
    }

    try { Update-Disk -Number $number } catch { Write-Verbose "Update-Disk: $_" }
    Write-Host ''
    Show-Disk (Get-Disk -Number $number)
    Write-Host ''
    Write-Host ('Done in {0:N0} s: disk {1} holds {2} and reads back the same.' -f `
            ((Get-Date) - $started).TotalSeconds, $number, $name) -ForegroundColor Green
    Write-Host 'If Windows offers to format a drive on the stick: click Cancel. It is not broken,'
    Write-Host 'Windows just cannot read the Linux part.'
}

$Image = (Resolve-Path -LiteralPath $Image).Path
if ($Log) { $Log = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Log) }

$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$isAdmin = (New-Object Security.Principal.WindowsPrincipal $identity).IsInRole(
    [Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    $argList = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', "`"$PSCommandPath`"",
        '-Image', "`"$Image`"", '-Pause')
    if ($Disk -ge 0) { $argList += @('-Disk', "$Disk") }
    if ($Log) { $argList += @('-Log', "`"$Log`"") }
    if ($AllowLarge) { $argList += '-AllowLarge' }
    Write-Host 'write-stick: this needs administrator rights. Windows asks for them; it continues in a new window.'
    $process = Start-Process -FilePath 'powershell.exe' -ArgumentList ($argList -join ' ') -Verb RunAs -PassThru -Wait
    exit $process.ExitCode
}

$exitCode = 1
if ($Log) { Start-Transcript -LiteralPath $Log -Append | Out-Null }
try {
    Invoke-WriteStick
    $exitCode = 0
} catch {
    Write-Host ''
    Write-Host "write-stick: $($_.Exception.Message)" -ForegroundColor Red
} finally {
    if ($Log) { Stop-Transcript | Out-Null }
}
if ($Pause) { [void](Read-Host 'Press Enter to close this window') }
exit $exitCode
