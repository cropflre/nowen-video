import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Loader2 } from 'lucide-react'
import VideoPlayer from './VideoPlayer'
import PlaybackFailure, { type PlaybackFailureKind } from './player/PlaybackFailure'
import SessionVideoPlayer from './SessionVideoPlayer'
import { streamApi, type PlaybackMethod, type PlaybackPlan } from '@/api/stream'
import { usePlayerStore } from '@/stores/player'
import { getMediaCapabilities, analyzeMediaError } from '@/utils/media-capabilities'
import { addBreadcrumb, reportPlayerError } from '@/lib/errorReporter'

export type BrowserPlaybackMode = 'direct' | 'remux' | 'smart_remux' | 'hls'

interface PlaybackSnapshot {
  position: number
  volume: number
  muted: boolean
  playbackRate: number
  paused: boolean
}

export interface PlaybackTransition {
  from: BrowserPlaybackMode
  to: BrowserPlaybackMode
  reason: string
}

interface AdaptiveWebVideoPlayerProps {
  mediaId: string
  initialPlan?: PlaybackPlan
  initialMode: BrowserPlaybackMode
  initialSrc: string
  initialRequiresSession: boolean
  resetKey: string
  supportsHEVC: boolean
  title?: string
  modeLabel?: string
  startPosition?: number
  onBack?: () => void
  onNext?: () => void
  nextTitle?: string
  isStrm?: boolean
  knownDuration?: number
  onPreprocessReady?: () => void
  spriteVttUrl?: string
  onModeChange?: (mode: BrowserPlaybackMode, plan?: PlaybackPlan) => void
  onTransition?: (transition: PlaybackTransition) => void
}

const PLAYBACK_MODE_RANK: Record<BrowserPlaybackMode, number> = {
  direct: 0,
  remux: 1,
  smart_remux: 2,
  hls: 3,
}

const MAX_SAME_SOURCE_RETRIES = 1
const SAME_SOURCE_RETRY_DELAY_MS = 500
const DIRECT_BUFFER_TIMEOUT_MS = 15_000

// Browser media errors often conceal the HTTP status. Check one byte from
// the original same-origin endpoint only after retries fail; never trigger
// a new playback plan or follow redirects to third-party storage.
async function classifyDirectFailure(src: string, signal: AbortSignal, fallback: PlaybackFailureKind): Promise<PlaybackFailureKind> {
  if (!navigator.onLine) return 'offline'
  try {
    const url = new URL(src, window.location.href)
    if (url.origin !== window.location.origin || !/^\/api\/stream\/[^/]+\/direct$/.test(url.pathname)) return fallback
    const response = await fetch(url, { headers: { Range: 'bytes=0-0' }, signal, redirect: 'error', cache: 'no-store' })
    void response.body?.cancel().catch(() => {})
    if (response.status === 401 || response.status === 403) return 'unavailable'
    if ([404, 410, 500, 502, 503, 504].includes(response.status)) return 'source'
  } catch {
    if (!navigator.onLine) return 'offline'
  }
  return fallback
}

function modeForMethod(method?: PlaybackMethod): BrowserPlaybackMode | null {
  switch (method) {
    case 'direct': return 'direct'
    case 'remux': return 'remux'
    case 'smart_remux': return 'smart_remux'
    case 'startup_stream':
    case 'transcode': return 'hls'
    default: return null
  }
}

function mediaErrorReason(error: MediaError | null): string {
  if (!error) return '浏览器未提供媒体错误详情'
  switch (error.code) {
    case error.MEDIA_ERR_ABORTED: return '媒体请求被浏览器中止'
    case error.MEDIA_ERR_NETWORK: return '媒体网络读取失败'
    case error.MEDIA_ERR_DECODE: return '浏览器解码失败'
    case error.MEDIA_ERR_SRC_NOT_SUPPORTED: return '浏览器不支持当前媒体源或编码'
    default: return error.message || `媒体错误 ${error.code}`
  }
}

function errorMessage(cause: unknown): string {
  if (cause instanceof Error && cause.message) return cause.message
  return '服务端无法生成下一种兼容播放方案'
}

function planHasUsableSource(plan: PlaybackPlan): boolean {
  if (plan.method === 'transcode' && plan.session_required) return Boolean(plan.session_template)
  return Boolean(plan.url)
}

