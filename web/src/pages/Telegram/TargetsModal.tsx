import DataTable, { type DataTableColumn } from '@/components/DataTable';
import TelegramAccountIdentity from '@/components/TelegramAccountIdentity';
import TelegramStatusBadge from '@/components/TelegramStatusBadge';
import { Alert, AlertTitle } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import {
  api,
  type TargetDisplayMode,
  type TelegramAccount,
  type TelegramTarget,
} from '@/services/api';
import { errorMessage } from '@/utils/format';
import { telegramAccountLabel, telegramModeLabel } from '@/utils/telegram';
import { CircleAlert, Loader2, Plus, Send, Trash2 } from 'lucide-react';
import { useEffect, useState } from 'react';
import { toast } from 'sonner';

interface Props {
  account: TelegramAccount | null;
  open: boolean;
  displayMode: TargetDisplayMode;
  onClose: () => void;
  onChanged: () => Promise<void> | void;
}

export default function TelegramTargetsModal({
  account,
  open,
  displayMode,
  onClose,
  onChanged,
}: Props) {
  const [targetInput, setTargetInput] = useState('');
  const [addingTarget, setAddingTarget] = useState(false);
  const [testingTargetId, setTestingTargetId] = useState<number | null>(null);
  const [pendingDeleteId, setPendingDeleteId] = useState<number | null>(null);

  useEffect(() => {
    if (open) {
      setTargetInput('');
      setPendingDeleteId(null);
    }
  }, [open, account?.id]);

  const handleAddTarget = async () => {
    if (!account) {
      return;
    }
    const chatId = targetInput.trim();
    if (!chatId) {
      toast.warning('请输入目标/会话 ID');
      return;
    }
    setAddingTarget(true);
    try {
      await api.addTelegramTarget(account.id, chatId);
      setTargetInput('');
      toast.success('已添加发送目标');
      await onChanged();
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setAddingTarget(false);
    }
  };

  const handleDeleteTarget = async (target: TelegramTarget) => {
    try {
      await api.deleteTelegramTarget(target.id);
      setPendingDeleteId(null);
      toast.success('发送目标已删除');
      await onChanged();
    } catch (error) {
      toast.error(errorMessage(error));
    }
  };

  const handleTestTarget = async (target: TelegramTarget) => {
    setTestingTargetId(target.id);
    try {
      await api.testTelegramTarget(target.id);
      toast.success('测试消息已发送');
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setTestingTargetId(null);
    }
  };

  const targetColumns: DataTableColumn<TelegramTarget>[] = [
    {
      key: 'chat_id',
      title: '目标 / 会话 ID',
      render: (target) => (
        <div className="flex flex-col">
          {displayMode === 'id' ? (
            <>
              <span>{target.chat_id}</span>
              {target.title ? (
                <span className="text-xs text-muted-foreground">
                  {target.title}
                </span>
              ) : null}
            </>
          ) : (
            <>
              {target.title ? <span>{target.title}</span> : null}
              <span className="text-xs text-muted-foreground">
                {target.chat_id}
              </span>
            </>
          )}
        </div>
      ),
    },
    {
      key: 'actions',
      title: '操作',
      className: 'w-[160px]',
      render: (target) => {
        if (pendingDeleteId === target.id) {
          return (
            <div className="flex items-center gap-1">
              <Button
                variant="destructive"
                size="xs"
                onClick={() => handleDeleteTarget(target)}
              >
                删除
              </Button>
              <Button
                variant="outline"
                size="xs"
                onClick={() => setPendingDeleteId(null)}
              >
                取消
              </Button>
            </div>
          );
        }
        const testing = testingTargetId === target.id;
        return (
          <div className="flex items-center gap-1">
            <Button
              variant="ghost"
              size="sm"
              disabled={testing}
              onClick={() => handleTestTarget(target)}
            >
              {testing ? <Loader2 className="animate-spin" /> : <Send />}
              测试
            </Button>
            <Button
              variant="ghost"
              size="icon-sm"
              className="text-destructive hover:bg-destructive/10 hover:text-destructive"
              aria-label="删除发送目标"
              onClick={() => setPendingDeleteId(target.id)}
            >
              <Trash2 />
            </Button>
          </div>
        );
      },
    },
  ];

  if (!account) {
    return null;
  }

  const status = account.status;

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
        <DialogHeader>
          <DialogTitle>{telegramAccountLabel(account)}</DialogTitle>
        </DialogHeader>
        <div className="flex flex-col gap-4">
          <div className="flex flex-wrap items-center gap-3">
            <span className="text-sm">{telegramModeLabel(account.mode)}</span>
            <TelegramStatusBadge status={status} />
            {status.account ? (
              <TelegramAccountIdentity
                status={status}
                className="text-xs text-muted-foreground"
              />
            ) : null}
          </div>
          {status.error && status.configured ? (
            <Alert variant="destructive">
              <CircleAlert />
              <AlertTitle>{status.error}</AlertTitle>
            </Alert>
          ) : null}
          <div className="flex flex-col gap-2">
            <span className="text-sm font-medium">发送目标</span>
            <div className="flex w-full max-w-[360px]">
              <Input
                className="rounded-r-none"
                value={targetInput}
                onChange={(event) => setTargetInput(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === 'Enter') {
                    handleAddTarget();
                  }
                }}
                placeholder="@channel 或 -100..."
              />
              <Button
                className="rounded-l-none"
                disabled={addingTarget}
                onClick={handleAddTarget}
              >
                {addingTarget ? <Loader2 className="animate-spin" /> : <Plus />}
                添加目标
              </Button>
            </div>
            <DataTable
              columns={targetColumns}
              rows={account.targets}
              rowKey={(target) => target.id}
              emptyText="暂无发送目标"
            />
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
