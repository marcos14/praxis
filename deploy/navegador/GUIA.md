# Guia do navegar: testes de navegação web (para agentes)

O comando `navegar` roda testes de navegação de aplicações web com o Playwright (Chromium),
com a configuração da plataforma: andamento passo a passo, prints, relatório HTML com trace e
vídeo das falhas, resultado por caso e resumo, sempre no mesmo formato. Use sempre esta
ferramenta para testes de navegação web; não escreva automação própria (scripts com
`curl`/puppeteer, `chromium --headless` solto, `playwright test` com outra configuração): ela
não deixa evidência padronizada e o controlador não a reconhece.

## Passo a passo

1. **Veja se o produto já tem suítes Playwright** (`playwright.config.*`, pastas `e2e`,
   `tests/e2e`, `*.spec.ts`). Se tiver, use-as e acrescente casos nelas (respeite os padrões de
   arquivo de teste do produto).
2. **Escreva o teste** com a API normal do Playwright Test:

   ```js
   const { test, expect } = require('@playwright/test');

   test('inclui um cliente', async ({ page }) => {
     await page.goto('/');
     await page.getByLabel('Nome').fill('Maria Silva');
     await page.getByRole('button', { name: 'Incluir' }).click();
     await expect(page.getByRole('status')).toHaveText('Cliente incluído.');
     await expect(page.getByRole('row', { name: /Maria Silva/ })).toBeVisible();
   });
   ```

   Prefira localizadores por papel e rótulo (`getByRole`, `getByLabel`, `getByText`) e
   asserções `expect` que esperam sozinhas; evite `waitForTimeout`. Cada caso deve preparar
   os próprios dados ou depender de uma ordem declarada (um arquivo roda em ordem num worker).
3. **Rode**:

   ```
   navegar executar                         # produto com playwright.config.* na pasta atual
   navegar executar e2e/clientes.spec.ts    # só um arquivo (filtro do Playwright)
   navegar executar --grep "inclui"         # opções do Playwright passam direto
   navegar executar --servidor "node servidor.js" --url http://127.0.0.1:3000 testes/navegacao
                                            # produto sem configuração própria
   ```

   O andamento aparece linha a linha (`-> Caso`, cada ação e conferência com `ok` ou
   `FALHOU`, `<- APROVADO/REPROVADO`), seguido do resumo. O código de saída é diferente de zero
   se algum caso falhou ou se nada foi executado. A saída do `webServer` do produto aparece em
   linhas `servidor:` (é nela que está o motivo de uma aplicação que não subiu, com
   `stdout: 'pipe'` na configuração para ver também a saída padrão) e o `console.log` da suíte
   em linhas `saída:`, dentro do caso.
4. **Confira as evidências** em `$PRAXIS_EVIDENCE` (nas etapas, `/out/navegar`; nas verificações
   do produto, a pasta que o controlador recolhe): `resumo.txt`, `prints/` (um print no fim
   de cada caso e em toda falha, com `FALHA` no nome), `relatorio/index.html` e `xunit.xml`.
   Cite-os no parecer. Uma falha não é automaticamente defeito do produto: leia a mensagem
   (`Expected`/`Received`) e veja o print antes de concluir; um localizador errado é defeito
   do teste.

## Configuração do produto

O `navegar` herda o `playwright.config.*` da pasta atual (ou `--config ARQUIVO`): pasta de
testes, projetos, `webServer`, `baseURL`, tempos, tentativas e workers continuam os do
produto. A plataforma troca só relatórios, pastas de saída, prints, trace e vídeo. Não mude a
configuração do produto para rodar no `navegar`. Sem configuração, informe a pasta das suítes
e, para subir a aplicação, `--servidor` e `--url`.

A aplicação em teste sobe e desce com o próprio Playwright (`webServer` na configuração do
produto, ou `--servidor`): nada continua rodando entre comandos, e um serviço iniciado à mão
num comando não existe no seguinte.

Se o produto instalou o próprio `@playwright/test` (`npm ci`), o `navegar` usa o dele. A
imagem só tem o Chromium da versão da plataforma (veja a linha `Playwright X` no início da
saída); com outra versão, o `navegar` baixa o Chromium dela (lento, precisa de rede), então
prefira a mesma versão. Firefox e WebKit não estão na imagem: use `--project` para escolher
o projeto Chromium se o produto tiver outros.

## Prints e conferências

Cada caso já gera um print do estado final, e cada falha gera print, trace e vídeo. Para um
estado intermediário importante, use a conferência da plataforma, que vira um passo no
andamento e um print em `prints/`:

```js
const { conferir } = require(process.env.PRAXIS_NAVEGADOR + '/conferir.cjs');
await conferir(page, 'lista com a cliente incluída');
```

Os prints de casos aprovados têm limite (`--prints N`, padrão 20); os de falhas não. Não tire
prints em todo passo: o relatório de uma falha já traz o trace com cada ação.

## Tela ao vivo

Nos produtos com verificação de navegação, o navegador do `navegar` abre com janela numa tela
virtual que as pessoas acompanham pelo painel ("Ver tela"), só assistindo: ninguém interage
com ela, e o teste não deve esperar interação. `--lento 300` deixa uma pausa após cada ação,
útil para demonstração (não use em verificações normais); `--sem-tela` roda sem janela.

## Outros comandos

- `navegar ajuda`: opções.
- `navegar config`: caminho da configuração da plataforma e como reproduzir a execução sem o
  `navegar`.
