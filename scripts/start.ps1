param([int]$Port = 8095, [switch]$Dreno, [string]$Espera = '2h')
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
Set-Location -LiteralPath $projectRoot
if ($Dreno -and -not $env:PRAXIS_TOKEN) { throw '-Dreno precisa de PRAXIS_TOKEN no ambiente (uma chave de acesso com a permissão "Limites de execução").' }
$dataPath = Join-Path $projectRoot 'data'
New-Item -ItemType Directory -Force -Path $dataPath | Out-Null
$envFile = Join-Path $projectRoot '.env'
if (-not (Test-Path -LiteralPath $envFile)) {
    $dockerPath = $dataPath.Replace('\', '/')
    @(
        "PRAXIS_HOST_DATA_DIR=$dockerPath"
        'PRAXIS_BIND=127.0.0.1'
        "PRAXIS_PORT=$Port"
        "PRAXIS_PUBLIC_URL=http://localhost:$Port"
    ) | Set-Content -LiteralPath $envFile -Encoding utf8
}
docker compose --profile build build
if ($LASTEXITCODE -ne 0) { throw 'Falha ao construir as imagens.' }
$recreate = @()
if ($Dreno -and (docker compose ps --status running -q controller)) {
    # The images are built: the running controller drains (praxis drain) and is recreated right after.
    Write-Host "Drenando o controlador: nada novo começa; espera máxima de $Espera."
    docker compose exec -T -e PRAXIS_TOKEN controller praxis drain -espera $Espera
    if ($LASTEXITCODE -ne 0) { throw 'O dreno não foi concluído; o controlador em execução não foi trocado.' }
    $recreate = @('--force-recreate')
}
docker compose up -d @recreate controller
if ($LASTEXITCODE -ne 0) { throw 'Falha ao iniciar o controlador.' }
Write-Host 'Aplicação iniciada. Consulte a porta configurada em .env.'
Write-Host "A chave inicial de acesso fica em $dataPath/bootstrap-token.txt."
