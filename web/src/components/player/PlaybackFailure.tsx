import { useAuthStore } from '@/stores/auth'

export type PlaybackFailureKind = 'unknown' | 'network' | 'offline' | 'decode' | 'unsupported' | 'source' | 'unavailable' | 'timeout'

const failureAdvice: Record<Exclude<PlaybackFailureKind, 'unknown'>, string> = {
  network: '读取视频时连接中断。检查网络和媒体服务器连接后重试。',
  offline: '设备当前离线。恢复网络连接后重试。',
  decode: '浏览器无法解码这个视频。重试仍失败时，可返回详情页使用已配置的系统播放器（如有此选项）。',
  unsupported: '浏览器无法打开这个视频源。重试仍失败时，可返回详情页使用已配置的系统播放器（如有此选项）。',
  source: '服务器暂时无法读取源文件。请检查文件是否仍在原位置、NAS 或网盘是否在线。',
  unavailable: '影片已不可用或当前账号没有访问权限。请返回片库确认。',
  timeout: '视频长时间没有数据。检查网络和媒体存储连接后重试。',
}

interface PlaybackFailureProps {
  kind?: PlaybackFailureKind
  title?: string
  detail: string
  directOnly?: boolean
  onRetry?: () => void
  onBack?: () => void
}

export default function PlaybackFailure({ detail, kind = 'unknown', title, directOnly = false, onRetry, onBack }: PlaybackFailureProps) {
  const isAdmin = useAuthStore((state) => state.user?.role === 'admin')
  return (
    <div className="flex h-full w-full flex-col items-center justify-center gap-4 overflow-y-auto bg-[var(--nv-player-canvas)] p-6 text-center text-[var(--nv-player-text-primary)]" role="alert">
      <h2 className="text-lg font-semibold">{title || (directOnly ? '暂时无法直接播放' : '这部影片暂时无法播放')}</h2>
      {kind !== 'unknown' && <p className="max-w-md text-sm leading-6 text-[var(--nv-player-text-secondary)]">{failureAdvice[kind]}</p>}
      <p className="text-sm text-[var(--nv-player-text-secondary)]">{directOnly ? '未自动转码。可以重试直接播放，或返回片库。' : '可以再试一次，或返回选择其他影片。'}</p>
      <div className="flex flex-wrap justify-center gap-3">
        {onRetry && <button type="button" onClick={onRetry} className="nv-button" data-variant="primary">{directOnly ? '重试直接播放' : '重试'}</button>}
        {onBack && <button type="button" onClick={onBack} className="nv-button" data-variant="secondary">返回</button>}
      </div>
      {isAdmin && <details className="max-w-xl break-words text-sm text-[var(--nv-player-text-secondary)]">
        <summary className="cursor-pointer py-3">查看故障详情</summary>
        <p>{detail}</p>
      </details>}
    </div>
  )
}
