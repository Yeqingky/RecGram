import DataTable, { type DataTableColumn } from '@/components/DataTable';
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import type { QueueTaskItem } from '@/services/api';
import { formatTime } from '@/utils/format';
import { QueueTaskStatus, queueLabels } from './TaskStatus';

interface Props {
  taskCode: string | null;
  tasks: QueueTaskItem[];
  open: boolean;
  onClose: () => void;
}

const columns: DataTableColumn<QueueTaskItem>[] = [
  {
    key: 'queue',
    title: '队列',
    className: 'w-[100px]',
    render: (item) => queueLabels[item.queue] ?? item.queue,
  },
  {
    key: 'file',
    title: '文件',
    render: (item) =>
      item.file_name ? (
        <span className="block max-w-56 truncate" title={item.file_name}>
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
      formatTime(item.state === 'history' ? item.finished_at : item.created_at),
  },
];

export default function TaskAssociationDialog({
  taskCode,
  tasks,
  open,
  onClose,
}: Props) {
  return (
    <Dialog
      open={open}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) {
          onClose();
        }
      }}
    >
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader className="border-b pb-3">
          <DialogTitle className="flex items-center gap-2">
            任务关联
            <span className="font-mono text-sm font-normal text-muted-foreground">
              {taskCode}
            </span>
          </DialogTitle>
        </DialogHeader>
        <DataTable
          columns={columns}
          rows={tasks}
          rowKey={(item) => item.key}
          pagination={false}
          minWidth={680}
          emptyText="暂无关联任务"
        />
      </DialogContent>
    </Dialog>
  );
}
