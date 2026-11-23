# shellcheck shell=bash
# Funções comuns dos scripts de imagem de VM Windows em Linux (abrir-imagem.sh,
# salvar-imagem.sh, instalar-imagem.sh, empacotar-imagem.sh). É lido por eles com
# "source"; não execute direto.
#
# Pastas:
#   imagens     PRAXIS_VM_IMAGES_DIR do ambiente ou do .env do projeto (a mesma que o
#               controlador usa)
#   instâncias  PRAXIS_VM_INSTANCES_DIR, ou "instancias" ao lado da pasta de imagens
set -euo pipefail

AQUI=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
RAIZ=$(cd "$AQUI/../.." && pwd)
REGRA_NOME='^[a-z0-9][a-z0-9._-]*$'
CONTAINER_VM=${PRAXIS_VM_CONTAINER_IMAGE:-dockurr/windows}

passo() { printf '==> %s\n' "$*"; }
erro() { printf 'ERRO: %s\n' "$*" >&2; exit 1; }

# Valor de uma variável num arquivo NOME=valor; vazio se o arquivo ou a variável não existir.
valor() { # arquivo, nome
  if [ -f "$1" ]; then sed -n "s/^$2=//p" "$1" | tail -n 1 | tr -d '\r'; fi
}

nome_valido() { [[ "$1" =~ $REGRA_NOME ]] || erro "nome inválido '$1': use letras minúsculas, números, '.', '-' ou '_'."; }

exige_docker() {
  command -v docker >/dev/null 2>&1 || erro "Docker não encontrado. Prepare o servidor: sudo ./scripts/preparar-ubuntu.sh"
  docker info >/dev/null 2>&1 || erro "o Docker não respondeu. O serviço está ativo? Seu usuário está no grupo docker?"
}

# Mesma conferência que o controlador faz antes de cada VM.
exige_kvm() {
  local ok
  ok=$(docker run --rm --privileged --pid=host alpine nsenter -t 1 -m -- sh -c \
    'test -e /dev/kvm || modprobe kvm_amd 2>/dev/null || modprobe kvm_intel 2>/dev/null; test -e /dev/kvm && echo ok' 2>/dev/null || true)
  [ "$ok" = ok ] || erro "KVM indisponível no host do Docker: confira a virtualização na BIOS (sudo ./scripts/preparar-ubuntu.sh mostra o diagnóstico)."
}

pastas() {
  IMAGENS=${PRAXIS_VM_IMAGES_DIR:-$(valor "$RAIZ/.env" PRAXIS_VM_IMAGES_DIR)}
  [ -n "$IMAGENS" ] || erro "pasta de imagens não definida: ponha PRAXIS_VM_IMAGES_DIR no .env do projeto (./scripts/start.sh --imagens PASTA)."
  case "$IMAGENS" in /*) ;; *) erro "PRAXIS_VM_IMAGES_DIR precisa ser um caminho absoluto: $IMAGENS" ;; esac
  [ -d "$IMAGENS" ] || erro "a pasta de imagens $IMAGENS não existe."
  INSTANCIAS=${PRAXIS_VM_INSTANCES_DIR:-$(dirname "$IMAGENS")/instancias}
}

# qemu-img da própria imagem do container das VMs. A pasta de imagens entra em /images para
# que um disco de sobreposição (apoiado em /images/<imagem>/storage/data.qcow2) seja lido.
qemu_img() { # montagens extras ("origem:destino[:ro]") antes de "--", depois os argumentos do qemu-img
  local montagens=(-v "$IMAGENS:/images:ro")
  while [ "$1" != -- ]; do montagens+=(-v "$1"); shift; done
  shift
  docker run --rm --entrypoint qemu-img "${montagens[@]}" "$CONTAINER_VM" "$@"
}

estado() { docker inspect -f '{{.State.Status}}' "$1" 2>/dev/null || echo "não criado"; }

# Apaga uma pasta que pode ter arquivos gravados pelo root dos containers.
apaga_pasta() {
  rm -rf "$1" 2>/dev/null || docker run --rm -v "$(dirname "$1"):/p" alpine rm -rf "/p/$(basename "$1")"
  [ ! -e "$1" ] || erro "não foi possível apagar $1."
}

tamanho() { du -sh "$1" 2>/dev/null | cut -f1; }
