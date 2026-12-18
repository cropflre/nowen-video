import { Link } from 'react-router-dom'
import { ChevronRight, Film, LayoutGrid, Tv } from 'lucide-react'
import { NowenSpotlightCard } from '@/components/nowen'
import { useTranslation } from '@/i18n'
import type { Library } from '@/types'

export default function LibraryTiles({ libraries }: { libraries: Library[] }) {
  const { t } = useTranslation()
  return (
    <div className="nv-home-library-grid">
      {libraries.map((library) => {
        const tone = library.type === 'movie' ? 'movie' : library.type === 'tvshow' ? 'tvshow' : 'mixed'
        return (
          <NowenSpotlightCard key={library.id} interactive className="nv-home-library-card">
            <Link to={`/library/${encodeURIComponent(library.id)}`} className="nv-home-library-tile">
              <span className="nv-home-library-icon" data-tone={tone} aria-hidden="true">
                {tone === 'movie' ? <Film size={18} /> : tone === 'tvshow' ? <Tv size={18} /> : <LayoutGrid size={18} />}
              </span>
              <span className="nv-home-library-copy">
                <span className="flex min-w-0 items-center gap-1.5">
                  <strong title={library.name}>{library.name}</strong>
                  {library.content_mode === 'jav' && (
                    <span role="img" className="shrink-0 text-base leading-none" aria-label={t('home.adultLibrary')} title={t('home.adultLibrary')}>🔞</span>
                  )}
                </span>
                {typeof library.media_count === 'number' && (
                  <span className="nv-home-library-count">{t('home.libraryCount', { count: library.media_count })}</span>
                )}
              </span>
              <ChevronRight size={15} className="nv-home-library-arrow" aria-hidden="true" />
            </Link>
          </NowenSpotlightCard>
        )
      })}
    </div>
  )
}
