import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { cn } from '@/lib/utils';
import {
  api,
  type ConvertFailureAction,
  type Settings,
  type Target,
} from '@/services/api';
import { errorMessage } from '@/utils/format';
import { Loader2 } from 'lucide-react';
import { useEffect, useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { toast } from 'sonner';

interface TargetConfigFormValues {
  convert_to_mp4: boolean;
  convert_failure_action: ConvertFailureAction;
  monitor_interval_seconds: number;
}

interface Props {
  open: boolean;
  target: Target | null;
  defaults: Settings | null;
  onClose: () => void;
  onChanged: () => Promise<void> | void;
}

const selectClassName =
  'flex h-8 w-40 rounded-lg border border-input bg-transparent px-2.5 py-1 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 dark:bg-input/30';

export default function TargetEditDialog({
  open,
  target,
  defaults,
  onClose,
  onChanged,
}: Props) {
  const [saving, setSaving] = useState(false);
  const [activeTab, setActiveTab] = useState('basic');
  const form = useForm<TargetConfigFormValues>({
    defaultValues: {
      convert_to_mp4: false,
      convert_failure_action: 'send_original',
      monitor_interval_seconds: 30,
    },
  });
  const convertToMP4 = form.watch('convert_to_mp4');

  useEffect(() => {
    if (!open || !target) {
      return;
    }
    form.reset({
      convert_to_mp4:
        target.convert_to_mp4 ?? defaults?.convert_to_mp4 ?? false,
      convert_failure_action:
        target.convert_failure_action ??
        defaults?.convert_failure_action ??
        'send_original',
      monitor_interval_seconds:
        target.monitor_interval_seconds ??
        defaults?.monitor_interval_seconds ??
        30,
    });
  }, [open, target, defaults, form]);

  const handleSave = form.handleSubmit(async (values) => {
    if (!target) {
      return;
    }
    setSaving(true);
    try {
      await api.updateTargetConfig(target.id, {
        convert_to_mp4: Boolean(values.convert_to_mp4),
        convert_failure_action:
          values.convert_failure_action ?? 'send_original',
        monitor_interval_seconds: Number(values.monitor_interval_seconds) || 30,
      });
      toast.success('目标配置已保存');
      onClose();
      await onChanged();
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setSaving(false);
    }
  });

  return (
    <Dialog
      open={open}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) {
          onClose();
        }
      }}
    >
      <DialogContent className="sm:max-w-xl">
        <DialogHeader className="border-b pb-3">
          <DialogTitle>编辑监听目标</DialogTitle>
        </DialogHeader>
        <form className="flex flex-col gap-4" onSubmit={handleSave}>
          <Tabs
            value={activeTab}
            onValueChange={setActiveTab}
            className="gap-4"
          >
            <TabsList>
              <TabsTrigger value="basic">基础配置</TabsTrigger>
              <TabsTrigger value="transcode">转码设置</TabsTrigger>
            </TabsList>
            <div>
              <TabsContent
                value="basic"
                forceMount
                className={cn(
                  'grid transition-all duration-300 ease-out',
                  activeTab === 'basic'
                    ? 'grid-rows-[1fr] opacity-100'
                    : 'grid-rows-[0fr] opacity-0',
                )}
                aria-hidden={activeTab !== 'basic'}
                inert={activeTab !== 'basic'}
              >
                <div className="overflow-hidden">
                  <div className="flex items-center justify-between gap-4 px-1 pb-1">
                    <Label htmlFor="target-monitor-interval">监听间隔</Label>
                    <div className="relative w-40">
                      <Input
                        id="target-monitor-interval"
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
              </TabsContent>
              <TabsContent
                value="transcode"
                forceMount
                className={cn(
                  'grid transition-all duration-300 ease-out',
                  activeTab === 'transcode'
                    ? 'grid-rows-[1fr] opacity-100'
                    : 'grid-rows-[0fr] opacity-0',
                )}
                aria-hidden={activeTab !== 'transcode'}
                inert={activeTab !== 'transcode'}
              >
                <div className="overflow-hidden">
                  <div className="flex flex-col pb-1">
                    <div className="flex items-center justify-between gap-4 px-1">
                      <Label htmlFor="target-convert-mp4">
                        转为 MP4 后再发送
                      </Label>
                      <Controller
                        control={form.control}
                        name="convert_to_mp4"
                        render={({ field }) => (
                          <Switch
                            id="target-convert-mp4"
                            checked={field.value}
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
                            <Label htmlFor="target-failure-action">
                              转码失败处理
                            </Label>
                            <Controller
                              control={form.control}
                              name="convert_failure_action"
                              render={({ field }) => (
                                <select
                                  id="target-failure-action"
                                  value={field.value}
                                  disabled={!convertToMP4}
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
                  </div>
                </div>
              </TabsContent>
            </div>
          </Tabs>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="outline" onClick={onClose}>
              取消
            </Button>
            <Button type="submit" disabled={saving}>
              {saving ? <Loader2 className="animate-spin" /> : null}
              保存
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
