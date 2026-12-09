param([ValidateRange(1,1000)][int]$Runs = 20)
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot -Parent)
function Compose { & docker compose @args; if ($LASTEXITCODE -ne 0) { throw "docker compose failed: $args" } }
New-Item -ItemType Directory -Force reports | Out-Null
$experimentStarted = [DateTime]::UtcNow.ToString('o')
if (Test-Path -LiteralPath 'reports/summary.json') { Remove-Item -LiteralPath 'reports/summary.json' }
Compose up -d --wait
Compose run --rm tests safety
for ($run = 1; $run -le $Runs; $run++) {
    # Remove only known control files from this project's reports directory.
    foreach ($name in @("ready-$run.json", "killed-$run.json", "run-$run.json")) {
        $file = Join-Path (Join-Path $PWD 'reports') $name
        if (Test-Path -LiteralPath $file) { Remove-Item -LiteralPath $file }
    }
    $container = "pgflight-chaos-$run"
    Compose run -d --name $container tests failover --run $run
    $victim = $null
    try {
        $deadline = (Get-Date).AddSeconds(90)
        while (-not (Test-Path "reports/ready-$run.json")) {
            $running = & docker inspect --format '{{.State.Running}}' $container
            if ($running -ne 'true') { & docker logs $container; throw 'Worker exited before migration started' }
            if ((Get-Date) -gt $deadline) { throw 'Worker never entered migration' }
            Start-Sleep -Milliseconds 300
        }
        foreach ($node in @('pg1','pg2','pg3')) {
            & docker compose exec -T $node curl -fsS http://localhost:8008/primary *> $null
            if ($LASTEXITCODE -eq 0) { $victim = $node; break }
        }
        if (-not $victim) { throw 'No primary found' }
        $stamp = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds() / 1000.0
        Compose kill -s SIGKILL $victim
        @{ time = $stamp; victim = $victim } | ConvertTo-Json | Set-Content "reports/killed-$run.tmp" -Encoding utf8
        Move-Item -LiteralPath "reports/killed-$run.tmp" -Destination "reports/killed-$run.json" -Force
        $code = & docker wait $container
        & docker logs $container
        if ($code -ne '0') { throw "Failover run $run failed" }
    } finally {
        if ($victim) { Compose up -d $victim }
        & docker rm -f $container *> $null
    }
    Compose up -d --wait
    Start-Sleep -Seconds 5
}
$results = @(1..$Runs | ForEach-Object { Get-Content "reports/run-$_.json" | ConvertFrom-Json })
$summary = @{ runs = $Runs; passed = @($results | Where-Object passed).Count; results = $results; completed = $true; started_utc = $experimentStarted; completed_utc = [DateTime]::UtcNow.ToString('o'); environment = 'Docker Compose primary-process failure lab' }
$summary | ConvertTo-Json -Depth 5 | Set-Content reports/summary.json
$summary | ConvertTo-Json -Depth 5
