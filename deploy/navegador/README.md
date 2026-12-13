# navegador: testes de navegação web da plataforma

Ferramenta `navegar` para produtos Linux com interface web: roda as suítes Playwright do
produto com a configuração da plataforma, que produz o contrato de evidência (o mesmo do
`robo` dos produtos Windows). Guia de uso para agentes: [GUIA.md](GUIA.md).

## Estrutura

| Arquivo | Papel |
|---|---|
| `navegar.mjs` | o comando: escolhe o Playwright, liga a tela ao vivo, roda e resume |
| `plataforma.config.cjs` | configuração Playwright da plataforma; carrega a do produto |
| `configuracao.cjs` | mescla: mantém a configuração do produto e impõe relatórios, saídas e evidências |
| `relator.cjs` | reporter: andamento em linhas legíveis, seleção e limite de prints, casos para o resumo |
| `casos.cjs` | observações versionadas por caso, tentativas, revisão da suíte e completude |
| `resumo.cjs` | `resumo.json` e `resumo.txt`, no formato do `robo` (deploy/robo/uirobot/summary.py) |
| `conferir.cjs` | conferência opcional com print para as suítes do produto |
| `ponte.cjs` | ponte VNC da tela ao vivo, executada pelo controlador com `docker exec` |
| `resolver.mjs`, `resolver-hooks.mjs` | suítes em ES modules importam o `@playwright/test` da imagem quando o produto não tem o seu |
| `tests/` | testes sem navegador (`node --test deploy/navegador/tests/navegador.test.cjs`) |

## Entrega

O controlador embute esta pasta (deploy/embed.go), grava uma cópia a cada execução e a monta
somente leitura em `/opt/praxis/navegador` em todo container de produto Linux, etapas e
verificações, com `PRAXIS_NAVEGADOR` apontando para ela (sem a pasta `tests`). Mudar a ferramenta
não exige imagem nova. A imagem (deploy/runner.Dockerfile) traz o que é pesado e estável: Node,
`@playwright/test` global, Chromium com as bibliotecas do sistema, Xvnc (TigerVNC) e o lançador
`/usr/local/bin/navegar`, que só chama `node /opt/praxis/navegador/navegar.mjs`.

## Evidências

`$PRAXIS_EVIDENCE` (padrão `./navegar-evidencias`): `xunit.xml`, `relatorio/` (relatório HTML do
Playwright, com prints, trace e vídeo das falhas em `data/`), `prints/NN-caso-final.png` e
`prints/NN-caso-FALHA.png`, `resumo.json`, `resumo.txt` e `casos.json`. Este último usa
`praxis-cases-v1`: o controlador valida os dados, confere as referências coletadas e atribui
identificadores e assinaturas depois do mascaramento. Relatório parcial, ausência de caso
ou nome encontrado no log não comprovam uma falha conhecida. Volume padrão: um print por caso
aprovado até 20 (`--prints`/`NAVEGAR_PRINTS`; além disso o print sai também do relatório HTML),
todos os prints de falhas, trace e vídeo só de falhas. Saída temporária do Playwright em
`/tmp`, apagada no fim. Aviso acima de 200 MB.

## Tela ao vivo

Com `PRAXIS_TELA=1` (o controlador define nos containers de produtos com verificação de
navegação), o `navegar` inicia o Xvnc (`:99`, 1280×800, porta 5900 só em 127.0.0.1 do
container, sem senha, `AcceptKeyEvents=0`, `AcceptPointerEvents=0`, `AcceptCutText=0`,
`SendCutText=0`, `AcceptSetDesktopSize=0`) e roda o Chromium com janela nele. O controlador
alcança o VNC por `docker exec -i <container> node /opt/praxis/navegador/ponte.cjs`,
com o mesmo cliente somente leitura das VMs Windows (internal/runner/screen.go).
