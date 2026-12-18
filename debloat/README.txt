pocketagent debloat: tidy up an installed Windows
=================================================

Run this inside Windows 10 or 11, on the PC you want to tidy up.

1. Open the POCKETAGENT drive in File Explorer, then the folder debloat.
2. Double-click Start-Debloat.cmd and allow it to make changes (UAC).
3. The list shows what is still to do on this PC. Switch items on or off by
   number; "i 5" shows exactly what item 5 changes. Type "go".
4. Read the plan and type "yes". Nothing changes before that.

Before it changes anything it makes a System Restore point. If that fails, it
stops. Running it again only offers what is not done yet.

What it does
------------
- Removes preinstalled apps you choose, for every user and for new accounts.
  The Microsoft Store, App Installer (winget), Windows Security, Notepad,
  Terminal, Calculator, Photos, Paint, Snipping Tool and Camera always stay.
- Turns off ads and suggestions in Start, Settings, the lock screen and
  File Explorer, Bing results in Start search, and the Widgets board.
- Sets diagnostic data to "required", the lowest level Home and Pro allow.

What it does not do
-------------------
- It does not change your account. To switch to a local account: Settings,
  Accounts, Your info, "Sign in with a local account instead".
- It does not remove OneDrive, Edge or drivers, and does not touch your files.
- It copies nothing off the PC. The log stays on the PC, in
  C:\ProgramData\pocketagent\debloat, with every value before and after.

Undo
----
Registry values and services: System Restore (run rstrui.exe) and pick the
restore point "pocketagent debloat". Removed apps: install them again from the
Microsoft Store; the restore point does not bring them back.

Other options (in PowerShell, in this folder):
  powershell -ExecutionPolicy Bypass -File pocketagent-debloat.ps1 -List
    shows every item and its state, changes nothing
  ... -Only ads.start,privacy.tailored
    offers only these items
