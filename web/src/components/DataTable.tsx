import { Button } from '@/components/ui/button';
import { Skeleton } from '@/components/ui/skeleton';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { cn } from '@/lib/utils';
import { type MouseEvent, type ReactNode, useEffect, useState } from 'react';

export interface DataTableColumn<T> {
  key: string;
  title: ReactNode;
  className?: string;
  render: (row: T) => ReactNode;
}

interface DataTableProps<T> {
  columns: DataTableColumn<T>[];
  rows: T[];
  rowKey: (row: T) => string | number;
  loading?: boolean;
  emptyText?: string;
  pageSize?: number;
  pagination?: boolean;
  minWidth?: number;
  onRowClick?: (row: T) => void;
}

const skeletonRowCount = 4;
const PAGE_SIZE_OPTIONS = [10, 20, 50, 100];
const DEFAULT_PAGE_SIZE = 20;

function normalizePageSize(value: number): number {
  if (!Number.isFinite(value) || value <= 0) {
    return DEFAULT_PAGE_SIZE;
  }
  return Math.min(100, Math.floor(value));
}

export default function DataTable<T>({
  columns,
  rows,
  rowKey,
  loading = false,
  emptyText = '暂无数据',
  pageSize = DEFAULT_PAGE_SIZE,
  pagination = true,
  minWidth,
  onRowClick,
}: DataTableProps<T>) {
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(() => normalizePageSize(pageSize));

  useEffect(() => {
    setSize(normalizePageSize(pageSize));
  }, [pageSize]);

  const handleRowClick = (row: T, event: MouseEvent<HTMLTableRowElement>) => {
    if (!onRowClick) {
      return;
    }
    if (
      event.target instanceof Element &&
      event.target.closest(
        'button, a, input, select, textarea, [role="button"]',
      )
    ) {
      return;
    }
    onRowClick(row);
  };
  const totalPages = pagination
    ? Math.max(1, Math.ceil(rows.length / size))
    : 1;
  const currentPage = Math.min(page, totalPages);

  useEffect(() => {
    if (page !== currentPage) {
      setPage(currentPage);
    }
  }, [page, currentPage]);

  const pageRows = pagination
    ? rows.slice((currentPage - 1) * size, (currentPage - 1) * size + size)
    : rows;

  return (
    <div className="overflow-hidden rounded-lg border">
      <Table
        style={minWidth ? { minWidth } : undefined}
        className={cn(loading && rows.length > 0 && 'opacity-60')}
        aria-busy={loading}
      >
        <TableHeader>
          <TableRow>
            {columns.map((column) => (
              <TableHead key={column.key} className={column.className}>
                {column.title}
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {loading && rows.length === 0 ? (
            Array.from({ length: skeletonRowCount }, (_, rowIndex) => (
              <TableRow key={`skeleton-${rowIndex}`}>
                {columns.map((column) => (
                  <TableCell
                    key={column.key}
                    className={cn('whitespace-nowrap', column.className)}
                  >
                    <Skeleton className="h-4 w-full max-w-32" />
                  </TableCell>
                ))}
              </TableRow>
            ))
          ) : pageRows.length === 0 ? (
            <TableRow>
              <TableCell
                colSpan={columns.length}
                className="h-24 text-center text-muted-foreground"
              >
                {emptyText}
              </TableCell>
            </TableRow>
          ) : (
            pageRows.map((row) => (
              <TableRow
                key={rowKey(row)}
                className={cn(onRowClick && 'cursor-pointer')}
                onClick={
                  onRowClick ? (event) => handleRowClick(row, event) : undefined
                }
              >
                {columns.map((column) => (
                  <TableCell
                    key={column.key}
                    className={cn('whitespace-nowrap', column.className)}
                  >
                    {column.render(row)}
                  </TableCell>
                ))}
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>
      {pagination ? (
        <div className="flex flex-wrap items-center justify-between gap-2 border-t px-3 py-2 text-sm text-muted-foreground">
          <span>
            第 {currentPage} / {totalPages} 页, 共 {rows.length} 条
          </span>
          <div className="flex items-center gap-1">
            <select
              value={size}
              onChange={(event) => {
                setSize(normalizePageSize(Number(event.target.value)));
                setPage(1);
              }}
              aria-label="每页条数"
              className="mr-1 flex h-7 rounded-lg border border-input bg-transparent px-2 text-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 dark:bg-input/30"
            >
              {PAGE_SIZE_OPTIONS.map((option) => (
                <option key={option} value={option}>
                  {option} 条/页
                </option>
              ))}
            </select>
            <Button
              variant="outline"
              size="sm"
              disabled={currentPage <= 1}
              onClick={() => setPage(currentPage - 1)}
            >
              上一页
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={currentPage >= totalPages}
              onClick={() => setPage(currentPage + 1)}
            >
              下一页
            </Button>
          </div>
        </div>
      ) : null}
    </div>
  );
}
