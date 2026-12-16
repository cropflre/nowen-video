import { useEffect, useState } from 'react'
import { useTranslation } from '@/i18n'
import { usePlayerPreferences } from '@/stores/playerPreferences'
import { keyLabel } from '@/utils/playerPreferences'

export default function ShortcutHint({ playing }: { playing: boolean }) {
  const { t } = useTranslation()
  const { preferences: { bindings, showHints } } = usePlayerPreferences()
  const [started, setStarted] = useState(false)
  const [expired, setExpired] = useState(false)
  useEffect(() => { if (playing) setStarted(true) }, [playing])
  useEffect(() => {
    if (!started || !showHints) return
    const timer = window.setTimeout(() => setExpired(true), 4000)
    return () => window.clearTimeout(timer)
  }, [started, showHints])
  if (!started || expired || !showHints) return null
  return (
    <div role="status" className="pointer-events-none absolute inset-x-3 top-[18%] z-30 flex justify-center">
      <div className="flex flex-wrap justify-center gap-3 rounded-xl bg-[var(--nv-player-surface)] px-4 py-3 text-xs text-[var(--nv-player-text-primary)]">
        {(['play', 'rewind', 'forward', 'fullscreen'] as const).map(action => (
          <span key={action}><kbd className="mr-1 rounded border border-[var(--nv-player-border)] px-1.5 py-0.5">{keyLabel(bindings[action])}</kbd>{t('playerPrefs.' + action)}</span>
        ))}
      </div>
    </div>
  )
}
