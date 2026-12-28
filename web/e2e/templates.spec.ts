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
  streamURL = `http://127.0.0.1:${address.port}/live/template-e2e.m3u8`;
});

test.afterAll(async () => {
  await new Promise<void>((resolve, reject) => {
    streamServer.close((error) => (error ? reject(error) : resolve()));
  });
});

test('文件名与描述模板与自定义变量', async ({ page }) => {
  await login(page);
  await page.goto('/settings');
  await page.locator('#filename-template').fill('[{tag}]-{日期-天}');
  await page.locator('#description-template').fill('{tag} - {文件名}');
  await page.getByRole('button', { name: '添加变量' }).click();
  await page.getByLabel('变量名').fill('tag');
  await page.getByLabel('显示名称').fill('主播名');
  await page.locator('#basic-config').getByRole('button', { name: '保存' }).click();
  await expect(page.getByText('设置已保存').last()).toBeVisible();

  await page.reload();
  await expect(page.locator('#filename-template')).toHaveValue(
    '[{tag}]-{日期-天}',
  );
  await expect(page.locator('#description-template')).toHaveValue(
    '{tag} - {文件名}',
  );
  await expect(page.getByLabel('变量名')).toHaveValue('tag');
  await expect(page.getByLabel('显示名称')).toHaveValue('主播名');

  await page.goto('/targets');
  await page.getByPlaceholder('直播间地址').fill(streamURL);
  await page.getByRole('button', { name: '添加监听' }).click();
  const row = page.getByRole('row').filter({ hasText: streamURL });
  await expect(row).toBeVisible();
  await row.getByRole('button', { name: '编辑监听目标' }).click();
  let dialog = page.getByRole('dialog');
  await expect(dialog.getByLabel('主播名')).toBeVisible();
  await dialog.getByLabel('主播名').fill('自定义主播');
  await dialog.getByRole('button', { name: '保存' }).click();
  await expect(page.getByText('目标配置已保存')).toBeVisible();
  await row.getByRole('button', { name: '编辑监听目标' }).click();
  dialog = page.getByRole('dialog');
  await expect(dialog.getByLabel('主播名')).toHaveValue('自定义主播');
});
