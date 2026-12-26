import api from './client'
import type {
  ErrorLogDetail,
  ErrorLogGroup,
  ErrorLogItem,
  ErrorLogListParams,
  ErrorLogStats,
  ErrorLogStatus,
} from '@/types/errorLogs'

export const errorLogsApi = {
  list: (params?: ErrorLogListParams) =>
    api.get<{ data: ErrorLogItem[]; total: number; page: number; size: number }>('/admin/error-logs', { params }),

  listGroups: (params?: ErrorLogListParams) =>
    api.get<{ data: ErrorLogGroup[]; total: number; page: number; size: number }>('/admin/error-logs/groups', { params }),

  stats: (hours = 24) =>
    api.get<{ data: ErrorLogStats; dropped_count: number }>('/admin/error-logs/stats', { params: { hours } }),

  detail: (id: string) =>
    api.get<{ data: ErrorLogDetail }>(`/admin/error-logs/${encodeURIComponent(id)}`),

  updateStatus: (id: string, status: ErrorLogStatus, note = '') =>
    api.patch<{ data: ErrorLogItem }>(`/admin/error-logs/${encodeURIComponent(id)}/status`, { status, note }),

  updateFingerprintStatus: (fingerprint: string, status: ErrorLogStatus, note = '') =>
    api.patch<{ message: string; affected: number }>(
      `/admin/error-logs/fingerprint/${encodeURIComponent(fingerprint)}/status`,
      { status, note },
    ),

  deleteOne: (id: string) =>
    api.delete<{ message: string }>(`/admin/error-logs/${encodeURIComponent(id)}`),

  cleanup: (payload: { older_than_days?: number; status?: string; clear_all?: boolean }) =>
    api.post<{ message: string; deleted: number }>('/admin/error-logs/cleanup', payload),

  createTestError: () =>
    api.post<{ data: ErrorLogItem }>('/admin/error-logs/test'),

  exportLogs: (params: ErrorLogListParams & { format?: 'json' | 'markdown'; id?: string }) =>
    api.get<Blob>('/admin/error-logs/export', {
      params,
      responseType: 'blob',
    }),
}
