import { expect, test } from '@playwright/test';
import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { login } from './auth';

let streamServer: Server;
let streamURL = '';

test.beforeAll(async () => {
  streamServer = createServer((_request, response) => {
    response.statusCode = 404;
    response.end('not found');
  });
  await new Promise<void>((resolve, reject) => {
    streamServer.once('error', reject);
    streamServer.listen(0, '127.0.0.1', resolve);
  });
  const address = streamServer.address() as AddressInfo;
  streamURL = `http://127.0.0.1:${address.port}/live/e2e.m3u8`;
});

test.afterAll(async () => {
  await new Promise<void>((resolve, reject) => {
    streamServer.close((error) => (error ? reject(error) : resolve()));
  });
});

test('监听目标添加、启停、配置与删除', async ({ page }) => {
  await login(page);
  await page.goto('/targets');
  await expect(
    page.getByRole('heading', { name: '监听目标', exact: true }),
  ).toBeVisible();

  await page.getByPlaceholder('直播间地址').fill(streamURL);
  await page.getByRole('button', { name: '添加监听' }).click();
  await expect(page.getByText('已添加监听目标')).toBeVisible();

  const row = page.getByRole('row').filter({ hasText: streamURL });
  await expect(row).toBeVisible();
  await expect(row.getByText('自定义M3U8')).toBeVisible();
  await expect(row.getByText('未开播')).toBeVisible({ timeout: 12_000 });

  const searchInput = page.getByPlaceholder('搜索主播 / 房间 / 直播间 URL');
  await expect(searchInput).toBeVisible();
  await expect(page.getByRole('button', { name: '平台' })).toBeVisible();
  await expect(page.getByRole('button', { name: '状态' })).toBeVisible();
  await searchInput.fill('no-match-target');
  await expect(row).toHaveCount(0);
  await searchInput.fill('e2e.m3u8');
  await expect(row).toBeVisible();
  await page.getByRole('button', { name: '平台' }).click();
  await expect(row).toBeVisible();

  await row.getByRole('button', { name: '停用监听' }).click();
  await expect(row.getByText('已暂停')).toBeVisible();
  await row.getByRole('button', { name: '启用监听' }).click();
  await expect(row.getByRole('button', { name: '停用监听' })).toBeVisible();

  await row.getByRole('button', { name: '编辑监听目标' }).click();
  let dialog = page.getByRole('dialog');
  await expect(
    dialog.getByRole('heading', { name: '编辑监听目标' }),
  ).toBeVisible();
  await dialog.locator('#target-monitor-interval').fill('15');
  await dialog.getByRole('button', { name: '保存' }).click();
  await expect(page.getByText('目标配置已保存')).toBeVisible();
  await expect(dialog).toBeHidden();

  await row.getByRole('button', { name: '编辑监听目标' }).click();
  dialog = page.getByRole('dialog');
  await expect(dialog.locator('#target-monitor-interval')).toHaveValue('15');
  await dialog.getByRole('button', { name: '取消' }).click();
  await expect(dialog).toBeHidden();

  await row.getByRole('button', { name: '删除监听目标' }).click();
  const confirm = page.getByRole('alertdialog');
  await confirm.getByRole('button', { name: '删除', exact: true }).click();
  await expect(page.getByText('已删除监听目标')).toBeVisible();
  await expect(
    page.getByRole('row').filter({ hasText: streamURL }),
  ).toHaveCount(0);
});
