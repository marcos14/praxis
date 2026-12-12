// Platform Playwright configuration, used by `navegar executar` (navegar.mjs passes the run
// settings in NAVEGAR_* variables). It loads the product's configuration, when there is one,
// and puts the evidence contract on top of it (configuracao.cjs).
'use strict';
const fs = require('node:fs');
const path = require('node:path');
const {montar, lerDispensados} = require('./configuracao.cjs');

const env = process.env;
let base = {};
if (env.NAVEGAR_CONFIG_PRODUTO) {
  // Playwright's loader is active here: a TypeScript product configuration is compiled like
  // its own. An ES module configuration comes back as a namespace with a default export.
  const m = require(env.NAVEGAR_CONFIG_PRODUTO);
  base = (m && m.default) || m || {};
}

module.exports = montar({
  base,
  dir: env.NAVEGAR_CONFIG_PRODUTO ? path.dirname(env.NAVEGAR_CONFIG_PRODUTO) : process.cwd(),
  pasta: env.NAVEGAR_PASTA || '',
  saida: env.NAVEGAR_SAIDA,
  tmp: env.NAVEGAR_TMP,
  servidor: env.NAVEGAR_SERVIDOR || '',
  url: env.NAVEGAR_URL || '',
  tela: env.NAVEGAR_TELA_ATIVA === '1',
  lento: Number(env.NAVEGAR_LENTO) || 0,
  prints: Number(env.NAVEGAR_PRINTS) || 20,
  relator: path.join(__dirname, 'relator.cjs'),
  // Cases a human waived in the demand: left out of the gate (decision 41, phase 0).
  dispensados: lerDispensados(env, fs),
});
