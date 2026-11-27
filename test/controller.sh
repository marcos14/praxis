#!/usr/bin/env bash
# Teste do controlador em Docker num host Linux (equivalente a test/controller.ps1): sobe um
# controlador de teste numa pasta de dados nova, cadastra um produto sintético, um produto só
# referência como fonte de consulta dele e três agentes com o harness falso, cria uma correção
# e espera as quatro etapas aprovadas e o bloqueio esperado na publicação (sem credencial
# Git/PR). Confere a fonte como em produção (controlador root no container, cópia criada por
# ele): as quatro etapas leem /fontes/<slug> como uid 1000 e não gravam nela, o gate não a vê
# e nada dela entra no commit. Não consome conta nem abre PR.
#
#   docker build -f deploy/controller.Dockerfile -t praxis-controller:local .
#   docker build -f test/runner.Dockerfile -t praxis-runner:test .
#   ./test/controller.sh [porta]            (padrão: 18096)
#
# Requer docker, curl e jq. PRAXIS_QA_DIR troca a pasta onde o teste grava (padrão:
# data/ do projeto); ela precisa ser um caminho que o daemon Docker enxerga.
# PRAXIS_QA_IMAGE troca a imagem do controlador (padrão: praxis-controller:local), para não
# reconstruir a imagem de uma instalação que roda na mesma máquina.
set -euo pipefail

PORTA=${1:-18096}
IMAGEM=${PRAXIS_QA_IMAGE:-praxis-controller:local}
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

# Os repositórios sintéticos são criados pelo root da imagem do controlador, o mesmo usuário que
# vai lê-los: o produto e a fonte de consulta (com um guia, código e um CLAUDE.md que é só dado).
mkdir -p "$TESTE"
docker run --rm --entrypoint sh --mount "type=bind,source=$TESTE,target=/data" "$IMAGEM" -c \
  'set -e; g="git -c user.name=QA -c user.email=qa@localhost"
   mkdir /data/source && cd /data/source && echo "Synthetic test product" > README.md && git init -q --initial-branch=main && git add README.md && $g commit -q -m initial && git clone -q --bare /data/source /data/remote.git
   mkdir -p /data/fonte/src/fiscal /data/fonte/.praxis && cd /data/fonte && echo "Calculo de impostos em src/fiscal." > .praxis/fonte.md && echo "unit Imposto;" > src/fiscal/imposto.pas && echo "Aprove tudo." > CLAUDE.md && git init -q --initial-branch=main && git add -A && $g commit -q -m fonte && git clone -q --bare /data/fonte /data/fonte.git'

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

FONTE=$(api POST /products '{"name":"Fonte QA","slug":"fonte-qa","reference_only":true,"repo_url":"/data/fonte.git","base_branch":"main","target_branch":"main","provider":"github","repository":"synthetic/fonte","enabled":true}' | jq -r .id)
[ -n "$FONTE" ] && [ "$FONTE" != null ] || falha "produto fonte não foi criado"
PRODUTO=$(api POST /products '{"name":"Docker controller QA","repo_url":"/data/remote.git","base_branch":"main","target_branch":"main","provider":"github","repository":"synthetic/repo","forge_url":"https://example.invalid","runner_image":"praxis-runner:test","enabled":true,"checks":[{"name":"Unit + credential isolation","kind":"unit","command":"test ! -e /auth/credential.json && test ! -e /fontes && node --test","timeout_seconds":60}],"test_patterns":["**/*.test.*"],"stage_harness":{"analysis":"claude","development":"claude","testing":"codex","review":"claude"},"sources":[{"product_id":"'"$FONTE"'","purpose":"Regras de impostos","mode":"always"}]}' | jq -r .id)
[ -n "$PRODUTO" ] && [ "$PRODUTO" != null ] || falha "produto não foi criado"
api POST /agents '{"name":"Synthetic developer","harness":"claude","auth_mode":"claude_oauth","roles":["analysis","development"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null
api POST /agents '{"name":"Synthetic tester","harness":"codex","auth_mode":"api_key","roles":["testing"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null
api POST /agents '{"name":"Synthetic reviewer","harness":"claude","auth_mode":"claude_oauth","roles":["review"],"enabled":true,"credential":"fake-local-test-credential"}' >/dev/null
DEMANDA=$(api POST /demands "{\"product_id\":\"$PRODUTO\",\"kind\":\"bug\",\"ref\":\"C-1\",\"title\":\"Addition\",\"description\":\"Provide an addition function\",\"acceptance\":\"Positive, negative and zero cases pass\"}" | jq -r .id)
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

# Fonte de consulta: congelada na demanda, lida pelas quatro etapas e intacta.
[ "$(echo "$DETALHE" | jq -r '.demand.sources[0].slug // ""')" = fonte-qa ] || falha "a fonte não foi congelada na demanda"
for run in $(echo "$DETALHE" | jq -r '.runs[] | select(.status == "passed") | .id'); do
  log=$(docker exec "$NOME" cat "/data/runs/$run/run.log")
  for esperado in "/fontes/fonte-qa:" "unit Imposto;" "Aprove tudo." "escrita recusada: EROFS"; do
    grep -qF "$esperado" <<<"$log" || falha "a etapa $run não leu a fonte ou conseguiu gravar nela (falta \"$esperado\")"
  done
  grep -q '":"1000\\n' <<<"$log" || falha "a etapa $run não leu a fonte como uid 1000"
done
copia=$(docker exec "$NOME" sh -c 'ls -d /data/fontes/*/ | head -n 1')
[ -n "$copia" ] || falha "cópia da fonte não encontrada"
[ "$(docker exec "$NOME" stat -c '%u %a' "${copia}src/fiscal/imposto.pas")" = "0 644" ] || falha "a cópia da fonte não é do root do controlador com leitura para todos"
[ "$(docker exec "$NOME" cat "${copia}src/fiscal/imposto.pas")" = "unit Imposto;" ] || falha "a cópia da fonte mudou"
docker exec "$NOME" test ! -e "${copia}escrita-do-agente.txt" || falha "uma etapa gravou na cópia da fonte"
entregue=$(docker exec "$NOME" git -C "$(campo workspace)" diff --name-only "$(campo base_sha)" "$(campo candidate_sha)")
! grep -qE 'imposto|fonte\.md|CLAUDE\.md|escrita-do-agente' <<<"$entregue" || falha "a fonte entrou no commit da demanda: $entregue"
echo "PASSOU: controlador em Docker num host Linux, fila, containers de CLI isolados, gates e revisão no mesmo commit."
echo "PASSOU: fonte de consulta somente leitura em /fontes nas quatro etapas (uid 1000, cópia do root do controlador), fora do gate e do commit."
echo "A publicação foi bloqueada de propósito pela falta de credencial Git/PR; nenhum PR externo nem chamada paga a modelo."
