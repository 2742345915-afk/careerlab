param([string]$ProjectRoot=(Split-Path -Parent $PSScriptRoot))
$ErrorActionPreference='Stop'
$ProjectRoot=[IO.Path]::GetFullPath($ProjectRoot)
$values=@{}
foreach($line in (Get-Content -LiteralPath (Join-Path $ProjectRoot '.env'))){if($line -match '^\s*([A-Za-z_][A-Za-z0-9_]*)=(.*)$'){$values[$matches[1]]=$matches[2].Trim().Trim('"').Trim("'")}}
function Test-Port([int]$Port){
  $client=New-Object Net.Sockets.TcpClient
  try{$pending=$client.BeginConnect('127.0.0.1',$Port,$null,$null);if(-not $pending.AsyncWaitHandle.WaitOne(300)){return $false};$client.EndConnect($pending);return $true}catch{return $false}finally{$client.Dispose()}
}
$logs=Join-Path $ProjectRoot '.data\services'
New-Item -ItemType Directory -Force -Path $logs|Out-Null
if(-not (Test-Port 3306)){
  $binary=if($values['MYSQL_EXECUTABLE']){$values['MYSQL_EXECUTABLE']}else{'C:\Program Files\MySQL\MySQL Server 8.4\bin\mysqld.exe'}
  $config=if($values['MYSQL_CONFIG']){$values['MYSQL_CONFIG']}else{'C:\ProgramData\MySQL\MySQL Server 8.4\my.ini'}
  if(-not (Test-Path -LiteralPath $binary)){throw 'MySQL is not running; configure MYSQL_EXECUTABLE or start the database service.'}
  # Only starts an existing initialized instance; never resets a database.
  Start-Process -FilePath $binary -ArgumentList @(('"--defaults-file='+$config+'"'),'--console') -WindowStyle Hidden -RedirectStandardError (Join-Path $logs 'mysql.err.log') -RedirectStandardOutput (Join-Path $logs 'mysql.log')|Out-Null
}
if(-not (Test-Port 6379)){
  $binary=$values['REDIS_EXECUTABLE'];$config=$values['REDIS_CONFIG']
  if(-not $binary -or -not $config -or -not (Test-Path -LiteralPath $binary) -or -not (Test-Path -LiteralPath $config)){throw 'Redis is not running; configure REDIS_EXECUTABLE and REDIS_CONFIG.'}
  Start-Process -FilePath $binary -ArgumentList @((Split-Path -Leaf $config)) -WorkingDirectory (Split-Path -Parent $config) -WindowStyle Hidden -RedirectStandardError (Join-Path $logs 'redis.err.log') -RedirectStandardOutput (Join-Path $logs 'redis.log')|Out-Null
}
$deadline=(Get-Date).AddSeconds(20)
while((Get-Date) -lt $deadline){if((Test-Port 3306) -and (Test-Port 6379)){Write-Output 'MySQL and Redis ports are ready. API startup separately verifies authentication and schema.';exit 0};Start-Sleep -Milliseconds 200}
throw 'Data service startup timed out; see .data/services logs.'
