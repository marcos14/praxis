// Example web product for the navigation test of the platform (TestDockerBrowserGate):
// a small customer CRUD served by Node, without dependencies. Data lives in memory and
// is lost when the process ends, as a test server should.
const http = require('node:http');
const fs = require('node:fs');
const path = require('node:path');

const port = Number(process.env.PORT || 3000);
const page = fs.readFileSync(path.join(__dirname, 'public', 'index.html'));
let clientes = [];
let proximo = 1;

function responder(res, status, body) {
  res.writeHead(status, {'Content-Type': 'application/json; charset=utf-8'});
  res.end(JSON.stringify(body));
}

function lerCorpo(req) {
  return new Promise((ok, falha) => {
    let texto = '';
    req.setEncoding('utf8');
    req.on('data', parte => {
      texto += parte;
      if (texto.length > 1e5) falha(new Error('corpo grande demais'));
    });
    req.on('end', () => {
      try { ok(texto ? JSON.parse(texto) : {}); } catch (e) { falha(e); }
    });
  });
}

function validar(dados) {
  const nome = String(dados.nome || '').trim();
  const email = String(dados.email || '').trim();
  if (!nome) return {erro: 'Informe o nome do cliente.'};
  if (email && !/^[^@\s]+@[^@\s]+$/.test(email)) return {erro: 'E-mail inválido.'};
  return {nome, email, cidade: String(dados.cidade || '').trim()};
}

const servidor = http.createServer(async (req, res) => {
  const url = new URL(req.url, 'http://localhost');
  const id = Number((url.pathname.match(/^\/api\/clientes\/(\d+)$/) || [])[1]);
  try {
    if (req.method === 'GET' && url.pathname === '/') {
      res.writeHead(200, {'Content-Type': 'text/html; charset=utf-8'});
      return res.end(page);
    }
    if (url.pathname === '/api/clientes' && req.method === 'GET') return responder(res, 200, clientes);
    if (url.pathname === '/api/clientes' && req.method === 'POST') {
      const dados = validar(await lerCorpo(req));
      if (dados.erro) return responder(res, 400, dados);
      const cliente = {id: proximo++, ...dados};
      clientes.push(cliente);
      return responder(res, 201, cliente);
    }
    if (id && req.method === 'PUT') {
      const atual = clientes.find(c => c.id === id);
      if (!atual) return responder(res, 404, {erro: 'Cliente não encontrado.'});
      const dados = validar(await lerCorpo(req));
      if (dados.erro) return responder(res, 400, dados);
      Object.assign(atual, dados);
      return responder(res, 200, atual);
    }
    if (id && req.method === 'DELETE') {
      clientes = clientes.filter(c => c.id !== id);
      res.writeHead(204);
      return res.end();
    }
    responder(res, 404, {erro: 'Rota inexistente.'});
  } catch (e) {
    responder(res, 400, {erro: 'Requisição inválida.'});
  }
});

servidor.listen(port, '127.0.0.1', () => console.log(`Exemplo web em http://127.0.0.1:${port}/`));
