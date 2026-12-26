import { useRef, useState } from 'react'
import { Download, Link2, Loader2, RefreshCw, Search, Trash2, Upload, X } from 'lucide-react'
import clsx from 'clsx'
import { mediaApi } from '@/api'
import type { DanmakuBinding, DanmakuListResponse, DanmakuSearchAnime } from '@/types'

interface DanmakuSourceControlsProps {
  mediaId: string
  defaultKeyword?: string
  binding: DanmakuBinding | null
  offsetSeconds: number
  hasDanmaku: boolean
  onApplied: (res: DanmakuListResponse) => void
  onOffsetChange: (nextOffset: number) => void
}

function matchTypeLabel(matchType?: string): string {
  switch ((matchType || '').toLowerCase()) {
    case 'auto_hash':
      return 'Hash 精准匹配'
    case 'auto_title':
      return '标题自动匹配'
    case 'auto_builtin':
      return '开箱内置直采'
    case 'manual':
      return '手动绑定'
    case 'xml_sidecar':
      return '本地同级 XML'
    case 'xml_upload':
      return '手动导入 XML'
    case 'webhook':
      return 'Webhook'
    case 'browser_ext':
      return '扩展直采'
    case 'browser_review':
      return '扩展短评'
    case 'unmatched':
      return '未命中'
    default:
      return ''
  }
}

