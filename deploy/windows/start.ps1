<#
.SYNOPSIS
  Gerencia maquinas Windows (dockurr/windows) a partir de templates.

.DESCRIPTION
  templates\<nome>\template.env  configuracao da VM (versao, RAM, CPU, disco, idioma, usuario)
  templates\<nome>\oem\           copiado para C:\OEM; oem\install.bat roda uma vez no fim da instalacao
  instances\<nome>\               disco da VM + instance.env (template e portas da instancia)
  images\<nome>\                  copia do disco de uma instancia ja configurada (imagem pronta)

.EXAMPLE
  .\start.ps1
  Sobe a instancia "base" usando o template "base".
.EXAMPLE
  .\start.ps1 -Template delphi -Name delphi-xe7
  Cria (ou sobe) a instancia "delphi-xe7" com o template "delphi".
.EXAMPLE
  .\start.ps1 -Name delphi-xe7 -SaveImage delphi-xe7
  Desliga a instancia e salva o disco dela como a imagem "delphi-xe7".
.EXAMPLE
  .\start.ps1 -Image delphi-xe7 -Name cliente-x
  Cria a instancia "cliente-x" clonada da imagem "delphi-xe7".
.EXAMPLE
  .\start.ps1 -CompactImage delphi-xe7
  Recompacta uma imagem ja salva (o original so e trocado depois de verificado).
.EXAMPLE
  Imagem para o Praxis: na VM, execute \\host.lan\Data\prepare-runner.cmd como
  administrador (SSH, Node, Git e CLIs) e salve com -SaveImage. O nome da imagem e o
  que se informa em "Imagem de VM Windows" no cadastro do produto.
.EXAMPLE
  .\start.ps1 -Name cliente-x -Stop
.EXAMPLE
  .\start.ps1 -List
#>
[CmdletBinding()]
param(
    [string]$Name,
    [string]$Template,
    [string]$Image,
    [int]$WebPort,
    [int]$RdpPort,
    [string]$SaveImage,
    [string]$CompactImage,
    [switch]$Stop,
    [switch]$List
)

$Root      = $PSScriptRoot
$Compose   = Join-Path $Root 'docker-compose.yml'
$Templates = Join-Path $Root 'templates'
$Instances = Join-Path $Root 'instances'
$NameRule  = '^[a-z0-9][a-z0-9._-]*$'

function Write-Step([string]$Msg) { Write-Host "==> $Msg" -ForegroundColor Cyan }

function Read-EnvFile([string]$Path) {
    $vars = @{}
    if (Test-Path $Path) {
        foreach ($line in Get-Content $Path) {
            if ($line -match '^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*?)\s*$') { $vars[$Matches[1]] = $Matches[2] }
        }
    }
    $vars
}

# config.env (opcional): IMAGES_DIR=<pasta onde ficam as imagens prontas>
$Config = Read-EnvFile (Join-Path $Root 'config.env')
$Images = if ($Config.IMAGES_DIR) { $Config.IMAGES_DIR } else { Join-Path $Root 'images' }

function Write-EnvFile([string]$Path, [hashtable]$Vars) {
    $Vars.GetEnumerator() | Sort-Object Name | ForEach-Object { "$($_.Name)=$($_.Value)" } |
        Set-Content -Path $Path -Encoding ASCII
}

function Assert-Docker {
    docker info 2>$null | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Docker nao esta respondendo. Abra o Docker Desktop e tente de novo.' }
}

# O kernel do Docker Desktop (WSL2) traz o KVM como modulo, mas nao o carrega sozinho.
function Enable-Kvm {
    $cmd = 'test -e /dev/kvm || modprobe kvm_amd 2>/dev/null || modprobe kvm_intel 2>/dev/null; test -e /dev/kvm && echo ok'
    $out = docker run --rm --privileged --pid=host alpine nsenter -t 1 -m -- sh -c $cmd 2>$null
    if ("$out" -notmatch 'ok') {
        throw 'Nao foi possivel habilitar o KVM na VM do Docker Desktop (verifique se a virtualizacao esta ativa na BIOS).'
    }
}

