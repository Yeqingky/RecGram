import { Badge } from '@/components/ui/badge';
import { cn } from '@/lib/utils';
import type { ReactNode } from 'react';

type Tone = 'muted' | 'info' | 'success' | 'warning' | 'danger' | 'processing';

const toneClasses: Record<Tone, string> = {
  muted: 'border-border bg-muted text-muted-foreground',
  info: 'border-blue-200 bg-blue-50 text-blue-700 dark:border-blue-900 dark:bg-blue-950/50 dark:text-blue-300',
  success:
    'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-900 dark:bg-emerald-950/50 dark:text-emerald-300',
  warning:
    'border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-900 dark:bg-amber-950/50 dark:text-amber-300',
  danger:
    'border-red-200 bg-red-50 text-red-700 dark:border-red-900 dark:bg-red-950/50 dark:text-red-300',
  processing:
    'border-sky-200 bg-sky-50 text-sky-700 dark:border-sky-900 dark:bg-sky-950/50 dark:text-sky-300',
};

interface StatusBadgeProps {
  tone?: Tone;
  icon?: ReactNode;
  className?: string;
  children: ReactNode;
}

export default function StatusBadge({
  tone = 'muted',
  icon,
  className,
  children,
}: StatusBadgeProps) {
  return (
    <Badge
      variant="outline"
      className={cn('gap-1', toneClasses[tone], className)}
    >
      {icon}
      {children}
    </Badge>
  );
}
