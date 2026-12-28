export interface Target {
  id: number;
  url: string;
  enabled: boolean;
  telegram_account_id: number;
  telegram_target_id: number;
  monitor_interval_seconds: number | null;
  auto_delete_original_after_convert: boolean | null;
  auto_delete_converted_after_send: boolean | null;
  auto_delete_original_after_send: boolean | null;
  custom_variables: Record<string, string>;
  created_at: number;
  platform: string;
  host_name: string;
  room_name: string;
  live: boolean;
  listening: boolean;
  recording: boolean;
  recording_preparing: boolean;
  initializing: boolean;
  last_error?: string;
  last_start_time?: number;
  live_id?: string;
}

export interface TelegramTarget {
  id: number;
  account_id: number;
  chat_id: string;
  title: string;
  created_at: number;
}

export interface TelegramStatus {
  mode: string;
  configured: boolean;
  authorized: boolean;
  account?: string;
  user_id?: number;
  premium?: boolean;
  error?: string;
}

export interface TelegramAccount {
  id: number;
  name: string;
  mode: 'bot' | 'user' | string;
  api_id: number;
  phone: string;
  has_api_hash: boolean;
  has_bot_token: boolean;
  created_at: number;
  updated_at: number;
  targets: TelegramTarget[];
  status: TelegramStatus;
}

export interface LoginResult {
  state: string;
  message?: string;
  resend_after?: number;
}

export interface TelegramAccountPayload {
  name: string;
  mode: string;
  api_id: number;
  api_hash: string;
  bot_token: string;
  phone: string;
}

export type TargetDisplayMode = 'name' | 'id';
export type ConvertFailureAction = 'send_original' | 'fail';
export type TargetSortKey = 'platform' | 'status';
export type SortDirection = 'asc' | 'desc';

export interface TargetQuery {
  search?: string;
  sort_by?: TargetSortKey;
  sort_order?: SortDirection;
}

export function targetQueryString(query?: TargetQuery): string {
  if (!query) {
    return '';
  }
  const params = new URLSearchParams();
  if (query.search) {
    params.set('search', query.search);
  }
  if (query.sort_by) {
    params.set('sort_by', query.sort_by);
    params.set('sort_order', query.sort_order ?? 'asc');
  }
  const value = params.toString();
  return value ? `?${value}` : '';
}

export interface CustomVariable {
  key: string;
  label: string;
}

export interface Settings {
  max_recording_concurrency: number;
  max_convert_concurrency: number;
  max_send_concurrency: number;
  queue_cleanup_days: number;
  premium_4gb_upload: boolean;
  single_file_size_percent: number;
  monitor_interval_seconds: number;
  send_target_display_mode: TargetDisplayMode;
  ffmpeg_path: string;
  convert_failure_action: ConvertFailureAction;
  auto_delete_original_after_convert: boolean;
  auto_delete_converted_after_send: boolean;
  auto_delete_original_after_send: boolean;
  filename_template: string;
  description_template: string;
  custom_variables: CustomVariable[];
  ffmpeg_status: 'available' | 'missing' | 'error';
  ffmpeg_available: boolean;
  ffmpeg_resolved: string;
  ffmpeg_version?: string;
  ffmpeg_error?: string;
}

export type QueueKey = 'recording' | 'convert' | 'send';

export interface AuthStatus {
  authenticated: boolean;
  username?: string;
}

export interface QueueSendProgress {
  sent_files: number;
  total_files: number;
  uploaded: number;
  total: number;
  speed: number;
}

export interface QueueTaskItem {
  key: string;
  id: number;
  queue_task_id: number;
  queue: QueueKey;
  state: 'active' | 'queued' | 'history';
  task_code: string;
  file_name: string;
  host_name: string;
  room_name: string;
  target_url: string;
  status: string;
  error?: string;
  file_size?: number;
  created_at?: number;
  finished_at?: number;
  retryable?: boolean;
  send_progress?: QueueSendProgress;
}

export interface QueueSection {
  active: QueueTaskItem[];
  queued: QueueTaskItem[];
  history: QueueTaskItem[];
}

export interface TaskQueue {
  recording: QueueSection;
  convert: QueueSection;
  send: QueueSection;
  associations: Record<string, QueueTaskItem[]>;
}

export interface QueueTaskDynamic {
  queue_task_id: number;
  state: 'active' | 'queued' | 'history';
  status: string;
  error?: string;
  file_size?: number;
  finished_at?: number;
  retryable?: boolean;
  send_progress?: QueueSendProgress;
}

export interface QueueSectionDynamic {
  active: QueueTaskDynamic[];
  queued: QueueTaskDynamic[];
}

export interface TaskQueueDynamic {
  meta_version: number;
  recording: QueueSectionDynamic;
  convert: QueueSectionDynamic;
  send: QueueSectionDynamic;
  associations: Record<string, QueueTaskDynamic[]>;
}

const PASSWORD_KEY = 'pass' + 'word';

