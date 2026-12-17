import { useEffect, useState } from 'react'
import { Layers } from 'lucide-react'
import { collectionApi } from '@/api'
import { Button, EmptyState } from '@/components/design-system'
import Pagination from '@/components/Pagination'
import { usePageCache } from '@/hooks/usePageCache'
import { MediaGrid } from '@/ui'
import CollectionCard from './CollectionCard'

const PAGE_SIZE = 24

export default function LibraryCollectionsPanel({ libraryId }: { libraryId: string }) {
  const [page, setPage] = useState(1)
  const { data, loading, error, refetch } = usePageCache(
    `collections:library:${encodeURIComponent(libraryId)}:page=${page}`,
    async () => {
      const res = await collectionApi.list({ page, size: PAGE_SIZE, library_id: libraryId })
      return { items: res.data.data || [], total: res.data.total || 0 }
    },
  )

  const total = data?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))
  useEffect(() => {
    if (data && page > totalPages) setPage(totalPages)
  }, [data, page, totalPages])

  return (
    <section className="space-y-4" aria-labelledby="library-collections-heading">
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h2 id="library-collections-heading" className="text-base font-semibold text-[var(--nv-text-primary)]">系列合集</h2>
        <span className="text-xs text-[var(--nv-text-tertiary)]" aria-live="polite">{loading ? '正在加载…' : `当前库 · ${total} 个合集`}</span>
      </div>

      {loading ? (
        <MediaGrid aria-busy="true" aria-label="正在加载合集">
          {Array.from({ length: 6 }, (_, index) => <div key={index} className="skeleton aspect-[2/3] rounded-[var(--nv-radius-card)]" />)}
        </MediaGrid>
      ) : error ? (
        <EmptyState icon={<Layers size={24} />} title="暂时无法加载合集" action={<Button variant="secondary" size="sm" onClick={() => void refetch(false)}>重试</Button>} />
      ) : !data?.items.length ? (
        <EmptyState icon={<Layers size={24} />} title="此媒体库暂无合集" description="本库影片匹配到系列后，会在这里集中展示。" />
      ) : (
        <MediaGrid>
          {data.items.map((collection) => <CollectionCard key={collection.id} collection={collection} libraryId={libraryId} />)}
        </MediaGrid>
      )}
      <Pagination page={page} totalPages={totalPages} total={total} pageSize={PAGE_SIZE} onPageChange={setPage} />
    </section>
  )
}
