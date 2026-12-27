import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import StatusText from '@/components/StatusText';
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
      <StatusText tone="success">已登录</StatusText>,
      status.error,
    );
  }
  return wrapTooltip(
    <StatusText tone="warning">未登录</StatusText>,
    status.error,
  );
}
