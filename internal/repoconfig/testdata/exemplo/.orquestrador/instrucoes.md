# Instruções do produto Exemplo

- Compile com `build.cmd` na raiz; o executável sai em `bin\Exemplo.exe`.
- Testes unitários ficam em `testes/unit` e rodam com `testes\unit\executar.cmd`.
- Testes de tela usam o kit do produto em `testes/robo` (palavras-chave em
  `testes/robo/recursos/exemplo.resource`) com o comando `robo` da plataforma.
- Use somente o banco de testes descrito em `ambiente-teste.env`; nunca um banco real.
