param([int]$Port = 8095)
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
Set-Location -LiteralPath $projectRoot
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
docker compose up -d controller
if ($LASTEXITCODE -ne 0) { throw 'Falha ao iniciar o controlador.' }
Write-Host 'Aplicação iniciada. Consulte a porta configurada em .env.'
Write-Host "A chave inicial de acesso fica em $dataPath/bootstrap-token.txt."
