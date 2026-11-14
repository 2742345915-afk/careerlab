@echo off
cd /d "%~dp0.."
where node >nul 2>nul
if %errorlevel% equ 0 (
  node scripts/dev.mjs
) else (
  "%LOCALAPPDATA%\Programs\nodejs\node.exe" scripts/dev.mjs
)
if errorlevel 1 pause
