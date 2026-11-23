#!/usr/bin/env bash
# Teste do controlador em Docker num host Linux (equivalente a test/controller.ps1): sobe um
# controlador de teste numa pasta de dados nova, cadastra um produto sintético e três agentes
# com o harness falso, cria uma correção e espera as quatro etapas aprovadas e o bloqueio
# esperado na publicação (sem credencial Git/PR). Não consome conta nem abre PR.
#
#   docker build -f deploy/controller.Dockerfile -t praxis-controller:local .
#   docker build -f test/runner.Dockerfile -t praxis-runner:test .
#   ./test/controller.sh [porta]            (padrão: 18096)
#
# Requer docker, curl e jq. PRAXIS_QA_DIR troca a pasta onde o teste grava (padrão:
# data/ do projeto); ela precisa ser um caminho que o daemon Docker enxerga.
set -euo pipefail

PORTA=${1:-18096}
RAIZ=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
for c in docker curl jq; do command -v "$c" >/dev/null 2>&1 || { echo "falta o comando $c" >&2; exit 1; }; done
SUFIXO=$(head -c 5 /dev/urandom | od -An -tx1 | tr -d ' \n')
TESTE="${PRAXIS_QA_DIR:-$RAIZ/data}/qa-controller-$SUFIXO"
NOME="praxis-qa-$SUFIXO"
BASE="http://localhost:$PORTA"
falha() { echo "FALHOU: $*" >&2; exit 1; }
limpa() {
  docker rm -f "$NOME" >/dev/null 2>&1 || true
  # O controlador grava como root dentro do container.
  rm -rf "$TESTE" 2>/dev/null || docker run --rm -v "$(dirname "$TESTE"):/p" alpine rm -rf "/p/$(basename "$TESTE")" || true
}
trap limpa EXIT

# O repositório sintético é criado pelo root da imagem do controlador, o mesmo usuário que vai lê-lo.
mkdir -p "$TESTE"
docker run --rm --entrypoint sh --mount "type=bind,source=$TESTE,target=/data" praxis-controller:local -c \
  'mkdir /data/source && cd /data/source && echo "Synthetic test product" > README.md && git init -q --initial-branch=main && git add README.md && git -c user.name=QA -c user.email=qa@localhost commit -q -m initial && git clone -q --bare /data/source /data/remote.git'

docker run -d --name "$NOME" --label praxis.qa=true -p "127.0.0.1:$PORTA:8095" \
  --mount "type=bind,source=$TESTE,target=/data" \
  --mount type=bind,source=/var/run/docker.sock,target=/var/run/docker.sock \
  -e "PRAXIS_HOST_DATA_DIR=$TESTE" -e "PRAXIS_PUBLIC_URL=$BASE" praxis-controller:local >/dev/null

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

PRODUTO=$(api POST /products '{"name":"Docker controller QA","repo_url":"/data/remote.git","base_branch":"main","target_branch":"main","provider":"github","repository":"synthetic/repo","forge_url":"https://example.invalid","runner_image":"praxis-runner:test","enabled":true,"checks":[{"name":"Unit + credential isolation","kind":"unit","command":"test ! -e /auth/credential.json && node --test","timeout_seconds":60}],"test_patterns":["**/*.test.*"],"stage_harness":{"analysis":"claude","development":"claude","testing":"codex","review":"claude"}}' | jq -r .id)
[ -n "$PRODUTO" ] && [ "$PRODUTO" != null ] || falha "produto não foi criado"
api POST /agents '{"name":"Synthetic developer","harness":"claude","auth_mode":"claude_oauth","roles":["analysis","development"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null
api POST /agents '{"name":"Synthetic tester","harness":"codex","auth_mode":"api_key","roles":["testing"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null
api POST /agents '{"name":"Synthetic reviewer","harness":"claude","auth_mode":"claude_oauth","roles":["review"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null
DEMANDA=$(api POST /demands "{\"product_id\":\"$PRODUTO\",\"kind\":\"bug\",\"title\":\"Addition\",\"description\":\"Provide an addition function\",\"acceptance\":\"Positive, negative and zero cases pass\"}" | jq -r .id)
[ -n "$DEMANDA" ] && [ "$DEMANDA" != null ] || falha "demanda não foi criada"

DETALHE=
for _ in $(seq 1 90); do
  sleep 2
  DETALHE=$(api GET "/demands/$DEMANDA")
  [ "$(echo "$DETALHE" | jq -r .demand.status)" != failed ] || break
done
campo() { echo "$DETALHE" | jq -r ".demand.$1 // \"\""; }
if [ "$(campo stage)" != publish ] || [ "$(campo status)" != failed ]; then
  falha "o fluxo não chegou ao bloqueio esperado na publicação: $(campo stage) / $(campo status) / $(campo error)"
fi
[ -n "$(campo tested_sha)" ] && [ "$(campo candidate_sha)" = "$(campo tested_sha)" ] && [ "$(campo tested_sha)" = "$(campo reviewed_sha)" ] \
  || falha "o candidato não foi testado e revisado no mesmo commit"
[ -z "$(campo pr_url)" ] || falha "o teste não pode abrir PR externo"
aprovadas=$(echo "$DETALHE" | jq '[.runs[] | select(.status == "passed")] | length')
[ "$aprovadas" = 4 ] || falha "esperava quatro etapas aprovadas; vieram $aprovadas"
dono=$(docker exec "$NOME" sh -c 'find /data/runs -maxdepth 3 -name workspace 2>/dev/null | head -n 1 | xargs -r stat -c %u:%g')
echo "PASSOU: controlador em Docker num host Linux, fila, containers de CLI isolados, gates e revisão no mesmo commit."
echo "Dono da cópia de trabalho das etapas: ${dono:-(já descartada)}. A publicação foi bloqueada de propósito pela falta de credencial Git/PR."