function Get-ContainerState([string]$Container) {
    $s = docker inspect -f '{{.State.Status}}' $Container 2>$null
    if ($LASTEXITCODE -ne 0) { return 'nao criado' }
    "$s".Trim()
}

function Get-UsedPorts {
    $used = @()
    Get-ChildItem $Instances -Filter instance.env -Recurse -ErrorAction SilentlyContinue | ForEach-Object {
        $v = Read-EnvFile $_.FullName
        if ($v.WEB_PORT) { $used += [int]$v.WEB_PORT }
        if ($v.RDP_PORT) { $used += [int]$v.RDP_PORT }
    }
    $used += Get-NetTCPConnection -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty LocalPort
    $used
}

function Get-FreePort([int]$Start, [int[]]$Used) {
    $p = $Start
    while ($Used -contains $p) { $p++ }
    $p
}

function Show-List {
    Write-Host "`nTemplates:" -ForegroundColor Yellow
    Get-ChildItem $Templates -Directory -ErrorAction SilentlyContinue | ForEach-Object { "  $($_.Name)" }

    Write-Host "`nImagens prontas:" -ForegroundColor Yellow
    Get-ChildItem $Images -Directory -ErrorAction SilentlyContinue | ForEach-Object {
        $v = Read-EnvFile (Join-Path $_.FullName 'image.env')
        "  {0,-20} template: {1,-12} criada: {2}" -f $_.Name, $v.TEMPLATE, $v.CRIADA
    }

    Write-Host "`nInstancias:" -ForegroundColor Yellow
    Get-ChildItem $Instances -Directory -ErrorAction SilentlyContinue | ForEach-Object {
        $v = Read-EnvFile (Join-Path $_.FullName 'instance.env')
        "  {0,-20} template: {1,-12} web: {2,-5} rdp: {3,-5} estado: {4}" -f `
            $_.Name, $v.TEMPLATE, $v.WEB_PORT, $v.RDP_PORT, (Get-ContainerState "win-$($_.Name)")
    }
    ''
}

# ---------------------------------------------------------------------------

if ($List) { Show-List; return }

if (-not $Name) {
    $Name = if ($Template) { $Template } elseif ($Image) { $Image } else { 'base' }
}
$Name = $Name.ToLower()
if ($Name -notmatch $NameRule) { throw "Nome invalido '$Name': use letras minusculas, numeros, '.', '-' ou '_'." }

$Container = "win-$Name"
$Project   = $Container -replace '\.', '-'   # projeto do compose nao aceita '.'
$InstDir   = Join-Path $Instances $Name
$Storage   = Join-Path $InstDir 'storage'
$InstEnv   = Join-Path $InstDir 'instance.env'

Assert-Docker

# --- Desligar ---------------------------------------------------------------
if ($Stop) {
    Write-Step "Desligando $Container (o Windows pode levar ate 2 min para desligar)..."
    docker stop -t 120 $Container | Out-Null
    return
}

# qemu-img vem da propria imagem dockurr/windows. A pasta de imagens entra em /images
# para que um disco de sobreposicao (backing file em /images/...) seja lido por inteiro:
# o resultado de "convert" e sempre um disco unico, sem dependencia de outra imagem.
function Invoke-QemuImg([string[]]$Mounts, [string[]]$QemuArgs) {
    $dockerArgs = @('run', '--rm', '--entrypoint', 'qemu-img')
    foreach ($m in $Mounts) { $dockerArgs += '-v', $m }
    if (Test-Path $Images) { $dockerArgs += '-v', "${Images}:/images:ro" }
    docker @dockerArgs dockurr/windows @QemuArgs
}

# --- Compactar imagem ja salva ----------------------------------------------
if ($CompactImage) {
    $ImgStorage = Join-Path (Join-Path $Images $CompactImage.ToLower()) 'storage'
    if (-not (Test-Path $ImgStorage)) { throw "Imagem '$CompactImage' nao encontrada em $Images." }

    foreach ($disk in Get-ChildItem $ImgStorage -Filter '*.qcow2') {
        $tmp     = "$($disk.Name).tmp"
        $tmpPath = Join-Path $ImgStorage $tmp
        $before  = $disk.Length
        Write-Step "Compactando $($disk.FullName) ..."
        Invoke-QemuImg @("${ImgStorage}:/img") @('convert', '-p', '-c', '-O', 'qcow2', "/img/$($disk.Name)", "/img/$tmp")
        if ($LASTEXITCODE -eq 0) {
            Invoke-QemuImg @("${ImgStorage}:/img:ro") @('check', "/img/$tmp")
        }
        if ($LASTEXITCODE -ne 0) {
            Remove-Item $tmpPath -ErrorAction SilentlyContinue
            throw "Falha ao compactar $($disk.Name). O original foi mantido."
        }
        Move-Item -Path $tmpPath -Destination $disk.FullName -Force -ErrorAction Stop
        Write-Step ("{0}: {1:N1} GB -> {2:N1} GB" -f $disk.Name, ($before / 1GB), ((Get-Item $disk.FullName).Length / 1GB))
    }
    return
}

# --- Salvar imagem pronta ---------------------------------------------------
if ($SaveImage) {
    $SaveImage = $SaveImage.ToLower()
    if ($SaveImage -notmatch $NameRule) { throw "Nome de imagem invalido '$SaveImage'." }
    if (-not (Test-Path (Join-Path $Storage '*'))) { throw "A instancia '$Name' nao existe ou nao tem disco." }
    $Dest = Join-Path $Images $SaveImage
    if (Test-Path $Dest) { throw "A imagem '$SaveImage' ja existe em $Dest." }

    if ((Get-ContainerState $Container) -eq 'running') {
        Write-Step "Desligando $Container para copiar o disco..."
        docker stop -t 120 $Container | Out-Null
    }

    Write-Step "Copiando o disco de '$Name' para $Dest (compactado, pode demorar)..."
    $DestStorage = Join-Path $Dest 'storage'
    New-Item -ItemType Directory -Path $DestStorage -Force | Out-Null
    Copy-Item -Path (Join-Path $Storage '*') -Destination $DestStorage -Recurse -Exclude '*.qcow2' -ErrorAction Stop

    # Descarta blocos vazios e comprime o disco em vez de copia-lo byte a byte.
    foreach ($disk in Get-ChildItem $Storage -Filter '*.qcow2') {
        Invoke-QemuImg @("${Storage}:/src:ro", "${DestStorage}:/dst") @('convert', '-p', '-c', '-O', 'qcow2', "/src/$($disk.Name)", "/dst/$($disk.Name)")
        if ($LASTEXITCODE -ne 0) {
            Remove-Item -Recurse -Force $Dest -ErrorAction SilentlyContinue
            throw "Falha ao copiar $($disk.Name). A imagem incompleta foi removida."
        }
    }

    $inst = Read-EnvFile $InstEnv
    # O Praxis sobe VMs descartaveis desta imagem com a mesma configuracao da instalacao.
    $srcTpl = Join-Path (Join-Path $Templates "$($inst.TEMPLATE)") 'template.env'
    if (Test-Path $srcTpl) { Copy-Item $srcTpl (Join-Path $Dest 'template.env') }
    Write-EnvFile (Join-Path $Dest 'image.env') @{
        TEMPLATE = $inst.TEMPLATE
        ORIGEM   = $Name
        CRIADA   = (Get-Date -Format 'yyyy-MM-dd HH:mm')
    }
    Write-Step "Imagem '$SaveImage' salva. Para usar: .\start.ps1 -Image $SaveImage -Name <nova-maquina>"
    return
}

# --- Subir ------------------------------------------------------------------
$inst  = Read-EnvFile $InstEnv
$isNew = -not (Test-Path (Join-Path $Storage '*'))

if ($Image) {
    $Image  = $Image.ToLower()
    $ImgDir = Join-Path $Images $Image
    if (-not $isNew) { throw "A instancia '$Name' ja tem disco. Use outro -Name para clonar a imagem '$Image'." }
    if (-not (Test-Path (Join-Path $ImgDir 'storage\*'))) { throw "Imagem '$Image' nao encontrada em $Images." }

    $img = Read-EnvFile (Join-Path $ImgDir 'image.env')
    if (-not $Template) { $Template = $img.TEMPLATE }

    Write-Step "Clonando a imagem '$Image' para a instancia '$Name'..."
    New-Item -ItemType Directory -Path $Storage -Force | Out-Null
    Copy-Item -Path (Join-Path $ImgDir 'storage\*') -Destination $Storage -Recurse -ErrorAction Stop
}

if (-not $Template) {
    $Template = if ($inst.TEMPLATE) { $inst.TEMPLATE } else { 'base' }
} elseif ($inst.TEMPLATE -and $inst.TEMPLATE -ne $Template -and -not $isNew) {
    Write-Warning "Instancia '$Name' foi criada com o template '$($inst.TEMPLATE)'. Passando a usar '$Template' (o install.bat nao roda de novo, so a configuracao da VM muda)."
}

$TplDir = Join-Path $Templates $Template
if (-not (Test-Path $TplDir)) { throw "Template '$Template' nao encontrado em $Templates." }
$TplEnv = Join-Path $TplDir 'template.env'
$OemDir = Join-Path $TplDir 'oem'
New-Item -ItemType Directory -Path $Storage, $OemDir -Force | Out-Null

# Portas: as informadas, as ja salvas da instancia, ou as proximas livres.
$inst.TEMPLATE = $Template
if ($WebPort) { $inst.WEB_PORT = $WebPort }
if ($RdpPort) { $inst.RDP_PORT = $RdpPort }
if (-not $inst.WEB_PORT -or -not $inst.RDP_PORT) {
    $used = Get-UsedPorts
    if (-not $inst.WEB_PORT) { $inst.WEB_PORT = Get-FreePort 8006 $used }
    if (-not $inst.RDP_PORT) { $inst.RDP_PORT = Get-FreePort 3389 $used }
}
Write-EnvFile $InstEnv $inst

# Deixa o preparo de runner do Praxis ao alcance da VM: \\host.lan\Data\prepare-runner.cmd
# (com o agente de sessao, session-agent.cmd, que ele instala).
$Shared = Join-Path $Root 'shared'
New-Item -ItemType Directory -Path $Shared -Force | Out-Null
Copy-Item (Join-Path $Root 'runner\*.cmd') $Shared -Force -ErrorAction SilentlyContinue

Write-Step 'Verificando KVM...'
Enable-Kvm

$envArgs = @()
if (Test-Path $TplEnv) { $envArgs += '--env-file', $TplEnv }
$envArgs += '--env-file', $InstEnv

# IMAGES_DIR entra em /images para a instancia clonada de uma imagem de sobreposicao.
New-Item -ItemType Directory -Path $Images -Force | Out-Null
$vars = @{ INSTANCE = $Name; STORAGE_DIR = $Storage; OEM_DIR = $OemDir; IMAGES_DIR = $Images }
try {
    foreach ($k in $vars.Keys) { Set-Item "env:$k" $vars[$k] }
    Write-Step "Subindo $Container (template: $Template)..."
    docker compose @envArgs -f $Compose -p $Project up -d
    if ($LASTEXITCODE -ne 0) { throw 'docker compose falhou.' }
} finally {
    foreach ($k in $vars.Keys) { Remove-Item "env:$k" -ErrorAction SilentlyContinue }
}

$tpl  = Read-EnvFile $TplEnv
$user = if ($tpl.WIN_USER) { $tpl.WIN_USER } else { 'Docker' }
Write-Host ''
Write-Host "  Instancia : $Name ($Container)"
Write-Host "  Navegador : http://localhost:$($inst.WEB_PORT)"
Write-Host "  RDP       : localhost:$($inst.RDP_PORT)   usuario: $user"
Write-Host "  Logs      : docker logs -f $Container"
Write-Host ''
