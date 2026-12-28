import ConfirmDialog from '@/components/ConfirmDialog';
import DataTable, { type DataTableColumn } from '@/components/DataTable';
import PageHeader from '@/components/PageHeader';
import StatusText from '@/components/StatusText';
import TelegramTargetPicker from '@/components/TelegramTargetPicker';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import {
  api,
  type Settings,
  type SortDirection,
  type Target,
  type TargetQuery,
  type TargetSortKey,
  type TelegramAccount,
  targetQueryString,
} from '@/services/api';
import { useEventStream } from '@/hooks/useEventStream';
import { errorMessage, formatElapsedTime } from '@/utils/format';
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Link as LinkIcon,
  Loader2,
  Pause,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Search,
  Trash2,
} from 'lucide-react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { toast } from 'sonner';
import TargetEditDialog from './TargetEditDialog';

interface TargetSortState {
  key: TargetSortKey;
  direction: SortDirection;
}

function SortableHeader({
  label,
  direction,
  onClick,
}: {
  label: string;
  direction: SortDirection | null;
  onClick: () => void;
}) {
  const Icon =
    direction === 'asc'
      ? ArrowUp
      : direction === 'desc'
        ? ArrowDown
        : ArrowUpDown;
  return (
    <button
      type="button"
      onClick={onClick}
      className="inline-flex items-center gap-1 rounded-sm hover:text-foreground/80 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
    >
      {label}
      <Icon
        className={
          direction ? 'size-3.5' : 'size-3.5 text-muted-foreground'
        }
        aria-hidden="true"
      />
    </button>
  );
}

