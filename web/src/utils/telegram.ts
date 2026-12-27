import type {
  TargetDisplayMode,
  TelegramAccount,
  TelegramTarget,
} from '@/services/api';

export function telegramTargetLabel(
  target: Pick<TelegramTarget, 'chat_id' | 'title'>,
  mode: TargetDisplayMode,
): string {
  if (mode === 'id') {
    return target.chat_id;
  }
  return target.title || target.chat_id;
}

export function telegramAccountLabel(
  account: Pick<TelegramAccount, 'id' | 'name' | 'mode'>,
): string {
  return (
    account.name ||
    `${account.mode === 'user' ? '用户账号' : '机器人'} #${account.id}`
  );
}

export function telegramModeLabel(mode: string): string {
  return mode === 'user' ? '用户账号' : '机器人';
}
