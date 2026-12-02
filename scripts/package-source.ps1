param(
  [string]$SourcePdf,
  [string]$DesktopPdf
)

$ErrorActionPreference = 'Stop'
$root = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$parent = Split-Path -Parent $root
$archivePath = Join-Path $parent 'CareerLab_初期工程_0.1.0.zip'
$manifestPath = Join-Path $root 'docs\source-manifest.json'
$receiptPath = Join-Path $parent 'CareerLab_交付校验.json'
$excludedDirectories = @('.git', 'node_modules', '.turbo', '.pnpm-store', '.npm-cache', '.data', 'coverage', 'dist', 'build', '.cache', 'tmp', 'release', 'renderer')

Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem

$sourceFiles = @(
  Get-ChildItem -LiteralPath $root -Recurse -File -Force | Where-Object {
    $relativePath = $_.FullName.Substring($root.Length + 1).Replace('\', '/')
    $segments = $relativePath.Split('/')
    $fileName = $segments[-1]
    -not ($segments | Where-Object { $_ -in $excludedDirectories }) -and
      ($fileName -eq '.env.example' -or -not $fileName.StartsWith('.env')) -and
      $_.Extension -notin @('.exe', '.log') -and
      $relativePath -ne 'docs/source-manifest.json'
  } | Sort-Object { $_.FullName.Substring($root.Length + 1).Replace('\', '/') }
)

$manifestFiles = @(
  foreach ($file in $sourceFiles) {
    $relativePath = $file.FullName.Substring($root.Length + 1).Replace('\', '/')
    $hash = (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
    [ordered]@{ path = $relativePath; bytes = [int64]$file.Length; sha256 = $hash }
  }
)

$manifest = [ordered]@{
  generatedAt = (Get-Date).ToUniversalTime().ToString('o')
  scope = 'source files; strict path exclusion for private .env/.data, dependencies, caches, dist and executables; manifest excludes itself'
  files = $manifestFiles
}
$manifest | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath $manifestPath -Encoding utf8

$temporaryArchive = Join-Path $parent ('.CareerLab_初期工程_' + [guid]::NewGuid().ToString('N') + '.tmp.zip')
$archive = [System.IO.Compression.ZipFile]::Open($temporaryArchive, [System.IO.Compression.ZipArchiveMode]::Create)
try {
  foreach ($file in $sourceFiles) {
    $relativePath = $file.FullName.Substring($root.Length + 1).Replace('\', '/')
    $entry = $archive.CreateEntry("careerlab/$relativePath", [System.IO.Compression.CompressionLevel]::Optimal)
    $input = [IO.File]::OpenRead($file.FullName)
    $output = $entry.Open()
    try { $input.CopyTo($output) } finally { $output.Dispose(); $input.Dispose() }
  }

  $manifestEntry = $archive.CreateEntry('careerlab/docs/source-manifest.json', [System.IO.Compression.CompressionLevel]::Optimal)
  $input = [IO.File]::OpenRead($manifestPath)
  $output = $manifestEntry.Open()
  try { $input.CopyTo($output) } finally { $output.Dispose(); $input.Dispose() }
} finally {
  $archive.Dispose()
}

$archive = [System.IO.Compression.ZipFile]::OpenRead($temporaryArchive)
try {
  $archiveEntries = @($archive.Entries)
  $missing = @()
  $mismatches = @()

  foreach ($file in $manifestFiles) {
    $entry = $archive.GetEntry("careerlab/$($file.path)")
    if ($null -eq $entry) { $missing += $file.path; continue }
    if ($entry.Length -ne [int64]$file.bytes) { $mismatches += $file.path; continue }
    $stream = $entry.Open()
    $sha256 = [Security.Cryptography.SHA256]::Create()
    try { $hash = [BitConverter]::ToString($sha256.ComputeHash($stream)).Replace('-', '').ToLowerInvariant() }
    finally { $sha256.Dispose(); $stream.Dispose() }
    if ($hash -ne $file.sha256) { $mismatches += $file.path }
  }

  $manifestEntry = $archive.GetEntry('careerlab/docs/source-manifest.json')
  if ($null -eq $manifestEntry) { $missing += 'docs/source-manifest.json' }
  else {
    $stream = $manifestEntry.Open()
    $sha256 = [Security.Cryptography.SHA256]::Create()
    try { $archivedManifestHash = [BitConverter]::ToString($sha256.ComputeHash($stream)).Replace('-', '').ToLowerInvariant() }
    finally { $sha256.Dispose(); $stream.Dispose() }
    $sourceManifestHash = (Get-FileHash -LiteralPath $manifestPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($archivedManifestHash -ne $sourceManifestHash) { $mismatches += 'docs/source-manifest.json' }
  }

  $invalidPrefix = @($archiveEntries | Where-Object { -not $_.FullName.StartsWith('careerlab/') })
  $excludedContent = @(
    $archiveEntries | Where-Object {
      $segments = $_.FullName.Split('/')
      $fileName = $segments[-1]
      ($segments | Where-Object { $_ -in $excludedDirectories }) -or
        ($fileName.StartsWith('.env') -and $fileName -ne '.env.example') -or
        $_.FullName.EndsWith('.exe') -or $_.FullName.EndsWith('.log')
    }
  )

  if ($missing.Count -or $mismatches.Count -or $invalidPrefix.Count -or $excludedContent.Count -or $archiveEntries.Count -ne ($manifestFiles.Count + 1)) {
    throw "Archive validation failed: missing=$($missing.Count), mismatch=$($mismatches.Count), prefix=$($invalidPrefix.Count), excluded=$($excludedContent.Count)"
  }
} finally {
  $archive.Dispose()
}

$pdfHash = $null
$desktopPdfMatches = $null
if ($SourcePdf -or $DesktopPdf) {
  if (-not $SourcePdf -or -not $DesktopPdf) { throw 'Pass both -SourcePdf and -DesktopPdf, or neither.' }
  $pdfHash = (Get-FileHash -LiteralPath $SourcePdf -Algorithm SHA256).Hash.ToLowerInvariant()
  $desktopHash = (Get-FileHash -LiteralPath $DesktopPdf -Algorithm SHA256).Hash.ToLowerInvariant()
  $desktopPdfMatches = $pdfHash -eq $desktopHash
  if (-not $desktopPdfMatches) { throw 'Source PDF and desktop copy differ.' }
}

$lineRows = (Import-Csv (Join-Path $root 'docs\document-line-audit.csv')).Count
if ($lineRows -ne 1322) { throw "Expected 1322 document audit rows; found $lineRows." }
$firstExtractedLine = Get-Content -LiteralPath (Join-Path $root 'docs\product-document-extracted.txt') -TotalCount 1
if ($firstExtractedLine -notmatch '^PAGES\s+(\d+)') { throw 'Could not read the extracted document page count.' }

Copy-Item -LiteralPath $temporaryArchive -Destination $archivePath -Force
[IO.File]::Delete($temporaryArchive)

$receipt = [ordered]@{
  checkedAt = (Get-Date).ToUniversalTime().ToString('o')
  sourceArchive = [IO.Path]::GetFileName($archivePath)
  archiveBytes = (Get-Item -LiteralPath $archivePath).Length
  archiveSHA256 = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
  sourceEntries = $manifestFiles.Count
  zipEntries = $archiveEntries.Count
  allEntryHashesMatch = $true
  archivePrefix = 'careerlab/'
  privateCredentialsExcluded = $true
  credentialExclusionMethod = 'Strict path exclusion for .data and private .env files; no credential contents are read by the packager. .env.example is retained.'
  sourcePdfSHA256 = $pdfHash
  desktopPdfMatches = $desktopPdfMatches
  documentLineRows = $lineRows
  documentPages = [int]$Matches[1]
  privateCredentialFile = 'CareerLab_本机账号密码_私密.txt (separate; excluded from archive)'
  scope = 'Source packaging and document indexing verification only; feature verification in careerlab/docs/verification.md'
}
$receipt | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath $receiptPath -Encoding utf8

[pscustomobject]@{
  status = 'passed'
  sourceEntries = $manifestFiles.Count
  zipEntries = $archiveEntries.Count
  archiveBytes = $receipt.archiveBytes
  archiveSHA256 = $receipt.archiveSHA256
  desktopPdfMatches = $desktopPdfMatches
  documentLineRows = $lineRows
  documentPages = [int]$Matches[1]
} | ConvertTo-Json
