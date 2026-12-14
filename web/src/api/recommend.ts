import api from './client'
import type {
  RecommendedMedia,
  ListResponse,
} from '@/types'

// ==================== 智能推荐 ====================
export const recommendApi = {
  getRecommendations: (limit = 20, catalog?: 'home') =>
    api.get<ListResponse<RecommendedMedia>>('/recommend', { params: { limit, catalog } }),

  getSimilarMedia: (mediaId: string, limit = 12) =>
    api.get<ListResponse<RecommendedMedia>>(`/recommend/similar/${mediaId}`, { params: { limit } }),
}
