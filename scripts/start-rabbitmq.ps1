param([string]$ProjectRoot=(Split-Path -Parent $PSScriptRoot))
$ErrorActionPreference='Stop'
$ProjectRoot=[IO.Path]::GetFullPath($ProjectRoot)
$values=@{}
foreach($line in (Get-Content -LiteralPath (Join-Path $ProjectRoot '.env'))){if($line -match '^\s*([A-Za-z_][A-Za-z0-9_]*)=(.*)$'){$values[$matches[1]]=$matches[2].Trim().Trim('"').Trim("'")}}
function Test-RabbitPort {
 $client=New-Object Net.Sockets.TcpClient
 try{$pending=$client.BeginConnect('127.0.0.1',5672,$null,$null);if(-not $pending.AsyncWaitHandle.WaitOne(300)){return $false};$client.EndConnect($pending);return $true}catch{return $false}finally{$client.Dispose()}
}
if(Test-RabbitPort){Write-Output 'AMQP port is already available. The API verifies broker credentials and topology independently.';exit 0}
$erlangRoot=$values['ERLANG_HOME'];$rabbitRoot=$values['RABBITMQ_HOME'];$base=$values['RABBITMQ_BASE']
if(-not $erlangRoot -or -not $rabbitRoot -or -not $base){throw 'Configure ERLANG_HOME, RABBITMQ_HOME and RABBITMQ_BASE using the portable setup instructions.'}
$entry=Join-Path $rabbitRoot 'sbin\rabbitmq-server.bat'
if(-not (Test-Path -LiteralPath (Join-Path $erlangRoot 'bin\erl.exe')) -or -not (Test-Path -LiteralPath $entry)){throw 'Portable Erlang/RabbitMQ runtime files are missing.'}
$credentials=Get-Content -Raw -LiteralPath (Join-Path $ProjectRoot '.data\setup\credentials.json')|ConvertFrom-Json
if(-not $credentials.rabbitCookie){throw 'Portable RabbitMQ cookie has not been provisioned.'}
$env:ERLANG_HOME=$erlangRoot
$env:RABBITMQ_HOME=$rabbitRoot
$env:RABBITMQ_BASE=$base
$env:RABBITMQ_CONFIG_FILE=Join-Path $base 'rabbitmq'
$env:RABBITMQ_MNESIA_BASE=Join-Path $base 'db'
$env:RABBITMQ_LOG_BASE=Join-Path $base 'log'
$env:RABBITMQ_NODENAME='careerlab@localhost'
$env:RABBITMQ_ERLANG_COOKIE=$credentials.rabbitCookie
$env:ERL_EPMD_ADDRESS='127.0.0.1'
$env:RABBITMQ_SERVER_ADDITIONAL_ERL_ARGS='-kernel inet_dist_use_interface {127,0,0,1} +S 2:2'
New-Item -ItemType Directory -Force -Path $base,$env:RABBITMQ_MNESIA_BASE,$env:RABBITMQ_LOG_BASE|Out-Null
$process=Start-Process -FilePath 'cmd.exe' -ArgumentList @('/d','/c',('"'+$entry+'"')) -WorkingDirectory $rabbitRoot -WindowStyle Hidden -RedirectStandardOutput (Join-Path $base 'rabbitmq.stdout.log') -RedirectStandardError (Join-Path $base 'rabbitmq.stderr.log') -PassThru
[IO.File]::WriteAllText((Join-Path $base 'launcher.pid'),[string]$process.Id)
$deadline=(Get-Date).AddSeconds(45)
while((Get-Date)-lt $deadline){if(Test-RabbitPort){Write-Output 'Portable RabbitMQ AMQP listener is ready on 127.0.0.1:5672. No Windows service was installed.';exit 0};if($process.HasExited){throw 'RabbitMQ launcher exited; inspect private .data/rabbitmq logs.'};Start-Sleep -Milliseconds 300}
throw 'RabbitMQ startup timed out; inspect private .data/rabbitmq logs.'
