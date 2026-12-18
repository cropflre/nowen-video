import { useEffect, useState } from 'react'
import { Apple, ArrowUpRight, Download, Monitor, Smartphone } from 'lucide-react'
import api from '@/api/client'
import { Surface, Tag } from '@/components/design-system'
import { useTranslation } from '@/i18n'

const repo = 'https://github.com/cropflre/nowen-video'
const releasePage = repo + '/releases/latest'
const apiUrl = '/admin/client-release'
const platforms = [
  { id: 'windows', label: 'Windows', icon: Monitor },
  { id: 'macos', label: 'macOS', icon: Apple },
  { id: 'android', label: 'Android', icon: Smartphone },
] as const
type Platform = typeof platforms[number]['id']
type Asset = { name: string; size: number; url: string; platform: Platform; kind: string }
type Release = { tag: string; assets: Asset[] }

function currentPlatform(): Platform | undefined {
  const ua = navigator.userAgent
  if (/android/i.test(ua)) return 'android'
  if (/iPhone|iPad|iPod/i.test(ua) || (/Macintosh/i.test(ua) && navigator.maxTouchPoints > 1)) return undefined
  if (/Windows/i.test(ua)) return 'windows'
  if (/Macintosh|Mac OS X/i.test(ua)) return 'macos'
}

function classify(name: string): Pick<Asset, 'platform' | 'kind'> | undefined {
  if (!/^nowen[._-]video[. _-][a-zA-Z0-9._ -]+$/i.test(name)) return
  if (/\.apk$/i.test(name)) return { platform: 'android', kind: 'apk' }
  if (/\.dmg$/i.test(name)) {
    const kind = /arm64|aarch64/i.test(name) ? 'macArm' : /x86_64|x64|amd64|intel/i.test(name) ? 'macIntel' : 'mac'
    return { platform: 'macos', kind }
  }
  if (/\.msi$|-setup\.exe$/i.test(name)) return { platform: 'windows', kind: /arm64|aarch64/i.test(name) ? 'winArm' : /x64|amd64|x86_64/i.test(name) ? 'winX64' : 'win' }
}

function parseRelease(value: unknown): Release {
  const data = value as { tag_name?: unknown; draft?: unknown; prerelease?: unknown; assets?: unknown } | null
  if (!data || data.draft || data.prerelease || typeof data.tag_name !== 'string' || !/^v?\d+\.\d+\.\d+$/.test(data.tag_name) || !Array.isArray(data.assets)) {
    throw new Error('Invalid release')
  }
  const assets: Asset[] = []
  const seen = new Set<string>()
  for (const item of data.assets) {
    if (!item || typeof item.name !== 'string' || item.state !== 'uploaded' || typeof item.size !== 'number' || !Number.isSafeInteger(item.size) || item.size <= 0) continue
    const type = classify(item.name)
    const url = `${repo}/releases/download/${data.tag_name}/${encodeURIComponent(item.name)}`
    if (!type || item.browser_download_url !== url || seen.has(item.name)) continue
    seen.add(item.name)
    assets.push({ ...type, name: item.name, size: item.size, url })
  }
  return { tag: data.tag_name, assets }
}

export default function NowenClientDownloads() {
  const { t } = useTranslation()
  const [current] = useState(currentPlatform)
  const [attempt, setAttempt] = useState(0)
  const [release, setRelease] = useState<Release | null>(null)
  const [status, setStatus] = useState<'loading' | 'error' | 'ready'>('loading')

  useEffect(() => {
    const controller = new AbortController()
    let active = true
    const timer = window.setTimeout(() => controller.abort(), 8000)
    void api.get<unknown>(apiUrl, { signal: controller.signal })
      .then(({ data: value }) => {
        if (active) {
          setRelease(parseRelease(value))
          setStatus('ready')
        }
      })
      .catch(() => { if (active) setStatus('error') })
      .finally(() => window.clearTimeout(timer))
    return () => { active = false; window.clearTimeout(timer); controller.abort() }
  }, [attempt])

  const ordered = [...platforms].sort((a, b) => Number(b.id === current) - Number(a.id === current))
  return (
    <div className="nv-ecosystem">
      <Surface as="section" variant="raised" className="nv-ecosystem-banner">
        <span className="nv-ecosystem-icon text-[var(--nv-action-primary)]"><Download size={20} aria-hidden="true" /></span>
        <div className="min-w-0">
          <h3 className="text-lg font-semibold text-[var(--nv-text-primary)]">{t('about.downloads')}</h3>
          <p className="mt-1 text-sm text-[var(--nv-text-secondary)]">{t('downloads.intro')}</p>
          {release && <div className="mt-2"><Tag tone="brand">{t('downloads.version', { version: release.tag })}</Tag></div>}
        </div>
      </Surface>
      {status === 'loading' && <p role="status" className="text-sm text-[var(--nv-text-secondary)]">{t('downloads.loading')}</p>}
      {status === 'error' && <Surface as="section" className="nv-ecosystem-card">
        <p role="status" className="text-sm text-[var(--nv-text-secondary)]">{t('downloads.unavailable')}</p>
        <div className="nv-ecosystem-actions"><button type="button" className="nv-button" data-variant="secondary" onClick={() => { setStatus('loading'); setAttempt(x => x + 1) }}>{t('family.retry')}</button></div>
      </Surface>}
      {status === 'ready' && !release?.assets.length && <p role="status" className="text-sm text-[var(--nv-text-secondary)]">{t('downloads.empty')}</p>}
      {ordered.map(({ id, label, icon: Icon }) => {
        const assets = release?.assets.filter(item => item.platform === id) ?? []
        if (!assets.length) return null
        return <Surface key={id} as="section" className="nv-ecosystem-card">
          <div className="nv-ecosystem-card-heading">
            <span className="nv-ecosystem-icon text-[var(--nv-action-primary)]"><Icon size={18} aria-hidden="true" /></span>
            <h4 className="font-semibold text-[var(--nv-text-primary)]">{label}</h4>
            {current === id && <Tag tone="brand">{t('downloads.currentDevice')}</Tag>}
          </div>
          <ul className="mt-3 space-y-2">
            {assets.map(item => <li key={item.name} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--nv-border-subtle)] p-3">
              <div className="min-w-0">
                <p className="text-sm font-medium text-[var(--nv-text-primary)]">{t(`downloads.${item.kind}`)}</p>
                <p className="break-all text-xs text-[var(--nv-text-secondary)]">{item.name} · {(item.size / 1048576).toFixed(1)} MB</p>
              </div>
              <a className="nv-button" data-variant="secondary" data-size="sm" href={item.url} target="_blank" rel="noopener noreferrer" aria-label={t('downloads.file', { name: t(`downloads.${item.kind}`) })}>
                <Download size={14} aria-hidden="true" />{t('downloads.button')}
              </a>
            </li>)}
          </ul>
        </Surface>
      })}
      <div><a className="nv-button" data-variant="secondary" data-size="sm" href={releasePage} target="_blank" rel="noopener noreferrer">{t('downloads.github')}<ArrowUpRight size={14} aria-hidden="true" /></a></div>
    </div>
  )
}
