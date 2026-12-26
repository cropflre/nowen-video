import { useEffect, useMemo } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { DesktopPlayer, desktop } from '@/desktop'
import { usePlayerPreferences } from '@/stores/playerPreferences'

/**
 * 桌面端本地视频直播页。
 *
 * 响应“文件 → 打开本地视频”或系统双击关联视频文件，直接交由 libmpv 原画播放，
 * 无需先导入媒体库。
 */
export default function LocalPlayerPage() {
  const [searchParams] = useSearchParams()
  const navigate = useNavigate()
  const { preferences: prefs } = usePlayerPreferences()
  const filePath = searchParams.get('path')?.trim() || ''

  const title = useMemo(() => {
    if (!filePath) return '本地视频'
    return filePath.split(/[\\/]/).pop() || filePath
  }, [filePath])

  // 本地播放期间临时透明挖空主 WebView 背景，透出底层 Render Surface。
  useEffect(() => {
    if (!desktop.isDesktop || !filePath) return
    const nodes = [document.documentElement, document.body, document.getElementById('root')].filter(
      (node): node is HTMLElement => Boolean(node),
    )
    const previous = nodes.map((node) => node.style.background)
    nodes.forEach((node) => {
      node.style.background = 'transparent'
    })
    return () => {
      nodes.forEach((node, index) => {
        node.style.background = previous[index]
      })
    }
  }, [filePath])

  const handleBack = () => {
    if (window.history.length > 1) {
      navigate(-1)
    } else {
      navigate('/', { replace: true })
    }
  }

  if (!desktop.isDesktop || !filePath) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-3 bg-[var(--nv-player-canvas)] p-6 text-center text-[var(--nv-player-text-primary)]">
        <p className="text-sm text-[var(--nv-player-text-secondary)]">未指定可播放的本地视频文件</p>
        <button
          type="button"
          onClick={handleBack}
          className="rounded-lg border border-[var(--nv-player-border)] bg-[var(--nv-player-surface-soft)] px-4 py-2 text-xs text-[var(--nv-player-text-primary)]"
        >
          返回
        </button>
      </div>
    )
  }

  return (
    <div className="nv-player-page group/player relative h-full w-full min-w-0 overflow-hidden bg-transparent">
      <DesktopPlayer
        key={filePath}
        streamUrl={filePath}
        sessionId={`local-${filePath}`}
        title={title}
        initialVolume={prefs.mpvVolume}
        playOptions={{ title }}
        onBack={handleBack}
        className="h-full w-full"
      />
    </div>
  )
}
