import AutoCleanupFields, {
  type AutoCleanupValues,
} from '@/components/AutoCleanupFields';
import PageHeader from '@/components/PageHeader';
import StatusText from '@/components/StatusText';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Skeleton } from '@/components/ui/skeleton';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import {
  api,
  type ConvertFailureAction,
  type CustomVariable,
  type Settings,
  type TargetDisplayMode,
} from '@/services/api';
import { errorMessage, formatBytes } from '@/utils/format';
import { cn } from '@/lib/utils';
import { Loader2, Plus, Save, Trash2 } from 'lucide-react';
import { useCallback, useEffect, useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { toast } from 'sonner';

interface SettingsFormValues {
  max_recording_concurrency: number;
  max_convert_concurrency: number;
  max_send_concurrency: number;
  queue_cleanup_days: number;
  premium_4gb_upload: boolean;
  single_file_size_percent: number;
  monitor_interval_seconds: number;
  send_target_display_mode: TargetDisplayMode;
  ffmpeg_path: string;
  convert_failure_action: ConvertFailureAction;
  auto_delete_original_after_convert: boolean;
  auto_delete_converted_after_send: boolean;
  auto_delete_original_after_send: boolean;
  filename_template: string;
  description_template: string;
}

type FfmpegMode = 'auto' | 'manual';

interface TemplateVariable {
  token: string;
  label: string;
}

const DEFAULT_FILENAME_TEMPLATE =
  '[{四位年}-{月}-{日} {时}-{分}-{秒}][{主播名}][{房间名}]';
const DEFAULT_DESCRIPTION_TEMPLATE = '{主播名} - {房间名}\n{文件名}';

const TEMPLATE_VARIABLES: TemplateVariable[] = [
  { token: '{主播名}', label: '主播名' },
  { token: '{房间名}', label: '房间名' },
  { token: '{平台}', label: '平台' },
  { token: '{四位年}', label: '四位年' },
  { token: '{月}', label: '月 (01)' },
  { token: '{日}', label: '日 (01)' },
  { token: '{日期-天}', label: '日期-天 (2026-1-1)' },
  { token: '{日期-秒}', label: '日期-秒 (2026-1-1 12:00:10)' },
  { token: '{时}', label: '时 (00-23)' },
  { token: '{分}', label: '分 (00-59)' },
  { token: '{秒}', label: '秒 (00-59)' },
  { token: '{时间}', label: '时间 (12:00:10)' },
  { token: '{时间戳}', label: 'Unix 时间戳' },
  { token: '{日期紧凑}', label: '日期紧凑 (20260101)' },
];

function TemplateVariableList({
  variables,
}: {
  variables: TemplateVariable[];
}) {
  if (variables.length === 0) {
    return null;
  }
  return (
    <div className="flex flex-wrap gap-1.5">
      {variables.map((variable) => (
        <span
          key={variable.token}
          className="inline-flex items-center gap-1 rounded-md border bg-muted/40 px-2 py-1 text-xs"
          title={variable.label}
        >
          <code className="font-mono">{variable.token}</code>
          <span className="text-muted-foreground">{variable.label}</span>
        </span>
      ))}
    </div>
  );
}

const SINGLE_FILE_SIZE_MIN = 10;
const SINGLE_FILE_SIZE_MAX = 95;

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
      filename_template: DEFAULT_FILENAME_TEMPLATE,
      description_template: DEFAULT_DESCRIPTION_TEMPLATE,
    },
  });
  const [settings, setSettings] = useState<Settings | null>(null);
  const [customVariables, setCustomVariables] = useState<CustomVariable[]>([]);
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
      setCustomVariables(data.custom_variables ?? []);
      setFfmpegMode(data.ffmpeg_path ? 'manual' : 'auto');
      form.reset({
        max_recording_concurrency: data.max_recording_concurrency,
        max_convert_concurrency: data.max_convert_concurrency,
        max_send_concurrency: data.max_send_concurrency,
        queue_cleanup_days: data.queue_cleanup_days,
        premium_4gb_upload: data.premium_4gb_upload,
        single_file_size_percent: data.single_file_size_percent,
        monitor_interval_seconds: data.monitor_interval_seconds,
        send_target_display_mode: data.send_target_display_mode,
        ffmpeg_path: data.ffmpeg_path,
        convert_failure_action: data.convert_failure_action ?? 'send_original',
        auto_delete_original_after_convert:
          data.auto_delete_original_after_convert,
        auto_delete_converted_after_send: data.auto_delete_converted_after_send,
        auto_delete_original_after_send: data.auto_delete_original_after_convert
          ? false
          : data.auto_delete_original_after_send,
        filename_template: data.filename_template || DEFAULT_FILENAME_TEMPLATE,
        description_template:
          data.description_template ?? DEFAULT_DESCRIPTION_TEMPLATE,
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
        max_recording_concurrency: settings?.max_recording_concurrency ?? 0,
        max_convert_concurrency: settings?.max_convert_concurrency ?? 1,
        max_send_concurrency: settings?.max_send_concurrency ?? 3,
        queue_cleanup_days: settings?.queue_cleanup_days ?? 7,
        premium_4gb_upload: settings?.premium_4gb_upload ?? true,
        single_file_size_percent: settings?.single_file_size_percent ?? 90,
        monitor_interval_seconds: settings?.monitor_interval_seconds ?? 30,
        send_target_display_mode: values.send_target_display_mode ?? 'name',
        ffmpeg_path: settings?.ffmpeg_path ?? '',
        convert_failure_action:
          settings?.convert_failure_action ?? 'send_original',
        auto_delete_original_after_convert:
          settings?.auto_delete_original_after_convert ?? false,
        auto_delete_converted_after_send:
          settings?.auto_delete_converted_after_send ?? false,
        auto_delete_original_after_send:
          settings?.auto_delete_original_after_send ?? false,
        filename_template:
          settings?.filename_template ?? DEFAULT_FILENAME_TEMPLATE,
        description_template:
          settings?.description_template ?? DEFAULT_DESCRIPTION_TEMPLATE,
        custom_variables: settings?.custom_variables ?? [],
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
    const normalizedVariables: CustomVariable[] = [];
    const seenKeys = new Set<string>();
    for (const variable of customVariables) {
      const key = variable.key.trim();
      const label = variable.label.trim();
      if (!key && !label) {
        continue;
      }
      if (!/^[a-z]+$/.test(key)) {
        toast.error('自定义变量名只能包含小写字母');
        return;
      }
      if (!label) {
        toast.error('自定义变量显示名称不能为空');
        return;
      }
      if (seenKeys.has(key)) {
        toast.error('自定义变量名不能重复');
        return;
      }
      seenKeys.add(key);
      normalizedVariables.push({ key, label });
    }
    setSaving('basic');
    try {
      const data = await api.updateSettings({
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
          3,
        ),
        queue_cleanup_days: normalizeNumber(
          Number(values.queue_cleanup_days),
          7,
        ),
        premium_4gb_upload: Boolean(values.premium_4gb_upload),
        single_file_size_percent: normalizeNumber(
          Number(values.single_file_size_percent),
          90,
        ),
        monitor_interval_seconds: settings?.monitor_interval_seconds ?? 30,
        send_target_display_mode: settings?.send_target_display_mode ?? 'name',
        ffmpeg_path: ffmpegMode === 'manual' ? (values.ffmpeg_path ?? '') : '',
        convert_failure_action:
          values.convert_failure_action ?? 'send_original',
        auto_delete_original_after_convert:
          settings?.auto_delete_original_after_convert ?? false,
        auto_delete_converted_after_send:
          settings?.auto_delete_converted_after_send ?? false,
        auto_delete_original_after_send:
          settings?.auto_delete_original_after_send ?? false,
        filename_template:
          values.filename_template?.trim() || DEFAULT_FILENAME_TEMPLATE,
        description_template: values.description_template ?? '',
        custom_variables: normalizedVariables,
      });
      setSettings(data);
      setCustomVariables(data.custom_variables ?? []);
      form.setValue('filename_template', data.filename_template);
      form.setValue('description_template', data.description_template);
      setFfmpegMode(data.ffmpeg_path ? 'manual' : 'auto');
      form.setValue(
        'max_recording_concurrency',
        data.max_recording_concurrency,
      );
      form.setValue('max_convert_concurrency', data.max_convert_concurrency);
      form.setValue('max_send_concurrency', data.max_send_concurrency);
      form.setValue('queue_cleanup_days', data.queue_cleanup_days);
      form.setValue('premium_4gb_upload', data.premium_4gb_upload);
      form.setValue(
        'single_file_size_percent',
        data.single_file_size_percent,
      );
      form.setValue('monitor_interval_seconds', data.monitor_interval_seconds);
      form.setValue('send_target_display_mode', data.send_target_display_mode);
      form.setValue('ffmpeg_path', data.ffmpeg_path);
      form.setValue('convert_failure_action', data.convert_failure_action);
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
        max_recording_concurrency: settings?.max_recording_concurrency ?? 0,
        max_convert_concurrency: settings?.max_convert_concurrency ?? 1,
        max_send_concurrency: settings?.max_send_concurrency ?? 3,
        queue_cleanup_days: settings?.queue_cleanup_days ?? 7,
        premium_4gb_upload: settings?.premium_4gb_upload ?? true,
        single_file_size_percent: settings?.single_file_size_percent ?? 90,
        monitor_interval_seconds: normalizeNumber(
          Number(values.monitor_interval_seconds),
          30,
        ),
        send_target_display_mode: settings?.send_target_display_mode ?? 'name',
        ffmpeg_path: settings?.ffmpeg_path ?? '',
        convert_failure_action:
          settings?.convert_failure_action ?? 'send_original',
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
        filename_template:
          settings?.filename_template ?? DEFAULT_FILENAME_TEMPLATE,
        description_template:
          settings?.description_template ?? DEFAULT_DESCRIPTION_TEMPLATE,
        custom_variables: settings?.custom_variables ?? [],
      });
      setSettings(data);
      form.setValue(
        'max_recording_concurrency',
        data.max_recording_concurrency,
      );
      form.setValue('max_convert_concurrency', data.max_convert_concurrency);
      form.setValue('max_send_concurrency', data.max_send_concurrency);
      form.setValue('queue_cleanup_days', data.queue_cleanup_days);
      form.setValue('premium_4gb_upload', data.premium_4gb_upload);
      form.setValue(
        'single_file_size_percent',
        data.single_file_size_percent,
      );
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

  const singleFileSizePercent = Number(
    form.watch('single_file_size_percent'),
  );
  const singleFileSizeValid =
    Number.isFinite(singleFileSizePercent) &&
    singleFileSizePercent >= SINGLE_FILE_SIZE_MIN &&
    singleFileSizePercent <= SINGLE_FILE_SIZE_MAX;
  const standardEstimatedFileSize = singleFileSizeValid
    ? formatBytes(
        (2000 * 1024 * 1024 * singleFileSizePercent) / 100,
      )
    : '-';
  const premiumEstimatedFileSize = singleFileSizeValid
    ? formatBytes(
        (4000 * 1024 * 1024 * singleFileSizePercent) / 100,
      )
    : '-';

  const autoCleanupValues: AutoCleanupValues = {
    auto_delete_original_after_convert: form.watch(
      'auto_delete_original_after_convert',
    ),
    auto_delete_converted_after_send: form.watch(
      'auto_delete_converted_after_send',
    ),
    auto_delete_original_after_send: form.watch(
      'auto_delete_original_after_send',
    ),
  };
  const customTokenVariables = customVariables
    .map((variable): TemplateVariable | null => {
      const key = variable.key.trim();
      if (!/^[a-z]+$/.test(key)) {
        return null;
      }
      return { token: `{${key}}`, label: variable.label.trim() || key };
    })
    .filter((variable): variable is TemplateVariable => variable !== null);
  const filenameVariables = [...TEMPLATE_VARIABLES, ...customTokenVariables];
  const descriptionVariables = [
    ...TEMPLATE_VARIABLES,
    { token: '{文件名}', label: '文件名' },
    ...customTokenVariables,
  ];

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
                        <div className="flex items-center justify-between gap-4">
                          <Label htmlFor="convert-failure-action">
                            转码失败处理
                          </Label>
                          <select
                            id="convert-failure-action"
                            className={selectClassName}
                            {...form.register('convert_failure_action')}
                          >
                            <option value="send_original">发送源文件</option>
                            <option value="fail">失败</option>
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
                      单文件大小
                    </div>
                    <div className="p-4">
                      <div className="flex flex-col gap-4 px-1">
                        <div className="flex items-center justify-between gap-4">
                          <div className="flex flex-col gap-1">
                            <Label htmlFor="premium-4gb-upload">
                              Premium 大文件上传
                            </Label>
                            <p className="text-xs text-muted-foreground">
                              {`开启后 Telegram Premium 账号可上传最大 4GB 单文件, 当前预估: ${premiumEstimatedFileSize}; 关闭后统一按 2GB 限制.`}
                            </p>
                          </div>
                          <Controller
                            control={form.control}
                            name="premium_4gb_upload"
                            render={({ field }) => (
                              <Switch
                                id="premium-4gb-upload"
                                checked={Boolean(field.value)}
                                onCheckedChange={field.onChange}
                              />
                            )}
                          />
                        </div>
                        <div className="flex items-center justify-between gap-4">
                          <div className="flex flex-col gap-1">
                            <Label htmlFor="single-file-size-percent">
                              单文件大小
                            </Label>
                            <p className="text-xs text-muted-foreground">
                              {`占普通账号 2GB 上传上限的百分比 (${SINGLE_FILE_SIZE_MIN}-${SINGLE_FILE_SIZE_MAX}), 当前预估: ${standardEstimatedFileSize}.`}
                            </p>
                          </div>
                          <div className="relative w-40 shrink-0">
                            <Input
                              id="single-file-size-percent"
                              type="number"
                              min={SINGLE_FILE_SIZE_MIN}
                              max={SINGLE_FILE_SIZE_MAX}
                              step={1}
                              required
                              className="pr-8"
                              {...form.register('single_file_size_percent', {
                                valueAsNumber: true,
                              })}
                            />
                            <span className="pointer-events-none absolute top-1/2 right-2.5 -translate-y-1/2 text-sm text-muted-foreground">
                              %
                            </span>
                          </div>
                        </div>
                      </div>
                    </div>
                  </div>
                  <div className="rounded-lg border">
                    <div className="flex h-10 items-center border-b bg-muted/50 px-4 text-sm font-medium">
                      文件名与描述
                    </div>
                    <div className="flex flex-col gap-4 p-4">
                      <div className="flex flex-col gap-2 px-1">
                        <Label htmlFor="filename-template">文件名</Label>
                        <Textarea
                          id="filename-template"
                          className="min-h-24 resize-y"
                          {...form.register('filename_template')}
                        />
                        <TemplateVariableList variables={filenameVariables} />
                      </div>
                      <div className="flex flex-col gap-2 px-1">
                        <Label htmlFor="description-template">描述</Label>
                        <Textarea
                          id="description-template"
                          className="min-h-24 resize-y"
                          {...form.register('description_template')}
                        />
                        <TemplateVariableList
                          variables={descriptionVariables}
                        />
                      </div>
                      <div className="flex flex-col gap-3 border-t px-1 pt-4">
                        <div className="flex items-center justify-between gap-4">
                          <Label>自定义变量</Label>
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            onClick={() =>
                              setCustomVariables([
                                ...customVariables,
                                { key: '', label: '' },
                              ])
                            }
                          >
                            <Plus />
                            添加变量
                          </Button>
                        </div>
                        {customVariables.length > 0 ? (
                          <div className="flex flex-col gap-2">
                            {customVariables.map((variable, index) => (
                              <div
                                key={index}
                                className="flex items-center gap-2"
                              >
                                <Input
                                  aria-label="变量名"
                                  placeholder="变量名 (小写字母)"
                                  className="w-40"
                                  value={variable.key}
                                  onChange={(event) => {
                                    const next = [...customVariables];
                                    next[index] = {
                                      ...next[index],
                                      key: event.target.value,
                                    };
                                    setCustomVariables(next);
                                  }}
                                />
                                <span className="text-muted-foreground">
                                  :
                                </span>
                                <Input
                                  aria-label="显示名称"
                                  placeholder="显示名称"
                                  value={variable.label}
                                  onChange={(event) => {
                                    const next = [...customVariables];
                                    next[index] = {
                                      ...next[index],
                                      label: event.target.value,
                                    };
                                    setCustomVariables(next);
                                  }}
                                />
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="icon-sm"
                                  aria-label="删除变量"
                                  onClick={() =>
                                    setCustomVariables(
                                      customVariables.filter(
                                        (_, itemIndex) => itemIndex !== index,
                                      ),
                                    )
                                  }
                                >
                                  <Trash2 />
                                </Button>
                              </div>
                            ))}
                          </div>
                        ) : null}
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
                      自动清理
                    </div>
                    <div className="p-4">
                      <AutoCleanupFields
                        idPrefix="settings"
                        className="px-1"
                        values={autoCleanupValues}
                        onChange={(next) => {
                          form.setValue(
                            'auto_delete_original_after_convert',
                            next.auto_delete_original_after_convert,
                          );
                          form.setValue(
                            'auto_delete_converted_after_send',
                            next.auto_delete_converted_after_send,
                          );
                          form.setValue(
                            'auto_delete_original_after_send',
                            next.auto_delete_original_after_send,
                          );
                        }}
                      />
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
          className="no-scrollbar sticky top-11 z-10 hidden max-h-[calc(100vh-3rem)] w-40 shrink-0 self-start overflow-y-auto lg:block"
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
