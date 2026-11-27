#!/usr/bin/env bash
# Direção humana de uma demanda no painel (decisão 33), num navegador de verdade: sobe um
# controlador de teste em Docker numa pasta de dados nova, cadastra o produto "Loja" e três
# agentes com o harness falso, e deixa três correções prontas para test/rota-web.cjs:
#   A, em espera no Backlog: movida para Concluída pelo card (encerra sem nada a publicar);
#   B, que percorre o fluxo inteiro e para na publicação (o provedor de PR não existe): orientada
#      e retomada pela página da demanda, depois movida para Concluída, que publica a branch
#      hotfix/T_<ID> sem PR;
#   C, em espera no Backlog: movida para Testes com o cenário; sem desenvolvimento o teste do
#      harness falso não acha a soma, e a demanda para em Testes à espera de um humano, sem
#      voltar sozinha ao desenvolvimento.
# Não consome conta nem abre PR.
#
#   docker build -f deploy/controller.Dockerfile -t praxis-controller:local .
#   docker build -f test/runner.Dockerfile -t praxis-runner:test .
#   ./test/rota-web.sh [porta]            (padrão: 18100)
#
# Requer docker, curl e jq. PRAXIS_QA_DIR troca a pasta onde o teste grava (padrão: data/ do
# projeto; precisa ser um caminho que o daemon Docker enxerga); PRAXIS_QA_IMAGE troca a imagem
# do controlador; PRAXIS_QA_SCREENS, uma pasta do host, guarda as capturas de tela.
set -euo pipefail

PORTA=${1:-18100}
IMAGEM=${PRAXIS_QA_IMAGE:-praxis-controller:local}
RAIZ=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
for c in docker curl jq; do command -v "$c" >/dev/null 2>&1 || { echo "falta o comando $c" >&2; exit 1; }; done
SUFIXO=$(head -c 5 /dev/urandom | od -An -tx1 | tr -d ' \n')
TESTE="${PRAXIS_QA_DIR:-$RAIZ/data}/qa-rota-$SUFIXO"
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
   for r in loja; do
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
LOJA=$(api POST /products '{"name":"Loja","slug":"loja","repo_url":"/data/loja.git","base_branch":"main","target_branch":"main","provider":"github","repository":"synthetic/loja","forge_url":"https://example.invalid","credential":"fake-local-git-token","enabled":true,'"$verificacoes"'}' | jq -r .id)
[ -n "$LOJA" ] && [ "$LOJA" != null ] || falha "produto não foi criado"
api POST /agents '{"name":"Synthetic developer","harness":"claude","auth_mode":"claude_oauth","roles":["analysis","development"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null
api POST /agents '{"name":"Synthetic tester","harness":"codex","auth_mode":"api_key","roles":["testing"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null
api POST /agents '{"name":"Synthetic reviewer","harness":"claude","auth_mode":"claude_oauth","roles":["review"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null

demanda() { # ID interno, título, em espera
  api POST /demands '{"product_id":"'"$LOJA"'","kind":"bug","ref":"'"$1"'","title":"'"$2"'","description":"Somar dois números.","acceptance":"A soma de 2 e 3 é 5","paused":'"$3"'}' | jq -r .id
}
A=$(demanda A-1 "Encerrar sem PR" true)
B=$(demanda B-2 "Soma no carrinho" false)
C=$(demanda C-3 "Testar só um cenário" true)
for _ in $(seq 1 120); do
  sleep 2
  read -r s e < <(api GET "/demands/$B" | jq -r '[.demand.status, .demand.stage] | join(" ")')
  [ "$s" = failed ] && break
done
[ "$s" = failed ] && [ "$e" = publish ] || falha "a demanda B não parou na publicação: $s $e $(api GET "/demands/$B" | jq -r .demand.error)"

telas=()
[ -z "${PRAXIS_QA_SCREENS:-}" ] || { mkdir -p "$PRAXIS_QA_SCREENS"; telas=(-v "$PRAXIS_QA_SCREENS:/telas" -e TELAS=/telas); }
# A chave vai pelo ambiente, nunca pela linha de comando.
PRAXIS_QA_TOKEN=$CHAVE docker run --rm --network host --user 0 --entrypoint node -e "TEST_URL=$BASE" -e PRAXIS_QA_TOKEN \
  -e "A=$A" -e "B=$B" -e "C=$C" "${telas[@]}" \
  -v "$RAIZ/test:/qa-test:ro" praxis-runner:local /qa-test/rota-web.cjs

# A branch publicada sem PR, no repositório do produto, no commit da demanda.
commit=$(api GET "/demands/$B" | jq -r .demand.candidate_sha)
remoto=$(docker exec "$NOME" git --git-dir=/data/loja.git rev-parse refs/heads/hotfix/T_B-2)
[ "$commit" = "$remoto" ] || falha "branch hotfix/T_B-2 não publicada no commit da demanda ($remoto, esperado $commit)"
echo "PASS: branch hotfix/T_B-2 publicada sem PR no commit $commit."
