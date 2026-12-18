import { useState } from 'react'
import clsx from 'clsx'
import { Tag } from '@/components/design-system'
import { useTranslation } from '@/i18n'

const COLLAPSED_COUNT = 3

export default function MediaGenreTags({ genres, className }: { genres: readonly string[]; className?: string }) {
  const [expanded, setExpanded] = useState(false)
  const { t } = useTranslation()
  if (!genres.length) return null
  const visible = expanded ? genres : genres.slice(0, COLLAPSED_COUNT)
  return (
    <div className={clsx('mt-1.5 flex flex-wrap items-center gap-1', className)}>
      {visible.map((genre, index) => <Tag key={`${genre}:${index}`}>{genre}</Tag>)}
      {genres.length > COLLAPSED_COUNT && (
        <button type="button" onClick={() => setExpanded(value => !value)}
          className="nv-browser-row-toggle pointer-events-auto" aria-expanded={expanded}>
          {expanded ? t('browse.collapseGenres') : t('browse.moreGenres', { count: genres.length - COLLAPSED_COUNT })}
        </button>
      )}
    </div>
  )
}
