@echo off
rem Starts pocketagent-debloat.ps1 from this folder in Windows PowerShell.
rem It shows the list first and asks before it changes anything; see README.txt.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0pocketagent-debloat.ps1" -Pause %*
