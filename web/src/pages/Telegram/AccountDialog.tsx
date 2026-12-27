import FormField from '@/components/FormField';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group';
import {
  api,
  type TelegramAccount,
  type TelegramAccountPayload,
} from '@/services/api';
import { errorMessage } from '@/utils/format';
import { Loader2 } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useForm } from 'react-hook-form';
import { toast } from 'sonner';

interface AccountFormValues {
  name?: string;
  mode: 'bot' | 'user';
  api_id?: number;
  api_hash?: string;
  bot_token?: string;
  phone?: string;
}

interface Props {
  open: boolean;
  account: TelegramAccount | null;
  onClose: () => void;
  onChanged: () => Promise<void> | void;
}

const emptyValues: AccountFormValues = {
  name: '',
  mode: 'bot',
  api_id: undefined,
  api_hash: '',
  bot_token: '',
  phone: '',
};

export default function TelegramAccountDialog({
  open,
  account,
  onClose,
  onChanged,
}: Props) {
  const [saving, setSaving] = useState(false);
  const [mode, setMode] = useState<'bot' | 'user'>('bot');
  const titleRef = useRef('添加 Telegram 账号');
  const title = account ? '编辑 Telegram 账号' : '添加 Telegram 账号';
  if (open) {
    titleRef.current = title;
  }
  const form = useForm<AccountFormValues>({
    defaultValues: emptyValues,
    shouldUnregister: true,
  });

  useEffect(() => {
    if (!open) {
      return;
    }
    if (account) {
      const nextMode = account.mode?.toLowerCase() === 'user' ? 'user' : 'bot';
      setMode(nextMode);
      form.reset({
        name: account.name,
        mode: nextMode,
        api_id: account.api_id,
        api_hash: '',
        bot_token: '',
        phone: account.phone,
      });
    } else {
      setMode('bot');
      form.reset(emptyValues);
    }
  }, [open, account, form]);

  const handleSave = form.handleSubmit(async (values) => {
    setSaving(true);
    const payload: TelegramAccountPayload = {
      name: values.name ?? '',
      mode: values.mode,
      api_id: Number(values.api_id ?? 0),
      api_hash: values.api_hash ?? '',
      bot_token: values.bot_token ?? '',
      phone: values.phone ?? '',
    };
    try {
      if (account) {
        await api.updateTelegramAccount(account.id, payload);
        toast.success('账号已更新');
      } else {
        await api.addTelegramAccount(payload);
        toast.success('账号已添加');
      }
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
      <DialogContent
        className="sm:max-w-md"
        onPointerDownOutside={(event) => event.preventDefault()}
        onInteractOutside={(event) => event.preventDefault()}
      >
        <DialogHeader>
          <DialogTitle>{open ? title : titleRef.current}</DialogTitle>
        </DialogHeader>
        <form noValidate className="flex flex-col gap-4" onSubmit={handleSave}>
          <FormField label="名称" htmlFor="telegram-account-name">
            <Input id="telegram-account-name" {...form.register('name')} />
          </FormField>
          <FormField label="类型">
            <RadioGroup
              value={mode}
              onValueChange={(value) => {
                const nextMode = value as AccountFormValues['mode'];
                setMode(nextMode);
                form.setValue('mode', nextMode, { shouldValidate: true });
              }}
              className="flex gap-4"
            >
              <label className="flex cursor-pointer items-center gap-2 text-sm">
                <RadioGroupItem value="bot" />
                机器人
              </label>
              <label className="flex cursor-pointer items-center gap-2 text-sm">
                <RadioGroupItem value="user" />
                用户账号
              </label>
            </RadioGroup>
          </FormField>
          <FormField
            label="API ID"
            htmlFor="telegram-api-id"
            error={form.formState.errors.api_id?.message}
          >
            <Input
              id="telegram-api-id"
              type="number"
              min={1}
              step={1}
              inputMode="numeric"
              placeholder="my.telegram.org 获取"
              {...form.register('api_id', {
                setValueAs: (value) =>
                  value === '' || value === null || value === undefined
                    ? undefined
                    : Number(value),
                validate: (value) => {
                  if (value === undefined || Number.isNaN(value)) {
                    return '请输入 API ID';
                  }
                  if (value < 1) {
                    return 'API ID 必须大于 0';
                  }
                  return true;
                },
              })}
            />
          </FormField>
          <FormField
            label="API Hash"
            htmlFor="telegram-api-hash"
            error={form.formState.errors.api_hash?.message}
          >
            <Input
              id="telegram-api-hash"
              type="password"
              autoComplete="new-password"
              placeholder={
                account?.has_api_hash
                  ? '已配置, 留空保持不变'
                  : 'my.telegram.org 获取'
              }
              {...form.register('api_hash', {
                required: account?.has_api_hash ? false : '请输入 API Hash',
              })}
            />
          </FormField>
          {mode === 'user' ? (
            <FormField
              label="手机号"
              htmlFor="telegram-phone"
              error={form.formState.errors.phone?.message}
            >
              <Input
                id="telegram-phone"
                placeholder="+86..."
                {...form.register('phone', {
                  required: '请输入手机号',
                })}
              />
            </FormField>
          ) : (
            <FormField
              label="Bot Token"
              htmlFor="telegram-bot-token"
              error={form.formState.errors.bot_token?.message}
            >
              <Input
                id="telegram-bot-token"
                type="password"
                autoComplete="new-password"
                placeholder={
                  account?.has_bot_token
                    ? '已配置, 留空保持不变'
                    : 'BotFather 提供的 Token'
                }
                {...form.register('bot_token', {
                  required: account?.has_bot_token ? false : '请输入 Bot Token',
                })}
              />
            </FormField>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              取消
            </Button>
            <Button type="submit" disabled={saving}>
              {saving ? <Loader2 className="animate-spin" /> : null}
              保存
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
