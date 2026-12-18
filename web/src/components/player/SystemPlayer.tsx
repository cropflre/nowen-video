import { useEffect, useRef, useState } from 'react'
import { ExternalLink, Loader2 } from 'lucide-react'
import { streamApi } from '@/api/stream'
import { desktop } from '@/platform/desktop/bridge'
import { browserPlayerHref, browserPlayerNames, browserPlayers, type BrowserPlayer } from '@/utils/browserPlayer'
import { useTranslation } from '@/i18n'

interface Props {
  mediaId: string
  title: string
  helperCode: string
  preferredApp: BrowserPlayer | 'auto'
  onBack: () => void
  onWeb: () => void
}

type Status = 'opening' | 'sent' | 'manual' | 'failed' | 'offline'

export default function SystemPlayer({ mediaId, title, helperCode, preferredApp, onBack, onWeb }: Props) {
  const { t } = useTranslation()
  const apps = browserPlayers(navigator.userAgent, navigator.maxTouchPoints)
  const preferred = preferredApp !== 'auto' && apps.includes(preferredApp) ? preferredApp : null
  const primaryLink = useRef<HTMLAnchorElement>(null)
  const [status, setStatus] = useState<Status>('opening')
  const [attempt, setAttempt] = useState(0)
  const [url, setUrl] = useState('')
  const [showUrl, setShowUrl] = useState(false)
  const label = (name: string) => t('playerPrefs.' + name)

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    async function launch() {
      const paired = !desktop.isDesktop && !preferred && !!helperCode
      if (paired) {
        const sent = await streamApi.launchSystemHelper(mediaId, helperCode, signal).catch(() => false)
        if (signal.aborted) return
        if (sent) { setStatus('sent'); return }
      }
      const stream = await streamApi.systemPlayerUrl(mediaId, signal)
      if (signal.aborted) return
      setUrl(stream)
      if (desktop.isDesktop) {
        const sent = await desktop.openSystemPlayer(stream)
        if (!signal.aborted) setStatus(sent ? 'sent' : 'failed')
      } else {
        setStatus(paired ? 'offline' : 'manual')
      }
    }
    // Defer the external side effect past React StrictMode's initial cleanup.
    const timer = window.setTimeout(() => {
      void launch().catch(() => { if (!signal.aborted) setStatus('failed') })
    }, 0)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [attempt, helperCode, mediaId, preferred])

  // A launch may be blocked or cancelled. Keep the actual links visible and
  // never infer successful playback from the browser losing focus.
  useEffect(() => {
    if (status !== 'manual' || !preferred || !url || !navigator.userActivation?.isActive) return
    primaryLink.current?.click()
  }, [preferred, status, url])

  const retry = () => {
    setShowUrl(false)
    setUrl('')
    setStatus('opening')
    setAttempt(value => value + 1)
  }
  const download = () => {
    const blob = new Blob(['#EXTM3U\n', url, '\n'], { type: 'audio/x-mpegurl' })
    const link = document.createElement('a')
    link.href = URL.createObjectURL(blob)
    link.download = 'Nowen Video.m3u8'
    link.click()
    window.setTimeout(() => URL.revokeObjectURL(link.href), 30000)
  }
  const error = status === 'failed' || status === 'offline'
  return (
    <div className="flex h-full flex-col items-center overflow-y-auto bg-[var(--nv-bg-canvas)] px-5 py-10 text-center text-[var(--nv-text-primary)]">
      <div className="my-auto flex w-full max-w-xl flex-col items-center gap-4 rounded-3xl border border-[var(--nv-border-default)] bg-[var(--nv-bg-surface)] px-5 py-8 shadow-[var(--color-shadow)] sm:px-8">
        {status === 'opening' ? <Loader2 size={32} className="animate-spin" /> : <ExternalLink size={32} className="text-[var(--nv-action-primary)]" />}
        <h1 className="max-w-full break-words text-lg font-semibold">{title}</h1>
        <p role={error ? 'alert' : 'status'}>{label(status)}</p>
        <p className="text-sm leading-6 text-[var(--nv-text-secondary)]">{label('systemLimits')}</p>
        {url && !desktop.isDesktop && (
          <div className="flex flex-wrap justify-center gap-3" role="group" aria-label={label('browserApp')}>
            {apps.map(id => (
              <a key={id} className="nv-button" data-variant={!preferred || preferred === id ? 'primary' : 'secondary'}
                ref={preferred === id ? primaryLink : undefined} rel="noreferrer" href={browserPlayerHref(id, url)}>
                {id === 'android' ? label('system') : browserPlayerNames[id]}
              </a>
            ))}
          </div>
        )}
        {status !== 'opening' && <div className="flex flex-wrap justify-center gap-3">
          {url && !desktop.isDesktop && <button className="nv-button" data-variant="secondary" onClick={download}>{label('playlist')}</button>}
          {url && <button className="nv-button" data-variant="secondary" aria-expanded={showUrl}
            onClick={() => setShowUrl(value => !value)}>{label('streamLink')}</button>}
          {status !== 'manual' &&
            <button className="nv-button" data-variant="secondary" onClick={retry}>{label('reopen')}</button>}
        </div>}
        {showUrl && url && <label className="w-full text-sm">
          {label('linkHint')}
          <input className="mt-2 w-full rounded-lg border border-[var(--nv-border-default)] bg-[var(--nv-bg-surface)] p-3" readOnly value={url}
            onFocus={e => e.currentTarget.select()} />
        </label>}
        <div className="flex flex-wrap justify-center gap-3">
          <button className="nv-button" data-variant="secondary" onClick={onWeb}>{label('playWeb')}</button>
          <button className="nv-button" data-variant="secondary" onClick={onBack}>{t('common.back')}</button>
        </div>
      </div>
    </div>
  )
}
