#!/usr/bin/env bash
# Sobe o Praxis 2 em Linux com Docker Compose: cria o .env na primeira vez, constrói as
# imagens do controlador e do runner e inicia o controlador. Executar de novo atualiza:
# reconstrói as imagens e recria o container, mantendo os dados.
#
#   ./scripts/start.sh [--url http://servidor:8095] [--porta 8095] [--local]
#                      [--dados /srv/praxis/data] [--imagens /srv/praxis/imagens]
#                      [--dreno [--espera 2h]]
#
#   --url      endereço pelo qual as pessoas abrem o painel (vai nos links dos avisos)
#   --porta    porta do painel (padrão: 8095)
#   --local    escuta só em 127.0.0.1 (padrão: todas as interfaces, HTTP sem TLS)
#   --dados    pasta de dados (padrão: /srv/praxis/data se /srv/praxis existir; senão ./data)
#   --imagens  pasta das imagens de VM Windows (padrão: /srv/praxis/imagens, se existir)
#   --dreno    antes de recriar o container, põe o controlador em dreno: nada novo começa e o
#              script espera as execuções em curso terminarem. Precisa de PRAXIS_TOKEN no
#              ambiente, com uma chave de acesso que tenha a permissão "Limites de execução"
#   --espera   espera máxima do dreno (padrão: 2h; por exemplo 90m ou 4h; no máximo 24h)
#
# As opções de --url a --imagens só valem quando o .env ainda não existe; depois, edite o .env
# e execute de novo.
set -euo pipefail

RAIZ=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$RAIZ"
URL='' PORTA=8095 BIND=0.0.0.0 DADOS='' IMAGENS='' OPCOES=0 DRENO=0 ESPERA=2h
while [ $# -gt 0 ]; do
  case "$1" in
    --url) URL=${2:?informe o endereço}; OPCOES=1; shift 2 ;;
    --porta) PORTA=${2:?informe a porta}; OPCOES=1; shift 2 ;;
    --local) BIND=127.0.0.1; OPCOES=1; shift ;;
    --dados) DADOS=${2:?informe a pasta}; OPCOES=1; shift 2 ;;
    --imagens) IMAGENS=${2:?informe a pasta}; OPCOES=1; shift 2 ;;
    --dreno) DRENO=1; shift ;;
    --espera) ESPERA=${2:?informe a espera, por exemplo 2h}; shift 2 ;;
    -h|--help|--ajuda) sed -n '2,21p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "Opção desconhecida: $1 (use --ajuda)" >&2; exit 2 ;;
  esac
done
passo() { printf '\n==> %s\n' "$*"; }
erro() { printf 'ERRO: %s\n' "$*" >&2; exit 1; }
do_env() { sed -n "s/^$1=//p" .env | tail -n 1 | tr -d '\r'; }

if [ "$DRENO" = 1 ] && [ -z "${PRAXIS_TOKEN:-}" ]; then
  erro "--dreno precisa de PRAXIS_TOKEN no ambiente (uma chave de acesso com a permissão \"Limites de execução\"). Por exemplo: read -rs PRAXIS_TOKEN && export PRAXIS_TOKEN"
fi
command -v docker >/dev/null 2>&1 || erro "Docker não encontrado. Prepare o servidor: sudo ./scripts/preparar-ubuntu.sh"
docker compose version >/dev/null 2>&1 || erro "'docker compose' não encontrado. Prepare o servidor: sudo ./scripts/preparar-ubuntu.sh"
docker info >/dev/null 2>&1 || erro "o Docker não respondeu. O serviço está ativo? Seu usuário está no grupo docker (saia e entre de novo depois do preparo)?"

if [ -f .env ]; then
  [ "$OPCOES" = 0 ] || echo "AVISO: o .env já existe; as opções da linha de comando foram ignoradas." >&2
