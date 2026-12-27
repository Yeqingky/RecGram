import { expect, test } from '@playwright/test';
import { login } from './auth';

test('Telegram 账号弹窗校验与增删流程', async ({ page }) => {
  await login(page);
  await page.goto('/telegram');
  await expect(
    page.getByRole('heading', { name: 'Telegram', exact: true }),
  ).toBeVisible();

  await page.getByRole('button', { name: '添加账号' }).click();
  const dialog = page.getByRole('dialog');
  await expect(
    dialog.getByRole('heading', { name: '添加 Telegram 账号' }),
  ).toBeVisible();

  await page.mouse.click(10, 10);
  await expect(dialog).toBeVisible();

  await dialog.getByRole('button', { name: '保存' }).click();
  await expect(dialog.getByText('请输入 API ID')).toBeVisible();
  await expect(dialog.getByText('请输入 API Hash')).toBeVisible();
  await expect(dialog.getByText('请输入 Bot Token')).toBeVisible();

  await dialog.locator('#telegram-account-name').fill('E2E 机器人');
  await dialog.locator('#telegram-api-id').fill('12345');
  await dialog.locator('#telegram-api-hash').fill('e2e-hash');
  await dialog.locator('#telegram-bot-token').fill('e2e-token');
  await dialog.getByRole('button', { name: '保存' }).click();
  await expect(page.getByText('账号已添加')).toBeVisible();
  await expect(dialog).toBeHidden();

  const row = page.getByRole('row').filter({ hasText: 'E2E 机器人' });
  await expect(row).toBeVisible();
  await expect(row.getByText('未登录')).toBeVisible();

  await row.getByRole('button', { name: '发送目标' }).click();
  const targetsDialog = page.getByRole('dialog');
  await expect(targetsDialog.getByText('暂无发送目标')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(targetsDialog).toBeHidden();

  await row.getByRole('button', { name: '删除账号' }).click();
  await page
    .getByRole('alertdialog')
    .getByRole('button', { name: '删除', exact: true })
    .click();
  await expect(page.getByText('账号已删除')).toBeVisible();
  await expect(
    page.getByRole('row').filter({ hasText: 'E2E 机器人' }),
  ).toHaveCount(0);
});
