[CmdletBinding()]
param(
 [switch]$Configurar,
 [switch]$NaoAbrirNavegador,
 [switch]$ValidarSomente,
 [string]$Escutar='127.0.0.1:8444',
 [ValidateRange(1024,65535)][int]$PortaMidia=8558,
 [string]$Catalogo='',
 [string]$DiretorioDados=(Join-Path $env:LOCALAPPDATA 'SentinellaRTC\audit.1\state')
)
$ErrorActionPreference='Stop'
if([string]::IsNullOrWhiteSpace($Catalogo)){$Catalogo=Join-Path $PSScriptRoot 'cameras.example.json'}
$exe=Join-Path $PSScriptRoot 'bin\viewer.exe'
$motor=Join-Path $PSScriptRoot 'bin\go2rtc.exe'
foreach($file in @($exe,$motor)){if(-not(Test-Path -LiteralPath $file -PathType Leaf)){throw 'Binario ausente; confira a integridade do pacote.'}}
$DiretorioDados=[IO.Path]::GetFullPath($DiretorioDados)
if($DiretorioDados.Contains('"')){throw 'Caminho de estado invalido.'}
$catalog=Get-Content -LiteralPath $Catalogo -Raw -Encoding UTF8|ConvertFrom-Json
if(@($catalog.cameras).Count -ne 5){throw 'Esta versao requer exatamente cinco cameras.'}
$ids=@{}
foreach($camera in $catalog.cameras){
 if($camera.id -notmatch '^[A-Z][A-Z0-9_]{0,31}$' -or $camera.id.EndsWith('_SUB') -or $ids.ContainsKey($camera.id)){throw 'Identificador de camera invalido ou duplicado.'}
 $ids[$camera.id]=$true
 if([string]::IsNullOrWhiteSpace($camera.name) -or $camera.name.Length -gt 80 -or $camera.port -lt 1 -or $camera.port -gt 65535 -or $camera.prelogin -isnot [bool]){throw 'Catalogo invalido.'}
 if($camera.PSObject.Properties.Name -contains 'password' -or $camera.PSObject.Properties.Name -contains 'user'){throw 'Nao grave credenciais no catalogo; use os prompts ocultos.'}
}
if($Escutar -notmatch '^[0-9.]+:[0-9]+$'){throw 'Escutar deve conter IPv4 e porta.'}
$bindParts=$Escutar.Split(':');$bind=$null
if(-not[Net.IPAddress]::TryParse($bindParts[0],[ref]$bind) -or [int]$bindParts[1] -lt 1024 -or [int]$bindParts[1] -gt 65535){throw 'Endereco de escuta invalido.'}
if($ValidarSomente){Write-Output 'DISTRIBUICAO_WINDOWS_OK';return}
function Read-ConfirmedSecret([string]$Label){
 $first=$null;$second=$null;$confirm=$null
 try{
  $first=Read-Host $Label -AsSecureString;$second=Read-Host 'Repita para confirmar' -AsSecureString
  $plain=[Net.NetworkCredential]::new('',$first).Password;$confirm=[Net.NetworkCredential]::new('',$second).Password
  if(-not[string]::Equals($plain,$confirm,[StringComparison]::Ordinal)){throw 'Os valores nao coincidem.'}
  return $plain
 }finally{if($first){$first.Dispose()};if($second){$second.Dispose()};$confirm=$null}
}
function Configure-Viewer {
 if(Test-Path -LiteralPath (Join-Path $DiretorioDados 'vault.dpapi')){throw 'Cadastro existente; nao sera substituido.'}
 Write-Host 'Configuracao inicial: cinco cameras, credenciais LOCAIS. Nenhuma camera sera acessada durante o cadastro.'
 Write-Host 'Use esta mesma conta do Windows ao iniciar. Estado privado separado de instalacoes anteriores.'
 $web=Read-ConfirmedSecret 'Crie a senha WEB (minimo 12 caracteres)'
 if($web.Length -lt 12){throw 'Senha web muito curta.'}
 $entries=@()
 foreach($camera in $catalog.cameras){
  Write-Host $camera.name
  $cameraAddress=[string]$camera.host;if([string]::IsNullOrWhiteSpace($cameraAddress)){$cameraAddress=Read-Host 'IP da camera'}
  $parsed=$null;if(-not[Net.IPAddress]::TryParse($cameraAddress,[ref]$parsed)){throw 'IP de camera invalido.'}
  $cameraUser=Read-Host 'Login LOCAL';if([string]::IsNullOrWhiteSpace($cameraUser)){throw 'Login local vazio.'}
  $cameraSecret=Read-ConfirmedSecret 'Senha LOCAL (Enter se conhecida vazia)'
  $entries+=@{id=$camera.id;name=$camera.name;host=$parsed.ToString();port=[int]$camera.port;prelogin=[bool]$camera.prelogin;user=$cameraUser;password=$cameraSecret}
  $cameraUser=$null;$cameraSecret=$null
 }
 $payload=@{viewerPassword=$web;cameras=$entries}|ConvertTo-Json -Depth 5 -Compress
 $proc=[Diagnostics.Process]::new();$proc.StartInfo=[Diagnostics.ProcessStartInfo]::new()
 $proc.StartInfo.FileName=$exe;$proc.StartInfo.Arguments='setup --data-dir "'+$DiretorioDados+'"';$proc.StartInfo.UseShellExecute=$false;$proc.StartInfo.CreateNoWindow=$true
 $proc.StartInfo.RedirectStandardInput=$true;$proc.StartInfo.RedirectStandardOutput=$true;$proc.StartInfo.RedirectStandardError=$true
 try{
  if(-not$proc.Start()){throw 'Nao foi possivel iniciar cadastro.'}
  $bytes=[Text.UTF8Encoding]::new($false).GetBytes($payload);$proc.StandardInput.BaseStream.Write($bytes,0,$bytes.Length);$proc.StandardInput.Close();[Array]::Clear($bytes,0,$bytes.Length)
  $stdout=$proc.StandardOutput.ReadToEndAsync();$stderr=$proc.StandardError.ReadToEndAsync()
  if(-not$proc.WaitForExit(60000)){$proc.Kill();throw 'Prazo de cadastro excedido.'}
  $null=$stdout.GetAwaiter().GetResult();$null=$stderr.GetAwaiter().GetResult()
  if($proc.ExitCode -ne 0){throw 'Cadastro recusado; confira os valores e o diretorio privado. Nenhuma senha sera impressa.'}
  Write-Host 'CONFIGURACAO_CONCLUIDA'
 }finally{$proc.Dispose();$payload=$null;$entries=$null;$web=$null;$bytes=$null}
}
if($Configurar){Configure-Viewer;return}
if(-not(Test-Path -LiteralPath (Join-Path $DiretorioDados 'vault.dpapi'))){throw 'Execute configurar.cmd primeiro. O cadastro de instalacoes antigas nao e aberto automaticamente.'}
. (Join-Path $PSScriptRoot 'processos.ps1')
$group=$null;$server=$null;$requested=$false
try{
 $group=[NvrWindowsViewer.ProcessGroup]::new();$server=[Diagnostics.Process]::new();$server.StartInfo=[Diagnostics.ProcessStartInfo]::new()
 $server.StartInfo.FileName=$exe;$server.StartInfo.Arguments='serve --data-dir "'+$DiretorioDados+'" --listen '+$Escutar+' --media-port '+$PortaMidia
 $server.StartInfo.UseShellExecute=$false;$server.StartInfo.CreateNoWindow=$true;$server.StartInfo.RedirectStandardOutput=$true;$server.StartInfo.RedirectStandardError=$true
 Write-Host ('HTTPS / firewall local: '+$exe);Write-Host ('Cameras / firewall local: '+$motor)
 if(-not$server.Start()){throw 'Servidor nao iniciou.'};$group.Assign($server.Handle)
 $read=$server.StandardOutput.ReadLineAsync();$errors=$server.StandardError.ReadToEndAsync()
 if(-not$read.Wait(60000)){throw 'Prazo de inicializacao excedido; confira os executaveis no firewall.'}
 $line=$read.GetAwaiter().GetResult();if(-not$line){throw 'Servidor recusou a partida. Confira portas, cofre e integridade do pacote.'}
 $ready=$line|ConvertFrom-Json;if($ready.event -ne 'ready'){throw 'Servidor nao confirmou prontidao.'}
 Write-Host ('SENTINELLA RTC: '+$ready.url);Write-Host ('CA publica SHA256: '+$ready.certificateSHA256)
 Write-Host 'Mantenha esta janela aberta. Q encerra somente este viewer. Ctrl+C ou fechar a janela encerram seus processos.'
 if(-not$NaoAbrirNavegador){Start-Process $ready.url}
 while(-not$server.HasExited){try{if([Console]::KeyAvailable -and [Console]::ReadKey($true).Key -eq 'Q'){$requested=$true;break}}catch{};$null=$server.WaitForExit(300)}
 if(-not$requested -and $server.ExitCode -ne 0){throw 'Viewer encerrou; confira recursos e integridade local.'}
}finally{if($server){try{if(-not$server.HasExited){$server.Kill();$null=$server.WaitForExit(5000)}}finally{$server.Dispose()}};if($group){$group.Dispose()}}
