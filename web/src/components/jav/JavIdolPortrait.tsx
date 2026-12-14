import { useState } from 'react'
import { javCatalogApi } from '@/api/jav'
import clsx from 'clsx'

interface Props {
  personId: string
  libraryId: string
  revision?: number
  alt?: string
  className?: string
}

/** The parent keeps an initial or icon visible underneath a missing portrait. */
export default function JavIdolPortrait({ personId, libraryId, revision, alt = '', className }: Props) {
  const src = javCatalogApi.idolAvatarUrl(personId, revision, libraryId)
  const [failed, setFailed] = useState('')
  if (failed === src) return null
  return (
    <img
      key={src}
      src={src}
      alt={alt}
      loading="lazy"
      decoding="async"
      onError={() => setFailed(src)}
      className={clsx(
        'absolute inset-0 h-full w-full bg-[var(--nv-bg-control)] object-cover object-top transition-transform duration-300 group-hover:scale-[1.03]',
        className,
      )}
    />
  )
}
