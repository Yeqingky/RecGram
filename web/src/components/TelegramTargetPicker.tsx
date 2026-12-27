import { Button } from '@/components/ui/button';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover';
import { cn } from '@/lib/utils';
import type { TargetDisplayMode, TelegramAccount } from '@/services/api';
import { telegramAccountLabel, telegramTargetLabel } from '@/utils/telegram';
import { Check, ChevronsUpDown, X } from 'lucide-react';
import { useState } from 'react';

interface TelegramTargetPickerProps {
  accounts: TelegramAccount[];
  accountId: number;
  targetId: number;
  displayMode: TargetDisplayMode;
  onChange: (accountId: number, targetId: number) => void;
}

export default function TelegramTargetPicker({
  accounts,
  accountId,
  targetId,
  displayMode,
  onChange,
}: TelegramTargetPickerProps) {
  const [open, setOpen] = useState(false);
  const [hoveredAccountId, setHoveredAccountId] = useState<number | null>(null);
  const selectedAccount = accounts.find((account) => account.id === accountId);
  const selectedTarget = selectedAccount?.targets.find(
    (target) => target.id === targetId,
  );
  const activeAccount =
    accounts.find(
      (account) => account.id === (hoveredAccountId ?? selectedAccount?.id),
    ) ??
    accounts.find((account) => account.targets.length > 0) ??
    accounts[0];
  const selected = Boolean(selectedAccount && selectedTarget);
  const label =
    selectedAccount && selectedTarget
      ? `${telegramAccountLabel(selectedAccount)} / ${telegramTargetLabel(selectedTarget, displayMode)}`
      : '选择账号 / 目标';

  const handleOpenChange = (nextOpen: boolean) => {
    setOpen(nextOpen);
    if (!nextOpen) {
      setHoveredAccountId(null);
    }
  };

  const select = (nextAccountId: number, nextTargetId: number) => {
    onChange(nextAccountId, nextTargetId);
    setOpen(false);
    setHoveredAccountId(null);
  };

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          className="w-60 justify-between gap-2 px-2.5 font-normal"
        >
          <span
            className={cn('truncate', !selected && 'text-muted-foreground')}
          >
            {label}
          </span>
          <ChevronsUpDown className="shrink-0 text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="w-[min(24rem,calc(100vw-2rem))] p-0"
      >
        <div className="flex max-h-72">
          <div className="flex min-w-0 flex-1 flex-col overflow-y-auto border-r p-1">
            {selected ? (
              <button
                type="button"
                className="mb-1 flex w-full items-center gap-2 rounded-md border-b px-2 py-1.5 text-left text-sm text-muted-foreground hover:bg-muted hover:text-foreground"
                onClick={() => select(0, 0)}
              >
                <X className="size-3.5" />
                清空选择
              </button>
            ) : null}
            {accounts.length === 0 ? (
              <p className="px-2 py-1.5 text-sm text-muted-foreground">
                暂无账号
              </p>
            ) : (
              accounts.map((account) => {
                const disabled = account.targets.length === 0;
                const isActive = activeAccount?.id === account.id;
                return (
                  <button
                    key={account.id}
                    type="button"
                    disabled={disabled}
                    onMouseEnter={() => setHoveredAccountId(account.id)}
                    onFocus={() => setHoveredAccountId(account.id)}
                    onClick={() => setHoveredAccountId(account.id)}
                    className={cn(
                      'flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-sm transition-colors',
                      isActive ? 'bg-muted' : 'hover:bg-muted',
                      disabled && 'cursor-not-allowed opacity-50',
                    )}
                  >
                    <span className="truncate">
                      {telegramAccountLabel(account)}
                    </span>
                    {account.id === accountId ? (
                      <Check className="size-3.5 shrink-0" />
                    ) : null}
                  </button>
                );
              })
            )}
          </div>
          <div className="flex min-w-0 flex-1 flex-col overflow-y-auto p-1">
            {!activeAccount || activeAccount.targets.length === 0 ? (
              <p className="px-2 py-1.5 text-sm text-muted-foreground">
                暂无发送目标
              </p>
            ) : (
              activeAccount.targets.map((target) => {
                const isSelected =
                  activeAccount.id === accountId && target.id === targetId;
                return (
                  <button
                    key={target.id}
                    type="button"
                    onClick={() => select(activeAccount.id, target.id)}
                    className={cn(
                      'flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-sm transition-colors hover:bg-muted',
                      isSelected && 'bg-muted',
                    )}
                  >
                    <span className="truncate">
                      {telegramTargetLabel(target, displayMode)}
                    </span>
                    {isSelected ? (
                      <Check className="size-3.5 shrink-0" />
                    ) : null}
                  </button>
                );
              })
            )}
          </div>
        </div>
      </PopoverContent>
    </Popover>
  );
}
