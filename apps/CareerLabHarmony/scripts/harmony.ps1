param(
  [ValidateSet('Check', 'Bundle', 'Build', 'Run')][string]$Action = 'Check',
  [string]$DevEcoRoot = 'D:\Huawei\DevEco-Studio\devecostudio-windows-26.0.1.290',
  [string]$CliPath = 'D:\CareerLab\deveco-cli\node_modules\.bin\devecocli.cmd'
)
$ErrorActionPreference = 'Stop'
$appRoot = Split-Path $PSScriptRoot -Parent
$productInfo = Join-Path $DevEcoRoot 'product-info.json'
$version = $null
if (Test-Path -LiteralPath $productInfo) {
  $version = (Get-Content -LiteralPath $productInfo -Raw | ConvertFrom-Json).version
}
$ready = $version -and ([version]($version -replace '[^0-9.].*$', '') -ge [version]'6.0.0')
$report = [ordered]@{
  checkedAt = (Get-Date).ToUniversalTime().ToString('o')
  requestedInstallRoot = $DevEcoRoot
  installedVersionAtRequestedRoot = $version
  cliInstalled = (Test-Path -LiteralPath $CliPath)
  minimumStudioVersion = '6.0.0'
  requiredCompileSdk = '26.0.0'
  nativeToolchainReady = [bool]$ready
  nativeBuildAccepted = $false
  emulatorAccepted = $false
}
$artifactDir = Join-Path $appRoot '.artifacts'
New-Item -ItemType Directory -Path $artifactDir -Force | Out-Null
$report | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $artifactDir 'environment.json') -Encoding utf8
if ($Action -eq 'Check') {
  $report | ConvertTo-Json
  if (!$ready) {exit 2}
  exit 0
}
Push-Location $appRoot
try {
  & node (Join-Path $PSScriptRoot 'bundle.cjs')
  if ($LASTEXITCODE -ne 0) {throw 'Harmony JavaScript bundling failed'}
  if ($Action -eq 'Bundle') {exit 0}
  if (!$ready) {
    throw "DevEco Studio >= 6.0.0 is required at $DevEcoRoot. Download requires Huawei developer login: https://developer.huawei.com/consumer/cn/download/deveco-studio"
  }
  if (!(Test-Path -LiteralPath $CliPath)) {throw "DevEco CLI not found: $CliPath"}
  # Hvigor's RNOH plugin invokes this exact shim. Some pnpm layouts omit it.
  $binDir = Join-Path $appRoot 'node_modules\.bin'
  $reactNativeShim = Join-Path $binDir 'react-native.cmd'
  if (!(Test-Path -LiteralPath $reactNativeShim)) {
    New-Item -ItemType Directory -Path $binDir -Force | Out-Null
    @'
@echo off
node "%~dp0..\..\scripts\tool.cjs" start %*
'@ | Set-Content -LiteralPath $reactNativeShim -Encoding ascii
  }
  $env:DEVECO_CLI_STUDIO_PATH = $DevEcoRoot
  $env:RNOH_C_API_ARCH = '1'
  $env:HERMES_V1_ENABLED = 'true'
  $env:HDC_SERVER_PORT = '7035'
  $profile = Join-Path $appRoot 'harmony\build-profile.json5'
  if (!(Test-Path -LiteralPath $profile)) {
    Copy-Item -LiteralPath (Join-Path $appRoot 'harmony\build-profile.template.json5') -Destination $profile
  }
  Push-Location (Join-Path $appRoot 'harmony')
  try {
    if ($Action -eq 'Run') {
      $hdc = Get-ChildItem -LiteralPath (Join-Path $DevEcoRoot 'sdk') -Filter hdc.exe -Recurse -File | Select-Object -First 1
      if (!$hdc) {throw 'HDC was not found in the installed SDK'}
      & $hdc.FullName rport tcp:3000 tcp:3000
      if ($LASTEXITCODE -ne 0) {throw 'HDC reverse port setup failed; check connected Harmony device'}
      & $CliPath run --module entry --build-mode debug
    } else {
      & $CliPath build --modules entry --build-mode debug
    }
    if ($LASTEXITCODE -ne 0) {throw "DevEco $Action failed"}
  } finally {Pop-Location}
} finally {Pop-Location}
