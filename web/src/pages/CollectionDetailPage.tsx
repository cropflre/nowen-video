import { useMemo } from 'react'
import { Layers } from 'lucide-react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { collectionApi } from '@/api'
import { usePageCache } from '@/hooks/usePageCache'
import type { CollectionWithMedia } from '@/types'
import { groupByMovie } from '@/utils/collectionGroup'
import { libraryCollectionsPath, positiveCollectionPage, safeBrowseCollectionsReturn, safeLibraryCollectionsReturn } from '@/utils/collectionNavigation'
import CollectionDetailHero from '@/components/media/CollectionDetailHero'
import CollectionMovieBrowser from '@/components/media/CollectionMovieBrowser'
import { Button, EmptyState, Surface } from '@/components/design-system'
import { MediaGrid } from '@/ui'
import '@/styles/ui-collection-detail.css'

export default function CollectionDetailPage() {
  const { id } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const libraryId = searchParams.get('library_id') || undefined
  const libraryPage = positiveCollectionPage(searchParams.get('collection_page'))
  const browseReturn = safeBrowseCollectionsReturn(searchParams.get('browse_return'))
  const libraryReturn = safeLibraryCollectionsReturn(searchParams.get('library_return'), libraryId)
  const collectionsPath = browseReturn ?? libraryReturn ?? (libraryId ? libraryCollectionsPath(libraryId, libraryPage) : '/collections')

  const { data, loading, error } = usePageCache<CollectionWithMedia>(
    id ? `collection:detail:${id}:lib=${libraryId || ''}` : null,
    async () => {
      const res = await collectionApi.getDetail(id!, libraryId)
      return res.data.data
    },
    { ttl: 60_000 },
  )

  const movieCount = useMemo(() => groupByMovie(data?.media || []).length, [data?.media])
  const fileCount = data?.media?.length || 0

  if (loading && !data) {
    return (
      <div className="nv-collection-detail-page" role="status" aria-label="合集内容加载中">
        <div className="skeleton nv-collection-detail-hero-skeleton" aria-hidden="true" />
        <div className="nv-collection-detail-body">
          <MediaGrid aria-hidden="true">
            {Array.from({ length: 12 }).map((_, index) => <div key={index} className="skeleton aspect-[2/3] rounded-[var(--nv-radius-card)]" />)}
          </MediaGrid>
        </div>
      </div>
    )
  }

  if (error || !data) {
    return (
      <Surface variant="raised" className="mx-auto max-w-3xl">
        <EmptyState
          icon={<Layers size={24} />}
          title={error ? '合集不存在或加载失败' : '合集不存在'}
          description="返回合集列表后可以继续浏览其他系列合集。"
          action={<Button type="button" variant="secondary" onClick={() => navigate(collectionsPath)}>返回合集列表</Button>}
        />
      </Surface>
    )
  }

  return (
    <div className="nv-collection-detail-page nv-detail-content-ready">
      <CollectionDetailHero
        data={data}
        libraryId={libraryId}
        movieCount={movieCount}
        fileCount={fileCount}
        onBack={() => {
          if (!browseReturn && !libraryId && window.history.length > 1) navigate(-1)
          else navigate(collectionsPath)
        }}
      />

      <div className="nv-collection-detail-body">
        <CollectionMovieBrowser media={data.media} />
      </div>
    </div>
  )
}
