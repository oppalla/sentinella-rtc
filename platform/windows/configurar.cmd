@echo off
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0abrir-viewer.ps1" -Configurar %*
if errorlevel 1 pause
