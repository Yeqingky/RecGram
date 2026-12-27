import { expect, test } from '@playwright/test';
import { login } from './auth';

test('导航与页面切换', async ({ page }) => {
  await login(page);
  await expect(page).toHaveURL(/\/targets$/);
  await expect(
    page.getByRole('heading', { name: '监听目标', exact: true }),
  ).toBeVisible();

  await page.getByRole('link', { name: '任务队列' }).click();
  await expect(page).toHaveURL(/\/tasks$/);
  await expect(
    page.getByRole('heading', { name: '任务队列', exact: true }),
  ).toBeVisible();

  await page.getByRole('link', { name: 'Telegram' }).click();
  await expect(page).toHaveURL(/\/telegram$/);
  await expect(
    page.getByRole('heading', { name: 'Telegram', exact: true }),
  ).toBeVisible();

  await page.getByRole('link', { name: '设置' }).click();
  await expect(page).toHaveURL(/\/settings$/);
  await expect(
    page.getByRole('heading', { name: '设置', exact: true }),
  ).toBeVisible();
});