export default function TargetsPage() {
  const [targets, setTargets] = useState<Target[]>([]);
  const [accounts, setAccounts] = useState<TelegramAccount[]>([]);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [url, setUrl] = useState('');
  const [searchInput, setSearchInput] = useState('');
  const [search, setSearch] = useState('');
  const [sort, setSort] = useState<TargetSortState | null>(null);
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [switchingId, setSwitchingId] = useState<number | null>(null);
  const [editingTarget, setEditingTarget] = useState<Target | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const initializedRef = useRef(false);
  const requestSeqRef = useRef(0);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setSearch(searchInput.trim());
    }, 300);
    return () => window.clearTimeout(timer);
  }, [searchInput]);

  const targetQuery = useMemo<TargetQuery>(() => {
    const query: TargetQuery = {};
    if (search) {
      query.search = search;
    }
    if (sort) {
      query.sort_by = sort.key;
      query.sort_order = sort.direction;
    }
    return query;
  }, [search, sort]);
  const queryPath = useMemo(
    () => targetQueryString(targetQuery),
    [targetQuery],
  );

  const refresh = useCallback(
    async (showLoading = false) => {
      const requestId = ++requestSeqRef.current;
      if (showLoading) {
        setLoading(true);
      }
      try {
        const data = await api.listTargets(targetQuery);
        if (requestId === requestSeqRef.current) {
          setTargets(data);
        }
      } catch (error) {
        toast.error(errorMessage(error));
      } finally {
        if (showLoading) {
          setLoading(false);
        }
      }
    },
    [targetQuery],
  );

  const refreshAccounts = useCallback(async () => {
    try {
      setAccounts(await api.listTelegramAccounts());
    } catch {
      // 发送账号列表轮询失败不反复弹窗提示.
    }
  }, []);

  useEffect(() => {
    const showLoading = !initializedRef.current;
    initializedRef.current = true;
    void refresh(showLoading);
  }, [refresh]);

  useEffect(() => {
    refreshAccounts();
    api
      .getSettings()
      .then(setSettings)
      .catch(() => {});
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [refreshAccounts]);

  useEventStream<Target[]>(`/api/events/targets${queryPath}`, (data) => {
    requestSeqRef.current += 1;
    setTargets(data);
    setLoading(false);
  });

  const toggleSort = (key: TargetSortKey) => {
    setSort((current) => {
      if (!current || current.key !== key) {
        return { key, direction: 'asc' };
      }
      return {
        key,
        direction: current.direction === 'asc' ? 'desc' : 'asc',
      };
    });
  };

  const handleAdd = async () => {
    const value = url.trim();
    if (!value) {
      toast.warning('请输入直播间地址');
      return;
    }
    setSubmitting(true);
    try {
      await api.addTarget(value);
      setUrl('');
      toast.success('已添加监听目标');
      await refresh();
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setSubmitting(false);
    }
  };

  const handleToggle = async (target: Target, enabled: boolean) => {
    setSwitchingId(target.id);
    try {
      await api.updateTarget(target.id, { enabled });
      await refresh();
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setSwitchingId(null);
    }
  };

  const handleDelete = async (target: Target) => {
    try {
      await api.deleteTarget(target.id);
      toast.success('已删除监听目标');
      await refresh();
    } catch (error) {
      toast.error(errorMessage(error));
    }
  };

  const handleTelegramChange = async (
    target: Target,
    accountId: number,
    targetId: number,
  ) => {
    try {
      await api.updateTarget(target.id, {
        telegram_account_id: accountId,
        telegram_target_id: targetId,
      });
      await refresh();
    } catch (error) {
      toast.error(errorMessage(error));
    }
  };

  const renderStatus = (target: Target) => {
    if (!target.enabled) {
      return <StatusText tone="danger">已暂停</StatusText>;
    }
    if (target.recording) {
      return (
        <StatusText tone="success">
          录制中(
          {target.last_start_time
            ? formatElapsedTime(target.last_start_time, now)
            : '00:00'}
          )
        </StatusText>
      );
    }
    if (target.recording_preparing) {
      return <StatusText tone="success">准备录制</StatusText>;
    }
    if (target.initializing) {
      return <StatusText tone="muted">初始化中</StatusText>;
    }
    if (target.live) {
      return <StatusText tone="success">直播中</StatusText>;
    }
    if (target.last_error) {
      return (
        <Tooltip>
          <TooltipTrigger asChild>
            <span tabIndex={0} className="inline-flex">
              <StatusText tone="danger">异常</StatusText>
            </span>
          </TooltipTrigger>
          <TooltipContent>{target.last_error}</TooltipContent>
        </Tooltip>
      );
    }
    return <StatusText tone="muted">未开播</StatusText>;
  };

  const columns: DataTableColumn<Target>[] = [
    {
      key: 'room',
      title: '主播 / 房间',
      render: (target) => (
        <div className="flex flex-col">
          <span className="font-medium">{target.host_name || '-'}</span>
          <span className="text-muted-foreground">
            {target.room_name || target.url}
          </span>
        </div>
      ),
    },
    {
      key: 'platform',
      title: (
        <SortableHeader
          label="平台"
          direction={sort?.key === 'platform' ? sort.direction : null}
          onClick={() => toggleSort('platform')}
        />
      ),
      className: 'w-[110px]',
      render: (target) => target.platform || '-',
    },
    {
      key: 'url',
      title: '直播间',
      render: (target) => (
        <a
          href={target.url}
          target="_blank"
          rel="noreferrer"
          className="block max-w-72 truncate text-primary underline-offset-4 hover:underline"
        >
          {target.url}
        </a>
      ),
    },
    {
      key: 'status',
      title: (
        <SortableHeader
          label="状态"
          direction={sort?.key === 'status' ? sort.direction : null}
          onClick={() => toggleSort('status')}
        />
      ),
      className: 'w-[120px]',
      render: (target) => renderStatus(target),
    },
    {
      key: 'telegram',
      title: '发送到',
      className: 'w-[260px]',
      render: (target) => (
        <TelegramTargetPicker
          accounts={accounts}
          accountId={target.telegram_account_id}
          targetId={target.telegram_target_id}
          displayMode={settings?.send_target_display_mode ?? 'name'}
          onChange={(accountId, targetId) =>
            handleTelegramChange(target, accountId, targetId)
          }
        />
      ),
    },
    {
      key: 'actions',
      title: '操作',
      className: 'w-[120px]',
      render: (target) => (
        <div className="flex items-center gap-1">
          <Tooltip>
            <TooltipTrigger asChild>
              <span className="inline-flex">
                <Button
                  variant="ghost"
                  size="icon-sm"
                  disabled={switchingId === target.id}
                  onClick={() => handleToggle(target, !target.enabled)}
                  aria-label={target.enabled ? '停用监听' : '启用监听'}
                >
                  {target.enabled ? <Pause /> : <Play />}
                </Button>
              </span>
            </TooltipTrigger>
            <TooltipContent>
              {target.enabled ? '停用监听' : '启用监听'}
            </TooltipContent>
          </Tooltip>
          <Tooltip>
            <TooltipTrigger asChild>
              <span className="inline-flex">
                <Button
                  variant="ghost"
                  size="icon-sm"
                  onClick={() => setEditingTarget(target)}
                  aria-label="编辑监听目标"
                >
                  <Pencil />
                </Button>
              </span>
            </TooltipTrigger>
            <TooltipContent>编辑监听目标</TooltipContent>
          </Tooltip>
          <Tooltip>
            <TooltipTrigger asChild>
              <span className="inline-flex">
                <ConfirmDialog
                  title="删除监听目标"
                  description="删除后停止监听与录制."
                  confirmLabel="删除"
                  onConfirm={() => handleDelete(target)}
                >
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                    aria-label="删除监听目标"
                  >
                    <Trash2 />
                  </Button>
                </ConfirmDialog>
              </span>
            </TooltipTrigger>
            <TooltipContent>删除监听目标</TooltipContent>
          </Tooltip>
        </div>
      ),
    },
  ];

  return (
    <>
      <PageHeader
        title="监听目标"
        actions={
          <Button variant="outline" onClick={() => refresh(true)}>
            <RefreshCw />
            刷新
          </Button>
        }
      />
      <div className="flex flex-col gap-4">
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex w-full max-w-xl">
            <div className="relative flex-1">
              <LinkIcon className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={url}
                onChange={(event) => setUrl(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === 'Enter') {
                    handleAdd();
                  }
                }}
                className="rounded-r-none pl-8"
                placeholder="直播间地址"
              />
            </div>
            <Button
              className="rounded-l-none"
              disabled={submitting}
              onClick={handleAdd}
            >
              {submitting ? <Loader2 className="animate-spin" /> : <Plus />}
              添加监听
            </Button>
          </div>
          <div className="relative w-72 max-w-full">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={searchInput}
              onChange={(event) => setSearchInput(event.target.value)}
              className="pl-8"
              placeholder="搜索主播 / 房间 / 直播间 URL"
              aria-label="搜索监听目标"
            />
          </div>
        </div>
        <DataTable
          columns={columns}
          rows={targets}
          rowKey={(target) => target.id}
          loading={loading}
          minWidth={1080}
          emptyText="暂无监听目标"
        />
      </div>
      <TargetEditDialog
        open={editingTarget !== null}
        target={editingTarget}
        defaults={settings}
        onClose={() => setEditingTarget(null)}
        onChanged={refresh}
      />
    </>
  );
}
