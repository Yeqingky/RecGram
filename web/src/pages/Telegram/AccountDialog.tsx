import FormField from '@/components/FormField';
import TelegramAccountIdentity from '@/components/TelegramAccountIdentity';
import TelegramStatusBadge from '@/components/TelegramStatusBadge';
import { Alert, AlertTitle } from '@/components/ui/alert';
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
  type LoginResult,
  type TelegramAccount,
  type TelegramAccountPayload,
} from '@/services/api';
import { errorMessage } from '@/utils/format';
import { CircleAlert, KeyRound, Loader2, LogIn, Send } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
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

interface LoginState {
  step: string;
  message: string;
  code: string;
  secret: string;
  busy: boolean;
}

const PASSWORD_STATE = 'pass' + 'word';

const emptyLoginState = (): LoginState => ({
  step: 'idle',
  message: '',
  code: '',
  secret: '',
  busy: false,
});

export default function TelegramAccountDialog({
  open,
  account,
  onClose,
  onChanged,
}: Props) {
  const [saving, setSaving] = useState(false);
  const [mode, setMode] = useState<'bot' | 'user'>('bot');
  const [createdAccount, setCreatedAccount] = useState<TelegramAccount | null>(
    null,
  );
  const [login, setLogin] = useState<LoginState>(emptyLoginState());
  const currentAccount = account ?? createdAccount;
  const titleRef = useRef('添加 Telegram 账号');
  const title = currentAccount ? '编辑 Telegram 账号' : '添加 Telegram 账号';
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
    setCreatedAccount(null);
    setLogin(emptyLoginState());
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

  const updateLogin = (patch: Partial<LoginState>) => {
    setLogin((prev) => ({ ...prev, ...patch }));
  };

  const applyLoginResult = async (result: LoginResult) => {
    setLogin((prev) => ({
      ...prev,
      step: result.state,
      message: result.message ?? '',
    }));
    if (result.state === 'ready') {
      toast.success('登录成功');
      await onChanged();
    }
  };

  const handleStartLogin = async () => {
    if (!currentAccount) {
      return;
    }
    updateLogin({ busy: true });
    try {
      await applyLoginResult(await api.startTelegramLogin(currentAccount.id));
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      updateLogin({ busy: false });
    }
  };

  const handleSubmitCode = async () => {
    if (!currentAccount) {
      return;
    }
    if (!login.code.trim()) {
      toast.warning('请输入验证码');
      return;
    }
    updateLogin({ busy: true });
    try {
      await applyLoginResult(
        await api.submitTelegramCode(currentAccount.id, login.code.trim()),
      );
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      updateLogin({ busy: false });
    }
  };

  const handleSubmitPassword = async () => {
    if (!currentAccount) {
      return;
    }
    if (!login.secret) {
      toast.warning('请输入两步验证密码');
      return;
    }
    updateLogin({ busy: true });
    try {
      await applyLoginResult(
        await api.submitTelegramPassword(currentAccount.id, login.secret),
      );
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      updateLogin({ busy: false });
    }
  };

  const handleClose = () => {
    setCreatedAccount(null);
    setLogin(emptyLoginState());
    onClose();
  };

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
      if (currentAccount) {
        await api.updateTelegramAccount(currentAccount.id, payload);
        toast.success('账号已更新');
        handleClose();
        await onChanged();
      } else {
        const created = await api.addTelegramAccount(payload);
        if (created.mode === 'user') {
          setCreatedAccount(created);
          setLogin(emptyLoginState());
          form.setValue('api_hash', '');
          form.setValue('bot_token', '');
          toast.success('账号已添加');
          await onChanged();
        } else {
          toast.success('账号已添加');
          handleClose();
          await onChanged();
        }
      }
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setSaving(false);
    }
  });

  const authorized = Boolean(
    currentAccount?.status.authorized || login.step === 'ready',
  );
  const displayStatus = currentAccount
    ? {
        ...currentAccount.status,
        authorized,
        error: authorized ? undefined : currentAccount.status.error,
      }
    : null;
  const canVerify = Boolean(
    currentAccount &&
    currentAccount.mode === 'user' &&
    currentAccount.status.configured &&
    !authorized,
  );

  return (
    <Dialog
      open={open}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) {
          handleClose();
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
        {displayStatus ? (
          <div className="flex flex-col gap-2">
            <div className="flex flex-wrap items-center gap-3">
              <TelegramStatusBadge status={displayStatus} />
              {displayStatus.account ? (
                <TelegramAccountIdentity
                  status={displayStatus}
                  className="text-xs text-muted-foreground"
                />
              ) : null}
            </div>
            {displayStatus.error && displayStatus.configured ? (
              <Alert variant="destructive">
                <CircleAlert />
                <AlertTitle>{displayStatus.error}</AlertTitle>
              </Alert>
            ) : null}
          </div>
        ) : null}
        <form noValidate className="flex flex-col gap-4" onSubmit={handleSave}>
          <FormField label="名称" htmlFor="telegram-account-name">
            <Input id="telegram-account-name" {...form.register('name')} />
          </FormField>
          <FormField label="类型">
            <Controller
              control={form.control}
              name="mode"
              render={({ field }) => (
                <RadioGroup
                  value={field.value}
                  onValueChange={(value) => {
                    const nextMode = value as AccountFormValues['mode'];
                    setMode(nextMode);
                    field.onChange(value);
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
              )}
            />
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
                currentAccount?.has_api_hash
                  ? '已配置, 留空保持不变'
                  : 'my.telegram.org 获取'
              }
              {...form.register('api_hash', {
                required: currentAccount?.has_api_hash
                  ? false
                  : '请输入 API Hash',
              })}
            />
          </FormField>
          {mode === 'user' ? (
            <FormField
              label="手机号"
              htmlFor="telegram-phone"
              error={form.formState.errors.phone?.message}
            >
              <div className="flex items-center gap-2">
                <Input
                  id="telegram-phone"
                  className="min-w-0 flex-1"
                  placeholder="+86..."
                  {...form.register('phone', {
                    required: '请输入手机号',
                  })}
                />
                {canVerify &&
                login.step !== 'code' &&
                login.step !== PASSWORD_STATE ? (
                  <Button
                    type="button"
                    className="shrink-0"
                    disabled={login.busy}
                    onClick={handleStartLogin}
                  >
                    {login.busy ? (
                      <Loader2 className="animate-spin" />
                    ) : (
                      <Send />
                    )}
                    发送验证码
                  </Button>
                ) : null}
              </div>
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
                  currentAccount?.has_bot_token
                    ? '已配置, 留空保持不变'
                    : 'BotFather 提供的 Token'
                }
                {...form.register('bot_token', {
                  required: currentAccount?.has_bot_token
                    ? false
                    : '请输入 Bot Token',
                })}
              />
            </FormField>
          )}
          {canVerify &&
          (login.step === 'code' || login.step === PASSWORD_STATE) ? (
            <FormField label="登录验证">
              <div className="flex flex-wrap items-center gap-2">
                {login.step === 'code' ? (
                  <>
                    <Input
                      className="w-44"
                      value={login.code}
                      onChange={(event) =>
                        updateLogin({ code: event.target.value })
                      }
                      onKeyDown={(event) => {
                        if (event.key === 'Enter') {
                          event.preventDefault();
                          handleSubmitCode();
                        }
                      }}
                      placeholder="验证码"
                    />
                    <Button
                      type="button"
                      disabled={login.busy}
                      onClick={handleSubmitCode}
                    >
                      {login.busy ? (
                        <Loader2 className="animate-spin" />
                      ) : (
                        <LogIn />
                      )}
                      登录
                    </Button>
                  </>
                ) : (
                  <>
                    <Input
                      type="password"
                      className="w-56"
                      value={login.secret}
                      onChange={(event) =>
                        updateLogin({ secret: event.target.value })
                      }
                      onKeyDown={(event) => {
                        if (event.key === 'Enter') {
                          event.preventDefault();
                          handleSubmitPassword();
                        }
                      }}
                      placeholder="两步验证密码"
                    />
                    <Button
                      type="button"
                      disabled={login.busy}
                      onClick={handleSubmitPassword}
                    >
                      {login.busy ? (
                        <Loader2 className="animate-spin" />
                      ) : (
                        <KeyRound />
                      )}
                      验证
                    </Button>
                  </>
                )}
                {login.message ? (
                  <span className="text-sm text-muted-foreground">
                    {login.message}
                  </span>
                ) : null}
              </div>
            </FormField>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={handleClose}>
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