else
  passo "Criando o .env"
  case "$PORTA" in ''|*[!0-9]*) erro "--porta precisa ser um número." ;; esac
  if [ -z "$DADOS" ]; then
    if [ -d /srv/praxis ]; then DADOS=/srv/praxis/data; else DADOS="$RAIZ/data"; fi
  fi
  if [ -z "$IMAGENS" ] && [ -d /srv/praxis/imagens ]; then IMAGENS=/srv/praxis/imagens; fi
  for p in "$DADOS" "$IMAGENS"; do
    case "$p" in ''|/*) ;; *) erro "use caminho absoluto: $p" ;; esac
  done
  if [ -z "$URL" ]; then
    if [ "$BIND" = 127.0.0.1 ]; then
      URL="http://localhost:${PORTA}"
    else
      ip=$(hostname -I 2>/dev/null | awk '{print $1}')
      URL="http://${ip:-$(hostname)}:${PORTA}"
    fi
  fi
  [ -d "$DADOS" ] || mkdir -p "$DADOS" 2>/dev/null || erro "não foi possível criar ${DADOS}. Prepare o servidor (sudo ./scripts/preparar-ubuntu.sh) ou informe --dados."
  umask 077
  {
    echo "PRAXIS_HOST_DATA_DIR=${DADOS}"
    echo "PRAXIS_BIND=${BIND}"
    echo "PRAXIS_PORT=${PORTA}"
    echo "PRAXIS_PUBLIC_URL=${URL}"
    if [ -n "$IMAGENS" ]; then echo "PRAXIS_VM_IMAGES_DIR=${IMAGENS}"; fi
  } > .env
  cat .env
fi

passo "Construindo as imagens (a primeira vez leva alguns minutos)"
docker compose --profile build build

RECRIAR=''
if [ "$DRENO" = 1 ]; then
  if [ -n "$(docker compose ps --status running -q controller 2>/dev/null)" ]; then
    # The images are built: the running controller drains in its own container (praxis drain) and
    # is recreated right after, with nothing running, or with what the wait left to be recovered.
    passo "Drenando o controlador: nada novo começa; espera máxima de ${ESPERA}"
    docker compose exec -T -e PRAXIS_TOKEN controller praxis drain -espera "$ESPERA" ||
      erro "o dreno não foi concluído; o controlador em execução não foi trocado. Se ele ficou em dreno, cancele com: docker compose exec -T -e PRAXIS_TOKEN controller praxis drain -cancelar. A versão em execução pode ser anterior ao dreno: nesse caso, atualize sem --dreno."
    RECRIAR=--force-recreate
  else
    echo "O controlador não está em execução: nada a drenar."
  fi
fi

passo "Iniciando o controlador"
docker compose up -d $RECRIAR controller

PORTA=$(do_env PRAXIS_PORT); PORTA=${PORTA:-8095}
URL=$(do_env PRAXIS_PUBLIC_URL); URL=${URL:-http://localhost:${PORTA}}
DADOS=$(do_env PRAXIS_HOST_DATA_DIR)
IMAGENS=$(do_env PRAXIS_VM_IMAGES_DIR)
ok=0
for _ in $(seq 1 30); do
  if docker compose exec -T controller wget -q --spider http://localhost:8095/healthz 2>/dev/null; then ok=1; break; fi
  sleep 2
done
if [ "$ok" != 1 ]; then
  docker compose logs --tail 30 controller >&2 || true
  erro "o controlador não respondeu em 60 s. Veja o log acima (docker compose logs controller)."
fi

echo
echo "Praxis 2 em execução."
echo "  Painel:          ${URL}"
echo "  Primeira chave:  sudo cat ${DADOS}/bootstrap-token.txt"
if [ -n "$IMAGENS" ]; then
  echo "  Imagens de VM:   ${IMAGENS}"
else
  echo "  Imagens de VM:   não configuradas (produtos Windows desligados; defina PRAXIS_VM_IMAGES_DIR no .env)"
fi
echo "  Log:             docker compose logs -f controller"
echo "  Parar:           docker compose stop controller"