export default function DanmakuSourceControls({
  mediaId,
  defaultKeyword = '',
  binding,
  offsetSeconds,
  hasDanmaku,
  onApplied,
  onOffsetChange,
}: DanmakuSourceControlsProps) {
  const fileInputRef = useRef<HTMLInputElement>(null)
  const [busy, setBusy] = useState<'match' | 'import' | 'export' | 'unbind' | 'bind' | null>(null)
  const [statusMsg, setStatusMsg] = useState<{ tone: 'info' | 'error'; text: string } | null>(null)

  const [searchOpen, setSearchOpen] = useState(false)
  const [keyword, setKeyword] = useState(defaultKeyword)
  const [searching, setSearching] = useState(false)
  const [candidates, setCandidates] = useState<DanmakuSearchAnime[]>([])
  const [expandedAnimeKey, setExpandedAnimeKey] = useState<string>('')

  const hasValidBinding = Boolean(binding && binding.match_type && binding.match_type !== 'unmatched' && binding.match_type !== 'manual_offset')

  const handleAutoMatch = async () => {
    if (busy) return
    setBusy('match')
    setStatusMsg(null)
    try {
      const { data } = await mediaApi.matchDanmaku(mediaId, true)
      onApplied(data)
      setStatusMsg({ tone: 'info', text: `已同步 ${data.total} 条弹幕` })
    } catch (e: unknown) {
      const msg = (e as { response?: { data?: { error?: string } } })?.response?.data?.error || '自动匹配弹幕失败'
      setStatusMsg({ tone: 'error', text: msg })
    } finally {
      setBusy(null)
    }
  }

  const handleSearch = async () => {
    const q = keyword.trim()
    if (!q || searching) return
    setSearching(true)
    setStatusMsg(null)
    try {
      const { data } = await mediaApi.searchDanmaku(q)
      const list = data.data || []
      setCandidates(list)
      if (list.length > 0) {
        setExpandedAnimeKey(`${list[0].provider_id}:${list[0].anime_id}`)
      } else {
        setStatusMsg({ tone: 'info', text: '未搜索到匹配作品，可缩短片名或改用原名再试' })
      }
    } catch (e: unknown) {
      const msg = (e as { response?: { data?: { error?: string } } })?.response?.data?.error || '搜索弹幕失败'
      setStatusMsg({ tone: 'error', text: msg })
    } finally {
      setSearching(false)
    }
  }

  const handleBind = async (anime: DanmakuSearchAnime, episodeId: string, episodeTitle: string) => {
    if (busy) return
    setBusy('bind')
    setStatusMsg(null)
    try {
      const { data } = await mediaApi.bindDanmaku(mediaId, {
        provider_id: anime.provider_id,
        episode_id: episodeId,
        anime_title: anime.anime_title,
        episode_title: episodeTitle,
      })
      onApplied(data)
      setSearchOpen(false)
      setStatusMsg({ tone: 'info', text: `已绑定「${anime.anime_title}」· ${data.total} 条弹幕` })
    } catch (e: unknown) {
      const msg = (e as { response?: { data?: { error?: string } } })?.response?.data?.error || '绑定分集弹幕失败'
      setStatusMsg({ tone: 'error', text: msg })
    } finally {
      setBusy(null)
    }
  }

  const handleImportFile = async (file: File | undefined) => {
    if (!file || busy) return
    setBusy('import')
    setStatusMsg(null)
    try {
      const { data } = await mediaApi.importDanmakuXML(mediaId, file)
      onApplied(data)
      setStatusMsg({ tone: 'info', text: `已导入 XML · 共 ${data.total} 条弹幕` })
    } catch (e: unknown) {
      const msg = (e as { response?: { data?: { error?: string } } })?.response?.data?.error || '导入 XML 弹幕失败'
      setStatusMsg({ tone: 'error', text: msg })
    } finally {
      setBusy(null)
      if (fileInputRef.current) fileInputRef.current.value = ''
    }
  }

  const handleExportXML = async () => {
    if (busy) return
    setBusy('export')
    setStatusMsg(null)
    try {
      const resp = await mediaApi.exportDanmakuXML(mediaId)
      const blob = new Blob([resp.data], { type: 'application/xml;charset=utf-8' })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `${(defaultKeyword || mediaId).replace(/[\\/:*?"<>|]/g, '_')}.danmaku.xml`
      document.body.appendChild(a)
      a.click()
      a.remove()
      URL.revokeObjectURL(url)
    } catch {
      setStatusMsg({ tone: 'error', text: '导出 XML 失败' })
    } finally {
      setBusy(null)
    }
  }

  const handleUnbind = async () => {
    if (busy) return
    setBusy('unbind')
    setStatusMsg(null)
    try {
      const { data } = await mediaApi.unbindDanmaku(mediaId)
      onApplied(data)
      setStatusMsg({ tone: 'info', text: '已清除外部弹幕绑定（站内实时弹幕已保留）' })
    } catch {
      setStatusMsg({ tone: 'error', text: '清除绑定失败' })
    } finally {
      setBusy(null)
    }
  }

  const shiftOffset = (delta: number) => {
    const next = Math.round((offsetSeconds + delta) * 10) / 10
    onOffsetChange(Math.max(-3600, Math.min(3600, next)))
  }

  return (
    <div className="space-y-2 rounded-lg border border-[var(--nv-player-border-subtle)] bg-[var(--nv-player-surface-soft)] p-2">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-1.5 text-[11px] font-medium text-[var(--nv-player-text-primary)]">
            <Link2 size={11} className="shrink-0 text-[var(--nv-player-accent)]" aria-hidden="true" />
            <span className="truncate">
              {hasValidBinding
                ? `${binding?.anime_title || binding?.episode_title || '已绑定外部弹幕'}${binding?.episode_title && binding.episode_title !== binding.anime_title ? ` · ${binding.episode_title}` : ''}`
                : '未绑定外部弹幕'}
            </span>
          </div>
          {hasValidBinding && (
            <div className="mt-0.5 truncate text-[10px] text-[var(--nv-player-text-faint)]">
              {binding?.provider_name || binding?.provider_id}
              {matchTypeLabel(binding?.match_type) ? ` · ${matchTypeLabel(binding?.match_type)}` : ''}
            </div>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-1">
          <button
            type="button"
            disabled={busy !== null}
            onClick={() => void handleAutoMatch()}
            className="inline-flex items-center gap-1 rounded border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] px-1.5 py-0.5 text-[10px] text-[var(--nv-player-text-secondary)] hover:border-[var(--nv-player-accent-border)] hover:text-[var(--nv-player-text-primary)] disabled:opacity-50"
            title="自动匹配或刷新外部弹幕"
          >
            {busy === 'match' ? <Loader2 size={10} className="animate-spin" /> : <RefreshCw size={10} />}
            匹配
          </button>
          <button
            type="button"
            onClick={() => {
              if (!searchOpen && !keyword.trim() && defaultKeyword) {
                setKeyword(defaultKeyword)
              }
              setSearchOpen((v) => !v)
            }}
            className={clsx(
              'inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[10px] transition-colors',
              searchOpen
                ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                : 'border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] text-[var(--nv-player-text-secondary)] hover:text-[var(--nv-player-text-primary)]',
            )}
            title="手动搜索作品并改绑分集"
          >
            <Search size={10} />
            搜源
          </button>
          <button
            type="button"
            disabled={busy !== null}
            onClick={() => fileInputRef.current?.click()}
            className="inline-flex items-center rounded border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] p-1 text-[var(--nv-player-text-secondary)] hover:text-[var(--nv-player-text-primary)] disabled:opacity-50"
            title="导入本地 B站 XML 弹幕"
            aria-label="导入本地 XML 弹幕"
          >
            {busy === 'import' ? <Loader2 size={10} className="animate-spin" /> : <Upload size={10} />}
          </button>
          {hasDanmaku && (
            <button
              type="button"
              disabled={busy !== null}
              onClick={() => void handleExportXML()}
              className="inline-flex items-center rounded border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] p-1 text-[var(--nv-player-text-secondary)] hover:text-[var(--nv-player-text-primary)] disabled:opacity-50"
              title="导出为标准 XML 弹幕文件"
              aria-label="导出 XML 弹幕"
            >
              {busy === 'export' ? <Loader2 size={10} className="animate-spin" /> : <Download size={10} />}
            </button>
          )}
          {hasValidBinding && (
            <button
              type="button"
              disabled={busy !== null}
              onClick={() => void handleUnbind()}
              className="inline-flex items-center rounded border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] p-1 text-[var(--nv-player-text-secondary)] hover:text-[var(--nv-player-danger)] disabled:opacity-50"
              title="解绑并清除外部弹幕"
              aria-label="清除外部弹幕"
            >
              <Trash2 size={10} />
            </button>
          )}
          <input
            ref={fileInputRef}
            type="file"
            accept=".xml,application/xml,text/xml"
            className="hidden"
            onChange={(e) => void handleImportFile(e.target.files?.[0])}
          />
        </div>
      </div>

      {/* 时间轴偏移微调 */}
      <div className="flex items-center justify-between gap-1 text-[10px]">
        <span className="text-[var(--nv-player-text-faint)]">时间偏移</span>
        <div className="flex items-center gap-1">
          {[-5, -1, 1, 5].map((delta) => (
            <button
              key={delta}
              type="button"
              onClick={() => shiftOffset(delta)}
              className="rounded border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] px-1.5 py-0.5 tabular-nums text-[var(--nv-player-text-secondary)] hover:border-[var(--nv-player-accent-border)] hover:text-[var(--nv-player-text-primary)]"
            >
              {delta > 0 ? `+${delta}s` : `${delta}s`}
            </button>
          ))}
          <button
            type="button"
            onClick={() => onOffsetChange(0)}
            disabled={offsetSeconds === 0}
            className={clsx(
              'min-w-[44px] rounded border px-1.5 py-0.5 text-center font-mono tabular-nums',
              offsetSeconds !== 0
                ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                : 'border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] text-[var(--nv-player-text-faint)]',
            )}
            title="点击归零偏移"
          >
            {offsetSeconds > 0 ? `+${offsetSeconds.toFixed(1)}s` : `${offsetSeconds.toFixed(1)}s`}
          </button>
        </div>
      </div>

      {/* 手动搜索并改绑面板 */}
      {searchOpen && (
        <div className="space-y-1.5 border-t border-[var(--nv-player-border-subtle)] pt-2">
          <div className="flex items-center gap-1">
            <input
              type="text"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              onKeyDown={(e) => {
                e.stopPropagation()
                if (e.key === 'Enter') {
                  e.preventDefault()
                  void handleSearch()
                }
              }}
              placeholder="输入片名/剧集名搜索弹幕..."
              className="min-w-0 flex-1 rounded border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] px-2 py-1 text-[11px] text-[var(--nv-player-text-primary)] placeholder:text-[var(--nv-player-text-faint)] focus:border-[var(--nv-player-accent)] focus:outline-none"
            />
            <button
              type="button"
              disabled={searching || !keyword.trim()}
              onClick={() => void handleSearch()}
              className="shrink-0 rounded bg-[var(--nv-player-accent)] px-2 py-1 text-[11px] font-medium text-white disabled:opacity-50"
            >
              {searching ? <Loader2 size={11} className="animate-spin" /> : '搜索'}
            </button>
            <button
              type="button"
              onClick={() => setSearchOpen(false)}
              className="shrink-0 rounded p-1 text-[var(--nv-player-text-faint)] hover:text-[var(--nv-player-text-primary)]"
              aria-label="关闭搜索"
            >
              <X size={12} />
            </button>
          </div>

          {candidates.length > 0 && (
            <div className="max-h-[168px] space-y-1 overflow-y-auto pr-0.5">
              {candidates.map((anime) => {
                const aKey = `${anime.provider_id}:${anime.anime_id}`
                const expanded = expandedAnimeKey === aKey
                return (
                  <div
                    key={aKey}
                    className="rounded border border-[var(--nv-player-border-subtle)] bg-[var(--nv-player-control-bg)]"
                  >
                    <button
                      type="button"
                      onClick={() => setExpandedAnimeKey(expanded ? '' : aKey)}
                      className="flex w-full items-center justify-between gap-2 px-2 py-1 text-left text-[11px] text-[var(--nv-player-text-primary)] hover:bg-[var(--nv-player-surface-hover)]"
                    >
                      <span className="min-w-0 flex-1 truncate font-medium">{anime.anime_title}</span>
                      <span className="shrink-0 text-[10px] text-[var(--nv-player-text-faint)]">
                        {anime.provider_name} · {anime.episodes.length}集
                      </span>
                    </button>
                    {expanded && (
                      <div className="flex flex-wrap gap-1 border-t border-[var(--nv-player-border-subtle)] p-1.5">
                        {anime.episodes.slice(0, 60).map((ep) => (
                          <button
                            key={ep.episode_id}
                            type="button"
                            disabled={busy !== null}
                            onClick={() => void handleBind(anime, ep.episode_id, ep.episode_title)}
                            className="max-w-full truncate rounded border border-[var(--nv-player-border)] bg-[var(--nv-player-surface)] px-1.5 py-0.5 text-[10px] text-[var(--nv-player-text-secondary)] hover:border-[var(--nv-player-accent-border)] hover:bg-[var(--nv-player-accent-soft)] hover:text-[var(--nv-player-accent)] disabled:opacity-50"
                            title={ep.episode_title}
                          >
                            {ep.episode_title || `第${ep.episode_num || '?'}集`}
                          </button>
                        ))}
                      </div>
                    )}
                  </div>
                )
              })}
            </div>
          )}
        </div>
      )}

      {statusMsg && (
        <p
          className={clsx(
            'text-[10px] leading-snug',
            statusMsg.tone === 'error' ? 'text-[var(--nv-player-danger)]' : 'text-[var(--nv-player-text-secondary)]',
          )}
        >
          {statusMsg.text}
        </p>
      )}
    </div>
  )
}
