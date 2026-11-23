#!/usr/bin/env bash
# Prepara um Ubuntu Server para executar o Praxis 2 (recomendado: 26.04 LTS, amd64).
# Instala o Docker Engine com Compose e Buildx, confere KVM e TUN (VMs Windows) e cria
# as pastas de dados, de imagens e de instâncias de VM. Pode ser executado mais de uma
# vez: o que já existe é mantido e nada é apagado.
#
#   sudo ./scripts/preparar-ubuntu.sh [--base /srv/praxis] [--usuario NOME]
#
#   --base     pasta que recebe data/, imagens/ e instancias/ (padrão: /srv/praxis)
#   --usuario  quem vai operar o Praxis sem sudo (padrão: o usuário que chamou o sudo)
set -euo pipefail

BASE=/srv/praxis
OPERADOR=${SUDO_USER:-}
while [ $# -gt 0 ]; do
  case "$1" in
    --base) BASE=${2:?informe a pasta}; shift 2 ;;
    --usuario) OPERADOR=${2:?informe o usuário}; shift 2 ;;
    -h|--help|--ajuda) sed -n '2,11p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "Opção desconhecida: $1 (use --ajuda)" >&2; exit 2 ;;
  esac
done

AVISOS=()
passo() { printf '\n==> %s\n' "$*"; }
aviso() { printf 'AVISO: %s\n' "$*" >&2; AVISOS+=("$*"); }
erro() { printf 'ERRO: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" = 0 ] || erro "execute com sudo."
case "$BASE" in /*) ;; *) erro "--base precisa ser um caminho absoluto." ;; esac
[ "$OPERADOR" = root ] && OPERADOR=
if [ -n "$OPERADOR" ] && ! id "$OPERADOR" >/dev/null 2>&1; then erro "usuário '$OPERADOR' não existe."; fi

passo "Sistema"
[ -r /etc/os-release ] || erro "sem /etc/os-release: este script é para Ubuntu."
. /etc/os-release
[ "${ID:-}" = ubuntu ] || erro "este script é para Ubuntu (encontrado: ${PRETTY_NAME:-desconhecido})."
CODINOME=${UBUNTU_CODENAME:-${VERSION_CODENAME:-}}
ARQ=$(dpkg --print-architecture)
echo "${PRETTY_NAME} (${CODINOME}), ${ARQ}"
[ "${VERSION_ID:-}" = 26.04 ] || aviso "versão recomendada: Ubuntu 26.04 LTS (esta é a ${VERSION_ID:-?}); o preparo continua."
[ "$ARQ" = amd64 ] || aviso "arquitetura ${ARQ}: o Praxis só foi validado em amd64."

passo "Pacotes básicos"
export DEBIAN_FRONTEND=noninteractive
apt-get update -q
apt-get install -y -q ca-certificates curl git zip unzip

passo "Docker"
tem_docker() { command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1 && docker buildx version >/dev/null 2>&1; }
if tem_docker; then
  echo "Docker com Compose e Buildx já instalado; mantido."
else
  # Pacotes da distribuição que conflitam com os oficiais (lista da documentação do Docker).
  antigos=$(dpkg --get-selections docker.io docker-compose docker-compose-v2 docker-doc docker-buildx podman-docker containerd runc 2>/dev/null | awk '$2 == "install" {print $1}')
  # shellcheck disable=SC2086
  [ -z "$antigos" ] || apt-get remove -y -q $antigos
  if curl -fsI "https://download.docker.com/linux/ubuntu/dists/${CODINOME}/Release" >/dev/null 2>&1; then
    install -m 0755 -d /etc/apt/keyrings
    curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
    chmod a+r /etc/apt/keyrings/docker.asc
    cat > /etc/apt/sources.list.d/docker.sources <<EOF
Types: deb
URIs: https://download.docker.com/linux/ubuntu
Suites: ${CODINOME}
Components: stable
Architectures: ${ARQ}
Signed-By: /etc/apt/keyrings/docker.asc
EOF
    apt-get update -q
    apt-get install -y -q docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
  else
    aviso "o repositório do Docker não tem pacotes para '${CODINOME}'; instalados os pacotes do Ubuntu (docker.io)."
    apt-get install -y -q docker.io docker-compose-v2 docker-buildx
  fi
fi
if [ -d /run/systemd/system ]; then
  systemctl enable --now docker >/dev/null
else
  aviso "systemd não está em execução: inicie o serviço do Docker por conta própria e garanta que ele suba no boot."
fi
tem_docker || erro "o Docker foi instalado, mas 'docker compose' ou 'docker buildx' não respondem."
docker --version
docker compose version
if docker info >/dev/null 2>&1; then echo "Serviço do Docker respondendo."; else aviso "o serviço do Docker não respondeu (docker info)."; fi

if [ -n "$OPERADOR" ]; then
  passo "Usuário ${OPERADOR} no grupo docker"
  if id -nG "$OPERADOR" | tr ' ' '\n' | grep -qx docker; then
    echo "Já está no grupo."
  else
    usermod -aG docker "$OPERADOR"
    echo "Adicionado. Saia da sessão e entre de novo para valer (quem está no grupo docker tem poder de root na máquina)."
  fi
else
  aviso "nenhum usuário operador informado: os scripts do Praxis terão de ser executados como root (ou use --usuario)."
fi

passo "KVM e TUN (VMs Windows)"
KVM=nao
modulo=
if grep -qw vmx /proc/cpuinfo; then modulo=kvm_intel; elif grep -qw svm /proc/cpuinfo; then modulo=kvm_amd; fi
if [ ! -e /dev/kvm ] && [ -n "$modulo" ]; then modprobe "$modulo" 2>/dev/null || true; fi
modprobe tun 2>/dev/null || true
if [ -e /dev/kvm ]; then
  KVM=sim
  echo "/dev/kvm presente."
  if [ -n "$modulo" ] && [ -d /etc/modules-load.d ]; then
    printf '%s\ntun\n' "$modulo" > /etc/modules-load.d/praxis.conf
    echo "Módulos ${modulo} e tun carregados no boot (/etc/modules-load.d/praxis.conf)."
  fi
elif [ -z "$modulo" ]; then
  aviso "o processador não expõe virtualização (vmx/svm): ligue-a na BIOS ou, se este servidor é uma VM, habilite a virtualização aninhada. Sem isso os produtos Windows não funcionam; os produtos Linux funcionam."
else
  aviso "/dev/kvm não apareceu mesmo com o módulo ${modulo}: confira a virtualização na BIOS. Sem isso os produtos Windows não funcionam; os produtos Linux funcionam."
fi
[ -e /dev/net/tun ] || aviso "/dev/net/tun ausente: as VMs Windows não terão rede."

passo "Pastas em ${BASE}"
install -d -m 0755 "$BASE"
install -d -m 0700 "$BASE/data"
if [ -n "$OPERADOR" ]; then
  install -d -m 0755 -o "$OPERADOR" -g "$(id -gn "$OPERADOR")" "$BASE/imagens" "$BASE/instancias"
else
  install -d -m 0755 "$BASE/imagens" "$BASE/instancias"
fi
echo "data/        dados do controlador (banco, cofre, execuções); só root lê"
echo "imagens/     imagens prontas de VM Windows"
echo "instancias/  VMs abertas para preparar imagens novas"

livre=$(df -BG --output=avail "$BASE" | tail -n 1 | tr -dc '0-9')
[ "${livre:-0}" -ge 100 ] || aviso "só ${livre:-?} GB livres em ${BASE}: cada imagem Windows ocupa de 15 a 45 GB e cada instância aberta, o que for gravado nela."
mem=$(awk '/^MemTotal:/ {printf "%d", $2/1048576}' /proc/meminfo)
[ "${mem:-0}" -ge 15 ] || aviso "${mem:-?} GB de memória: cada VM Windows usa a memória do template (4 a 6 GB) e cada etapa em container, até 4 GB."

passo "Resumo"
echo "Docker: $(docker --version | sed 's/,.*//')"
echo "KVM:    ${KVM}"
echo "Pastas: ${BASE}/data, ${BASE}/imagens, ${BASE}/instancias"
if [ ${#AVISOS[@]} -gt 0 ]; then
  echo
  echo "Avisos (${#AVISOS[@]}):"
  for a in "${AVISOS[@]}"; do echo " - $a"; done
fi
echo
echo "Próximo passo, na pasta do projeto, com o usuário operador (sem sudo):"
echo "  ./scripts/start.sh --url http://NOME-OU-IP-DO-SERVIDOR:8095"
