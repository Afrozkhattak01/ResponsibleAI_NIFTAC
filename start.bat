@echo off
REM Double-click launcher for ResponsibleAI NIFTAC
REM Runs start.ps1 in PowerShell
cd /d "%~dp0"
powershell -ExecutionPolicy Bypass -File "%~dp0start.ps1" %*
pause
