import { expect, test } from '@playwright/test';
import { login } from './auth';

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('任务队列空状态与标签页切换', async ({ page }) => {
  await page.goto('/tasks');
  await expect(
    page.getByRole('heading', { name: '任务队列', exact: true }),
  ).toBeVisible();
  await expect(page.getByRole('tab', { name: '录制队列' })).toBeVisible();
  await expect(page.getByText('暂无任务')).toBeVisible();

  await page.getByRole('tab', { name: '发送队列' }).click();
  await expect(page.getByText('暂无任务')).toBeVisible();
});

test('发送队列发送中状态悬停显示进度浮层与任务关联', async ({ page }) => {
  const metaTask = {
    key: 'send-1-active',
    id: 1,
    queue_task_id: 1,
    queue: 'send',
    state: 'active',
    task_code: 'abc123',
    file_name: 'e2e.mp4',
    host_name: 'E2E 主播',
    room_name: 'E2E 房间',
    target_url: 'https://example.com/live',
    status: 'uploading',
    file_size: 5 * 1024 * 1024 * 1024,
    created_at: 1700000000,
  };
  const sendProgress = {
    sent_files: 2,
    total_files: 4,
    uploaded: 4 * 1024 * 1024 * 1024,
    total: 5 * 1024 * 1024 * 1024,
    speed: 10 * 1024 * 1024,
  };
  const metaQueue = {
    recording: { active: [], queued: [], history: [] },
    convert: { active: [], queued: [], history: [] },
    send: { active: [metaTask], queued: [], history: [] },
    associations: { abc123: [metaTask] },
  };
  const dynamicTask = {
    queue_task_id: 1,
    state: 'active',
    status: 'uploading',
    file_size: metaTask.file_size,
    send_progress: sendProgress,
  };
  const dynamicQueue = {
    meta_version: 1,
    recording: { active: [], queued: [] },
    convert: { active: [], queued: [] },
    send: { active: [dynamicTask], queued: [] },
    associations: { abc123: [dynamicTask] },
  };

  await page.route(
    (url) => url.pathname === '/api/task-queue',
    (route) => route.fulfill({ json: metaQueue }),
  );
  await page.route(
    (url) => url.pathname === '/api/events/task-queue',
    (route) =>
      route.fulfill({
        status: 200,
        headers: { 'Content-Type': 'text/event-stream' },
        body: `data: ${JSON.stringify(dynamicQueue)}\n\n`,
      }),
  );

  await page.goto('/tasks');
  await page.getByRole('tab', { name: '发送队列' }).click();
  const status = page.getByText('发送中');
  await expect(status).toBeVisible();

  await status.hover();
  const popover = page.locator('[data-slot="popover-content"]');
  await expect(popover).toBeVisible();
  await expect(popover.getByText('已发送文件数量')).toBeVisible();
  await expect(popover.getByText('2 / 4')).toBeVisible();
  await expect(popover.getByText('当前上传进度')).toBeVisible();
  await expect(
    popover.getByText('4.00 GB / 5.00 GB · 10.00 MB/s'),
  ).toBeVisible();
  await expect(popover.locator('div[style*="width: 50%"]')).toHaveCount(1);
  await expect(popover.locator('div[style*="width: 80%"]')).toHaveCount(1);

  await page.getByText('e2e.mp4').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('heading', { name: '任务关联' })).toBeVisible();
  await expect(dialog.getByText('abc123')).toBeVisible();
  await expect(dialog.getByText('E2E 主播')).toBeVisible();
});
