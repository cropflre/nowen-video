import api from './client'
import type {
  Media,
  Series,
  WatchHistory,
  PaginatedResponse,
  ListResponse,
  AggregatedRecentResponse,
  MixedItem,
  MediaDetailEnhanced,
  DanmakuComment,
} from '@/types'

// ==================== 媒体 ====================
export const mediaApi = {
  list: (params: { page?: number; size?: number; library_id?: string }) =>
    api.get<PaginatedResponse<Media>>('/media', { params }),

  listAggregated: (params: { page?: number; size?: number; library_id?: string }) =>
    api.get<PaginatedResponse<Media>>('/media/aggregated', { params }),

  detail: (id: string) =>
    api.get<{ data: Media }>(`/media/${id}`),

  detailEnhanced: (id: string) =>
    api.get<{ data: MediaDetailEnhanced }>(`/media/${id}/enhanced`),

  getPersons: (id: string) =>
    api.get<ListResponse<import('@/types').MediaPerson>>(`/media/${id}/persons`),

  recent: (limit = 20) =>
    api.get<ListResponse<Media>>('/media/recent', { params: { limit } }),

  recentAggregated: (limit = 20) =>
    api.get<AggregatedRecentResponse>('/media/recent/aggregated', { params: { limit } }),

  recentMixed: (limit = 20, catalog?: 'home') =>
    api.get<ListResponse<MixedItem>>('/media/recent/mixed', { params: { limit, catalog } }),

  listMixed: (params: {
    page?: number
    size?: number
    library_id?: string
    type?: 'movie' | 'series'
    genre?: string
    genres?: string
    country?: string
    min_rating?: number
    facets?: 1
    q?: string
    year_from?: number
    year_to?: number
    sort?: 'added' | 'title' | 'year' | 'rating' | 'relevance'
    order?: 'asc' | 'desc'
  }, signal?: AbortSignal) =>
    api.get<PaginatedResponse<MixedItem> & { movie_count: number; series_count: number; facets?: { genres: string[]; countries: string[]; total: number; series_count: number } | null }>('/media/mixed', { params, signal }),

  continueWatching: (limit = 10, catalog?: 'home') =>
    api.get<ListResponse<WatchHistory>>('/media/continue', { params: { limit, catalog } }),

  search: (q: string, page = 1, size = 20) =>
    api.get<PaginatedResponse<Media>>('/search', { params: { q, page, size } }),

  searchAdvanced: (params: {
    q?: string
    type?: string
    genre?: string
    year_min?: number
    year_max?: number
    min_rating?: number
    sort_by?: string
    sort_order?: string
    page?: number
    size?: number
  }) =>
    api.get<PaginatedResponse<Media>>('/search/advanced', { params }),

  searchMixed: (q: string, page = 1, size = 20) =>
    api.get<{
      media: Media[]
      series: Series[]
      media_total: number
      series_total: number
      page: number
      size: number
    }>('/search/mixed', { params: { q, page, size } }),

  scrape: (id: string, mode?: 'fill-missing' | 'replace') =>
    api.post(`/media/${id}/scrape`, mode ? { mode } : undefined),

  danmaku: (id: string, params?: number | { limit?: number; auto_match?: boolean }) => {
    const query = typeof params === 'number'
      ? { limit: params }
      : {
          ...(params?.limit ? { limit: params.limit } : {}),
          ...(params?.auto_match ? { auto_match: 1 } : {}),
        }
    return api.get<import('@/types').DanmakuListResponse>(`/media/${id}/danmaku`, { params: query })
  },

  sendDanmaku: (id: string, payload: { content: string; position: number; color?: string; mode?: string }) =>
    api.post<{ data: DanmakuComment }>(`/media/${id}/danmaku`, payload),

  matchDanmaku: (id: string, force = true) =>
    api.post<import('@/types').DanmakuListResponse>(`/media/${id}/danmaku/match`, { force }),

  searchDanmaku: (keyword: string, episode?: string, providerId?: string) =>
    api.get<{ data: import('@/types').DanmakuSearchAnime[]; total: number }>('/danmaku/search', {
      params: {
        keyword,
        ...(episode ? { episode } : {}),
        ...(providerId ? { provider_id: providerId } : {}),
      },
    }),

  bindDanmaku: (id: string, payload: { provider_id: string; episode_id: string; anime_title?: string; episode_title?: string }) =>
    api.post<import('@/types').DanmakuListResponse>(`/media/${id}/danmaku/bind`, payload),

  updateDanmakuOffset: (id: string, offsetSeconds: number) =>
    api.patch<{ binding: import('@/types').DanmakuBinding; offset_seconds: number }>(`/media/${id}/danmaku/offset`, {
      offset_seconds: offsetSeconds,
    }),

  importDanmakuXML: (id: string, file: File) => {
    const form = new FormData()
    form.append('file', file)
    return api.post<import('@/types').DanmakuListResponse>(`/media/${id}/danmaku/import-xml`, form, {
      headers: { 'Content-Type': 'multipart/form-data' },
    })
  },

  exportDanmakuXML: (id: string) =>
    api.get<Blob>(`/media/${id}/danmaku/export-xml`, { responseType: 'blob' }),

  unbindDanmaku: (id: string) =>
    api.delete<import('@/types').DanmakuListResponse>(`/media/${id}/danmaku/binding`),

  batchMatchSeriesDanmaku: (seriesId: string, force = false) =>
    api.post<{ data: import('@/types').DanmakuBatchResult }>(`/series/${seriesId}/danmaku/match`, { force }),

  batchMatchDanmaku: (mediaIds: string[], force = false) =>
    api.post<{ data: import('@/types').DanmakuBatchResult }>('/danmaku/batch-match', { media_ids: mediaIds, force }),
}

