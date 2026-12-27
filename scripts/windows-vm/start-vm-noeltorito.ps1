# Same VM, but the M.2 is used through a qcow2 overlay in which El Torito is hidden
# (one byte of the boot record's system identifier changed). Writes go to the overlay only.
$dir  = $PSScriptRoot
$q    = 'C:\Program Files\qemu'
$vars = Join-Path $dir 'vars.fd'
$ov   = Join-Path $dir 'm2-overlay.qcow2'
$log  = Join-Path $dir 'qemu2.log'
$disk = Get-Disk -Number 1
if ($disk.FriendlyName -notlike '*RTL9210*') { Write-Host "Disk 1 is not the M.2"; Read-Host 'Enter'; exit 1 }
Remove-Item $ov -ErrorAction SilentlyContinue
& "$q\qemu-img.exe" create -f qcow2 -u -b '\\.\PhysicalDrive1' -F raw $ov $disk.Size *>> $log
# offset 17*2048+7 = 34823: 'E' of "EL TORITO SPECIFICATION" -> 'X'
& "$q\qemu-io.exe" -f qcow2 -c 'write -P 0x58 34823 1' -c 'read -v 34816 48' $ov *>> $log
$qargs = @(
  '-machine', 'q35', '-m', '4096', '-smp', '2', '-accel', 'tcg',
  '-drive', "if=pflash,format=raw,unit=0,readonly=on,file=$q\share\edk2-x86_64-code.fd",
  '-drive', "if=pflash,format=raw,unit=1,file=$vars",
  '-device', 'qemu-xhci',
  '-drive', "file=$ov,format=qcow2,if=none,id=stick",
  '-device', 'usb-storage,drive=stick,bootindex=0',
  '-nic', 'none',
  '-monitor', 'tcp:127.0.0.1:4444,server,nowait',
  '-display', 'sdl'
)
& "$q\qemu-system-x86_64.exe" @qargs *>> $log
Read-Host 'QEMU stopped. Enter to close'
