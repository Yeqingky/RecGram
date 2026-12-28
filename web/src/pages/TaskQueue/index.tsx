import ConfirmDialog from '@/components/ConfirmDialog';
import DataTable, { type DataTableColumn } from '@/components/DataTable';
import PageHeader from '@/components/PageHeader';
import { Button } from '@/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import {
  api,
  type QueueKey,
  type QueueSection,
  type QueueSectionDynamic,
  type QueueTaskDynamic,
  type QueueTaskItem,
  type TaskQueue,
  type TaskQueueDynamic,
} from '@/services/api';
import { useEventStream } from '@/hooks/useEventStream';
import { errorMessage, formatBytes, formatTime } from '@/utils/format';
import {
  Loader2,
  Pause,
  Play,
  RefreshCw,
  RotateCcw,
  Trash2,
} from 'lucide-react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { toast } from 'sonner';
import TaskAssociationDialog from './TaskAssociationDialog';
import { QueueTaskStatus } from './TaskStatus';

type TaskAction = 'retry' | 'pause' | 'resume' | 'delete';

const emptySection: QueueSection = { active: [], queued: [], history: [] };

const initialQueue: TaskQueue = {
  recording: emptySection,
  convert: emptySection,
  send: emptySection,
  associations: {},
};

const queueTabs: { key: QueueKey; label: string }[] = [
  { key: 'recording', label: '录制队列' },
  { key: 'convert', label: '转码队列' },
  { key: 'send', label: '发送队列' },
];

function buildTaskMetaMap(queue: TaskQueue | null) {
  const metadata = new Map<number, QueueTaskItem>();
  if (!queue) {
    return metadata;
  }
  const collect = (items: QueueTaskItem[]) => {
    for (const item of items) {
      metadata.set(item.queue_task_id, item);
    }
  };
  for (const key of ['recording', 'convert', 'send'] as QueueKey[]) {
    collect(queue[key].active);
    collect(queue[key].queued);
    collect(queue[key].history);
  }
  for (const items of Object.values(queue.associations)) {
    collect(items);
  }
  return metadata;
}

function mergeDynamicItem(
  dynamic: QueueTaskDynamic,
  queueKey: QueueKey,
  metadata: Map<number, QueueTaskItem>,
): QueueTaskItem {
  const base = metadata.get(dynamic.queue_task_id);
  if (!base) {
    return {
      key: `${queueKey}-${dynamic.queue_task_id}-${dynamic.state}`,
      id: 0,
      queue_task_id: dynamic.queue_task_id,
      queue: queueKey,
      state: dynamic.state,
      task_code: '',
      file_name: '',
      host_name: '',
      room_name: '',
      target_url: '',
      status: dynamic.status,
      error: dynamic.error,
      file_size: dynamic.file_size,
      finished_at: dynamic.finished_at,
      retryable: dynamic.retryable,
      send_progress: dynamic.send_progress,
    };
  }
  return {
    ...base,
    key: `${base.queue}-${base.queue_task_id}-${dynamic.state}`,
    state: dynamic.state,
    status: dynamic.status,
    error: dynamic.error,
    file_size: dynamic.file_size,
    finished_at: dynamic.finished_at,
    retryable: dynamic.retryable,
    send_progress: dynamic.send_progress,
  };
}

function mergeDynamicSection(
  metaSection: QueueSection | undefined,
  section: QueueSectionDynamic | undefined,
  queueKey: QueueKey,
  metadata: Map<number, QueueTaskItem>,
): QueueSection {
  const merge = (items: QueueTaskDynamic[] | undefined) =>
    (items ?? []).map((item) => mergeDynamicItem(item, queueKey, metadata));
  return {
    active: merge(section?.active),
    queued: merge(section?.queued),
    history: metaSection?.history ?? [],
  };
}

function mergeTaskQueue(
  metaQueue: TaskQueue | null,
  dynamic: TaskQueueDynamic,
): TaskQueue {
  const metadata = buildTaskMetaMap(metaQueue);
  const associations: Record<string, QueueTaskItem[]> = {
    ...(metaQueue?.associations ?? {}),
  };
  for (const [code, items] of Object.entries(dynamic.associations ?? {})) {
    associations[code] = (items ?? []).map((item) =>
      mergeDynamicItem(
        item,
        metadata.get(item.queue_task_id)?.queue ?? 'recording',
        metadata,
      ),
    );
  }
  return {
    recording: mergeDynamicSection(
      metaQueue?.recording,
      dynamic.recording,
      'recording',
      metadata,
    ),
    convert: mergeDynamicSection(
      metaQueue?.convert,
      dynamic.convert,
      'convert',
      metadata,
    ),
    send: mergeDynamicSection(metaQueue?.send, dynamic.send, 'send', metadata),
    associations,
  };
}

