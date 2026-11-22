param([int]$Port = 18096)
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$suffix = [Guid]::NewGuid().ToString('N').Substring(0, 10)
$testRoot = Join-Path $projectRoot "data/qa-controller-$suffix"
$source = Join-Path $testRoot 'source'
$remote = Join-Path $testRoot 'remote.git'
$containerName = "orquestrador-qa-$suffix"
New-Item -ItemType Directory -Force -Path $source | Out-Null
Set-Content -LiteralPath (Join-Path $source 'README.md') -Value 'Synthetic test product'
git -C $source init --initial-branch=main | Out-Null
git -C $source add README.md
git -C $source -c user.name=QA -c user.email=qa@localhost commit -m initial | Out-Null
git clone --bare $source $remote
if ($LASTEXITCODE -ne 0) { throw 'Could not prepare temporary Git repository' }
$hostPath = $testRoot.Replace('\', '/')
docker run -d --name $containerName --label orquestrador.qa=true -p "127.0.0.1:${Port}:8095" --mount "type=bind,source=$hostPath,target=/data" --mount 'type=bind,source=/var/run/docker.sock,target=/var/run/docker.sock' -e "ORCH_HOST_DATA_DIR=$hostPath" -e "ORCH_PUBLIC_URL=http://localhost:$Port" orquestrador-controller:local | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Could not start QA controller' }
try {
    $baseURL = "http://localhost:$Port"
    $deadline = (Get-Date).AddSeconds(30)
    do {
        try { $health = Invoke-WebRequest -UseBasicParsing "$baseURL/healthz"; break } catch { Start-Sleep -Milliseconds 500 }
    } while ((Get-Date) -lt $deadline)
    if (-not $health -or $health.StatusCode -ne 200) { throw 'QA controller did not become healthy' }
    $key = (Get-Content -LiteralPath (Join-Path $testRoot 'bootstrap-token.txt') -Raw).Trim()
    $headers = @{ Authorization = "Bearer $key" }
    function CallAPI($Method, $Path, $Payload) {
        $params = @{ Method = $Method; Uri = "$baseURL/api/v1$Path"; Headers = $headers; ContentType = 'application/json' }
        if ($null -ne $Payload) { $params.Body = $Payload | ConvertTo-Json -Depth 12 -Compress }
        Invoke-RestMethod @params
    }
    $product = CallAPI POST '/products' @{
        name = 'Docker controller QA'; repo_url = '/data/remote.git'
        base_branch = 'main'; target_branch = 'main'; provider = 'github'
        repository = 'synthetic/repo'; forge_url = 'https://example.invalid'
        runner_image = 'orquestrador-runner:test'; enabled = $true
        checks = @(@{ name = 'Unit + credential isolation'; kind = 'unit'; command = 'test ! -e /auth/credential.json && node --test'; timeout_seconds = 60 })
        test_patterns = @('**/*.test.*')
        stage_harness = @{ analysis = 'claude'; development = 'claude'; testing = 'codex'; review = 'claude' }
    }
    foreach ($account in @(
        @{ name = 'Synthetic developer'; harness = 'claude'; auth_mode = 'claude_oauth'; roles = @('analysis', 'development') },
        @{ name = 'Synthetic tester'; harness = 'codex'; auth_mode = 'api_key'; roles = @('testing') },
        @{ name = 'Synthetic reviewer'; harness = 'claude'; auth_mode = 'claude_oauth'; roles = @('review') }
    )) {
        $account.enabled = $true
        $account.credential = 'fake-local-test-credential'
        CallAPI POST '/agents' $account | Out-Null
    }
    $demand = CallAPI POST '/demands' @{ product_id = $product.id; kind = 'bug'; title = 'Addition'; description = 'Provide an addition function'; acceptance = 'Positive, negative and zero cases pass' }
    $deadline = (Get-Date).AddMinutes(3)
    do {
        Start-Sleep -Seconds 2
        $detail = CallAPI GET "/demands/$($demand.id)" $null
        $d = $detail.demand
        if ($d.status -eq 'failed') { break }
    } while ((Get-Date) -lt $deadline)
    if ($d.stage -ne 'publish' -or $d.status -ne 'failed') {
        throw "Pipeline did not reach intentional publication failure: $($d.stage) / $($d.status) / $($d.error)"
    }
    if (-not $d.tested_sha -or $d.candidate_sha -ne $d.tested_sha -or $d.tested_sha -ne $d.reviewed_sha) {
        throw 'Candidate was not tested and independently reviewed'
    }
    if ($d.pr_url) { throw 'QA must not create an external PR' }
    $passed = @($detail.runs | Where-Object status -eq 'passed')
    if ($passed.Count -ne 4) { throw "Expected four approved stages; got $($passed.Count)" }
    Write-Host 'PASS: Linux controller, Windows bind mounts, queue, isolated CLI containers, deterministic gates and same-commit review.'
    Write-Host 'Publication was intentionally blocked by the missing Git/PR credential; no external PR or paid model call.'
} finally {
    docker rm -f $containerName | Out-Null
}
