#!/usr/bin/env bash
# Demandas ligadas no painel (decisão 31, fase 5) num navegador de verdade: sobe um controlador
# de teste em Docker numa pasta de dados nova, cadastra o produto "Chat" com duas fontes, a
# "API de Webhooks" (recebe demandas, quando pedida) e as "Regras Fiscais" (só referência), e
# três agentes com o harness falso. Três correções cuja análise declara mudança em outro
# produto ([ligada:<slug>] no pedido, que o harness falso entende) param à espera de um humano,
# e test/ligadas-web.cjs (Playwright, Chromium da imagem do runner) decide: cria a demanda
# ligada pelo card do quadro escolhendo o tipo, segue sem ela pela página da demanda (texto
# obrigatório; produto só referência só oferece seguir) e pelo card; confere a ligação nas duas
# demandas e a espera pelo PR da ligada no quadro. Sem provedor de PR, a ligada para na
# publicação (falta de credencial), e a origem continua esperando. Não consome conta nem abre PR.
#
#   docker build -f deploy/controller.Dockerfile -t praxis-controller:local .
#   docker build -f test/runner.Dockerfile -t praxis-runner:test .
#   ./test/ligadas-web.sh [porta]            (padrão: 18098)
#
# Requer docker, curl e jq. PRAXIS_QA_DIR troca a pasta onde o teste grava (padrão: data/ do
# projeto; precisa ser um caminho que o daemon Docker enxerga); PRAXIS_QA_IMAGE troca a imagem
# do controlador; PRAXIS_QA_SCREENS, uma pasta do host, guarda as capturas de tela.
set -euo pipefail

PORTA=${1:-18098}
IMAGEM=${PRAXIS_QA_IMAGE:-praxis-controller:local}
RAIZ=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
for c in docker curl jq; do command -v "$c" >/dev/null 2>&1 || { echo "falta o comando $c" >&2; exit 1; }; done
SUFIXO=$(head -c 5 /dev/urandom | od -An -tx1 | tr -d ' \n')
TESTE="${PRAXIS_QA_DIR:-$RAIZ/data}/qa-ligadas-$SUFIXO"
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
   for r in chat api regras; do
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

verificacoes='"checks":[{"name":"Unit","kind":"unit","command":"node --test","timeout_seconds":60}],"test_patterns":["**/*.test.*"],"runner_image":"praxis-runner:test","stage_harness":{"analysis":"claude","development":"claude","testing":"codex","review":"claude"}'
API=$(api POST /products '{"name":"API de Webhooks","slug":"api","repo_url":"/data/api.git","base_branch":"main","target_branch":"main","provider":"github","repository":"synthetic/api","forge_url":"https://example.invalid","enabled":true,'"$verificacoes"'}' | jq -r .id)
REGRAS=$(api POST /products '{"name":"Regras Fiscais","slug":"regras","reference_only":true,"repo_url":"/data/regras.git","base_branch":"main","target_branch":"main","provider":"github","repository":"synthetic/regras","enabled":true}' | jq -r .id)
for id in "$API" "$REGRAS"; do [ -n "$id" ] && [ "$id" != null ] || falha "produto fonte não foi criado"; done
fontes='[{"product_id":"'"$API"'","purpose":"API que o chat consome","mode":"on_demand"},{"product_id":"'"$REGRAS"'","purpose":"Regras de impostos","mode":"always"}]'
CHAT=$(api POST /products '{"name":"Chat","slug":"chat","repo_url":"/data/chat.git","base_branch":"main","target_branch":"main","provider":"github","repository":"synthetic/chat","forge_url":"https://example.invalid","enabled":true,'"$verificacoes"',"sources":'"$fontes"'}' | jq -r .id)
[ -n "$CHAT" ] && [ "$CHAT" != null ] || falha "produto não foi criado"
api POST /agents '{"name":"Synthetic developer","harness":"claude","auth_mode":"claude_oauth","roles":["analysis","development"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null
api POST /agents '{"name":"Synthetic tester","harness":"codex","auth_mode":"api_key","roles":["testing"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null
api POST /agents '{"name":"Synthetic reviewer","harness":"claude","auth_mode":"claude_oauth","roles":["review"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null

demanda() { # título, descrição; o ID interno é único no produto (a chamada roda num subshell)
  api POST /demands '{"product_id":"'"$CHAT"'","kind":"bug","ref":"L-'"$RANDOM$RANDOM"'","title":"'"$1"'","description":"'"$2"'","acceptance":"O chat mostra a informação"}' | jq -r .id
}
CRIAR=$(demanda "Status do pedido no chat" "O chat mostra o status do pedido. [ligada:api]")
REFERENCIA=$(demanda "Imposto no chat" "O chat mostra o imposto do pedido. [ligada:regras]")
SEGUIR=$(demanda "Rastreio no chat" "O chat mostra o rastreio do pedido. [ligada:api]")
for _ in $(seq 1 90); do
  sleep 2
  n=0
  for id in "$CRIAR" "$REFERENCIA" "$SEGUIR"; do
    s=$(api GET "/demands/$id" | jq -r .demand.status)
    [ "$s" != failed ] || falha "a demanda $id falhou: $(api GET "/demands/$id" | jq -r .demand.error)"
    [ "$s" != link_pending ] || n=$((n+1))
  done
  [ "$n" != 3 ] || break
done
[ "$n" = 3 ] || falha "as três análises não pararam à espera da decisão sobre a demanda ligada"

telas=()
[ -z "${PRAXIS_QA_SCREENS:-}" ] || { mkdir -p "$PRAXIS_QA_SCREENS"; telas=(-v "$PRAXIS_QA_SCREENS:/telas" -e TELAS=/telas); }
# A chave vai pelo ambiente, nunca pela linha de comando.
PRAXIS_QA_TOKEN=$CHAVE docker run --rm --network host --user 0 --entrypoint node -e "TEST_URL=$BASE" -e PRAXIS_QA_TOKEN \
  -e "CRIAR=$CRIAR" -e "REFERENCIA=$REFERENCIA" -e "SEGUIR=$SEGUIR" "${telas[@]}" \
  -v "$RAIZ/test:/qa-test:ro" praxis-runner:local /qa-test/ligadas-web.cjs