export default function TaskQueuePage() {
  const [metaQueue, setMetaQueue] = useState<TaskQueue | null>(null);
  const [dynamicQueue, setDynamicQueue] = useState<TaskQueueDynamic | null>(
    null,
  );
  const [loading, setLoading] = useState(true);
  const [pendingAction, setPendingAction] = useState<{
    taskId: number;
    action: TaskAction;
  } | null>(null);
  const [selectedTaskCode, setSelectedTaskCode] = useState<string | null>(null);
  const metaQueueRef = useRef<TaskQueue | null>(null);
  const metaVersionRef = useRef<number | null>(null);
  const refreshInFlightRef = useRef(false);
  const initializedRef = useRef(false);

  const refresh = useCallback(async (showLoading = false) => {
    if (showLoading) {
      setLoading(true);
    }
    refreshInFlightRef.current = true;
    try {
      const data = await api.getTaskQueue();
      metaQueueRef.current = data;
      setMetaQueue(data);
    } catch {
      // 任务队列刷新失败不反复提示.
    } finally {
      refreshInFlightRef.current = false;
      if (showLoading) {
        setLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    if (initializedRef.current) {
      return;
    }
    initializedRef.current = true;
    refresh(true);
  }, [refresh]);

  useEventStream<TaskQueueDynamic>('/api/events/task-queue', (dynamic) => {
    if (
      !dynamic ||
      typeof dynamic !== 'object' ||
      typeof dynamic.meta_version !== 'number' ||
      !dynamic.recording ||
      !dynamic.convert ||
      !dynamic.send
    ) {
      return;
    }
    setDynamicQueue(dynamic);
    setLoading(false);
    const previousVersion = metaVersionRef.current;
    metaVersionRef.current = dynamic.meta_version;
    if (previousVersion !== null && previousVersion !== dynamic.meta_version) {
      void refresh();
    } else if (!metaQueueRef.current && !refreshInFlightRef.current) {
      void refresh();
    }
  });

  const queue = useMemo(
    () =>
      dynamicQueue
        ? mergeTaskQueue(metaQueue, dynamicQueue)
        : (metaQueue ?? initialQueue),
    [metaQueue, dynamicQueue],
  );

  const runTaskAction = async (
    item: QueueTaskItem,
    action: TaskAction,
    task: () => Promise<unknown>,
    successMessage: string,
  ) => {
    setPendingAction({ taskId: item.queue_task_id, action });
    try {
      await task();
      toast.success(successMessage);
      await refresh();
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setPendingAction(null);
    }
  };

  const handleRetry = (item: QueueTaskItem) =>
    runTaskAction(
      item,
      'retry',
      () =>
        item.queue === 'convert'
          ? api.retryQueueTask(item.queue_task_id)
          : api.retryRecording(item.id, item.queue_task_id),
      item.queue === 'convert' ? '已重新加入转码队列' : '已重新加入发送队列',
    );

  const handlePause = (item: QueueTaskItem) =>
    runTaskAction(
      item,
      'pause',
      () => api.pauseQueueTask(item.queue_task_id),
      '任务已暂停',
    );

  const handleResume = (item: QueueTaskItem) =>
    runTaskAction(
      item,
      'resume',
      () => api.resumeQueueTask(item.queue_task_id),
      '任务已继续',
    );

  const handleDelete = (item: QueueTaskItem) =>
    runTaskAction(
      item,
      'delete',
      () => api.deleteQueueTask(item.queue_task_id),
      '任务已删除',
    );

  const renderActions = (item: QueueTaskItem) => {
    const busy =
      pendingAction?.taskId === item.queue_task_id
        ? pendingAction.action
        : null;
    const buttons = [];
    if (item.state === 'active') {
      buttons.push(
        <Tooltip key="pause">
          <TooltipTrigger asChild>
            <span className="inline-flex">
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={busy !== null}
                onClick={() => void handlePause(item)}
                aria-label="暂停"
              >
                {busy === 'pause' ? (
                  <Loader2 className="animate-spin" />
                ) : (
                  <Pause />
                )}
              </Button>
            </span>
          </TooltipTrigger>
          <TooltipContent>暂停</TooltipContent>
        </Tooltip>,
      );
    }
    if (item.status === 'paused') {
      buttons.push(
        <Tooltip key="resume">
          <TooltipTrigger asChild>
            <span className="inline-flex">
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={busy !== null}
                onClick={() => void handleResume(item)}
                aria-label="运行"
              >
                {busy === 'resume' ? (
                  <Loader2 className="animate-spin" />
                ) : (
                  <Play />
                )}
              </Button>
            </span>
          </TooltipTrigger>
          <TooltipContent>运行</TooltipContent>
        </Tooltip>,
      );
    }
    if (item.state === 'history' && item.retryable) {
      buttons.push(
        <Tooltip key="retry">
          <TooltipTrigger asChild>
            <span className="inline-flex">
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={busy !== null}
                onClick={() => void handleRetry(item)}
                aria-label="重试"
              >
                {busy === 'retry' ? (
                  <Loader2 className="animate-spin" />
                ) : (
                  <RotateCcw />
                )}
              </Button>
            </span>
          </TooltipTrigger>
          <TooltipContent>重试</TooltipContent>
        </Tooltip>,
      );
    }
    const deletable =
      item.status === 'paused' ||
      (item.state === 'history' &&
        ['failed', 'completed', 'sent', 'skipped'].includes(item.status));
    if (deletable) {
      buttons.push(
        <Tooltip key="delete">
          <TooltipTrigger asChild>
            <span className="inline-flex">
              <ConfirmDialog
                title="删除任务"
                description="删除后无法恢复."
                confirmLabel="删除"
                onConfirm={() => handleDelete(item)}
              >
                <Button
                  variant="ghost"
                  size="icon-sm"
                  disabled={busy !== null}
                  className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                  aria-label="删除"
                >
                  {busy === 'delete' ? (
                    <Loader2 className="animate-spin" />
                  ) : (
                    <Trash2 />
                  )}
                </Button>
              </ConfirmDialog>
            </span>
          </TooltipTrigger>
          <TooltipContent>删除</TooltipContent>
        </Tooltip>,
      );
    }
    if (buttons.length === 0) {
      return null;
    }
    return <div className="flex items-center gap-1">{buttons}</div>;
  };

  const buildColumns = (
    queueKey: QueueKey,
  ): DataTableColumn<QueueTaskItem>[] => [
    {
      key: 'task',
      title: '任务 ID',
      className: 'w-[110px]',
      render: (item) =>
        item.task_code ? (
          <span className="font-mono text-xs text-muted-foreground">
            {item.task_code}
          </span>
        ) : (
          <span className="text-muted-foreground">-</span>
        ),
    },
    {
      key: 'file',
      title: '文件',
      render: (item) =>
        item.file_name ? (
          <span className="block max-w-64 truncate" title={item.file_name}>
            {item.file_name}
          </span>
        ) : (
          <span className="text-muted-foreground">-</span>
        ),
    },
    {
      key: 'room',
      title: '直播间',
      render: (item) => (
        <div className="flex flex-col">
          <span>{item.host_name || '-'}</span>
          <span className="text-muted-foreground">
            {item.room_name || item.target_url}
          </span>
        </div>
      ),
    },
    {
      key: 'file_size',
      title: '大小',
      className: 'w-[110px]',
      render: (item) =>
        item.file_size ? (
          formatBytes(item.file_size)
        ) : (
          <span className="text-muted-foreground">-</span>
        ),
    },
    {
      key: 'status',
      title: '状态',
      className: 'w-[130px]',
      render: (item) => <QueueTaskStatus item={item} />,
    },
    {
      key: 'time',
      title: '时间',
      className: 'w-[170px]',
      render: (item) =>
        formatTime(
          item.state === 'history' ? item.finished_at : item.created_at,
        ),
    },
    ...(queueKey === 'convert' || queueKey === 'send'
      ? [
          {
            key: 'actions',
            title: '操作',
            className: 'w-[120px]',
            render: (item: QueueTaskItem) => renderActions(item),
          },
        ]
      : []),
  ];

  const rowsFor = (section: QueueSection) => [
    ...section.active,
    ...section.queued,
    ...section.history,
  ];

  return (
    <>
      <PageHeader
        title="任务队列"
        actions={
          <Button variant="outline" onClick={() => refresh(true)}>
            <RefreshCw />
            刷新
          </Button>
        }
      />
      <Tabs defaultValue="recording" className="gap-4">
        <TabsList>
          {queueTabs.map((tab) => (
            <TabsTrigger key={tab.key} value={tab.key}>
              {tab.label}
            </TabsTrigger>
          ))}
        </TabsList>
        {queueTabs.map((tab) => (
          <TabsContent key={tab.key} value={tab.key}>
            <DataTable
              columns={buildColumns(tab.key)}
              rows={rowsFor(queue[tab.key])}
              rowKey={(item) => item.key}
              loading={loading}
              minWidth={920}
              emptyText="暂无任务"
              onRowClick={(item) => {
                if (item.task_code) {
                  setSelectedTaskCode(item.task_code);
                }
              }}
            />
          </TabsContent>
        ))}
      </Tabs>
      <TaskAssociationDialog
        taskCode={selectedTaskCode}
        tasks={
          selectedTaskCode ? (queue.associations[selectedTaskCode] ?? []) : []
        }
        open={selectedTaskCode !== null}
        onClose={() => setSelectedTaskCode(null)}
      />
    </>
  );
}
