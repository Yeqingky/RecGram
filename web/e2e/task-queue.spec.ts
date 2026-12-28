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

test('转码与发送队列暂停、运行、重试与删除操作', async ({ page }) => {
  const task = (
    id: number,
    queue: 'convert' | 'send',
    state: 'active' | 'queued' | 'history',
    status: string,
    fileName: string,
    finished = false,
  ) => ({
    key: `${queue}-${id}-${state}`,
    id,
    queue_task_id: id,
    queue,
    state,
    task_code: `code${id}`,
    file_name: fileName,
    host_name: 'E2E 主播',
    room_name: 'E2E 房间',
    target_url: 'https://example.com/live',
    status,
    created_at: 1700000000,
    ...(finished ? { finished_at: 1700000100 } : {}),
    ...(state === 'history' && status === 'failed' ? { retryable: true } : {}),
  });
  const convertActive = task(
    1,
    'convert',
    'active',
    'converting',
    'converting.mp4',
  );
  const convertPaused = task(
    2,
    'convert',
    'queued',
    'paused',
    'paused-convert.mp4',
  );
  const convertFailed = task(
    3,
    'convert',
    'history',
    'failed',
    'failed-convert.mp4',
    true,
  );
  const convertCompleted = task(
    4,
    'convert',
    'history',
    'completed',
    'completed-convert.mp4',
    true,
  );
  const sendActive = task(5, 'send', 'active', 'uploading', 'uploading.mp4');
  const sendPaused = task(6, 'send', 'queued', 'paused', 'paused-send.mp4');
  const sendFailed = task(
    7,
    'send',
    'history',
    'failed',
    'failed-send.mp4',
    true,
  );
  const sendSent = task(8, 'send', 'history', 'sent', 'sent.mp4', true);
  const metaQueue = {
    recording: { active: [], queued: [], history: [] },
    convert: {
      active: [convertActive],
      queued: [convertPaused],
      history: [convertFailed, convertCompleted],
    },
    send: {
      active: [sendActive],
      queued: [sendPaused],
      history: [sendFailed, sendSent],
    },
    associations: {},
  };
  const dynamicTask = (item: ReturnType<typeof task>) => ({
    queue_task_id: item.queue_task_id,
    state: item.state,
    status: item.status,
    retryable: 'retryable' in item ? item.retryable : undefined,
  });
  const dynamicQueue = {
    meta_version: 1,
    recording: { active: [], queued: [] },
    convert: {
      active: [dynamicTask(convertActive)],
      queued: [dynamicTask(convertPaused)],
    },
    send: {
      active: [dynamicTask(sendActive)],
      queued: [dynamicTask(sendPaused)],
    },
    associations: {},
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
  await page.getByRole('tab', { name: '转码队列' }).click();
  const convertingRow = page
    .getByRole('row')
    .filter({ hasText: 'converting.mp4' });
  await expect(convertingRow.getByText('转码中')).toBeVisible();
  await expect(
    convertingRow.getByRole('button', { name: '暂停' }),
  ).toBeVisible();
  const convertPausedRow = page
    .getByRole('row')
    .filter({ hasText: 'paused-convert.mp4' });
  await expect(convertPausedRow.getByText('已暂停')).toBeVisible();
  await expect(
    convertPausedRow.getByRole('button', { name: '运行' }),
  ).toBeVisible();
  await expect(
    convertPausedRow.getByRole('button', { name: '删除' }),
  ).toBeVisible();
  const convertFailedRow = page
    .getByRole('row')
    .filter({ hasText: 'failed-convert.mp4' });
  await expect(
    convertFailedRow.getByRole('button', { name: '重试' }),
  ).toBeVisible();
  await expect(
    convertFailedRow.getByRole('button', { name: '删除' }),
  ).toBeVisible();
  const convertCompletedRow = page
    .getByRole('row')
    .filter({ hasText: 'completed-convert.mp4' });
  await expect(
    convertCompletedRow.getByRole('button', { name: '删除' }),
  ).toBeVisible();
  await expect(
    convertCompletedRow.getByRole('button', { name: '重试' }),
  ).toHaveCount(0);

  await page.getByRole('tab', { name: '发送队列' }).click();
  const uploadingRow = page
    .getByRole('row')
    .filter({ hasText: 'uploading.mp4' });
  await expect(
    uploadingRow.getByRole('button', { name: '暂停' }),
  ).toBeVisible();
  const sendPausedRow = page
    .getByRole('row')
    .filter({ hasText: 'paused-send.mp4' });
  await expect(sendPausedRow.getByText('已暂停')).toBeVisible();
  await expect(
    sendPausedRow.getByRole('button', { name: '运行' }),
  ).toBeVisible();
  await expect(
    sendPausedRow.getByRole('button', { name: '删除' }),
  ).toBeVisible();
  const sendFailedRow = page
    .getByRole('row')
    .filter({ hasText: 'failed-send.mp4' });
  await expect(
    sendFailedRow.getByRole('button', { name: '重试' }),
  ).toBeVisible();
  await expect(
    sendFailedRow.getByRole('button', { name: '删除' }),
  ).toBeVisible();
  const sendSentRow = page.getByRole('row').filter({ hasText: 'sent.mp4' });
  await expect(sendSentRow.getByRole('button', { name: '删除' })).toBeVisible();
});