async function request<T>(input: string, init?: RequestInit): Promise<T> {
  const response = await fetch(input, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  });
  if (response.status === 204) {
    return undefined as T;
  }
  const data = await response.json().catch(() => null);
  if (!response.ok) {
    if (response.status === 401 && input !== '/api/auth/login') {
      window.dispatchEvent(new Event('recgram-unauthorized'));
    }
    const message =
      data && typeof data === 'object' && 'error' in data
        ? String((data as { error?: string }).error)
        : `请求失败 (${response.status})`;
    throw new Error(message);
  }
  return data as T;
}

export const api = {
  getAuthStatus: () => request<AuthStatus>('/api/auth/status'),
  login: (username: string, password: string) =>
    request<{ username: string }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  listTargets: (query?: TargetQuery) =>
    request<Target[]>(`/api/targets${targetQueryString(query)}`),
  addTarget: (url: string) =>
    request<Target>('/api/targets', {
      method: 'POST',
      body: JSON.stringify({ url }),
    }),
  updateTarget: (
    id: number,
    payload: {
      enabled?: boolean;
      telegram_account_id?: number;
      telegram_target_id?: number;
    },
  ) =>
    request<Target>(`/api/targets/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  deleteTarget: (id: number) =>
    request<void>(`/api/targets/${id}`, { method: 'DELETE' }),
  updateTargetConfig: (
    id: number,
    payload: {
      monitor_interval_seconds: number;
      auto_delete_original_after_convert: boolean;
      auto_delete_converted_after_send: boolean;
      auto_delete_original_after_send: boolean;
      custom_variables?: Record<string, string>;
    },
  ) =>
    request<Target>(`/api/targets/${id}/config`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  getTaskQueue: () => request<TaskQueue>('/api/task-queue'),
  retryRecording: (id: number, queueTaskId: number) =>
    request<{ status: string }>(`/api/recordings/${id}/retry`, {
      method: 'POST',
      body: JSON.stringify({ queue_task_id: queueTaskId }),
    }),
  pauseQueueTask: (id: number) =>
    request<{ status: string }>(`/api/queue-tasks/${id}/pause`, {
      method: 'POST',
    }),
  resumeQueueTask: (id: number) =>
    request<{ status: string }>(`/api/queue-tasks/${id}/resume`, {
      method: 'POST',
    }),
  retryQueueTask: (id: number) =>
    request<{ status: string }>(`/api/queue-tasks/${id}/retry`, {
      method: 'POST',
    }),
  deleteQueueTask: (id: number) =>
    request<void>(`/api/queue-tasks/${id}`, { method: 'DELETE' }),
  getSettings: () => request<Settings>('/api/settings'),
  updateSettings: (payload: {
    max_recording_concurrency: number;
    max_convert_concurrency: number;
    max_send_concurrency: number;
    queue_cleanup_days: number;
    premium_4gb_upload: boolean;
    single_file_size_percent: number;
    monitor_interval_seconds: number;
    send_target_display_mode: TargetDisplayMode;
    ffmpeg_path: string;
    convert_failure_action: ConvertFailureAction;
    auto_delete_original_after_convert: boolean;
    auto_delete_converted_after_send: boolean;
    auto_delete_original_after_send: boolean;
    filename_template: string;
    description_template: string;
    custom_variables: CustomVariable[];
  }) =>
    request<Settings>('/api/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  listTelegramAccounts: () =>
    request<TelegramAccount[]>('/api/telegram/accounts'),
  refreshTelegramAccount: (id: number) =>
    request<TelegramStatus>(`/api/telegram/accounts/${id}/refresh`, {
      method: 'POST',
    }),
  addTelegramAccount: (payload: TelegramAccountPayload) =>
    request<TelegramAccount>('/api/telegram/accounts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateTelegramAccount: (id: number, payload: TelegramAccountPayload) =>
    request<TelegramAccount>(`/api/telegram/accounts/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteTelegramAccount: (id: number) =>
    request<void>(`/api/telegram/accounts/${id}`, { method: 'DELETE' }),
  startTelegramLogin: (accountId: number) =>
    request<LoginResult>(`/api/telegram/accounts/${accountId}/login/start`, {
      method: 'POST',
    }),
  submitTelegramCode: (accountId: number, code: string) =>
    request<LoginResult>(`/api/telegram/accounts/${accountId}/login/code`, {
      method: 'POST',
      body: JSON.stringify({ code }),
    }),
  submitTelegramPassword: (accountId: number, secret: string) =>
    request<LoginResult>(
      `/api/telegram/accounts/${accountId}/login/${PASSWORD_KEY}`,
      {
        method: 'POST',
        body: JSON.stringify({ secret }),
      },
    ),
  addTelegramTarget: (accountId: number, chatId: string) =>
    request<TelegramTarget>(`/api/telegram/accounts/${accountId}/targets`, {
      method: 'POST',
      body: JSON.stringify({ chat_id: chatId }),
    }),
  deleteTelegramTarget: (id: number) =>
    request<void>(`/api/telegram/targets/${id}`, { method: 'DELETE' }),
  testTelegramTarget: (id: number) =>
    request<{ status: string }>(`/api/telegram/targets/${id}/test`, {
      method: 'POST',
    }),
};
