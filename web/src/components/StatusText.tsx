import { cn } from '@/lib/utils';
import type { ReactNode } from 'react';

export type StatusTone = 'muted' | 'success' | 'warning' | 'danger';

const statusToneClass: Record<StatusTone, string> = {
  muted: 'text-zinc-600 dark:text-zinc-400',
  success: 'text-emerald-600 dark:text-emerald-400',
  warning: 'text-amber-600 dark:text-amber-400',
  danger: 'text-red-600 dark:text-red-400',
};

interface StatusTextProps {
  tone: StatusTone;
  children: ReactNode;
}

export default function StatusText({ tone, children }: StatusTextProps) {
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1.5 text-sm',
        statusToneClass[tone],
      )}
    >
      <span className="relative flex size-1.5">
        <span className="absolute inline-flex size-full animate-ping rounded-full bg-current opacity-60" />
        <span className="relative inline-flex size-1.5 rounded-full bg-current" />
      </span>
      {children}
    </span>
  );
}
