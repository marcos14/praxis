Language: Brazilian Portuguese

*** Settings ***
Documentation     Exercita o núcleo genérico do robô numa aplicação VCL mínima (fixture de
...               TestWindowsVMRobo): campos, botões, lista, abas, mensagem do Windows e
...               diálogo do Delphi. O último caso falha de propósito.
Library           uirobot.UIRobot
Suite Setup       Abrir Aplicação    ${APP}    janela=FormPrincipal
Suite Teardown    Fechar Aplicação

*** Variables ***
${APP}            app${/}Exemplo.exe

*** Test Cases ***
Incluir clientes pela tela
    Preencher Campo    Nome    Maria Silva
    Preencher Campo    Cidade    Curitiba
    Clicar    Incluir
    Preencher Campo    EditNome    João Souza
    Preencher Campo    PageControl1/TabCadastro/EditCidade    São Paulo
    Clicar    ButtonIncluir
    Então Verificar Lista Contém    ListClientes    Maria Silva
    Verificar Quantidade De Linhas    ListClientes    2
    Verificar Título Da Tela    2 cliente(s)
    Verificar Campo Vazio    EditNome

Ler a lista
    ${linhas}=    Ler Linhas    ListClientes
    Should Be Equal    ${linhas}[1][1]    São Paulo
    Should Be Equal    ${linhas}[0][2]    Sim

Mensagem de validação
    Clicar    Incluir
    Verificar Mensagem    Informe o nome
    Responder Mensagem    OK
    Verificar Sem Mensagem    1

Excluir com confirmação
    Verificar Desabilitado    ButtonExcluir
    Selecionar Linha    ListClientes    Maria Silva
    Verificar Habilitado    ButtonExcluir
    Clicar    Excluir
    Verificar Mensagem    Excluir o cliente "Maria Silva"?
    Responder Mensagem    Sim
    Então Verificar Lista Não Contém    ListClientes    Maria Silva
    Verificar Quantidade De Linhas    ListClientes    1

Diálogo do Delphi
    Clicar Sem Esperar    Limpar
    Verificar Mensagem    Limpar todos os clientes?
    Responder Mensagem    Não
    Verificar Quantidade De Linhas    ListClientes    1

Abas
    Abrir Aba    Sobre
    Verificar Desabilitado    EditCodigo
    Verificar Texto Do Campo    Código    42
    Navegar Em Todas As Abas
    Abrir Aba    Cadastro
    Digitar    EditNome    Ana[Tab]
    Verificar Texto Do Campo    EditNome    Ana

Caso propositalmente falho
    [Documentation]    Falha de propósito: o teste real confere que a falha é detectada com print.
    [Tags]    falha-proposital
    Verificar Texto Do Campo    EditCidade    texto que não está na tela
