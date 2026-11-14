param(
 [string]$ProjectRoot=(Split-Path -Parent $PSScriptRoot),
 [string]$ToolRoot='C:\Users\lin\Documents\Codex\2026-11-13\gen\work\toolchain',
 [string]$DownloadRoot='C:\Users\lin\Documents\Codex\2026-11-13\gen\work\downloads'
)
$ErrorActionPreference='Stop'
$ProjectRoot=[IO.Path]::GetFullPath($ProjectRoot)
$ToolRoot=[IO.Path]::GetFullPath($ToolRoot)
$DownloadRoot=[IO.Path]::GetFullPath($DownloadRoot)
New-Item -ItemType Directory -Force -Path $ToolRoot,$DownloadRoot|Out-Null
function Get-OfficialArchive([string]$AssetURL,[string]$Name,[string]$ExpectedSHA256,[string]$Destination){
 $archive=Join-Path $DownloadRoot $Name
 if(-not (Test-Path -LiteralPath $archive) -or (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant() -ne $ExpectedSHA256){
  & curl.exe -sSfL -C - --connect-timeout 15 --max-time 900 -H 'Accept: application/octet-stream' -H 'User-Agent: CareerLab-local-dev' $AssetURL -o $archive
  if($LASTEXITCODE -ne 0){throw 'Official runtime download did not complete; rerun to resume the partial archive.'}
 }
 if((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant() -ne $ExpectedSHA256){throw 'Official release archive checksum mismatch.'}
 New-Item -ItemType Directory -Force -Path $Destination|Out-Null
 Expand-Archive -LiteralPath $archive -DestinationPath $Destination -Force
}
$erlangFolder=Join-Path $ToolRoot 'erlang'
$rabbitFolder=Join-Path $ToolRoot 'rabbitmq'
# Official GitHub release asset IDs and SHA-256 digests for fixed compatible
# versions. These are ZIP distributions, not machine installers.
Get-OfficialArchive 'https://api.github.com/repos/erlang/otp/releases/assets/316375734' 'otp_win64_27.3.4.6.zip' '78324aef406a97dcd8030a931f568d2c0f03d3fd10c5ba56dae2fb47450e3c5a' $erlangFolder
Get-OfficialArchive 'https://api.github.com/repos/rabbitmq/rabbitmq-server/releases/assets/329004427' 'rabbitmq-server-windows-4.2.2.zip' 'cb1270e7e49e3206a3462b437ad0156db6bcfdbe7f8cc395bc4ded7faff65758' $rabbitFolder
$erlangExecutable=Get-ChildItem -LiteralPath $erlangFolder -Filter 'erl.exe' -Recurse|Where-Object{$_.Directory.Name -eq 'bin' -and $_.Directory.Parent.Name -notlike 'erts-*'}|Select-Object -First 1
if(-not $erlangExecutable){throw 'Official portable Erlang archive is incomplete.'}
$erlangRoot=Split-Path -Parent (Split-Path -Parent $erlangExecutable.FullName)
# The official Windows ZIP is already relocatable. Its bin/erl.exe works
# directly; no system installer, registry changes or local initializer is used.
& $erlangExecutable.FullName -noshell -eval 'halt().'
if($LASTEXITCODE -ne 0){throw 'Portable Erlang could not run; check its documented VC++ runtime prerequisite.'}
$entry=Get-ChildItem -LiteralPath $rabbitFolder -Filter 'rabbitmq-server.bat' -Recurse|Select-Object -First 1
if(-not $entry){throw 'Official RabbitMQ ZIP archive is incomplete.'}
$rabbitRoot=Split-Path -Parent (Split-Path -Parent $entry.FullName)
$credentialsPath=Join-Path $ProjectRoot '.data\setup\credentials.json'
$credentials=Get-Content -Raw -LiteralPath $credentialsPath|ConvertFrom-Json
function New-Secret { $bytes=New-Object byte[] 32;$random=[Security.Cryptography.RandomNumberGenerator]::Create();try{$random.GetBytes($bytes)}finally{$random.Dispose()};return ([BitConverter]::ToString($bytes)).Replace('-','').ToLowerInvariant() }
if(-not $credentials.rabbitPassword){$credentials|Add-Member -NotePropertyName rabbitPassword -NotePropertyValue (New-Secret)}
if(-not $credentials.rabbitCookie){$credentials|Add-Member -NotePropertyName rabbitCookie -NotePropertyValue (New-Secret)}
[IO.File]::WriteAllText($credentialsPath,($credentials|ConvertTo-Json),[Text.UTF8Encoding]::new($false))
$base=Join-Path $ProjectRoot '.data\rabbitmq'
New-Item -ItemType Directory -Force -Path $base|Out-Null
$config=@"
listeners.tcp.1 = 127.0.0.1:5672
default_user = careerlab
default_pass = $($credentials.rabbitPassword)
default_vhost = careerlab
loopback_users.guest = true
distribution.listener.port_range.min = 25672
distribution.listener.port_range.max = 25672
disk_free_limit.absolute = 256MB
vm_memory_high_watermark.absolute = 256MB
log.file.level = warning
"@
[IO.File]::WriteAllText((Join-Path $base 'rabbitmq.conf'),$config,[Text.UTF8Encoding]::new($false))
$envPath=Join-Path $ProjectRoot '.env'
$lines=Get-Content -LiteralPath $envPath
$updates=@{ERLANG_HOME=$erlangRoot;RABBITMQ_HOME=$rabbitRoot;RABBITMQ_BASE=$base;RABBITMQ_URL=('amqp://careerlab:'+$credentials.rabbitPassword+'@127.0.0.1:5672/careerlab');START_LOCAL_RABBITMQ='true'}
foreach($key in $updates.Keys){$found=$false;$lines=@($lines|ForEach-Object{if($_ -match ('^'+[regex]::Escape($key)+'=')){$found=$true;$key+'='+$updates[$key]}else{$_}});if(-not $found){$lines+=($key+'='+$updates[$key])}}
[IO.File]::WriteAllLines($envPath,$lines,[Text.UTF8Encoding]::new($false))
& (Join-Path $PSScriptRoot 'start-rabbitmq.ps1') -ProjectRoot $ProjectRoot
