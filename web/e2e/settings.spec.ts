import { expect, test } from '@playwright/test';
import { login } from './auth';

const defaultSettings = {
  max_recording_concurrency: 0,
  max_convert_concurrency: 1,
  max_send_concurrency: 3,
  queue_cleanup_days: 7,
  premium_4gb_upload: true,
  single_file_size_percent: 90,
  monitor_interval_seconds: 30,
  send_target_display_mode: 'name',
  ffmpeg_path: '',
  convert_failure_action: 'send_original',
  auto_delete_original_after_convert: false,
  auto_delete_converted_after_send: false,
  auto_delete_original_after_send: false,
};

test('设置页保存并持久化各项配置', async ({ page }) => {
  await login(page);
  await page.goto('/settings');
  await expect(
    page.getByRole('heading', { name: '设置', exact: true }),
  ).toBeVisible();

  const preferences = page.locator('#preferences');
  await page.locator('#send-target-display-mode').selectOption('id');
  await preferences.getByRole('button', { name: '保存' }).click();
  await expect(page.getByText('设置已保存').last()).toBeVisible();

  const basicConfig = page.locator('#basic-config');
  await expect(page.locator('#max-send-concurrency')).toHaveValue('3');
  await page.locator('#max-recording-concurrency').fill('2');
  await page.locator('#max-convert-concurrency').fill('3');
  await page.locator('#max-send-concurrency').fill('4');
  await page.locator('#queue-cleanup-days').fill('14');
  await page.locator('#convert-failure-action').selectOption('fail');
  await page.locator('#single-file-size-percent').fill('80');
  await expect(page.getByText(/当前预估: 1\.56 GB/)).toBeVisible();
  await expect(page.getByText(/当前预估: 3\.13 GB/)).toBeVisible();
  await page.locator('#premium-4gb-upload').click();
  await expect(page.locator('#premium-4gb-upload')).toHaveAttribute(
    'aria-checked',
    'false',
  );
  await basicConfig.getByRole('button', { name: '保存' }).click();
  await expect(page.getByText('设置已保存').last()).toBeVisible();

  const monitorDefaults = page.locator('#monitor-defaults');
  await page.locator('#monitor-interval').fill('45');
  await page.locator('#settings-auto-delete-original-after-convert').click();
  await expect(
    page.locator('#settings-auto-delete-original-after-send'),
  ).toBeDisabled();
  await page.locator('#settings-auto-delete-converted-after-send').click();
  await monitorDefaults.getByRole('button', { name: '保存' }).click();
  await expect(page.getByText('设置已保存').last()).toBeVisible();

  await page.reload();
  await expect(page.locator('#send-target-display-mode')).toHaveValue('id');
  await expect(page.locator('#max-recording-concurrency')).toHaveValue('2');
  await expect(page.locator('#max-convert-concurrency')).toHaveValue('3');
  await expect(page.locator('#max-send-concurrency')).toHaveValue('4');
  await expect(page.locator('#queue-cleanup-days')).toHaveValue('14');
  await expect(page.locator('#convert-failure-action')).toHaveValue('fail');
  await expect(page.locator('#single-file-size-percent')).toHaveValue('80');
  await expect(page.locator('#premium-4gb-upload')).toHaveAttribute(
    'aria-checked',
    'false',
  );
  await expect(page.locator('#monitor-interval')).toHaveValue('45');
  await expect(
    page.locator('#settings-auto-delete-original-after-convert'),
  ).toHaveAttribute('aria-checked', 'true');
  await expect(
    page.locator('#settings-auto-delete-converted-after-send'),
  ).toHaveAttribute('aria-checked', 'true');
  await expect(
    page.locator('#settings-auto-delete-original-after-send'),
  ).toHaveAttribute('aria-checked', 'false');

  const restored = await page.request.put('/api/settings', {
    data: defaultSettings,
  });
  expect(restored.ok()).toBeTruthy();
});
