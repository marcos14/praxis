# Guia do robô de testes de navegação (para agentes)

O comando `robo` testa programas Windows pela tela, como uma pessoa: abre o programa, preenche
campos, clica com o mouse de verdade, digita pelo teclado, lê textos, listas e mensagens e tira
prints. As suítes são de Robot Framework e usam a biblioteca `uirobot.UIRobot`. Hoje o robô
entende programas Delphi/VCL; os nomes dos componentes vêm dos `.dfm` do código.

Use sempre esta ferramenta para testes de navegação. Não escreva automação de interface própria
(PowerShell, SendKeys, scripts de clique): ela costuma falhar de formas difíceis de diagnosticar
e não deixa evidência padronizada.

## Passo a passo para testar uma tela

1. **Compile** o programa (o comando de build está nas instruções do produto).
2. **Inspecione** a tela antes de escrever o teste:

   ```
   robo inspecionar --abrir Programa.exe
   ```

   O robô abre o programa, lista cada janela e fecha. Para cada controle mostra classe, **NOME**
   (o nome do componente no `.dfm`; é o melhor para usar no teste), rótulo, campo de dados,
   habilitado, visível, texto e caminho; também as abas, as linhas das listas, os botões de
   barra e as mensagens abertas. A saída e um print ficam em `inspecao_<Classe>.txt/.png` na
   pasta de evidências. Para uma janela que só aparece depois de alguma ação (um formulário de
   edição, uma mensagem), escreva primeiro o caminho até ela num teste e use `Tirar Print` e
   `robo inspecionar` com o programa aberto (`--processo Programa`). Sem abrir o programa:
   `robo mapa caminho\Tela.dfm` lista os componentes do `.dfm`.
3. **Escreva a suíte** (`.robot`) na pasta de testes do produto (respeite os padrões de arquivo
   de teste do produto):

   ```robotframework
   Language: Brazilian Portuguese

   *** Settings ***
   Library           uirobot.UIRobot
   Suite Setup       Abrir Aplicação    Programa.exe    janela=FormPrincipal
   Suite Teardown    Fechar Aplicação

   *** Test Cases ***
   Incluir um cliente
       Clicar    Novo
       Preencher Campo    Nome    Maria Silva
       Preencher Campo    Cidade    Curitiba
       Clicar    Salvar
       Então Verificar Lista Contém    ListaClientes    Maria Silva

   Excluir pede confirmação
       Selecionar Linha    ListaClientes    Maria Silva
       Clicar    Excluir
       Verificar Mensagem    Excluir o cliente "Maria Silva"?
       Responder Mensagem    Sim
       Então Verificar Lista Não Contém    ListaClientes    Maria Silva
   ```

   A primeira linha `Language: Brazilian Portuguese` liga os prefixos Dado/Quando/E/Então/Mas.
   Células separadas por 4 espaços. O caminho do executável é relativo à pasta atual.
4. **Rode**:

   ```
   robo executar testes\navegacao
   ```

   O andamento aparece passo a passo. No fim sai um resumo (casos, falhas, prints da falha,
   onde está o relatório) e o código de saída é diferente de zero se algum caso falhou.
   Opções do Robot passam direto: `--test "Incluir um cliente"`, `--include tag`,
   `--variable APP:caminho\Programa.exe`.
5. **Confira a falha pelo print** antes de concluir que é defeito: primeiro separe "falha do
   teste" (nome errado, tempo curto, passo faltando) de "falha do programa".

## Evidências

Em `%ORCH_EVIDENCE%` (nas etapas, `C:\w\out\robo`, que vira arquivo da execução; nas
verificações do produto, uma pasta que o orquestrador recolhe como artefato do gate):

| Arquivo | O que é |
|---|---|
| `resumo.txt` / `resumo.json` | resultado, casos aprovados e com falha, mensagem e prints de cada falha |
| `xunit.xml` | resultado por caso |
| `log.html`, `report.html`, `output.xml` | relatórios do Robot, com os prints embutidos por link relativo |
| `prints/` e `prints.jsonl` | prints de cada falha, de cada passo de conferência e de `Tirar Print` |
| `inspecao_*.txt/.png` | saída de `robo inspecionar` |

Se a pasta já tem uma execução, a seguinte vai para `execucao-2`, `execucao-3`... Cite os prints
e o `log.html` como evidência nos critérios.

## Como o robô acha um controle

| Forma | Exemplo |
|---|---|
| Nome do componente (`.dfm`) | `EditNome` |
| Rótulo (TLabel com FocusControl, à esquerda ou acima) | `Nome` (o `*` e os `:` finais são ignorados) |
| Campo de dados (DataField) | `NOME_CLIENTE` |
| Texto do botão ou da aba | `Salvar` (sem `&`; o começo do texto também vale) |
| Caminho a partir da tela | `PageControl1/TabDados/EditNome` (`.` também separa) |
| Janela por classe, texto e índice | `Window(TButton, &Sim, 1)` (curingas `*` e `?`) |
| A partir de um processo | `Processo(Programa)/Window(#32770, Aviso)` |

Maiúsculas e acentos não importam para rótulo e texto. Repetido: vale o primeiro visível.
Sem os `.dfm` (`--fontes`, `%ROBO_FONTES%` ou a pasta atual), os controles só são achados pelo
texto ou pelo caminho de janelas.

## Palavras-chave

`robo palavras` lista todas com a ajuda. As principais:

