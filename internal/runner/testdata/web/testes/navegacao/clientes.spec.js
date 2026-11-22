// Navigation suite of the example product. One case fails on purpose: the Docker test of the
// platform checks that the failure is detected, with screenshot, trace and video.
const { test, expect } = require('@playwright/test');
const { conferir } = require(process.env.PRAXIS_NAVEGADOR + '/conferir.cjs');

async function incluir(page, nome, email, cidade) {
  await page.getByLabel('Nome').fill(nome);
  await page.getByLabel('E-mail').fill(email);
  await page.getByLabel('Cidade').fill(cidade);
  await page.getByRole('button', { name: 'Incluir' }).click();
  await expect(page.getByRole('status')).toHaveText('Cliente incluído.');
}

// The cases share the server's data and run in order, in one worker (the product config).
test.describe('Cadastro de clientes', () => {
  test.beforeEach(async ({ page }) => {
    await page.goto('/');
  });

  test('abre a tela vazia', async ({ page }) => {
    await expect(page.getByRole('heading', { name: 'Cadastro de clientes' })).toBeVisible();
    await expect(page.locator('#total')).toHaveText('Nenhum cliente cadastrado.');
  });

  test('inclui um cliente', async ({ page }) => {
    await incluir(page, 'Maria Silva', 'maria@exemplo.com', 'Curitiba');
    const linha = page.getByRole('row', { name: /Maria Silva/ });
    await expect(linha).toContainText('Curitiba');
    await conferir(page, 'lista com a cliente incluída');
    await expect(page.locator('#total')).toHaveText('Total: 1 cliente(s)');
  });

  test('exige o nome', async ({ page }) => {
    await page.getByLabel('E-mail').fill('sem-nome@exemplo.com');
    await page.getByRole('button', { name: 'Incluir' }).click();
    await expect(page.getByRole('status')).toHaveText('Informe o nome do cliente.');
  });

  test('altera a cidade', async ({ page }) => {
    await page.getByRole('button', { name: 'Editar Maria Silva' }).click();
    await page.getByLabel('Cidade').fill('Londrina');
    await page.getByRole('button', { name: 'Salvar alterações' }).click();
    await expect(page.getByRole('status')).toHaveText('Cliente alterado.');
    await expect(page.getByRole('row', { name: /Maria Silva/ })).toContainText('Londrina');
  });

  test('caso propositalmente falho', async ({ page }) => {
    // The list has one customer: this expectation is wrong on purpose.
    await expect(page.locator('#total')).toHaveText('Total: 99 cliente(s)');
  });

  test('exclui com confirmação', async ({ page }) => {
    page.once('dialog', dialog => dialog.accept());
    await page.getByRole('button', { name: 'Excluir Maria Silva' }).click();
    await expect(page.getByRole('status')).toHaveText('Cliente excluído.');
    await expect(page.locator('#total')).toHaveText('Nenhum cliente cadastrado.');
  });
});
