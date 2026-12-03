[CmdletBinding()]
param([string]$Release='')
$ErrorActionPreference='Stop'
if([string]::IsNullOrWhiteSpace($Release)){$Release=Join-Path $PSScriptRoot '..\out\windows'}
$Release=[IO.Path]::GetFullPath($Release)
$tokens=$null;$errors=$null
foreach($name in @('abrir-viewer.ps1','liberar-rede-local.ps1','processos.ps1')){
 $null=[Management.Automation.Language.Parser]::ParseFile((Join-Path $Release $name),[ref]$tokens,[ref]$errors)
 if($errors.Count){throw ('Syntax error: '+$name)}
}
$out=& (Join-Path $Release 'abrir-viewer.ps1') -ValidarSomente
if($out -notcontains 'DISTRIBUICAO_WINDOWS_OK'){throw 'Validation failed'}
$dir=Join-Path $PSScriptRoot ('..\out\test-output\launcher-'+[Guid]::NewGuid().ToString('N'))
$null=New-Item -ItemType Directory -Path $dir -Force
$catalog=Get-Content -LiteralPath (Join-Path $Release 'cameras.example.json') -Raw|ConvertFrom-Json
$catalog.cameras[0]|Add-Member -NotePropertyName password -NotePropertyValue 'SYNTHETIC_TEST_ONLY'
$file=Join-Path $dir 'invalid-catalog.json';$catalog|ConvertTo-Json -Depth 5|Set-Content -LiteralPath $file -Encoding UTF8
$rejected=$false
try{& (Join-Path $Release 'abrir-viewer.ps1') -ValidarSomente -Catalogo $file|Out-Null}catch{$rejected=$true}
if(-not$rejected){throw 'Credential in public catalog accepted'}
$catalog.cameras[0].PSObject.Properties.Remove('password');$catalog.cameras[1].id=$catalog.cameras[0].id
$catalog|ConvertTo-Json -Depth 5|Set-Content -LiteralPath $file -Encoding UTF8
$rejected=$false
try{& (Join-Path $Release 'abrir-viewer.ps1') -ValidarSomente -Catalogo $file|Out-Null}catch{$rejected=$true}
if(-not$rejected){throw 'Duplicate camera accepted'}
[ordered]@{result='WINDOWS_LAUNCHER_OK';checks=6;serverStarted=$false;vaultOpened=$false;firewallChanged=$false}|ConvertTo-Json