| Palavra-chave | Faz |
|---|---|
| `Abrir Aplicação    exe    [args...]    pasta=    janela=    ambiente=A=1;B=2    timeout=` | abre o programa; a janela principal vira a tela atual |
| `Conectar Aplicação    pid_ou_nome` / `Fechar Aplicação` | usa um programa já aberto / fecha (no teardown) |
| `Aguardar Tela    tela    [timeout=15]` | espera uma janela (classe, nome do form, título ou caminho) e faz dela a tela atual |
| `Fechar Tela    [tela]` / `Verificar Tela Aberta` / `Verificar Tela Fechada` / `Verificar Título Da Tela    texto` | |
| `Preencher Campo    campo    texto` | seleciona o conteúdo, digita e sai com TAB (dispara validações); em combo de lista escolhe pela legenda |
| `Digitar    objeto    teclas...` | teclas no formato `123[Enter]`, `^a`, `[F5]`, `![Tab]`; objeto `${EMPTY}` = tela atual |
| `Clicar    botao` / `Duplo Clique    objeto` | clique real do mouse; recusa controle desabilitado ou coberto |
| `Clicar Botão    botao` / `Clicar Sem Esperar    botao` | clique sem mouse (BM_CLICK), sem esperar o programa |
| `Clicar Na Barra    botao` | botão de TToolBar (nome, atalho ou dica) |
| `Pressionar Tecla    {ENTER}` | teclas para a tela atual: `{F5}`, `{ESC}`, `^s`, `%a`, `+{TAB}` |
| `Abrir Aba    legenda` / `Clicar Na Aba    controle    legenda` / `Navegar Em Todas As Abas` | |
| `Selecionar Linha    lista    texto` | clica na linha (TListView, TListBox) que tem o texto |
| `Ler Linhas    lista` / `Verificar Lista Contém` / `Verificar Lista Não Contém` / `Verificar Quantidade De Linhas` | conteúdo de listas |
| `Ler Texto    objeto` / `Verificar Texto Do Campo    campo    esperado` (contém) / `Verificar Campo Preenchido` / `Verificar Campo Vazio` | |
| `Verificar Habilitado` / `Verificar Desabilitado` / `Verificar Campos Da Tela Desabilitados` | |
| `Verificar Mensagem    texto` / `Ler Mensagem` / `Responder Mensagem    Sim` / `Verificar Sem Mensagem` / `Fechar Mensagens Abertas` | mensagens do Windows e do Delphi; `Sim` também responde `Yes` |
| `Responder Diálogo    botao    titulo` | botão de um diálogo pelo título |
| `Aguardar Elemento    objeto` / `Elemento Existe    objeto` / `Aguardar    segundos` | |
| `Comparar    atual    cmpEqual    esperado` | também cmpContains, cmpGreater, cmpMatches... |
| `Tirar Print    nome` / `Data Formatada    dias    formato` | |

Do Robot: `Should Be Equal`, `Should Contain`, `Log`, `Fail`, `VAR`, `IF`, `FOR`, `TRY`.
Toda falha tira print; todo passo `Então ...` e todo `Verificar ...` chamado no caso também.

## Armadilhas (genéricas, aprendidas pelo time de QA)

- **Janela modal trava passos síncronos.** Se o clique abre uma mensagem ou um formulário modal,
  o passo seguinte deve tratá-lo (`Verificar Mensagem`, `Responder Mensagem`, `Aguardar Tela`).
  Para botões cujo clique abre modal, `Clicar Sem Esperar` é o mais seguro. Ninguém responde
  diálogos na VM: uma mensagem esquecida prende a etapa até o tempo limite.
- **Foco.** Não use mouse e teclado da sessão enquanto a suíte roda. O robô traz o programa para
  a frente e se recusa a digitar se o foco do teclado não foi para o campo, e a clicar num ponto
  coberto por outra janela; a mensagem diz quem estava na frente.
- **Campo desabilitado** não recebe digitação: confira o passo anterior (faltou clicar em Novo,
  selecionar uma linha?). `Preencher Campo` falha em vez de digitar no lugar errado.
- **Nunca salve sem conferir o que foi digitado** quando o teste altera dados: `Ler Texto` ou
  `Verificar Texto Do Campo` antes do `Salvar`. Texto digitado em outro campo vira dado errado
  gravado. Tire um print do registro antes de editar.
- **ESC** pode fechar a tela inteira (formulários com KeyPreview que fecham no ESC). Para cancelar,
  prefira o botão Cancelar ou responder Não.
- **Abas que nunca foram abertas** podem ainda não ter os controles criados: `Abrir Aba` antes de
  usar um campo dela.
- **Grades desenhadas pelo programa** (TDBGrid, TStringGrid) não expõem o conteúdo: confira pelo
  efeito (outra tela, mensagem, arquivo) ou pelo print. Listas nativas (TListView, TListBox) são
  lidas linha a linha.
- **Mensagem que aparece depois de outra janela fechar** pode não vir para a frente sozinha; o robô
  tenta de novo, mas deixe um `Verificar Mensagem` explícito antes de responder.
- **Teste que depende de dado anterior** (registro criado no caso de cima) quebra em cadeia: prefira
  casos independentes ou deixe a dependência explícita no nome e na documentação do caso.
- **A primeira rodada quase sempre revela problema do teste** (nome errado, tempo curto, passo
  faltando): leia o print e o `log.html`, corrija e rode de novo antes de reportar defeito.
- **Feche o programa** no teardown (`Fechar Aplicação`); o robô fecha no fim da execução, mas um
  processo vivo entre suítes atrapalha a seguinte.
- **Resolução e escala** da tela mudam posições: o robô trabalha em pixels reais, mas prints de
  execuções diferentes só são comparáveis na mesma resolução.

## O que fica com o produto

Palavras-chave próprias do produto (entrar no sistema, abrir uma tela pelo menu ou por código,
consultar o banco de teste) ficam em arquivos `.resource` e bibliotecas do repositório do
produto, importados pela suíte (`Resource    ../comum/Sistema.resource`). Este núcleo só sabe
conduzir telas.
