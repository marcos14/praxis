// Optional checkpoint screenshot for product suites run by navegar:
//
//   const { conferir } = require(process.env.PRAXIS_NAVEGADOR + '/conferir.cjs');
//   await conferir(page, 'lista com o cliente incluído');
//
// It shows up as a step in the progress and in the HTML report, and the screenshot goes to
// prints/ (subject to the limit of screenshots of passing cases). Every case already gets one
// screenshot at its end; use this only for the main intermediate states.
'use strict';

function playwright() {
  // The same @playwright/test instance that runs the suite (navegar.mjs passes its folder).
  return require(process.env.NAVEGAR_PLAYWRIGHT || '@playwright/test');
}

async function conferir(page, nome) {
  const {test} = playwright();
  await test.step(`Conferência: ${nome}`, async () => {
    const body = await page.screenshot();
    await test.info().attach(`conferência: ${nome}`, {body, contentType: 'image/png'});
  });
}

module.exports = {conferir};
