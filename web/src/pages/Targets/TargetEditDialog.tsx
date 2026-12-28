import AutoCleanupFields, {
  type AutoCleanupValues,
} from '@/components/AutoCleanupFields';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { cn } from '@/lib/utils';
import { api, type Settings, type Target } from '@/services/api';
import { errorMessage } from '@/utils/format';
import { Loader2 } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useForm } from 'react-hook-form';
import { toast } from 'sonner';

interface TargetConfigFormValues {
  monitor_interval_seconds: number;
  auto_delete_original_after_convert: boolean;
  auto_delete_converted_after_send: boolean;
  auto_delete_original_after_send: boolean;
  custom_variables: Record<string, string>;
}

interface Props {
  open: boolean;
  target: Target | null;
  defaults: Settings | null;
  onClose: () => void;
  onChanged: () => Promise<void> | void;
}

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
      monitor_interval_seconds: 30,
      auto_delete_original_after_convert: false,
      auto_delete_converted_after_send: false,
      auto_delete_original_after_send: false,
      custom_variables: {},
    },
  });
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

  useEffect(() => {
    if (!open || !target) {
      return;
    }
    const autoDeleteOriginalAfterConvert =
      target.auto_delete_original_after_convert ??
      defaults?.auto_delete_original_after_convert ??
      false;
    const customVariables: Record<string, string> = {};
    for (const variable of defaults?.custom_variables ?? []) {
      customVariables[variable.key] =
        target.custom_variables?.[variable.key] ?? '';
    }
    form.reset({
      monitor_interval_seconds:
        target.monitor_interval_seconds ??
        defaults?.monitor_interval_seconds ??
        30,
      auto_delete_original_after_convert: autoDeleteOriginalAfterConvert,
      auto_delete_converted_after_send:
        target.auto_delete_converted_after_send ??
        defaults?.auto_delete_converted_after_send ??
        false,
      auto_delete_original_after_send: autoDeleteOriginalAfterConvert
        ? false
        : (target.auto_delete_original_after_send ??
          defaults?.auto_delete_original_after_send ??
          false),
      custom_variables: customVariables,
    });
  }, [open, target, defaults, form]);

  const handleSave = form.handleSubmit(async (values) => {
    if (!target) {
      return;
    }
    setSaving(true);
    const customVariables: Record<string, string> = {};
    for (const variable of defaults?.custom_variables ?? []) {
      customVariables[variable.key] = String(
        values.custom_variables?.[variable.key] ?? '',
      );
    }
    try {
      await api.updateTargetConfig(target.id, {
        monitor_interval_seconds: Number(values.monitor_interval_seconds) || 30,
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
        custom_variables: customVariables,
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
              <TabsTrigger value="cleanup">自动清理</TabsTrigger>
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
                  <div className="flex flex-col gap-4 px-1 pb-1">
                    <div className="flex items-center justify-between gap-4">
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
                    {(defaults?.custom_variables ?? []).map((variable) => (
                      <div
                        key={variable.key}
                        className="flex items-center justify-between gap-4"
                      >
                        <Label
                          htmlFor={`target-custom-variable-${variable.key}`}
                        >
                          {variable.label}
                        </Label>
                        <Input
                          id={`target-custom-variable-${variable.key}`}
                          className="w-40"
                          {...form.register(
                            `custom_variables.${variable.key}`,
                          )}
                        />
                      </div>
                    ))}
                  </div>
                </div>
              </TabsContent>
              <TabsContent
                value="cleanup"
                forceMount
                className={cn(
                  'grid transition-all duration-300 ease-out',
                  activeTab === 'cleanup'
                    ? 'grid-rows-[1fr] opacity-100'
                    : 'grid-rows-[0fr] opacity-0',
                )}
                aria-hidden={activeTab !== 'cleanup'}
                inert={activeTab !== 'cleanup'}
              >
                <div className="overflow-hidden">
                  <AutoCleanupFields
                    idPrefix="target"
                    className="px-1 pb-1"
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
