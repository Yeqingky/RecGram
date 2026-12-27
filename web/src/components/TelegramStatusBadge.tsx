import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import StatusBadge from '@/components/StatusBadge';
import type { TelegramStatus } from '@/services/api';
import type { ReactNode } from 'react';

function wrapTooltip(content: ReactNode, error?: string) {
  if (!error) {
    return content;
  }
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span tabIndex={0} className="inline-flex">
          {content}
        </span>
      </TooltipTrigger>
      <TooltipContent>{error}</TooltipContent>
    </Tooltip>
  );
}

export default function TelegramStatusBadge({
  status,
}: {
  status: TelegramStatus;
}) {
  if (!status.configured) {
    return <span className="text-sm text-muted-foreground">未配置</span>;
  }
  if (status.authorized) {
    return wrapTooltip(
      <span className="inline-flex items-center gap-1.5 text-sm">
        <span className="size-2 shrink-0 rounded-full bg-emerald-500" />
        已登录
      </span>,
      status.error,
    );
  }
  return wrapTooltip(
    <StatusBadge tone="warning">未登录</StatusBadge>,
    status.error,
  );
}
