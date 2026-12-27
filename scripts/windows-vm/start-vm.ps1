# Boots the external M.2 (disk 1) read-only in QEMU, UEFI without Secure Boot, like the MSI test.
# snapshot=on: every write goes to a temporary file, never to the M.2.
$dir  = $PSScriptRoot
$q    = 'C:\Program Files\qemu'
$vars = Join-Path $dir 'vars.fd'
if (-not (Test-Path $vars)) { [IO.File]::WriteAllBytes($vars, [byte[]](,0xFF * 540672)) }
$disk = Get-Disk -Number 1
if ($disk.FriendlyName -notlike '*RTL9210*') { Write-Host "Disk 1 is not the M.2: $($disk.FriendlyName)"; Read-Host 'Enter'; exit 1 }
$qargs = @(
  '-machine', 'q35', '-m', '4096', '-smp', '2', '-accel', 'whpx,kernel-irqchip=off', '-accel', 'tcg',
  '-drive', "if=pflash,format=raw,unit=0,readonly=on,file=$q\share\edk2-x86_64-code.fd",
  '-drive', "if=pflash,format=raw,unit=1,file=$vars",
  '-device', 'qemu-xhci',
  '-drive', 'file=\\.\PhysicalDrive1,format=raw,if=none,id=stick,snapshot=on',
  '-device', 'usb-storage,drive=stick,bootindex=0',
  '-nic', 'none',
  '-monitor', 'tcp:127.0.0.1:4444,server,nowait',
  '-display', 'sdl'
)
& "$q\qemu-system-x86_64.exe" @qargs 2>&1 | Tee-Object -FilePath (Join-Path $dir 'qemu.log')
Read-Host 'QEMU stopped. Enter to close'
