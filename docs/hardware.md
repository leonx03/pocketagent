# Hardware tests

pocketagent on real machines: does the image boot with Secure Boot on, without changing a
firmware setting, and does the hardware work? The first entry is MVP work package 2.

## Before you boot a Windows machine

- **BitLocker or Device encryption on?** Make sure you can get the recovery key; for a
  Microsoft account it is at <https://account.microsoft.com/devices/recoverykey>. Booting the
  stick through the one-time boot menu changes nothing Windows measures, but changing a
  firmware setting (Secure Boot, boot order) can make Windows ask for the key at its next
  start.
- **Use Restart, not Shut down**, and press the boot-menu key as the screen goes dark: with
  Fast Startup on, a shutdown is a hibernation and some machines then skip the boot menu.
- Change no firmware setting. If the stick only boots after a change, that is a finding:
  write down which one.

## Checklist

Write the image with [`scripts/write-stick.ps1`](../scripts/write-stick.ps1) (Windows) or
`dd` (Linux), then:

1. **Boot menu**: the stick is listed. Pick its UEFI entry.
2. **Secure Boot**: the pocketagent menu says Secure Boot is on. In a shell (Alt+F2):
   `mokutil --sb-state`.
3. **Start menu** appears on its own after boot. Note how long it took from the boot menu.
4. **Wi-Fi**: Network in the menu, connect, then `ping -c 3 deb.debian.org`.
5. **Disk guard**: `pa-diskguard status` shows every internal disk read-only and the stick
   not; `cat /sys/block/nvme0n1/ro` prints `1`. Do not try a real write on your own
   machine: the CI boot test does that on a spare disk.
6. **An agent starts**: pick Claude Code; it shows its sign-in. Finishing the sign-in is
   optional for this test.
7. **Build**: `pocketagent status` prints the image version and agent versions. A photo of
   the screen is enough.
8. Anything odd: error messages during boot, a black screen, no keyboard, slow menu.

A Windows partition with BitLocker shows up encrypted on the stick. That is expected; do not
type the recovery key on the stick for this test.

## Results

| Machine | Firmware | Wi-Fi | Image | Secure Boot boot | Wi-Fi works | Disk guard | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Lenovo IdeaPad 5 14ALC05 (82LM), AMD Ryzen, Samsung NVMe | G5CN60WW 2.06 (2021) | Realtek RTL8852AE | 0.1.0-dev, CI run 47548945592 | pending | pending | pending | Boot menu: F12 or Fn+F12. Windows has Device encryption on. |
