#!/usr/bin/env bash
# Fontes de consulta no painel (decisão 31, fase 2) num navegador de verdade: sobe um
# controlador de teste em Docker numa pasta de dados nova, cadastra um produto com três fontes
# (uma "sempre" e duas "quando pedida"), um produto só referência que não é fonte dele e três
# agentes com o harness falso, e roda test/fontes-web.cjs (Playwright, Chromium da imagem do
# runner): autocompletar do @ por teclado e mouse, prévia, menção recusada, edição no Backlog e
# inclusão de fonte na página da demanda e no card. Não consome conta nem abre PR.
#
#   docker build -f deploy/controller.Dockerfile -t praxis-controller:local .
#   docker build -f test/runner.Dockerfile -t praxis-runner:test .
#   ./test/fontes-web.sh [porta]            (padrão: 18097)
#
# Requer docker, curl e jq. PRAXIS_QA_DIR troca a pasta onde o teste grava (padrão: data/ do
# projeto; precisa ser um caminho que o daemon Docker enxerga); PRAXIS_QA_IMAGE troca a imagem
# do controlador; PRAXIS_QA_SCREENS, uma pasta do host, guarda as capturas de tela.
set -euo pipefail

PORTA=${1:-18097}
IMAGEM=${PRAXIS_QA_IMAGE:-praxis-controller:local}
RAIZ=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
for c in docker curl jq; do command -v "$c" >/dev/null 2>&1 || { echo "falta o comando $c" >&2; exit 1; }; done
SUFIXO=$(head -c 5 /dev/urandom | od -An -tx1 | tr -d ' \n')
TESTE="${PRAXIS_QA_DIR:-$RAIZ/data}/qa-fontes-$SUFIXO"
NOME="praxis-qa-$SUFIXO"
BASE="http://127.0.0.1:$PORTA"
falha() { echo "FALHOU: $*" >&2; exit 1; }
limpa() {
  docker rm -f "$NOME" >/dev/null 2>&1 || true
  # O controlador grava como root dentro do container.
  rm -rf "$TESTE" 2>/dev/null || docker run --rm -v "$(dirname "$TESTE"):/p" alpine rm -rf "/p/$(basename "$TESTE")" || true
}
trap limpa EXIT

# Repositórios sintéticos, criados pelo root da imagem do controlador, o mesmo usuário que vai lê-los.
mkdir -p "$TESTE"
docker run --rm --entrypoint sh --mount "type=bind,source=$TESTE,target=/data" "$IMAGEM" -c \
  'set -e; g="git -c user.name=QA -c user.email=qa@localhost"
   for r in web erp api chat outro; do
     mkdir -p /data/src/$r && cd /data/src/$r && echo "Repositorio $r" > README.md && git init -q --initial-branch=main && git add -A && $g commit -q -m inicial && git clone -q --bare /data/src/$r /data/$r.git
   done'

docker run -d --name "$NOME" --label praxis.qa=true -p "127.0.0.1:$PORTA:8095" \
  --mount "type=bind,source=$TESTE,target=/data" \
  --mount type=bind,source=/var/run/docker.sock,target=/var/run/docker.sock \
  -e "PRAXIS_HOST_DATA_DIR=$TESTE" -e "PRAXIS_PUBLIC_URL=$BASE" "$IMAGEM" >/dev/null

api() { # método, rota, corpo
  local args=(-s -S -X "$1" -H "Authorization: Bearer $CHAVE" -H 'Content-Type: application/json')
  [ -z "${3:-}" ] || args+=(-d "$3")
  curl "${args[@]}" "$BASE/api/v1$2"
}
ok=0
for _ in $(seq 1 60); do
  if curl -s -f "$BASE/healthz" >/dev/null 2>&1; then ok=1; break; fi
  sleep 0.5
done
[ "$ok" = 1 ] || falha "o controlador de teste não respondeu em $BASE"
CHAVE=$(docker exec "$NOME" cat /data/bootstrap-token.txt | tr -d '\r\n')

referencia() { # nome, slug
  local id
  id=$(api POST /products '{"name":"'"$1"'","slug":"'"$2"'","reference_only":true,"repo_url":"/data/'"$2"'.git","base_branch":"main","target_branch":"main","provider":"github","repository":"synthetic/'"$2"'","enabled":true}' | jq -r .id)
  [ -n "$id" ] && [ "$id" != null ] || falha "produto $2 não foi criado"
  echo "$id"
}
ERP=$(referencia "ERP Desktop" erp)
API=$(referencia "Backend de API" api)
CHAT=$(referencia "Chat de atendimento" chat)
referencia "Outro sistema" outro >/dev/null
fontes='[{"product_id":"'"$ERP"'","purpose":"Regras de impostos","mode":"always"},{"product_id":"'"$API"'","purpose":"Contratos da API","mode":"on_demand"},{"product_id":"'"$CHAT"'","purpose":"Mensagens do chat","mode":"on_demand"}]'
PRODUTO=$(api POST /products '{"name":"ERP Web","slug":"erp-web","repo_url":"/data/web.git","base_branch":"main","target_branch":"main","provider":"github","repository":"synthetic/web","forge_url":"https://example.invalid","runner_image":"praxis-runner:test","enabled":true,"checks":[{"name":"Unit","kind":"unit","command":"node --test","timeout_seconds":60}],"test_patterns":["**/*.test.*"],"stage_harness":{"analysis":"claude","development":"claude","testing":"codex","review":"claude"},"sources":'"$fontes"'}' | jq -r .id)
[ -n "$PRODUTO" ] && [ "$PRODUTO" != null ] || falha "produto não foi criado"
api POST /agents '{"name":"Synthetic developer","harness":"claude","auth_mode":"claude_oauth","roles":["analysis","development"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null
api POST /agents '{"name":"Synthetic tester","harness":"codex","auth_mode":"api_key","roles":["testing"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null
api POST /agents '{"name":"Synthetic reviewer","harness":"claude","auth_mode":"claude_oauth","roles":["review"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null

telas=()
[ -z "${PRAXIS_QA_SCREENS:-}" ] || { mkdir -p "$PRAXIS_QA_SCREENS"; telas=(-v "$PRAXIS_QA_SCREENS:/telas" -e TELAS=/telas); }
# A chave vai pelo ambiente, nunca pela linha de comando.
PRAXIS_QA_TOKEN=$CHAVE docker run --rm --network host --user 0 --entrypoint node -e "TEST_URL=$BASE" -e PRAXIS_QA_TOKEN "${telas[@]}" \
  -v "$RAIZ/test:/qa-test:ro" praxis-runner:local /qa-test/fontes-web.cjs
