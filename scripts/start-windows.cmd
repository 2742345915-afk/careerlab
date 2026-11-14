@echo off
setlocal
cd /d "%~dp0.."
where node >nul 2>nul
if %errorlevel% equ 0 (
  set "CAREERLAB_NODE=node"
) else (
  set "CAREERLAB_NODE=%LOCALAPPDATA%\Programs\nodejs\node.exe"
)
"%CAREERLAB_NODE%" scripts/check-local-services.mjs
if not errorlevel 1 (
  echo CareerLab is already running.
  echo User app: http://localhost:3001
  echo Console:  http://localhost:3004
  exit /b 0
)
"%CAREERLAB_NODE%" scripts/dev.mjs
if errorlevel 1 pause
