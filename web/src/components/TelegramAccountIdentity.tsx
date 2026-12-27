import { Badge } from '@/components/ui/badge';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';
import type { TelegramStatus } from '@/services/api';

interface Props {
  status: TelegramStatus;
  fallback?: string;
  className?: string;
}

export default function TelegramAccountIdentity({
  status,
  fallback,
  className,
}: Props) {
  const label = status.account || fallback || '-';
  const content = (
    <span
      tabIndex={status.user_id ? 0 : undefined}
      className={cn(
        'inline-flex min-w-0 max-w-full items-center gap-1.5',
        className,
      )}
    >
      <span className="min-w-0 truncate">{label}</span>
      {status.premium ? (
        <Badge
          variant="outline"
          className="h-4 shrink-0 border-amber-200 bg-amber-50 px-1.5 text-[10px] font-medium text-amber-700 dark:border-amber-900 dark:bg-amber-950/50 dark:text-amber-300"
        >
          Premium
        </Badge>
      ) : null}
    </span>
  );
  if (!status.user_id) {
    return content;
  }
  return (
    <Tooltip>
      <TooltipTrigger asChild>{content}</TooltipTrigger>
      <TooltipContent>{status.user_id}</TooltipContent>
    </Tooltip>
  );
}
