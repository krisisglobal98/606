# Elevated update of DOD Minimal production to the given release zip, then the automatic checks.
# Run as administrator:
#   Start-Process powershell -Verb RunAs -Wait -ArgumentList '-NoProfile','-ExecutionPolicy','Bypass','-File','D:\DODSourceMinimal\deploy\windows\Update-DOD.ps1','-Zip','D:\DODSourceMinimal\release\dodmin-<versi>.zip'
# Log: D:\DODMinimal\logs\update.log (overwritten on each run).
param(
  [Parameter(Mandatory)][string]$Zip,
  [string]$Log = 'D:\DODMinimal\logs\update.log',
  [string]$Nssm = 'C:\Tools\nssm\nssm.exe',
  [string]$BaseUrl = 'http://localhost:8100'
)
Start-Transcript -Path $Log -Force | Out-Null
$name = [IO.Path]::GetFileNameWithoutExtension($Zip)
$setup = Join-Path $env:TEMP "$name-setup"
try {
  Set-ExecutionPolicy -Scope Process Bypass -Force
  if (Test-Path $setup) { Remove-Item $setup -Recurse -Force }
  Expand-Archive $Zip $setup
  Set-Location "$setup\deploy\windows"
  Write-Host '===== Deploy-DOD (update) ====='
  & .\Deploy-DOD.ps1 -Zip $Zip -Nssm $Nssm
  Write-Host "===== exit: $LASTEXITCODE ====="
  Write-Host '===== Test-DOD ====='
  & .\Test-DOD.ps1 -BaseUrl $BaseUrl
  Write-Host "===== exit: $LASTEXITCODE ====="
} catch {
  Write-Host "ERROR: $($_.Exception.Message)"
  Write-Host $_.ScriptStackTrace
} finally {
  Set-Location $env:SystemRoot
  if (Test-Path $setup) { Remove-Item $setup -Recurse -Force -ErrorAction SilentlyContinue }
  Stop-Transcript | Out-Null
}
