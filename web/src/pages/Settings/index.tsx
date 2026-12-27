import PageHeader from '@/components/PageHeader';
import StatusText from '@/components/StatusText';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Skeleton } from '@/components/ui/skeleton';
import { Switch } from '@/components/ui/switch';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import {
  api,
  type ConvertFailureAction,
  type Settings,
  type TargetDisplayMode,
} from '@/services/api';
import { errorMessage } from '@/utils/format';
import { cn } from '@/lib/utils';
import { Loader2, Save } from 'lucide-react';
import { useCallback, useEffect, useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { toast } from 'sonner';

interface SettingsFormValues {
  convert_to_mp4: boolean;
  convert_failure_action: ConvertFailureAction;
  max_recording_concurrency: number;
  max_convert_concurrency: number;
  max_send_concurrency: number;
  queue_cleanup_days: number;
  monitor_interval_seconds: number;
  send_target_display_mode: TargetDisplayMode;
  ffmpeg_path: string;
  auto_delete_original_after_convert: boolean;
  auto_delete_converted_after_send: boolean;
  auto_delete_original_after_send: boolean;
}

type FfmpegMode = 'auto' | 'manual';

const selectClassName =
  'flex h-8 w-40 rounded-lg border border-input bg-transparent px-2.5 py-1 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 dark:bg-input/30';

function normalizeNumber(value: number, fallback: number): number {
  return Number.isFinite(value) ? value : fallback;
}

function formatFfmpegVersion(version: string): string {
  const raw = version.replace(/^n(?=\d)/, '');
  const parts = raw.split('-');
  const date = parts[parts.length - 1];
  return /^\d{8}$/.test(date) ? `${parts[0]} ${date}` : parts[0];
}

export default function SettingsPage() {
  const form = useForm<SettingsFormValues>({
    defaultValues: {
      convert_to_mp4: false,
      convert_failure_action: 'send_original',
      max_recording_concurrency: 0,
      max_convert_concurrency: 1,
      max_send_concurrency: 0,
      queue_cleanup_days: 7,
      monitor_interval_seconds: 30,
      send_target_display_mode: 'name',
      ffmpeg_path: '',
      auto_delete_original_after_convert: false,
      auto_delete_converted_after_send: false,
      auto_delete_original_after_send: false,
    },
  });
  const [settings, setSettings] = useState<Settings | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState<
    'preferences' | 'basic' | 'monitor' | null
  >(null);
  const [ffmpegMode, setFfmpegMode] = useState<FfmpegMode>('auto');

  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      const data = await api.getSettings();
      setSettings(data);
      setFfmpegMode(data.ffmpeg_path ? 'manual' : 'auto');
      form.reset({
        convert_to_mp4: data.convert_to_mp4,
        convert_failure_action: data.convert_failure_action,
        max_recording_concurrency: data.max_recording_concurrency,
        max_convert_concurrency: data.max_convert_concurrency,
        max_send_concurrency: data.max_send_concurrency,
        queue_cleanup_days: data.queue_cleanup_days,
        monitor_interval_seconds: data.monitor_interval_seconds,
        send_target_display_mode: data.send_target_display_mode,
        ffmpeg_path: data.ffmpeg_path,
        auto_delete_original_after_convert:
          data.auto_delete_original_after_convert,
        auto_delete_converted_after_send: data.auto_delete_converted_after_send,
        auto_delete_original_after_send: data.auto_delete_original_after_convert
          ? false
          : data.auto_delete_original_after_send,
      });
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setLoading(false);
    }
  }, [form]);

  useEffect(() => {
    refresh();
  }, [refresh]);

  const handleSavePreferences = form.handleSubmit(async (values) => {
    setSaving('preferences');
    try {
      const data = await api.updateSettings({
        convert_to_mp4: settings?.convert_to_mp4 ?? false,
        convert_failure_action:
          settings?.convert_failure_action ?? 'send_original',
        max_recording_concurrency: settings?.max_recording_concurrency ?? 0,
        max_convert_concurrency: settings?.max_convert_concurrency ?? 1,
        max_send_concurrency: settings?.max_send_concurrency ?? 0,
        queue_cleanup_days: settings?.queue_cleanup_days ?? 7,
        monitor_interval_seconds: settings?.monitor_interval_seconds ?? 30,
        send_target_display_mode: values.send_target_display_mode ?? 'name',
        ffmpeg_path: settings?.ffmpeg_path ?? '',
        auto_delete_original_after_convert:
          settings?.auto_delete_original_after_convert ?? false,
        auto_delete_converted_after_send:
          settings?.auto_delete_converted_after_send ?? false,
        auto_delete_original_after_send:
          settings?.auto_delete_original_after_send ?? false,
      });
      setSettings(data);
      form.setValue('send_target_display_mode', data.send_target_display_mode);
      toast.success('设置已保存');
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setSaving(null);
    }
  });

  const handleSaveBasic = form.handleSubmit(async (values) => {
    setSaving('basic');
    try {
      const data = await api.updateSettings({
        convert_to_mp4: settings?.convert_to_mp4 ?? false,
        convert_failure_action:
          settings?.convert_failure_action ?? 'send_original',
        max_recording_concurrency: normalizeNumber(
          Number(values.max_recording_concurrency),
          0,
        ),
        max_convert_concurrency: normalizeNumber(
          Number(values.max_convert_concurrency),
          1,
        ),
        max_send_concurrency: normalizeNumber(
          Number(values.max_send_concurrency),
          0,
        ),
        queue_cleanup_days: normalizeNumber(
          Number(values.queue_cleanup_days),
          7,
        ),
        monitor_interval_seconds: settings?.monitor_interval_seconds ?? 30,
        send_target_display_mode: settings?.send_target_display_mode ?? 'name',
        ffmpeg_path: ffmpegMode === 'manual' ? (values.ffmpeg_path ?? '') : '',
        auto_delete_original_after_convert: Boolean(
          values.auto_delete_original_after_convert,
        ),
        auto_delete_converted_after_send: Boolean(
          values.auto_delete_converted_after_send,
        ),
        auto_delete_original_after_send: Boolean(
          values.auto_delete_original_after_convert,
        )
          ? false
          : Boolean(values.auto_delete_original_after_send),
      });
      setSettings(data);
      setFfmpegMode(data.ffmpeg_path ? 'manual' : 'auto');
      form.setValue('convert_failure_action', data.convert_failure_action);
      form.setValue(
        'max_recording_concurrency',
        data.max_recording_concurrency,
      );
      form.setValue('max_convert_concurrency', data.max_convert_concurrency);
      form.setValue('max_send_concurrency', data.max_send_concurrency);
      form.setValue('queue_cleanup_days', data.queue_cleanup_days);
      form.setValue('monitor_interval_seconds', data.monitor_interval_seconds);
      form.setValue('send_target_display_mode', data.send_target_display_mode);
      form.setValue('ffmpeg_path', data.ffmpeg_path);
      form.setValue(
        'auto_delete_original_after_convert',
        data.auto_delete_original_after_convert,
      );
      form.setValue(
        'auto_delete_converted_after_send',
        data.auto_delete_converted_after_send,
      );
      form.setValue(
        'auto_delete_original_after_send',
        data.auto_delete_original_after_send,
      );
      toast.success('设置已保存');
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setSaving(null);
    }
  });

  const handleSaveMonitor = form.handleSubmit(async (values) => {
    setSaving('monitor');
    try {
      const data = await api.updateSettings({
        convert_to_mp4: Boolean(values.convert_to_mp4),
        convert_failure_action:
          values.convert_failure_action ?? 'send_original',
        max_recording_concurrency: settings?.max_recording_concurrency ?? 0,
        max_convert_concurrency: settings?.max_convert_concurrency ?? 1,
        max_send_concurrency: settings?.max_send_concurrency ?? 0,
        queue_cleanup_days: settings?.queue_cleanup_days ?? 7,
        monitor_interval_seconds: normalizeNumber(
          Number(values.monitor_interval_seconds),
          30,
        ),
        send_target_display_mode: settings?.send_target_display_mode ?? 'name',
        ffmpeg_path: settings?.ffmpeg_path ?? '',
        auto_delete_original_after_convert:
          settings?.auto_delete_original_after_convert ?? false,
        auto_delete_converted_after_send:
          settings?.auto_delete_converted_after_send ?? false,
        auto_delete_original_after_send:
          settings?.auto_delete_original_after_send ?? false,
      });
      setSettings(data);
      form.setValue('convert_to_mp4', data.convert_to_mp4);
      form.setValue('convert_failure_action', data.convert_failure_action);
      form.setValue(
        'max_recording_concurrency',
        data.max_recording_concurrency,
      );
      form.setValue('max_convert_concurrency', data.max_convert_concurrency);
      form.setValue('max_send_concurrency', data.max_send_concurrency);
      form.setValue('queue_cleanup_days', data.queue_cleanup_days);
      form.setValue('monitor_interval_seconds', data.monitor_interval_seconds);
      form.setValue('send_target_display_mode', data.send_target_display_mode);
      form.setValue(
        'auto_delete_original_after_convert',
        data.auto_delete_original_after_convert,
      );
      form.setValue(
        'auto_delete_converted_after_send',
        data.auto_delete_converted_after_send,
      );
      form.setValue(
        'auto_delete_original_after_send',
        data.auto_delete_original_after_send,
      );
      toast.success('设置已保存');
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setSaving(null);
    }
  });

  const ffmpegAvailable = settings?.ffmpeg_status === 'available';
  const convertToMP4 = form.watch('convert_to_mp4');
  const autoDeleteOriginalAfterConvert = form.watch(
    'auto_delete_original_after_convert',
  );

  return (
    <div className="mx-auto w-full max-w-6xl">
      <PageHeader title="设置" />
      <div className="flex items-start gap-8">
        <div className="min-w-0 flex-1">
          {loading ? (
            <div className="flex flex-col gap-6">
              <div className="flex flex-col gap-4">
                <Skeleton className="h-5 w-20" />
                <Skeleton className="h-4 w-56" />
                <div className="flex flex-col gap-1.5">
                  <Skeleton className="h-4 w-20" />
                  <Skeleton className="h-8 w-full" />
                </div>
              </div>
              <div className="flex flex-col gap-4">
                <Skeleton className="h-5 w-24" />
                <div className="flex flex-col gap-1.5">
                  <Skeleton className="h-4 w-32" />
                  <Skeleton className="h-[18px] w-8 rounded-full" />
                </div>
              </div>
              <Skeleton className="h-8 w-16" />
            </div>
          ) : (
            <div className="flex flex-col gap-6">
              <form onSubmit={handleSavePreferences}>
                <section
                  id="preferences"
                  className="flex scroll-mt-6 flex-col gap-3"
                >
                  <h2 className="text-base font-medium">偏好</h2>
                  <div className="rounded-lg border">
                    <div className="flex h-10 items-center border-b bg-muted/50 px-4 text-sm font-medium">
                      显示偏好
                    </div>
                    <div className="flex items-center justify-between gap-4 p-4">
                      <div className="flex flex-col gap-1">
                        <Label htmlFor="send-target-display-mode">
                          发送目标
                        </Label>
                        <p className="text-xs text-muted-foreground">
                          控制监听目标"发送到"中所选账号/目标里目标的显示方式:
                          显示名字时展示频道/群组名称, 显示 ID 时展示会话 ID.
                        </p>
                      </div>
                      <Controller
                        control={form.control}
                        name="send_target_display_mode"
                        render={({ field }) => (
                          <select
                            id="send-target-display-mode"
                            value={field.value}
                            onChange={field.onChange}
                            className={selectClassName}
                          >
                            <option value="name">显示名字</option>
                            <option value="id">显示 ID</option>
                          </select>
                        )}
                      />
                    </div>
                  </div>
                  <div className="flex justify-end">
                    <Button type="submit" disabled={saving !== null}>
                      {saving === 'preferences' ? (
                        <Loader2 className="animate-spin" />
                      ) : (
                        <Save />
                      )}
                      保存
                    </Button>
                  </div>
                </section>
              </form>
              <form onSubmit={handleSaveBasic}>
                <section
                  id="basic-config"
                  className="flex scroll-mt-6 flex-col gap-3"
                >
                  <h2 className="text-base font-medium">基础配置</h2>
                  <div className="rounded-lg border">
                    <div className="flex h-10 items-center border-b bg-muted/50 px-4 text-sm font-medium">
                      FFmpeg 配置
                    </div>
                    <div className="p-4">
                      <div className="flex flex-col gap-4 px-1">
                        <div className="flex items-center justify-between gap-4 text-sm">
                          <span className="shrink-0 font-medium">
                            FFmpeg状态
                          </span>
                          {settings?.ffmpeg_status === 'available' ? (
                            settings.ffmpeg_version ? (
                              <Tooltip>
                                <TooltipTrigger asChild>
                                  <span tabIndex={0} className="inline-flex">
                                    <StatusText tone="success">
                                      正常 (version:{' '}
                                      {formatFfmpegVersion(
                                        settings.ffmpeg_version,
                                      )}
                                      )
                                    </StatusText>
                                  </span>
                                </TooltipTrigger>
                                <TooltipContent>
                                  {settings.ffmpeg_version}
                                </TooltipContent>
                              </Tooltip>
                            ) : (
                              <StatusText tone="success">正常</StatusText>
                            )
                          ) : settings?.ffmpeg_status === 'missing' ? (
                            <StatusText tone="muted">未检测到</StatusText>
                          ) : (
                            <Tooltip>
                              <TooltipTrigger asChild>
                                <span tabIndex={0} className="inline-flex">
                                  <StatusText tone="danger">异常</StatusText>
                                </span>
                              </TooltipTrigger>
                              <TooltipContent>
                                {settings?.ffmpeg_error || 'FFmpeg 异常'}
                              </TooltipContent>
                            </Tooltip>
                          )}
                        </div>
                        <div className="flex items-center justify-between gap-4">
                          <Label htmlFor="ffmpeg-mode">配置方式</Label>
                          <select
                            id="ffmpeg-mode"
                            value={ffmpegMode}
                            onChange={(event) =>
                              setFfmpegMode(event.target.value as FfmpegMode)
                            }
                            className={selectClassName}
                          >
                            <option value="auto">自动检测</option>
                            <option value="manual">手动配置</option>
                          </select>
                        </div>
                      </div>
                      <div
                        className={cn(
                          'grid transition-all duration-200 ease-out',
                          ffmpegMode === 'manual'
                            ? 'grid-rows-[1fr] opacity-100'
                            : 'grid-rows-[0fr] opacity-0',
                        )}
                        aria-hidden={ffmpegMode !== 'manual'}
                        inert={ffmpegMode !== 'manual'}
                      >
                        <div className="overflow-hidden">
                          <div className="flex items-center justify-between gap-4 px-1 pt-4 pb-1">
                            <Label htmlFor="ffmpeg-path">FFmpeg 路径</Label>
                            <Input
                              id="ffmpeg-path"
                              className="w-40"
                              {...form.register('ffmpeg_path')}
                            />
                          </div>
                        </div>
                      </div>
                    </div>
                  </div>
                  <div className="rounded-lg border">
                    <div className="flex h-10 items-center border-b bg-muted/50 px-4 text-sm font-medium">
                      队列管理
                    </div>
                    <div className="p-4">
                      <div className="flex flex-col gap-4 px-1">
                        <p className="text-xs text-muted-foreground">
                          并发数设为 0 表示不限制.
                        </p>
                        <div className="flex items-center justify-between gap-4">
                          <Label htmlFor="max-recording-concurrency">
                            最大录制并发
                          </Label>
                          <Input
                            id="max-recording-concurrency"
                            type="number"
                            min={0}
                            max={16}
                            step={1}
                            required
                            className="w-40"
                            {...form.register('max_recording_concurrency', {
                              valueAsNumber: true,
                            })}
                          />
                        </div>
                        <div className="flex items-center justify-between gap-4">
                          <Label htmlFor="max-convert-concurrency">
                            最大转码并发
                          </Label>
                          <Input
                            id="max-convert-concurrency"
                            type="number"
                            min={0}
                            max={16}
                            step={1}
                            required
                            className="w-40"
                            {...form.register('max_convert_concurrency', {
                              valueAsNumber: true,
                            })}
                          />
                        </div>
                        <div className="flex items-center justify-between gap-4">
                          <Label htmlFor="max-send-concurrency">
                            最大发送并发
                          </Label>
                          <Input
                            id="max-send-concurrency"
                            type="number"
                            min={0}
                            max={16}
                            step={1}
                            required
                            className="w-40"
                            {...form.register('max_send_concurrency', {
                              valueAsNumber: true,
                            })}
                          />
                        </div>
                        <div className="flex items-center justify-between gap-4">
                          <Label htmlFor="queue-cleanup-days">
                            定期清理已完成队列
                          </Label>
                          <div className="relative w-40 shrink-0">
                            <Input
                              id="queue-cleanup-days"
                              type="number"
                              min={1}
                              max={365}
                              step={1}
                              required
                              className="pr-8"
                              {...form.register('queue_cleanup_days', {
                                valueAsNumber: true,
                              })}
                            />
                            <span className="pointer-events-none absolute top-1/2 right-2.5 -translate-y-1/2 text-sm text-muted-foreground">
                              天
                            </span>
                          </div>
                        </div>
                      </div>
                    </div>
                  </div>
                  <div className="rounded-lg border">
                    <div className="flex h-10 items-center border-b bg-muted/50 px-4 text-sm font-medium">
                      自动清理
                    </div>
                    <div className="p-4">
                      <div className="flex flex-col gap-4 px-1">
                        <div className="flex items-center justify-between gap-4">
                          <Label htmlFor="auto-delete-original-after-convert">
                            转码完成后自动删除原始文件
                          </Label>
                          <Controller
                            control={form.control}
                            name="auto_delete_original_after_convert"
                            render={({ field }) => (
                              <Switch
                                id="auto-delete-original-after-convert"
                                checked={field.value}
                                onCheckedChange={(checked) => {
                                  field.onChange(checked);
                                  if (checked) {
                                    form.setValue(
                                      'auto_delete_original_after_send',
                                      false,
                                    );
                                  }
                                }}
                              />
                            )}
                          />
                        </div>
                        <div className="flex items-center justify-between gap-4">
                          <Label htmlFor="auto-delete-converted-after-send">
                            发送完成后自动删除转码文件
                          </Label>
                          <Controller
                            control={form.control}
                            name="auto_delete_converted_after_send"
                            render={({ field }) => (
                              <Switch
                                id="auto-delete-converted-after-send"
                                checked={field.value}
                                onCheckedChange={field.onChange}
                              />
                            )}
                          />
                        </div>
                        <div className="flex items-center justify-between gap-4">
                          <Label
                            htmlFor="auto-delete-original-after-send"
                            className={cn(
                              autoDeleteOriginalAfterConvert &&
                                'text-muted-foreground',
                            )}
                          >
                            发送完成后自动删除原始文件
                          </Label>
                          <Controller
                            control={form.control}
                            name="auto_delete_original_after_send"
                            render={({ field }) => (
                              <Switch
                                id="auto-delete-original-after-send"
                                checked={field.value}
                                disabled={autoDeleteOriginalAfterConvert}
                                onCheckedChange={field.onChange}
                              />
                            )}
                          />
                        </div>
                      </div>
                    </div>
                  </div>
                  <div className="flex justify-end">
                    <Button type="submit" disabled={saving !== null}>
                      {saving === 'basic' ? (
                        <Loader2 className="animate-spin" />
                      ) : (
                        <Save />
                      )}
                      保存
                    </Button>
                  </div>
                </section>
              </form>
              <form onSubmit={handleSaveMonitor}>
                <section
                  id="monitor-defaults"
                  className="flex scroll-mt-6 flex-col gap-3"
                >
                  <h2 className="text-base font-medium">监听默认配置</h2>
                  <div className="rounded-lg border">
                    <div className="flex h-10 items-center border-b bg-muted/50 px-4 text-sm font-medium">
                      基础配置
                    </div>
                    <div className="flex items-center justify-between gap-4 p-4">
                      <div className="flex flex-col gap-1 px-1">
                        <Label htmlFor="monitor-interval">监听间隔</Label>
                        <p className="text-xs text-muted-foreground">
                          每隔指定秒数检测一次直播状态, 间隔越短开播发现越及时,
                          但检测请求也会更多.
                        </p>
                      </div>
                      <div className="relative w-40 shrink-0">
                        <Input
                          id="monitor-interval"
                          type="number"
                          min={1}
                          max={3600}
                          step={1}
                          required
                          className="pr-8"
                          {...form.register('monitor_interval_seconds', {
                            valueAsNumber: true,
                          })}
                        />
                        <span className="pointer-events-none absolute top-1/2 right-2.5 -translate-y-1/2 text-sm text-muted-foreground">
                          秒
                        </span>
                      </div>
                    </div>
                  </div>
                  <div className="rounded-lg border">
                    <div className="flex h-10 items-center border-b bg-muted/50 px-4 text-sm font-medium">
                      转码设置
                    </div>
                    <div
                      className={cn('p-4', !ffmpegAvailable && 'opacity-60')}
                    >
                      <div className="flex items-center justify-between gap-4 px-1">
                        <Label
                          htmlFor="convert-to-mp4"
                          className={cn(
                            !ffmpegAvailable && 'text-muted-foreground',
                          )}
                        >
                          转为 MP4 后再发送
                        </Label>
                        <Controller
                          control={form.control}
                          name="convert_to_mp4"
                          render={({ field }) => (
                            <Switch
                              id="convert-to-mp4"
                              checked={field.value}
                              disabled={!ffmpegAvailable}
                              onCheckedChange={field.onChange}
                            />
                          )}
                        />
                      </div>
                      <div
                        className={cn(
                          'grid transition-all duration-200 ease-out',
                          convertToMP4
                            ? 'grid-rows-[1fr] opacity-100'
                            : 'grid-rows-[0fr] opacity-0',
                        )}
                        aria-hidden={!convertToMP4}
                        inert={!convertToMP4}
                      >
                        <div className="overflow-hidden">
                          <div className="flex flex-col gap-4 px-1 pt-4 pb-1">
                            <div className="flex items-center justify-between gap-4">
                              <Label htmlFor="convert-failure-action">
                                转码失败处理
                              </Label>
                              <Controller
                                control={form.control}
                                name="convert_failure_action"
                                render={({ field }) => (
                                  <select
                                    id="convert-failure-action"
                                    value={field.value}
                                    disabled={!ffmpegAvailable}
                                    onChange={field.onChange}
                                    className={selectClassName}
                                  >
                                    <option value="send_original">
                                      发送原文件
                                    </option>
                                    <option value="queue">加入等待队列</option>
                                  </select>
                                )}
                              />
                            </div>
                          </div>
                        </div>
                      </div>
                      {!ffmpegAvailable ? (
                        <p className="mt-2 px-1 text-xs text-muted-foreground">
                          此功能依赖 FFmpeg, 请先配置 FFmpeg
                        </p>
                      ) : null}
                    </div>
                  </div>
                  <div className="flex justify-end">
                    <Button type="submit" disabled={saving !== null}>
                      {saving === 'monitor' ? (
                        <Loader2 className="animate-spin" />
                      ) : (
                        <Save />
                      )}
                      保存
                    </Button>
                  </div>
                </section>
              </form>
            </div>
          )}
        </div>
        <nav
          aria-label="目录"
          className="sticky top-6 hidden w-40 shrink-0 lg:block"
        >
          <div className="mb-2 text-sm font-medium">目录</div>
          <ul className="flex flex-col gap-1 text-sm text-muted-foreground">
            <li>
              <a href="#preferences" className="hover:text-foreground">
                偏好
              </a>
            </li>
            <li>
              <a href="#basic-config" className="hover:text-foreground">
                基础配置
              </a>
            </li>
            <li>
              <a href="#monitor-defaults" className="hover:text-foreground">
                监听默认配置
              </a>
            </li>
          </ul>
        </nav>
      </div>
    </div>
  );
}
