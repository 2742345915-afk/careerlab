param(
  [Parameter(Mandatory = $true)][string]$ElectronZip,
  [string]$OutputRoot = (Join-Path $PSScriptRoot '..\apps\desktop\release')
)

$ErrorActionPreference = 'Stop'
$root = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$desktop = Join-Path $root 'apps\desktop'
$stage = Join-Path $OutputRoot 'CareerLab-win32-x64'
$archive = Join-Path $OutputRoot 'CareerLab-win32-x64-portable.zip'

if (-not (Test-Path -LiteralPath $ElectronZip)) { throw "Electron archive not found: $ElectronZip" }
& pnpm --filter @careerlab/desktop build
if ($LASTEXITCODE -ne 0) { throw 'Desktop build failed.' }

Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue
Remove-Item -LiteralPath $archive -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Path $OutputRoot -Force | Out-Null
$extract = Join-Path ([IO.Path]::GetTempPath()) ('careerlab-electron-' + [guid]::NewGuid().ToString('N'))
try {
  Expand-Archive -LiteralPath $ElectronZip -DestinationPath $extract -Force
  New-Item -ItemType Directory -Path $stage -Force | Out-Null
  Get-ChildItem -LiteralPath $extract -Force | Copy-Item -Destination $stage -Recurse -Force
  Move-Item -LiteralPath (Join-Path $stage 'electron.exe') -Destination (Join-Path $stage 'CareerLab.exe') -Force
  $appRoot = Join-Path $stage 'resources\app'
  New-Item -ItemType Directory -Path $appRoot -Force | Out-Null
  Copy-Item -LiteralPath (Join-Path $desktop 'dist') -Destination (Join-Path $appRoot 'dist') -Recurse -Force
  Copy-Item -LiteralPath (Join-Path $desktop 'renderer') -Destination (Join-Path $appRoot 'renderer') -Recurse -Force
  $package = [ordered]@{ name = 'careerlab-desktop'; version = '0.2.0'; main = 'dist/main.js'; private = $true; type = 'module' }
  $package | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $appRoot 'package.json') -Encoding utf8
  Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $archive -CompressionLevel Optimal
  $exeHash = (Get-FileHash -LiteralPath (Join-Path $stage 'CareerLab.exe') -Algorithm SHA256).Hash.ToLowerInvariant()
  $zipHash = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
  [ordered]@{ status = 'passed'; executable = (Join-Path $stage 'CareerLab.exe'); archive = $archive; executableSHA256 = $exeHash; archiveSHA256 = $zipHash } | ConvertTo-Json
} finally {
  Remove-Item -LiteralPath $extract -Recurse -Force -ErrorAction SilentlyContinue
}