export default function AdaptiveWebVideoPlayer({
  mediaId,
  initialPlan,
  initialMode,
  initialSrc,
  initialRequiresSession,
  resetKey,
  title,
  modeLabel,
  startPosition = 0,
  onBack,
  onNext,
  nextTitle,
  isStrm = false,
  knownDuration,
  onPreprocessReady,
  spriteVttUrl,
  onModeChange,
  onTransition,
}: AdaptiveWebVideoPlayerProps) {
  const rootRef = useRef<HTMLDivElement>(null)
  const operationRef = useRef(0)
  const transitionInFlightRef = useRef(false)
  const failedModesRef = useRef<Set<BrowserPlaybackMode>>(new Set())
  const sameSourceRetryCountRef = useRef<Map<BrowserPlaybackMode, number>>(new Map())
  const snapshotRef = useRef<PlaybackSnapshot | null>(null)
  const resetConfigRef = useRef({ initialPlan, startPosition })
  resetConfigRef.current = { initialPlan, startPosition }

  const [activePlan, setActivePlan] = useState<PlaybackPlan | undefined>(initialPlan)
  const [resumePosition, setResumePosition] = useState(Math.max(0, startPosition))
  const [transitioning, setTransitioning] = useState(false)
  const [terminalError, setTerminalError] = useState<{ detail: string; kind: PlaybackFailureKind } | null>(null)
  const sourceProbeRef = useRef<AbortController | null>(null)
  const [retryVersion, setRetryVersion] = useState(0)

  useEffect(() => {
    const resetConfig = resetConfigRef.current
    operationRef.current += 1
    sourceProbeRef.current?.abort()
    transitionInFlightRef.current = false
    failedModesRef.current.clear()
    sameSourceRetryCountRef.current.clear()
    snapshotRef.current = null
    setActivePlan(resetConfig.initialPlan)
    setResumePosition(Math.max(0, resetConfig.startPosition))
    setTransitioning(false)
    setTerminalError(null)
  }, [mediaId, resetKey])

  const activeMode = useMemo(() => modeForMethod(activePlan?.method) || initialMode, [activePlan?.method, initialMode])

  const requiresSession = useMemo(() => {
    if (!activePlan) return initialRequiresSession
    return activePlan.method === 'transcode' && activePlan.session_required
  }, [activePlan, initialRequiresSession])

  const activeSrc = useMemo(() => {
    if (!activePlan || requiresSession) return initialSrc
    return activePlan.url ? streamApi.withTokenUrl(activePlan.url) : initialSrc
  }, [activePlan, initialSrc, requiresSession])

  useEffect(() => { onModeChange?.(activeMode, activePlan) }, [activeMode, activePlan, onModeChange])

  const requestFallback = useCallback(async (video: HTMLVideoElement, timedOut = false) => {
    const from = activeMode
    if (from === 'hls' || transitionInFlightRef.current || failedModesRef.current.has(from)) return

    transitionInFlightRef.current = true
    failedModesRef.current.add(from)
    const operation = ++operationRef.current
    const store = usePlayerStore.getState()
    const storePosition = Number.isFinite(store.currentTime) ? Math.max(0, store.currentTime) : 0
    const elementPosition = Number.isFinite(video.currentTime) ? Math.max(0, video.currentTime) : 0
    const position = from === 'direct'
      ? ((video.readyState > 0 || elementPosition > 0) ? elementPosition : snapshotRef.current?.position ?? resumePosition)
      : Math.max(storePosition, elementPosition, video.readyState === 0 ? resumePosition : 0)
    const reason = timedOut ? '媒体缓冲超时' : mediaErrorReason(video.error)
    const caps = getMediaCapabilities()
    const analysis = analyzeMediaError(video.error, caps)
    const kind: PlaybackFailureKind = !navigator.onLine ? 'offline' : timedOut ? 'timeout' : analysis.errorType === 'aborted' ? 'unknown' : analysis.errorType
    if (!timedOut && analysis.errorType === 'aborted') {
      failedModesRef.current.delete(from)
      transitionInFlightRef.current = false
      return
    }

    snapshotRef.current = {
      position,
      volume: video.volume,
      muted: video.muted,
      playbackRate: video.playbackRate || 1,
      paused: video.paused && position > 0 && !store.isPlaying,
    }
    setResumePosition(position)
    setTransitioning(true)
    setTerminalError(null)

    // Once direct playback is selected, a browser error must not start
    // a transcoding session. Retry the original stream before showing failure.
    if (from === 'direct' || analysis.suggestedFallback === 'retry') {
      const retries = sameSourceRetryCountRef.current.get(from) ?? 0
      if (retries < MAX_SAME_SOURCE_RETRIES) {
        sameSourceRetryCountRef.current.set(from, retries + 1)
        window.setTimeout(() => {
          if (operationRef.current === operation) {
            failedModesRef.current.delete(from)
            transitionInFlightRef.current = false
            setTransitioning(false)
            setRetryVersion((value) => value + 1)
          }
        }, SAME_SOURCE_RETRY_DELAY_MS)
        return
      }
      let failureKind: PlaybackFailureKind = kind
      if (from === 'direct' && kind !== 'decode') {
        const probe = new AbortController()
        sourceProbeRef.current = probe
        const timer = window.setTimeout(() => probe.abort(), 2_500)
        try {
          failureKind = await classifyDirectFailure(activeSrc, probe.signal, kind)
        } finally {
          window.clearTimeout(timer)
          if (sourceProbeRef.current === probe) sourceProbeRef.current = null
        }
      }
      if (operationRef.current !== operation) return
      transitionInFlightRef.current = false
      setTransitioning(false)
      const terminalDetail = from === 'direct'
        ? `${reason}；直接播放重试失败，未启动转码`
        : `${reason}；网络重试失败`
      reportPlayerError({
        mediaId,
        mediaTitle: title,
        mode: from,
        errorCode: timedOut ? 'PLAYBACK_BUFFER_TIMEOUT' : `MEDIA_ERR_${video.error?.code ?? failureKind.toUpperCase()}`,
        title: `播放失败 (${from}): ${reason}`,
        message: terminalDetail,
        videoElement: video,
        context: {
          failure_kind: failureKind,
          timed_out: timedOut,
          analysis,
          capabilities: caps,
          position,
        },
      })
      setTerminalError({ kind: failureKind, detail: terminalDetail })
      return
    }

    try {
      const response = await streamApi.getPlaybackPlan(mediaId, {
        supportsDirect: false,
        supportsRemux: false,
        forceTranscode: true,
      })
      if (operationRef.current !== operation) return

      const nextPlan = response.data.data
      const to = modeForMethod(nextPlan.method)
      if (!to || PLAYBACK_MODE_RANK[to] <= PLAYBACK_MODE_RANK[from]) throw new Error(`服务端返回了无效的降级方案：${nextPlan.method}`)
      if (failedModesRef.current.has(to)) throw new Error(`兼容播放方案 ${nextPlan.method} 已经失败，已阻止循环重试`)
      if (!planHasUsableSource(nextPlan)) throw new Error(`兼容播放方案 ${nextPlan.method} 没有可用地址或会话模板`)

      const transition = { from, to, reason }
      addBreadcrumb('player', 'fallback', `播放模式降级 ${from} → ${to} (${reason})`, { media_id: mediaId }, 'warn')
      setActivePlan(nextPlan)
      onTransition?.(transition)
    } catch (cause) {
      const fallbackDetail = `${reason}；${errorMessage(cause)}`
      reportPlayerError({
        mediaId,
        mediaTitle: title,
        mode: from,
        errorCode: 'PLAYBACK_FALLBACK_FAILED',
        title: `播放降级失败 (${from}): ${reason}`,
        message: fallbackDetail,
        videoElement: video,
        context: {
          failure_kind: kind,
          timed_out: timedOut,
          analysis,
          capabilities: caps,
          position,
        },
      })
      if (operationRef.current === operation) setTerminalError({ kind, detail: fallbackDetail })
    } finally {
      if (operationRef.current === operation) {
        setTransitioning(false)
        transitionInFlightRef.current = false
      }
    }
  }, [activeMode, activeSrc, mediaId, onTransition, resumePosition])

  useEffect(() => {
    const root = rootRef.current
    if (!root) return
    const handleMediaError = (event: Event) => {
      if (!(event.target instanceof HTMLVideoElement) || activeMode === 'hls') return
      void requestFallback(event.target)
    }
    root.addEventListener('error', handleMediaError, true)
    return () => root.removeEventListener('error', handleMediaError, true)
  }, [activeMode, requestFallback, terminalError, retryVersion])

  useEffect(() => {
    const root = rootRef.current
    if (!root || activeMode !== 'direct') return
    let timer: number | undefined
    const clear = () => { window.clearTimeout(timer); timer = undefined }
    const watch = (event: Event) => {
      const video = event.target
      if (!(video instanceof HTMLVideoElement) || timer !== undefined || document.hidden || video.ended) return
      if (video.paused && video.readyState > HTMLMediaElement.HAVE_NOTHING) return
      timer = window.setTimeout(() => {
        clear()
        if (!document.hidden && root.contains(video) && !video.ended && !video.error &&
          video.readyState < HTMLMediaElement.HAVE_FUTURE_DATA &&
          (!video.paused || video.readyState === HTMLMediaElement.HAVE_NOTHING)) {
          void requestFallback(video, true)
        }
      }, DIRECT_BUFFER_TIMEOUT_MS)
    }
    const startEvents = ['loadstart', 'waiting', 'stalled']
    const stopEvents = ['canplay', 'playing', 'pause', 'ended', 'error']
    startEvents.forEach(event => root.addEventListener(event, watch, true))
    stopEvents.forEach(event => root.addEventListener(event, clear, true))
    return () => {
      clear()
      startEvents.forEach(event => root.removeEventListener(event, watch, true))
      stopEvents.forEach(event => root.removeEventListener(event, clear, true))
    }
  }, [activeMode, requestFallback, retryVersion, terminalError])

  useEffect(() => {
    const root = rootRef.current
    if (!root) return
    const restorePlaybackState = (event: Event) => {
      if (!(event.target instanceof HTMLVideoElement)) return
      const snapshot = snapshotRef.current
      if (!snapshot) return
      const video = event.target
      window.setTimeout(() => {
        if (!root.contains(video)) return
        video.volume = snapshot.volume
        video.muted = snapshot.muted
        video.playbackRate = snapshot.playbackRate
        if (snapshot.paused) video.pause()
        else void video.play().catch(() => undefined)
      }, 0)
    }
    root.addEventListener('loadedmetadata', restorePlaybackState, true)
    return () => root.removeEventListener('loadedmetadata', restorePlaybackState, true)
  }, [activeMode, activeSrc, requiresSession, terminalError, retryVersion])

  useEffect(() => () => {
    operationRef.current += 1
    sourceProbeRef.current?.abort()
    transitionInFlightRef.current = false
  }, [])

  const handleRetry = () => {
    // Keep the absolute playhead, including session offsets, when remounting.
    const current = usePlayerStore.getState().currentTime
    if (activeMode !== 'direct' && Number.isFinite(current) && current > 0) setResumePosition(current)
    operationRef.current += 1
    sourceProbeRef.current?.abort()
    transitionInFlightRef.current = false
    failedModesRef.current.clear()
    sameSourceRetryCountRef.current.clear()
    setTerminalError(null)
    setTransitioning(false)
    setRetryVersion((value) => value + 1)
  }

  if (terminalError) return <PlaybackFailure detail={terminalError.detail} kind={terminalError.kind} directOnly={activeMode === 'direct'} onRetry={handleRetry} onBack={onBack} />

  return (
    <div ref={rootRef} className="group/player relative h-full w-full bg-[var(--nv-player-canvas)]">
      {requiresSession ? (
        <SessionVideoPlayer
          key={`${mediaId}:${activePlan?.method || activeMode}:${activePlan?.url || 'session'}:${retryVersion}`}
          mediaId={mediaId}
          title={title}
          modeLabel={modeLabel}
          isStrm={isStrm}
          startPosition={resumePosition}
          knownDuration={knownDuration}
          onBack={onBack}
          onRetry={handleRetry}
          onNext={onNext}
          nextTitle={nextTitle}
          onPreprocessReady={onPreprocessReady}
          spriteVttUrl={spriteVttUrl}
        />
      ) : (
        <VideoPlayer
          key={`${mediaId}:${activeMode}:${activeSrc}:${retryVersion}`}
          src={activeSrc}
          mode={activeMode}
          mediaId={mediaId}
          title={title}
          modeLabel={modeLabel}
          startPosition={resumePosition}
          onBack={onBack}
          onRetry={handleRetry}
          onNext={onNext}
          nextTitle={nextTitle}
          isStrm={isStrm}
          knownDuration={knownDuration}
          onPreprocessReady={activeMode === 'direct' ? undefined : onPreprocessReady}
          spriteVttUrl={spriteVttUrl}
        />
      )}

      {transitioning && (
        <div className="absolute inset-0 z-[70] flex flex-col items-center justify-center gap-3 bg-[color-mix(in_srgb,var(--nv-player-canvas)_80%,transparent)] text-[var(--nv-player-text-primary)] backdrop-blur-sm" role="status">
          <Loader2 className="animate-spin text-[var(--nv-player-accent)]" size={32} aria-hidden="true" />
          <p className="text-sm text-[var(--nv-player-text-secondary)]">{activeMode === 'direct' ? '正在重试直接播放…' : '正在尝试另一种播放方式，请稍候…'}</p>
        </div>
      )}
    </div>
  )
}
