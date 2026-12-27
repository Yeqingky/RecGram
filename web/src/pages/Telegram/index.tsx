import ConfirmDialog from '@/components/ConfirmDialog';
import DataTable, { type DataTableColumn } from '@/components/DataTable';
import PageHeader from '@/components/PageHeader';
import TelegramAccountIdentity from '@/components/TelegramAccountIdentity';
import TelegramStatusBadge from '@/components/TelegramStatusBadge';
import { Button } from '@/components/ui/button';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import { api, type Settings, type TelegramAccount } from '@/services/api';
import { errorMessage } from '@/utils/format';
import { telegramAccountLabel, telegramModeLabel } from '@/utils/telegram';
import { Loader2, Pencil, Plus, RefreshCw, Settings2, Trash2 } from 'lucide-react';
import { useCallback, useEffect, useState } from 'react';
import { toast } from 'sonner';
import TelegramAccountDialog from './AccountDialog';
import TelegramTargetsModal from './TargetsModal';

export default function TelegramPage() {
  const [accounts, setAccounts] = useState<TelegramAccount[]>([]);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [loading, setLoading] = useState(true);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<TelegramAccount | null>(null);
  const [targetAccountId, setTargetAccountId] = useState<number | null>(null);
  const [refreshingId, setRefreshingId] = useState<number | null>(null);
  const targetAccount =
    targetAccountId === null
      ? null
      : (accounts.find((item) => item.id === targetAccountId) ?? null);

  const refresh = useCallback(async (showLoading = false) => {
    if (showLoading) {
      setLoading(true);
    }
    try {
      const data = await api.listTelegramAccounts();
      setAccounts(data);
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      if (showLoading) {
        setLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    refresh(true);
    api
      .getSettings()
      .then(setSettings)
      .catch(() => {});
    const timer = window.setInterval(() => refresh(), 5000);
    return () => window.clearInterval(timer);
  }, [refresh]);

  const openAddModal = () => {
    setEditing(null);
    setModalOpen(true);
  };

  const openEditModal = (account: TelegramAccount) => {
    setEditing(account);
    setModalOpen(true);
  };

  const closeModal = () => {
    setModalOpen(false);
    setEditing(null);
  };

  const handleDeleteAccount = async (account: TelegramAccount) => {
    try {
      await api.deleteTelegramAccount(account.id);
      if (targetAccountId === account.id) {
        setTargetAccountId(null);
      }
      toast.success('账号已删除');
      await refresh();
    } catch (error) {
      toast.error(errorMessage(error));
    }
  };

  const handleRefreshAccount = async (account: TelegramAccount) => {
    setRefreshingId(account.id);
    try {
      await api.refreshTelegramAccount(account.id);
      await refresh();
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setRefreshingId(null);
    }
  };

  const columns: DataTableColumn<TelegramAccount>[] = [
    {
      key: 'name',
      title: '名称',
      className: 'w-[180px]',
      render: (account) => (
        <span className="block max-w-40 truncate">
          {telegramAccountLabel(account)}
        </span>
      ),
    },
    {
      key: 'mode',
      title: '类型',
      className: 'w-[100px]',
      render: (account) => (
        <span className="text-sm">{telegramModeLabel(account.mode)}</span>
      ),
    },
    {
      key: 'identity',
      title: '账号',
      className: 'w-[220px]',
      render: (account) => (
        <TelegramAccountIdentity
          status={account.status}
          fallback={account.mode === 'user' ? account.phone : '机器人'}
          className="max-w-52"
        />
      ),
    },
    {
      key: 'api_id',
      title: 'API ID',
      className: 'w-[110px]',
      render: (account) => account.api_id,
    },
    {
      key: 'status',
      title: '状态',
      className: 'w-[100px]',
      render: (account) => <TelegramStatusBadge status={account.status} />,
    },
    {
      key: 'targets',
      title: '发送目标',
      className: 'w-[90px]',
      render: (account) => account.targets.length,
    },
    {
      key: 'actions',
      title: '操作',
      className: 'w-[160px]',
      render: (account) => {
        const refreshing = refreshingId === account.id;
        return (
          <div className="flex items-center gap-1">
            <Tooltip>
              <TooltipTrigger asChild>
                <span className="inline-flex">
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    disabled={refreshing}
                    onClick={() => handleRefreshAccount(account)}
                    aria-label="刷新状态"
                  >
                    {refreshing ? (
                      <Loader2 className="animate-spin" />
                    ) : (
                      <RefreshCw />
                    )}
                  </Button>
                </span>
              </TooltipTrigger>
              <TooltipContent>刷新状态</TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger asChild>
                <span className="inline-flex">
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => setTargetAccountId(account.id)}
                    aria-label="发送目标"
                  >
                    <Settings2 />
                  </Button>
                </span>
              </TooltipTrigger>
              <TooltipContent>发送目标</TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger asChild>
                <span className="inline-flex">
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => openEditModal(account)}
                    aria-label="编辑账号"
                  >
                    <Pencil />
                  </Button>
                </span>
              </TooltipTrigger>
              <TooltipContent>编辑账号</TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger asChild>
                <span className="inline-flex">
                  <ConfirmDialog
                    title="删除 Telegram 账号"
                    description="删除会同时删除其发送目标并清除监听目标关联."
                    confirmLabel="删除"
                    onConfirm={() => handleDeleteAccount(account)}
                  >
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                      aria-label="删除账号"
                    >
                      <Trash2 />
                    </Button>
                  </ConfirmDialog>
                </span>
              </TooltipTrigger>
              <TooltipContent>删除账号</TooltipContent>
            </Tooltip>
          </div>
        );
      },
    },
  ];

  return (
    <>
      <PageHeader
        title="Telegram"
        actions={
          <>
            <Button variant="outline" onClick={() => refresh(true)}>
              <RefreshCw />
              刷新
            </Button>
            <Button onClick={openAddModal}>
              <Plus />
              添加账号
            </Button>
          </>
        }
      />
      <DataTable
        columns={columns}
        rows={accounts}
        rowKey={(account) => account.id}
        loading={loading}
        minWidth={960}
        emptyText="暂无 Telegram 账号"
      />
      <TelegramAccountDialog
        open={modalOpen}
        account={editing}
        onClose={closeModal}
        onChanged={refresh}
      />
      <TelegramTargetsModal
        account={targetAccount}
        open={targetAccountId !== null && targetAccount !== null}
        displayMode={settings?.send_target_display_mode ?? 'name'}
        onClose={() => setTargetAccountId(null)}
        onChanged={refresh}
      />
    </>
  );
}
