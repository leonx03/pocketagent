# Hardwaretests pocketagent: één ronde voor Leon

Alles uit `docs/hardware.md` op `main`, in de volgorde waarin het in één sessie kan. Noteer per machine de uitkomst; ik zet ze daarna in de tabel "Results" van `docs/hardware.md`. Nodig: je desktop (MSI, RX 9060 XT), een laptop met wifi, een oudere BIOS-pc, en een Windows 11-VM.

## 0. Vooraf
- [ ] BitLocker-herstelsleutel bij de hand (account.microsoft.com/devices/recoverykey).
- [ ] Herstarten (niet afsluiten) en de bootmenu-toets indrukken. Geen firmware-instelling veranderen; moet dat toch, noteer welke.

## 1. Thuis, op je eigen pc (Windows)
- [ ] De schijf `POCKETAGENT` verschijnt in Verkenner.
- [ ] `setup\pocketagent-setup-windows-amd64.exe`: vault aanmaken, wachtzin noteren, Claude-token toevoegen (`claude setup-token`).
- [ ] `pocketagent-setup layout`: de vrije ruimte verdelen (PA-WINDOWS, PA-LINUX1-3, PA-DATA). Typ de naam van de schijf ter bevestiging.
- [ ] `pocketagent-setup installers`: Windows 11 (taal naar keuze, ISO van Microsoft), Ubuntu, Debian, Omarchy. Noteer welke CA de Windows boot manager tekent.
- [ ] `pocketagent-setup windows`: standaardkeuzes, naam, `yes`. Open `autounattend.xml` op PA-WINDOWS en lees hem.
- [ ] `pocketagent-setup models get <id>`: een model dat past bij je kaart (of later op de stick).
- [ ] Optioneel: Mullvad- of Tailscale-sleutel in de vault (`pocketagent-setup add mullvad|tailscale`).

## 2. Opstarten op elke machine (desktop, laptop, oude BIOS-pc)
- [ ] Bootmenu (F11/F12/F8/Esc), UEFI-entry van de stick. Het menu van de stick start na 5 s.
- [ ] Menu zegt Secure Boot aan; `mokutil --sb-state`.
- [ ] Startmenu verschijnt vanzelf; noteer de tijd.
- [ ] Netwerk: kabel vanzelf, wifi via "Network" (laptop). `ping -c 3 deb.debian.org`.
- [ ] Disk guard: `pa-diskguard status` toont interne schijven alleen-lezen, de stick niet.
- [ ] Vault: "Unlock" met de wachtzin; Claude Code start ingelogd.
- [ ] Na "Lock" en opnieuw opstarten: ververste login is bewaard (Claude start weer ingelogd).
- [ ] `pocketagent status`: versie en agentversies (foto is genoeg).
- [ ] Machinegegevens: `cat /sys/class/dmi/id/{sys_vendor,product_name,bios_version}` en `lspci -nn | grep -i net`.
- [ ] Optioneel: remote help over SSH vanaf je eigen pc, scheelt typen.
- [ ] VPN: menu "VPN", Mullvad of Tailscale aan, dan uit.

## 3. Werkplaats (op ten minste één machine)
- [ ] Menu "Hardware workshop" → Health check: alle schijven (niet de stick), temperaturen, antwoord van fwupd, Windows-foutlogboek gelezen.
- [ ] Specs: kloppen PCIe en geheugen? Daarna `sudo pa-workshop specs --expect BESTAND` met het specblad.
- [ ] Stress CPU 5 min (sensor gevonden, Ctrl+C schrijft toch een rapport), geheugen 10 min, GPU 3 min (scherm komt terug).
- [ ] Schijf: `sudo pa-workshop stress disk /dev/nvme0n1 --surface --minutes 5`; daarna nog steeds alleen-lezen.
- [ ] Rapporten: na Lock staan ze versleuteld op de stick; thuis `pocketagent-setup reports` opent ze.

## 4. Lokaal model (desktop met de grafische kaart; RTX-kaart als je die hebt)
- [ ] Menu "Local model": eerste regel noemt kaart en geheugen. Klopt het advies (past, krap, deels)?
- [ ] Laden: noteer laadtijd en hoeveel lagen op de GPU (`pa-model status`).
- [ ] Netwerk eruit; "opencode, with the local model" en daarna Codex beantwoorden een vraag.
- [ ] Snelheid: `sudo journalctl -u pocketagent-llama | grep 'tokens per second' | tail -n 2`. Stoppen via het menu.

## 5. Installers (Secure Boot aan)
- [ ] Bootmenu van de stick toont "Install: ..." per slot. Windows Setup, Ubuntu en Debian starten (stop vóór installeren). Omarchy zegt dat Secure Boot uit moet en start niet.
- [ ] In het menu "Installers" → "Start an installer": herstart in de gekozen installer, de keer daarna weer pocketagent.
- [ ] Firmware-bootmenu: zijn PA-WINDOWS en PA-LINUX zichtbaar en starten ze?
- [ ] Debian vindt zijn pakketten op het slot. Windows Setup komt voorbij "Waar wil je Windows installeren?" met de gesplitste `install.swm`.
- [ ] Alleen als je dat besluit: Secure Boot uit, Omarchy start; Secure Boot weer aan.

## 6. Windows-VM (en daarna je pc)
- [ ] Debloat geïnstalleerde Windows: `debloat\Start-Debloat.cmd` op POCKETAGENT, UAC ja, `i 1`, een paar items, `go`, `yes`. Herstelpunt "pocketagent debloat" bestaat. Tweede run: "Nothing to do". Store en `winget --version` werken. Log in `C:\ProgramData\pocketagent\debloat`. Herstelpunt terugzetten.
- [ ] Verse Windows: installer met `autounattend.xml` (in een VM op een kleine FAT-schijf). Geen Microsoft-accountscherm, lokaal account zonder wachtwoord, venster "finishing this new Windows" met de lijst, herstelpunt, wachtwoord instellen. Tweede run: niets te doen. Op een Nederlandse Windows is het account beheerder. `pocketagent-setup windows remove` haalt het bestand weg.
- [ ] Noteer editie en versie (`winver`).
