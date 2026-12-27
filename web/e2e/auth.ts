import { expect, type Page } from '@playwright/test';

export const e2eUsername = 'admin';
export const e2ePassword =
  process.env.RECGRAM_E2E_PASSWORD ?? 'AbcDefGhi123456';

export async function login(page: Page) {
  await page.goto('/');
  await page.getByLabel('用户名').fill(e2eUsername);
  await page.getByLabel('密码').fill(e2ePassword);
  await page.getByRole('button', { name: '登录' }).click();
  await expect(page).toHaveURL(/\/targets$/);
}
