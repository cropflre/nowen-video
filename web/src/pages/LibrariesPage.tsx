import { useEffect } from 'react'
import { Link } from 'react-router-dom'
import { LibraryBig, Search } from 'lucide-react'
import { libraryApi } from '@/api'
import { Button, EmptyState } from '@/components/design-system'
import LibraryTiles from '@/components/library/LibraryTiles'
import { usePageCache } from '@/hooks/usePageCache'
import { useWebSocket, WS_EVENTS } from '@/hooks/useWebSocket'
import { useTranslation } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useSettingsModalStore } from '@/stores/settingsModal'
import type { Library } from '@/types'

export default function LibrariesPage() {
  const { t } = useTranslation()
  const { on, off } = useWebSocket()
  const child = useAuthStore((state) => Boolean(state.user?.child_mode))
  const canManage = useAuthStore((state) => state.user?.role === 'admin' && !state.user.child_mode)
  const openSettings = useSettingsModalStore((state) => state.openSettings)
  const { data: libraries, loading, error, refetch } = usePageCache<Library[]>(
    `libraries:directory:${child ? 'child' : 'standard'}`,
    async () => (await libraryApi.list()).data.data ?? [],
    { ttl: 0, keepStaleOnError: false },
  )

  useEffect(() => {
    const refresh = () => { void refetch(true) }
    const events = [WS_EVENTS.LIBRARY_UPDATED, WS_EVENTS.LIBRARY_DELETED, WS_EVENTS.SCAN_COMPLETED]
    events.forEach((event) => on(event, refresh))
    window.addEventListener('focus', refresh)
    return () => {
      events.forEach((event) => off(event, refresh))
      window.removeEventListener('focus', refresh)
    }
  }, [on, off, refetch])

  return (
    <div className="nv-section-stack">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-0">
          <h1 className="text-xl font-semibold text-[var(--nv-text-primary)]">{t('nav.libraryHub')}</h1>
          <p className="mt-1 text-sm text-[var(--nv-text-secondary)]">{t('libraries.description')}</p>
        </div>
        <Link to="/browse" className="nv-button" data-variant="secondary" data-size="sm">
          <Search size={15} aria-hidden="true" />{t('libraries.browseAll')}
        </Link>
      </div>
      {loading ? (
        <div className="nv-home-library-grid" role="status" aria-busy="true" aria-label={t('libraries.loading')}>
          {Array.from({ length: 4 }, (_, index) => <div key={index} className="skeleton h-[76px] rounded-[var(--nv-radius-card)]" />)}
        </div>
      ) : error ? (
        <EmptyState title={t('libraries.error')} action={<Button onClick={() => void refetch(false)}>{t('family.retry')}</Button>} />
      ) : libraries?.length ? (
        <LibraryTiles libraries={libraries} />
      ) : (
        <EmptyState icon={<LibraryBig size={24} aria-hidden="true" />} title={t('libraries.empty')}
          description={t(canManage ? 'libraries.emptyAdmin' : 'libraries.emptyViewer')}
          action={canManage && (import.meta.env.MODE === 'cloudflare'
            ? <Link to="/manage-library" className="nv-button" data-variant="primary">{t('family.manageLibrary')}</Link>
            : <Button onClick={() => openSettings('library')}>{t('family.manageLibrary')}</Button>)} />
      )}
    </div>
  )
}
