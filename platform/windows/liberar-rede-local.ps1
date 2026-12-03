[CmdletBinding()]
param([switch]$Remover,[ValidateRange(1024,65535)][int]$PortaHTTPS=8444,[ValidateRange(1024,65535)][int]$PortaMidia=8558)
$ErrorActionPreference='Stop'
$identity=[Security.Principal.WindowsIdentity]::GetCurrent()
if(-not([Security.Principal.WindowsPrincipal]::new($identity)).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)){throw 'Execute este helper como administrador somente se quiser criar/remover estas regras.'}
$rules=@(@{Name='SentinellaPortable1-HTTPS';File='viewer.exe';Port=$PortaHTTPS},@{Name='SentinellaPortable1-Media';File='go2rtc.exe';Port=$PortaMidia})
foreach($rule in $rules){
 $program=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot ('bin\'+$rule.File)))
 if(-not(Test-Path -LiteralPath $program -PathType Leaf)){throw 'Binario ausente.'}
 $existing=Get-NetFirewallRule -Name $rule.Name -ErrorAction SilentlyContinue
 if($existing){
  if(($existing|Get-NetFirewallApplicationFilter).Program -ne $program){throw 'A regra existente pertence a outro caminho.'}
  if($Remover){$existing|Remove-NetFirewallRule;continue}
  $existing|Set-NetFirewallRule -Enabled True -Direction Inbound -Action Allow -Profile Private -Protocol TCP -LocalPort $rule.Port -RemoteAddress LocalSubnet
 }elseif(-not$Remover){New-NetFirewallRule -Name $rule.Name -DisplayName $rule.Name -Group 'SENTINELLA RTC audit.1' -Program $program -Enabled True -Direction Inbound -Action Allow -Profile Private -Protocol TCP -LocalPort $rule.Port -RemoteAddress LocalSubnet|Out-Null}
}
Write-Host 'Regras solicitadas processadas: somente executaveis desta pasta e sub-rede local em perfil Privado. Confira separadamente o firewall local.'
