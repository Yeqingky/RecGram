import StatusText, { type StatusTone } from '@/components/StatusText';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import type { QueueKey, QueueTaskItem } from '@/services/api';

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
    completed: { label: '已完成', tone: 'success' },
    failed: { label: '失败', tone: 'danger' },
  },
  convert: {
    converting: { label: '转码中', tone: 'success' },
    queued: { label: '排队中', tone: 'muted' },
    completed: { label: '已完成', tone: 'success' },
    failed: { label: '失败', tone: 'danger' },
  },
  send: {
    uploading: { label: '发送中', tone: 'success' },
    queued: { label: '排队中', tone: 'muted' },
    sent: { label: '已发送', tone: 'success' },
    failed: { label: '发送失败', tone: 'danger' },
    skipped: { label: '未发送', tone: 'danger' },
  },
};

export function QueueTaskStatus({ item }: { item: QueueTaskItem }) {
  const meta = statusMeta[item.queue]?.[item.status] ?? {
    label: item.status,
    tone: 'muted' as StatusTone,
  };
  const status = <StatusText tone={meta.tone}>{meta.label}</StatusText>;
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
