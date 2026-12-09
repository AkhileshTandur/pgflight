param([switch]$Compact, [string]$NodeImage = 'kindest/node:v1.33.1')
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot -Parent)
if (-not (Get-Command kind -ErrorAction SilentlyContinue) -and (Test-Path '.tools/kind.exe')) {
    $env:PATH = "$(Join-Path $PWD '.tools');$env:PATH"
}
if (-not (Get-Command terraform -ErrorAction SilentlyContinue) -and (Test-Path '.tools/terraform/terraform.exe')) {
    $env:PATH = "$(Join-Path $PWD '.tools/terraform');$env:PATH"
}
function Run { param([string]$Exe, [string[]]$Arguments) & $Exe @Arguments; if ($LASTEXITCODE -ne 0) { throw "$Exe failed" } }
$clusters = & kind get clusters
if ($LASTEXITCODE -ne 0) { throw 'Cannot list kind clusters' }
if ($clusters -notcontains 'pgflight') {
    $previousContext = & kubectl config current-context 2>$null
    $kindConfig = if ($Compact) { 'infra/kind-compact.yaml' } else { 'infra/kind.yaml' }
    Run kind @('create','cluster','--name','pgflight','--config',$kindConfig,'--image',$NodeImage)
    if ($previousContext) { Run kubectl @('config','use-context',$previousContext) }
}
Run docker @('build','-t','pgflight-postgres:local','-f','docker/postgres/Dockerfile','.')
Run kind @('load','docker-image','pgflight-postgres:local','--name','pgflight')
Run docker @('build','-t','pgflight-salt:local','infra/salt')
Run docker @('run','--rm','-v',"${PWD}:/work",'pgflight-salt:local','state.apply')
Run terraform @('-chdir=infra/terraform','init')
Run terraform @('-chdir=infra/terraform','apply','-auto-approve')
if ($clusters -contains 'pgflight') {
    Run kubectl @('--context','kind-pgflight','-n','pgflight','rollout','restart','statefulset/postgres')
}
Run kubectl @('--context','kind-pgflight','-n','pgflight','rollout','status','statefulset/postgres','--timeout=300s')
Run docker @('build','-t','pgflight-tests:local','-f','tests/Dockerfile','.')
Run kind @('load','docker-image','pgflight-tests:local','--name','pgflight')
Run kubectl @('--context','kind-pgflight','-n','pgflight','delete','job','pgflight-safety','--ignore-not-found=true')
Run kubectl @('--context','kind-pgflight','apply','-f','infra/kubernetes-test.yaml')
Run kubectl @('--context','kind-pgflight','-n','pgflight','wait','--for=condition=complete','job/pgflight-safety','--timeout=240s')
Run kubectl @('--context','kind-pgflight','-n','pgflight','logs','job/pgflight-safety')
