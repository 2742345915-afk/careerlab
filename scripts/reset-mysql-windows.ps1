param(
  [string]$ProjectRoot = (Split-Path -Parent $PSScriptRoot),
  [string]$ServiceName = 'MySQL84',
  [string]$InstallRoot = 'C:\Program Files\MySQL\MySQL Server 8.4',
  [string]$ConfigPath = 'C:\ProgramData\MySQL\MySQL Server 8.4\my.ini',
  [string]$DataPath = 'C:\ProgramData\MySQL\MySQL Server 8.4\Data',
  [switch]$ResetAuthorized,
  [switch]$ResumePrepared,
  [switch]$ResumeArchived
)

# This script resets the named MySQL instance only after explicit authorization.
# It stops the Windows service, archives its datadir, and initializes an empty
# one. It never recursively deletes existing user data. Run elevated.
$ErrorActionPreference='Stop'
trap {
  $diagnostic=Join-Path $ProjectRoot '.data\setup\reset-error.txt'
  [IO.File]::WriteAllText($diagnostic,($_.Exception.Message+"`r`nline="+$_.InvocationInfo.ScriptLineNumber))
  exit 1
}
$identity=[Security.Principal.WindowsIdentity]::GetCurrent()
$principal=New-Object Security.Principal.WindowsPrincipal($identity)
if(-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Administrator elevation is required.' }
if(-not $ResetAuthorized) { throw 'Explicit -ResetAuthorized is required; this resets all databases in this instance.' }
$ProjectRoot=[IO.Path]::GetFullPath($ProjectRoot)
$ConfigPath=[IO.Path]::GetFullPath($ConfigPath)
$DataPath=[IO.Path]::GetFullPath($DataPath).TrimEnd('\')
$allowedData='C:\ProgramData\MySQL\MySQL Server 8.4\Data'
if($DataPath -cne $allowedData) { throw 'Datadir differs from the reviewed reset target.' }
if(Test-Path -LiteralPath $DataPath){if((Get-Item -LiteralPath $DataPath).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Refusing a reparse-point datadir.' }}
$service=Get-CimInstance Win32_Service -Filter "Name='$ServiceName'"
if(-not $service -or $service.PathName -notlike ('*'+$ConfigPath+'*') -or $service.PathName -notlike ('*'+$InstallRoot+'*')) { throw 'Service configuration does not match the reviewed MySQL instance.' }
$actualData=@(Get-Content -LiteralPath $ConfigPath | Where-Object {$_ -match '^\s*datadir\s*='})
if($actualData.Count -ne 1 -or [IO.Path]::GetFullPath(($actualData[0] -split '=',2)[1].Trim().Replace('/','\')) -cne $DataPath) { throw 'my.ini datadir mismatch.' }
$private=Join-Path $ProjectRoot '.data\setup'
New-Item -ItemType Directory -Force -Path $private | Out-Null
$resultPath=Join-Path $private 'mysql-reset-result.json'
$credentialsPath=Join-Path $private 'credentials.json'
function New-Password {
  $bytes=New-Object byte[] 24
  $rng=[Security.Cryptography.RandomNumberGenerator]::Create()
  try{$rng.GetBytes($bytes)}finally{$rng.Dispose()}
  return [BitConverter]::ToString($bytes).Replace('-','').ToLowerInvariant()
}
$secrets=@{mysqlRoot=(New-Password);mysqlApp=(New-Password);mysqlMigration=(New-Password);mysqlTest=(New-Password);redis=(New-Password)}
if(Test-Path -LiteralPath $credentialsPath){
  if(-not $ResumePrepared){throw 'Existing generated credentials found; refusing an accidental second reset.'}
  $prepared=Get-Content -Raw -LiteralPath $credentialsPath | ConvertFrom-Json
  foreach($key in @('mysqlRoot','mysqlApp','mysqlMigration','mysqlTest','redis')) {
    if($prepared.$key -notmatch '^[a-f0-9]{48}$'){throw 'Invalid prepared credential.'}
    $secrets[$key]=$prepared.$key
  }
}
$utf8=New-Object Text.UTF8Encoding($false)
[IO.File]::WriteAllText($credentialsPath,($secrets|ConvertTo-Json),$utf8)
# Keep credentials readable only by the desktop user, administrators and SYSTEM.
$desktopSid=(New-Object Security.Principal.NTAccount($env:COMPUTERNAME,'lin')).Translate([Security.Principal.SecurityIdentifier]).Value
$agentSid=(New-Object Security.Principal.NTAccount($env:COMPUTERNAME,'CodexSandboxOffline')).Translate([Security.Principal.SecurityIdentifier]).Value
& icacls.exe $private '/inheritance:r' '/grant:r' ('*'+$desktopSid+':(OI)(CI)F') ('*'+$agentSid+':(OI)(CI)F') '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' | Out-Null
if($LASTEXITCODE -ne 0){throw 'Could not protect generated credentials.'}
$stamp=Get-Date -Format 'yyyyMMdd-HHmmss'
$archive=Join-Path (Split-Path -Parent $DataPath) ('Data.before-careerlab-'+$stamp)
if($ResumeArchived){
  $previous=Get-Content -Raw -LiteralPath $resultPath | ConvertFrom-Json
  if(-not $previous.oldDataMoved -or -not (Test-Path -LiteralPath $previous.previousDataArchive)){throw 'No completed datadir archive to resume.'}
  $archive=[IO.Path]::GetFullPath($previous.previousDataArchive)
  if((Split-Path -Parent $archive) -cne (Split-Path -Parent $DataPath) -or (Split-Path -Leaf $archive) -notmatch '^Data\.before-careerlab-\d{8}-\d{6}$'){throw 'Archive is outside the exact reviewed MySQL target.'}
}
$initFile=Join-Path (Split-Path -Parent $DataPath) ('careerlab-init-'+$stamp+'.sql')
$originalIni=[IO.File]::ReadAllText($ConfigPath)
$stopped=$false
$moved=$false
try {
  if((Get-Service -Name $ServiceName).Status -ne 'Stopped'){Stop-Service -Name $ServiceName}
  (Get-Service -Name $ServiceName).WaitForStatus('Stopped',[TimeSpan]::FromSeconds(30))
  $stopped=$true
  # Both resolved paths were checked above and are under the exact named MySQL
  # target; native PowerShell performs the move without shell composition.
  if(-not $ResumeArchived){Move-Item -LiteralPath $DataPath -Destination $archive}
  $moved=$true
  $initArgs=@(('"--defaults-file='+$ConfigPath+'"'),'--initialize-insecure',('"--datadir='+$DataPath+'"'),'--console')
  $initialization=Start-Process -FilePath (Join-Path $InstallRoot 'bin\mysqld.exe') -ArgumentList $initArgs -WindowStyle Hidden -RedirectStandardError (Join-Path $private 'initialize.log') -RedirectStandardOutput (Join-Path $private 'initialize.stdout.log') -Wait -PassThru
  if($initialization.ExitCode -ne 0){throw 'MySQL initialization failed; see protected initialize.log.'}
  $sql=@"
ALTER USER 'root'@'localhost' IDENTIFIED BY '$($secrets.mysqlRoot)';
CREATE DATABASE careerlab CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE DATABASE careerlab_test CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE USER 'careerlab_app'@'localhost' IDENTIFIED BY '$($secrets.mysqlApp)';
CREATE USER 'careerlab_app'@'127.0.0.1' IDENTIFIED BY '$($secrets.mysqlApp)';
GRANT SELECT, INSERT, UPDATE, DELETE ON careerlab.* TO 'careerlab_app'@'localhost', 'careerlab_app'@'127.0.0.1';
CREATE USER 'careerlab_migrator'@'localhost' IDENTIFIED BY '$($secrets.mysqlMigration)';
CREATE USER 'careerlab_migrator'@'127.0.0.1' IDENTIFIED BY '$($secrets.mysqlMigration)';
GRANT ALL PRIVILEGES ON careerlab.* TO 'careerlab_migrator'@'localhost', 'careerlab_migrator'@'127.0.0.1';
CREATE USER 'careerlab_test'@'localhost' IDENTIFIED BY '$($secrets.mysqlTest)';
CREATE USER 'careerlab_test'@'127.0.0.1' IDENTIFIED BY '$($secrets.mysqlTest)';
GRANT ALL PRIVILEGES ON careerlab_test.* TO 'careerlab_test'@'localhost', 'careerlab_test'@'127.0.0.1';
"@
  [IO.File]::WriteAllText($initFile,$sql,$utf8)
  & icacls.exe $initFile '/inheritance:r' '/grant:r' '*S-1-5-32-544:F' '*S-1-5-18:F' | Out-Null
  # init-file runs before accepting normal clients; no blank-password server is
  # exposed while the new root/app accounts are configured.
  $injected=$originalIni -replace '(?m)^\[mysqld\]',("[mysqld]`r`ninit-file="+$initFile.Replace('\','/'))
  [IO.File]::WriteAllText($ConfigPath,$injected,$utf8)
  Start-Service -Name $ServiceName
  (Get-Service -Name $ServiceName).WaitForStatus('Running',[TimeSpan]::FromSeconds(30))
  $env:MYSQL_PWD=$secrets.mysqlApp
  $ready=$false
  for($attempt=0;$attempt -lt 30;$attempt++) {
    $checkArgs=@('--no-defaults','--host=127.0.0.1','--port=3306','--user=careerlab_app','--database=careerlab','--batch','"--execute=SELECT 1;"')
    $check=Start-Process -FilePath (Join-Path $InstallRoot 'bin\mysql.exe') -ArgumentList $checkArgs -WindowStyle Hidden -RedirectStandardError (Join-Path $private 'connection-check.log') -RedirectStandardOutput (Join-Path $private 'connection-check.stdout.log') -Wait -PassThru
    if($check.ExitCode -eq 0){$ready=$true;break}
    Start-Sleep -Seconds 1
  }
  Remove-Item Env:MYSQL_PWD -ErrorAction SilentlyContinue
  if(-not $ready){throw 'Dedicated application login did not become ready.'}
  [IO.File]::WriteAllText($ConfigPath,$originalIni,$utf8)
  Remove-Item -LiteralPath $initFile
  $envPath=Join-Path $ProjectRoot '.env'
  $lines=if(Test-Path -LiteralPath $envPath){@(Get-Content -LiteralPath $envPath)}else{@()}
  $newValues=@{
    MYSQL_DSN="careerlab_app:$($secrets.mysqlApp)@tcp(127.0.0.1:3306)/careerlab?parseTime=true&charset=utf8mb4&loc=UTC&timeout=5s&readTimeout=15s&writeTimeout=15s"
    MYSQL_MIGRATION_DSN="careerlab_migrator:$($secrets.mysqlMigration)@tcp(127.0.0.1:3306)/careerlab?parseTime=true&charset=utf8mb4&loc=UTC&multiStatements=true&timeout=5s"
    REDIS_URL="redis://:$($secrets.redis)@127.0.0.1:6379/0"
    RUN_MIGRATIONS='true'
  }
  $lines=@($lines|Where-Object{$_ -notmatch '^\s*(MYSQL_DSN|MYSQL_MIGRATION_DSN|REDIS_URL|RUN_MIGRATIONS|CAREERLAB_DATA_FILE|GO_DATA_PATH)='})
  foreach($key in $newValues.Keys){$lines+=($key+'='+$newValues[$key])}
  [IO.File]::WriteAllText($envPath,($lines -join "`r`n")+"`r`n",$utf8)
  @{status='passed';service=$ServiceName;host='127.0.0.1';port=3306;database='careerlab';previousDataArchive=$archive;rootPasswordChanged=$true;appLoginVerified=$true;completedAt=(Get-Date).ToUniversalTime().ToString('o')}|ConvertTo-Json|Set-Content -LiteralPath $resultPath -Encoding UTF8
} catch {
  [IO.File]::WriteAllText($ConfigPath,$originalIni,$utf8)
  if(Test-Path -LiteralPath $initFile){Remove-Item -LiteralPath $initFile}
  @{status='failed';previousDataArchive=$archive;oldDataMoved=$moved;message=$_.Exception.Message;completedAt=(Get-Date).ToUniversalTime().ToString('o')}|ConvertTo-Json|Set-Content -LiteralPath $resultPath -Encoding UTF8
  throw
} finally {
  Remove-Item Env:MYSQL_PWD -ErrorAction SilentlyContinue
}
