$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot -Parent)
function Run { param([string]$Exe, [string[]]$Arguments) & $Exe @Arguments; if ($LASTEXITCODE -ne 0) { throw "$Exe failed" } }
Run docker @('build','-t','pgflight-postgres:local','-f','docker/postgres/Dockerfile','.')
Run docker @('build','-t','pgflight-cli:local','.')
Run docker @('build','-t','pgflight-tests:local','-f','tests/Dockerfile','.')
Run docker @('compose','up','-d','--wait','--no-build')
Run docker @('compose','run','--rm','tests','safety')
Write-Host 'Cluster ready at localhost:55432. Safety checks passed.'
