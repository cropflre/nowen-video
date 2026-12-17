import { ChevronRight, Layers } from 'lucide-react'
import { Link, useNavigate } from 'react-router-dom'
import clsx from 'clsx'
import { streamApi } from '@/api'
import { useTranslation } from '@/i18n'
import { getCollectionOriginLabel, getCollectionTitle } from '@/utils/mediaDetailTitle'
import type { MovieCollection } from '@/types'
import { Button, Tag } from '@/components/design-system'
import { MediaArtwork } from '@/ui'

interface CollectionCardProps {
  collection: MovieCollection
  libraryId?: string
  variant?: 'grid' | 'list'
  className?: string
}

export default function CollectionCard({ collection, variant = 'grid', className, libraryId }: CollectionCardProps) {
  const { locale } = useTranslation()
  const collectionTitle = getCollectionTitle(collection, locale)
  const query = libraryId ? `?${new URLSearchParams({ library_id: libraryId })}` : ''
  const detailTo = `/collections/${collection.id}${query}`
  const poster = collection.poster_path ? streamApi.getCollectionPosterUrl(collection.id, undefined, libraryId) : null
  if (variant === 'list') return <CollectionListCard collection={collection} collectionTitle={collectionTitle} detailTo={detailTo} poster={poster} />
  return <CollectionGridCard collection={collection} collectionTitle={collectionTitle} detailTo={detailTo} poster={poster} className={className} />
}

type CollectionCardViewProps = { collection: MovieCollection; collectionTitle: string; detailTo: string; poster: string | null }

function CollectionGridCard({ collection, collectionTitle, detailTo, poster, className }: CollectionCardViewProps & { className?: string }) {
  const navigate = useNavigate()
  const originLabel = collection.auto_matched ? getCollectionOriginLabel(collection) : ''

  return (
    <article className={clsx('nv-media-card group', className)}>
      <MediaArtwork
        src={poster}
        alt={collectionTitle}
        ratio="poster"
        className="nv-media-card-poster"
        imageClassName="nv-media-card-image"
        fallback={(
          <div className="flex flex-col items-center justify-center gap-2 text-[var(--nv-text-tertiary)]">
            <Layers size={24} aria-hidden="true" />
            <span className="text-[10px]">暂无海报</span>
          </div>
        )}
      >
        <Link
          to={detailTo}
          className="absolute inset-0 z-10 rounded-[inherit]"
          aria-label={`查看合集 ${collectionTitle}`}
        />

        <div className="nv-media-card-overlay z-20 pointer-events-none">
          <Button
            variant="primary"
            size="sm"
            iconOnly
            className="nv-media-card-play pointer-events-auto"
            onClick={() => navigate(detailTo)}
            aria-label={`查看合集 ${collectionTitle}`}
            title="查看合集"
          >
            <Layers size={16} aria-hidden="true" />
          </Button>
        </div>

        {originLabel && (
          <Tag tone="quality" className="nv-media-card-badge absolute left-2 top-2 z-30">
            {originLabel}
          </Tag>
        )}
        <Tag tone="quality" className="nv-media-card-badge absolute right-2 top-2 z-30">
          {collection.media_count} 部
        </Tag>
      </MediaArtwork>

      <div className="pb-1 pt-2">
        <Link to={detailTo} className="nv-media-card-title" title={collectionTitle}>
          {collectionTitle}
        </Link>
        <div className="nv-media-card-meta mt-1 flex min-w-0 items-center gap-1.5 overflow-hidden">
          {collection.year_range && <span className="shrink-0">{collection.year_range}</span>}
          {collection.year_range && <span aria-hidden="true">·</span>}
          <span className="shrink-0">{collection.media_count} 部电影</span>
          {collection.file_count != null && collection.file_count > collection.media_count && (
            <>
              <span aria-hidden="true">·</span>
              <span className="shrink-0">{collection.file_count} 文件</span>
            </>
          )}
        </div>
      </div>
    </article>
  )
}

function CollectionListCard({ collection, collectionTitle, detailTo, poster }: CollectionCardViewProps) {
  const originLabel = getCollectionOriginLabel(collection)
  return (
    <Link
      to={detailTo}
      className="nv-collection-list-card flex min-w-0 items-center gap-3 px-1 py-2.5"
    >
      <MediaArtwork
        src={poster}
        alt=""
        ratio="poster"
        className="h-16 w-11 shrink-0 rounded-[9px]"
        fallback={<Layers size={15} aria-hidden="true" />}
      />

      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <h3 className="min-w-0 truncate text-xs font-medium text-[var(--nv-text-primary)]" title={collectionTitle}>{collectionTitle}</h3>
          {originLabel && <Tag className="shrink-0">{originLabel}</Tag>}
        </div>
        <div className="mt-1 flex flex-wrap items-center gap-x-2 text-[10px] text-[var(--nv-text-tertiary)]">
          {collection.year_range && <span>{collection.year_range}</span>}
          <span>{collection.media_count} 部电影</span>
          {collection.file_count != null && collection.file_count > collection.media_count && (
            <span>{collection.file_count} 文件</span>
          )}
        </div>
      </div>

      <ChevronRight
        size={15}
        className="nv-collection-list-chevron shrink-0 text-[var(--nv-text-tertiary)]"
        aria-hidden="true"
      />
    </Link>
  )
}
