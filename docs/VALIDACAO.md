# Validação da primeira versão

Executada em 2026-11-20 no Windows, com Go 1.26.4 e Docker Desktop em modo Linux.
Os dados de teste ficam separados em data/qa-*. A instalação principal em :8095
foi entregue sem produtos, agentes ou demandas sintéticas.

## Verificações realizadas

| Verificação | Resultado |
|---|---|
| go test ./... | Aprovado |
| go vet ./... | Aprovado |
| Sintaxe de web/app.js e deploy/adapter.mjs | Aprovado |
| Build das imagens controller e runner | Aprovado |
| docker compose config e subida do controlador | Aprovado; health HTTP 200 |
| Pipeline nativo com Git e containers reais | Aprovado |
| Controlador Linux, fila/API e volumes do Windows | Aprovado |
| Navegação Playwright em desktop e celular | Aprovado |

O teste de pipeline usa CLIs determinísticas **somente na imagem runner:test**.
Passa pelos adaptadores Claude/Codex, aplica mudanças, acrescenta testes independentes,
executa node --test em container sem credenciais, revisa o mesmo commit e faz push
em um repositório Git temporário. Também inclui dependência ignorada com link simbólico,
como os links de node_modules/.bin.

O teste do controlador temporário percorre análise, desenvolvimento, testes e revisão
pela fila real. A publicação é bloqueada deliberadamente por falta de credencial de PR.
As APIs GitHub, GitLab e Azure DevOps são verificadas por servidores HTTP locais,
incluindo branch de destino, repetição idempotente e recusa de commit sem aceite.

O teste de interface cobre login, produto, conta inativa, demanda, detalhe, API
autenticada e cancelamento. Capturas ficam em data/qa-interface-3/screens/.
O layout de 390 pixels foi inspecionado e não tem transbordamento horizontal da página.

Os testes de backend incluem separação de contexto, identidades distintas, preservação
de especialista no sorteio, reaproveitamento da função em retrabalho, worktrees separadas,
troca de repositório sem redirecionar demandas antigas, reprovação de gate, alteração
indevida pelo testador, avanço da branch destino, autenticação, CSRF, revogação,
idempotência concorrente, criptografia, caminhos de evidência e limpeza de credenciais
temporárias após interrupção. O caso de symlink nativo pode ser pulado se o Windows
não autorizar a criação desse tipo de arquivo.

## O que depende do cadastro real

- Autenticação e renovação junto às contas Claude/Codex do proprietário.
- Execução de uma demanda real de produto por modelos pagos.
- Abertura de PR/MR no repositório remoto e permissões das credenciais.
- Ambiente e comandos de teste de cada produto, incluindo API, navegador e serviços.

Nenhuma conta real foi consumida, credencial de outro projeto importada ou PR externo
aberto para esta validação. Os testes não demonstram qualidade de raciocínio dos modelos;
demonstram o funcionamento e as invariantes do controlador.