// ==================== 演员 ====================
export const personApi = {
  /** 搜索演员/演职人员（匹配名称和原名） */
  search: (q: string, limit = 10) =>
    api.get<{ data: import('@/types').Person[] }>('/persons/search', { params: { q, limit } }),

  /** 获取演员详情 */
  getDetail: (personId: string) =>
    api.get<{ data: import('@/types').Person }>(`/persons/${personId}`),

  /** 获取某个演员参演的所有影视作品 */
  getMedia: (personId: string) =>
    api.get<{ media: Media[]; series: Series[] }>(`/persons/${personId}/media`),
}

// ==================== 电影系列合集 ====================
export const collectionApi = {
  /** Read-only cards grouped by source library, with per-library counts. */
  listByLibrary: (params: { page: number; size: number; library_id?: string; keyword?: string; decade?: number; min_count?: number; sort?: string; locale?: string; include_genres?: 1 }) =>
    api.get<{ data: (import('@/types').MovieCollection & { library_id: string })[]; total: number }>('/collections', { params: { ...params, scope: 'library' } }),

  /** 获取电影所属的合集 */
  getMediaCollection: (mediaId: string) =>
    api.get<{ data: import('@/types').CollectionWithMedia | null }>(`/media/${mediaId}/collection`),

  /** 获取合集详情 */
  getDetail: (collectionId: string, libraryId?: string) =>
    api.get<{ data: import('@/types').CollectionWithMedia }>(`/collections/${collectionId}`, { params: { library_id: libraryId } }),

  /** 获取合集列表（支持排序和来源筛选） */
  list: (params?: { page?: number; size?: number; sort?: string; auto?: string; library_id?: string }) =>
    api.get<{ data: import('@/types').MovieCollection[]; total: number }>('/collections', { params }),

  /** 搜索合集 */
  search: (keyword: string, limit = 10) =>
    api.get<{ data: import('@/types').MovieCollection[] }>('/collections/search', { params: { keyword, limit } }),

  /** 合并所有同名重复合集（管理员） */
  mergeDuplicates: () =>
    api.post<{ message: string; merged: number }>('/admin/collections/merge-duplicates'),

  /** 清理所有空壳合集（管理员） */
  cleanupEmpty: () =>
    api.post<{ message: string; cleaned: number }>('/admin/collections/cleanup-empty'),

  /** 重新匹配所有合集（管理员） */
  rematch: () =>
    api.post<{ message: string; created: number }>('/admin/collections/rematch'),

  /** 获取重复合集统计信息（管理员） */
  getDuplicateStats: () =>
    api.get<{ data: Record<string, number>; count: number }>('/admin/collections/duplicate-stats'),
}
