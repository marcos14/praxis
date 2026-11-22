---
name: teste-de-tela
description: Roteiro para testar uma tela do Exemplo com o robô (login, abertura da tela, evidências). Use ao criar ou executar testes de navegação.
---

# Teste de tela do Exemplo

1. Leia `roteiro.md` desta pasta antes de escrever a suíte.
2. Crie a suíte em `testes/robo/suites/` usando as palavras-chave de
   `testes/robo/recursos/exemplo.resource` (login, abrir tela, fechar).
3. Rode `robo executar testes/robo/suites/<suite>.robot` e cite os prints como evidência.
4. As credenciais do banco vêm de `%EXEMPLO_BANCO_USUARIO%` e `%EXEMPLO_BANCO_SENHA%`:
   nunca escreva os valores na suíte.
