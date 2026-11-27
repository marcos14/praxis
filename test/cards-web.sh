#!/usr/bin/env bash
# Importação de cards do Azure DevOps no painel (decisão 32) num navegador de verdade: sobe um
# Azure DevOps de mentira em HTTPS (test/cards-azure.cjs, certificado criado na hora), um
# controlador de teste em Docker numa pasta de dados nova que confia só nesse certificado, e
# cadastra o produto "Loja" no provedor Azure com o token no cofre. test/cards-web.cjs
# (Playwright, Chromium da imagem do runner) lista os cards pelo endereço de um quadro com
# filtro de campo, importa os escolhidos em espera, confere que um card importado não entra de
# novo, que a demanda mostra a origem e que um endereço de outra organização é recusado. Não há
# agente cadastrado: nenhuma etapa roda, nenhuma conta é consumida e nada vai ao Azure de verdade.
#
#   docker build -f deploy/controller.Dockerfile -t praxis-controller:local .
#   ./test/cards-web.sh [porta]            (padrão: 18099)
#
# Requer docker, curl e jq. PRAXIS_QA_DIR troca a pasta onde o teste grava (padrão: data/ do
# projeto; precisa ser um caminho que o daemon Docker enxerga); PRAXIS_QA_IMAGE troca a imagem
# do controlador; PRAXIS_QA_SCREENS, uma pasta do host, guarda as capturas de tela.
set -euo pipefail

PORTA=${1:-18099}
IMAGEM=${PRAXIS_QA_IMAGE:-praxis-controller:local}
RAIZ=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
for c in docker curl jq; do command -v "$c" >/dev/null 2>&1 || { echo "falta o comando $c" >&2; exit 1; }; done
SUFIXO=$(head -c 5 /dev/urandom | od -An -tx1 | tr -d ' \n')
TESTE="${PRAXIS_QA_DIR:-$RAIZ/data}/qa-cards-$SUFIXO"
NOME="praxis-qa-$SUFIXO"
BASE="http://127.0.0.1:$PORTA"
AZURE="https://azure.qa.test:8443/acme"
PAT="qa-azure-pat-$SUFIXO"
falha() { echo "FALHOU: $*" >&2; exit 1; }
limpa() {
  docker rm -f "$NOME" "$NOME-azure" >/dev/null 2>&1 || true
  docker network rm "$NOME" >/dev/null 2>&1 || true
  # O controlador grava como root dentro do container.
  rm -rf "$TESTE" 2>/dev/null || docker run --rm -v "$(dirname "$TESTE"):/p" alpine rm -rf "/p/$(basename "$TESTE")" || true
}
trap limpa EXIT

# Repositório sintético e certificado do Azure de mentira, criados por root como o controlador.
mkdir -p "$TESTE"
docker run --rm --entrypoint sh --mount "type=bind,source=$TESTE,target=/data" "$IMAGEM" -c \
  'set -e; g="git -c user.name=QA -c user.email=qa@localhost"
   mkdir -p /data/src/loja && cd /data/src/loja && echo "Loja" > README.md && git init -q --initial-branch=main && git add -A && $g commit -q -m inicial && git clone -q --bare /data/src/loja /data/loja.git'
docker run --rm --user 0 --entrypoint sh --mount "type=bind,source=$TESTE,target=/data" praxis-runner:local -c \
  'mkdir -p /data/tls && openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj "/CN=azure.qa.test" -addext "subjectAltName=DNS:azure.qa.test" -keyout /data/tls/key.pem -out /data/tls/cert.pem 2>/dev/null && chmod 644 /data/tls/*.pem'

docker network create "$NOME" >/dev/null
docker run -d --name "$NOME-azure" --label praxis.qa=true --network "$NOME" --network-alias azure.qa.test --user 0 --entrypoint node \
  -e "AZURE_PAT=$PAT" -e TLS_KEY=/tls/key.pem -e TLS_CERT=/tls/cert.pem \
  -v "$TESTE/tls:/tls:ro" -v "$RAIZ/test:/qa-test:ro" praxis-runner:local /qa-test/cards-azure.cjs >/dev/null
# SSL_CERT_FILE: o controlador de teste confia só no certificado do Azure de mentira.
docker run -d --name "$NOME" --label praxis.qa=true --network "$NOME" -p "127.0.0.1:$PORTA:8095" \
  --mount "type=bind,source=$TESTE,target=/data" \
  --mount type=bind,source=/var/run/docker.sock,target=/var/run/docker.sock \
  -e "PRAXIS_HOST_DATA_DIR=$TESTE" -e "PRAXIS_PUBLIC_URL=$BASE" -e SSL_CERT_FILE=/data/tls/cert.pem "$IMAGEM" >/dev/null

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

LOJA=$(api POST /products '{"name":"Loja","slug":"loja","repo_url":"/data/loja.git","base_branch":"main","target_branch":"main","provider":"azure","repository":"Loja/api","forge_url":"'"$AZURE"'","enabled":true,"credential":"'"$PAT"'","checks":[{"name":"Unit","kind":"unit","command":"node --test","timeout_seconds":60}],"test_patterns":["**/*.test.*"],"runner_image":"praxis-runner:test"}' | jq -r .id)
[ -n "$LOJA" ] && [ "$LOJA" != null ] || falha "produto não foi criado"
# Um produto de outro provedor não oferece a importação.
api POST /products '{"name":"Site","repo_url":"/data/loja.git","base_branch":"main","target_branch":"main","provider":"github","repository":"synthetic/site","forge_url":"https://example.invalid","enabled":true,"credential":"x-site","checks":[{"name":"Unit","kind":"unit","command":"node --test","timeout_seconds":60}],"test_patterns":["**/*.test.*"],"runner_image":"praxis-runner:test"}' >/dev/null

telas=()
[ -z "${PRAXIS_QA_SCREENS:-}" ] || { mkdir -p "$PRAXIS_QA_SCREENS"; telas=(-v "$PRAXIS_QA_SCREENS:/telas" -e TELAS=/telas); }
# A chave vai pelo ambiente, nunca pela linha de comando.
PRAXIS_QA_TOKEN=$CHAVE docker run --rm --network host --user 0 --entrypoint node -e "TEST_URL=$BASE" -e PRAXIS_QA_TOKEN \
  -e "AZURE=$AZURE" -e "LOJA=$LOJA" "${telas[@]}" \
  -v "$RAIZ/test:/qa-test:ro" praxis-runner:local /qa-test/cards-web.cjs
# O token do produto não aparece em nenhuma resposta nem no registro do controlador.
! api GET /products | grep -q "$PAT" || falha "o token do produto saiu na lista de produtos"
! docker logs "$NOME" 2>&1 | grep -q "$PAT" || falha "o token do produto saiu no registro do controlador"
docker logs "$NOME-azure" 2>&1 | grep -q "WIQL SELECT \[System.Id\] FROM WorkItems WHERE \[System.TeamProject\] = @project AND (\[System.AreaPath\] UNDER 'Loja\\\\N3') AND \[System.WorkItemType\] IN ('Product Backlog Item', 'Bug') AND \[System.State\] IN ('New')" || falha "a consulta do quadro não chegou ao Azure como esperado: $(docker logs "$NOME-azure" 2>&1 | grep WIQL)"
echo "OK: cards listados e importados pelo painel"
