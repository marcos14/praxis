---
name: consulta-banco
description: >
  Como consultar o banco de testes do Exemplo para conferir o resultado de uma operação
  feita pela tela.
---

# Consulta ao banco de testes

Use `scripts/consulta.ps1 -Sql "<consulta>"`. O script lê servidor, usuário e senha das
variáveis `EXEMPLO_BANCO_*`. Somente consultas de leitura.
