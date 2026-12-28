import StatusText, { type StatusTone } from '@/components/StatusText';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import type {
  QueueKey,
  QueueSendProgress,
  QueueTaskItem,
} from '@/services/api';
import { formatBytes } from '@/utils/format';
import { useEffect, useRef, useState } from 'react';

export const queueLabels: Record<QueueKey, string> = {
  recording: '录制队列',
  convert: '转码队列',
  send: '发送队列',
};

const statusMeta: Record<
  QueueKey,
  Record<string, { label: string; tone: StatusTone }>
> = {
  recording: {
    preparing: { label: '准备中', tone: 'success' },
    recording: { label: '录制中', tone: 'success' },
    queued: { label: '排队中', tone: 'muted' },
    completed: { label: '已完成', tone: 'muted' },
    interrupted: { label: '异常中断', tone: 'warning' },
    failed: { label: '失败', tone: 'danger' },
  },
  convert: {
    converting: { label: '转码中', tone: 'success' },
    queued: { label: '排队中', tone: 'muted' },
    paused: { label: '已暂停', tone: 'warning' },
    completed: { label: '已完成', tone: 'muted' },
    failed: { label: '失败', tone: 'danger' },
  },
  send: {
    uploading: { label: '发送中', tone: 'success' },
    queued: { label: '排队中', tone: 'muted' },
    paused: { label: '已暂停', tone: 'warning' },
    sent: { label: '已发送', tone: 'muted' },
    failed: { label: '发送失败', tone: 'danger' },
    skipped: { label: '未发送', tone: 'danger' },
  },
};

function clampPercent(value: number, total: number): number {
  if (!total || total <= 0) {
    return 0;
  }
  return Math.min(100, Math.max(0, (value / total) * 100));
}

function ProgressBar({ value, total }: { value: number; total: number }) {
  return (
    <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
      <div
        className="h-full rounded-full bg-foreground/80 transition-[width] duration-300"
        style={{ width: `${clampPercent(value, total)}%` }}
      />
    </div>
  );
}

function SendProgressContent({ progress }: { progress: QueueSendProgress }) {
  const speed = progress.speed > 0 ? ` · ${formatBytes(progress.speed)}/s` : '';
  return (
    <div className="flex flex-col gap-2.5">
      <div className="flex flex-col gap-1.5">
        <div className="flex items-center justify-between gap-4">
          <span className="text-muted-foreground">已发送文件数量</span>
          <span className="tabular-nums">
            {progress.sent_files} / {progress.total_files}
          </span>
        </div>
        <ProgressBar value={progress.sent_files} total={progress.total_files} />
      </div>
      <div className="flex flex-col gap-1.5 border-t pt-2.5">
        <div className="flex items-center justify-between gap-4">
          <span className="text-muted-foreground">当前上传进度</span>
          <span className="whitespace-nowrap tabular-nums">
            {formatBytes(progress.uploaded)} / {formatBytes(progress.total)}
            {speed}
          </span>
        </div>
        <ProgressBar value={progress.uploaded} total={progress.total} />
      </div>
    </div>
  );
}

export function QueueTaskStatus({ item }: { item: QueueTaskItem }) {
  const [open, setOpen] = useState(false);
  const closeTimerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (closeTimerRef.current !== null) {
        window.clearTimeout(closeTimerRef.current);
      }
    };
  }, []);

  const cancelClose = () => {
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
      closeTimerRef.current = null;
    }
  };
  const openPopover = () => {
    cancelClose();
    setOpen(true);
  };
  const scheduleClose = () => {
    cancelClose();
    closeTimerRef.current = window.setTimeout(() => {
      closeTimerRef.current = null;
      setOpen(false);
    }, 120);
  };

  const meta = statusMeta[item.queue]?.[item.status] ?? {
    label: item.status,
    tone: 'muted' as StatusTone,
  };
  const status = <StatusText tone={meta.tone}>{meta.label}</StatusText>;
  if (
    item.queue === 'send' &&
    item.status === 'uploading' &&
    item.send_progress
  ) {
    return (
      <Popover open={open}>
        <PopoverTrigger asChild>
          <span
            tabIndex={0}
            className="inline-flex cursor-default"
            onMouseEnter={openPopover}
            onMouseLeave={scheduleClose}
            onFocus={openPopover}
            onBlur={scheduleClose}
          >
            {status}
          </span>
        </PopoverTrigger>
        <PopoverContent
          side="bottom"
          align="start"
          sideOffset={6}
          className="w-80"
          onMouseEnter={openPopover}
          onMouseLeave={scheduleClose}
          onOpenAutoFocus={(event) => event.preventDefault()}
          onCloseAutoFocus={(event) => event.preventDefault()}
        >
          <SendProgressContent progress={item.send_progress} />
        </PopoverContent>
      </Popover>
    );
  }
  if (!item.error) {
    return status;
  }
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span tabIndex={0} className="inline-flex">
          {status}
        </span>
      </TooltipTrigger>
      <TooltipContent>{item.error}</TooltipContent>
    </Tooltip>
  );
}
