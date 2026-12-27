import DataTable, { type DataTableColumn } from '@/components/DataTable';
import PageHeader from '@/components/PageHeader';
import { Button } from '@/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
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
import { Loader2, RefreshCw, RotateCcw } from 'lucide-react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { toast } from 'sonner';
import TaskAssociationDialog from './TaskAssociationDialog';
import { QueueTaskStatus } from './TaskStatus';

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
  const [retryingId, setRetryingId] = useState<number | null>(null);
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

  const handleRetry = async (item: QueueTaskItem) => {
    setRetryingId(item.queue_task_id);
    try {
      await api.retryRecording(item.id, item.queue_task_id);
      toast.success('已重新加入发送队列');
      await refresh();
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setRetryingId(null);
    }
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
    ...(queueKey === 'send'
      ? [
          {
            key: 'actions',
            title: '操作',
            className: 'w-[100px]',
            render: (item: QueueTaskItem) => {
              if (!item.retryable) {
                return null;
              }
              const retrying = retryingId === item.queue_task_id;
              return (
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={retrying}
                  onClick={() => handleRetry(item)}
                >
                  {retrying ? (
                    <Loader2 className="animate-spin" />
                  ) : (
                    <RotateCcw />
                  )}
                  重试
                </Button>
              );
            },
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
