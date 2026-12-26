import { defaultSubtitleCandidates } from '@/utils/defaultSubtitles'
import { useAutoSubtitle } from '@/hooks/useAutoSubtitle'
import ShortcutHint from './player/ShortcutHint'
import PlaybackSpeedPanel, { playbackSpeedForKey } from './player/PlaybackSpeedPanel'
import { usePlayerPreferences } from '@/stores/playerPreferences'
import { playerAction } from '@/utils/playerPreferences'
import { useRef, useEffect, useCallback, useState, useMemo, type CSSProperties } from 'react'
import Hls from 'hls.js'
import { shouldIgnorePlaybackShortcut, timelineKeyPosition } from '@/utils/playbackShortcuts'
import { usePlayerStore } from '@/stores/player'
import { useAuthStore } from '@/stores/auth'
import { mediaApi, userApi, subtitleApi, subtitlePreprocessApi } from '@/api'
import { reportPlayerError } from '@/lib/errorReporter'
import { useWebSocket, WS_EVENTS } from '@/hooks/useWebSocket'
import type { SubtitleTrack, ExternalSubtitle, ASRTask, TranslatedSubtitle, SubtitlePreprocessTask, DanmakuComment, DanmakuBinding, DanmakuListResponse } from '@/types'
import {
  Play,
  Pause,
  Volume2,
  VolumeX,
  Maximize,
  Minimize,
  SkipBack,
  SkipForward,
  Settings,
  Subtitles,
  Monitor,
  Gauge,
  ChevronRight,
  PictureInPicture2,
  Sparkles,
  Loader2,
  Languages,
  Search,
  MessageCircle,
  Palette,
} from 'lucide-react'
import clsx from 'clsx'
import CastPanel from './CastPanel'
import PlaybackFailure, { type PlaybackFailureKind } from './player/PlaybackFailure'
import CaptionStyleEditor from './player/CaptionStyleEditor'
import DanmakuSourceControls from './player/DanmakuSourceControls'
import {
  DEFAULT_DANMAKU_LAYOUT,
  danmakuSourceGroup,
  formatDanmakuAuthor,
  isLowQualityDanmaku,
  loadDanmakuLayout,
  prepareDanmakuTimeline,
  queryActiveDanmaku,
  saveDanmakuLayout,
  type DanmakuLayoutPreferences,
  type DanmakuSourceGroup,
} from '@/utils/danmakuEngine'
import { prepareChildViewing } from '@/hooks/useChildViewing'
import SubtitleSearchPanel from './SubtitleSearchPanel'
import SubtitleContentSearch from './SubtitleContentSearch'
import { Tag } from '@/components/design-system'
import { parseWebVtt, type ParsedSubtitleCue } from '@/utils/webVtt'
import {
  DANMAKU_STYLE_STORAGE_KEY,
  DEFAULT_DANMAKU_APPEARANCE,
  DEFAULT_SUBTITLE_APPEARANCE,
  SUBTITLE_STYLE_STORAGE_KEY,
  hexToRgba,
  loadCaptionAppearance,
  saveCaptionAppearance,
  type CaptionAppearance,
} from '@/utils/playerCaptionStyle'

interface VideoPlayerProps {
  src: string
  mode?: 'direct' | 'hls' | 'remux' | 'smart_remux'
  mediaId: string
  title?: string
  modeLabel?: string
  startPosition?: number
  onRetry?: () => void
  onBack?: () => void
  onNext?: () => void
  nextTitle?: string
  isStrm?: boolean
  knownDuration?: number
  onRemuxFallback?: () => void
  onPreprocessReady?: () => void
  spriteVttUrl?: string
}

const PLAYER_CONTROL_CLASS = 'flex h-11 min-w-11 items-center justify-center rounded-[var(--nv-player-radius-control)] text-[var(--nv-player-text-secondary)] transition-[background-color,color,transform] hover:bg-[var(--nv-player-surface-hover)] hover:text-[var(--nv-player-text-primary)] active:scale-[0.98]'
const PLAYER_MENU_CLASS = 'nv-player-popup absolute bottom-full right-0 mb-2 min-w-[200px] overflow-hidden rounded-[var(--nv-player-radius-panel)] border border-[var(--nv-player-border)] bg-[var(--nv-player-surface)] p-2 shadow-[var(--nv-player-shadow)] backdrop-blur-xl'
const PLAYER_MENU_ITEM = 'flex min-h-10 w-full items-center gap-2 rounded-[var(--nv-player-radius-control)] border border-transparent px-3 py-2 text-left text-sm text-[var(--nv-player-text-secondary)] transition-[background-color,border-color,color] hover:bg-[var(--nv-player-surface-hover)] hover:text-[var(--nv-player-text-primary)]'
const PLAYER_MENU_ACTIVE = 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
const PLAYER_MENU_LABEL = 'px-3 py-1.5 text-[10px] font-bold uppercase tracking-[0.14em] text-[var(--nv-player-text-faint)]'
const PLAYER_DIVIDER = 'mx-2 my-1.5 border-t border-[var(--nv-player-border-subtle)]'

export default function VideoPlayer({
  src,
  mode = 'hls',
  mediaId,
  title,
  modeLabel,
  startPosition = 0,
  onRetry,
  onBack,
  onNext,
  nextTitle,
  isStrm = false,
  knownDuration,
  onPreprocessReady,
  onRemuxFallback,
  spriteVttUrl,
}: VideoPlayerProps) {
  const autoPlayNext = useAuthStore((state) => state.user?.viewing_preferences?.auto_play_next ?? true)
  const subtitleLanguage = useAuthStore((state) => state.user?.viewing_preferences?.subtitle_language || 'auto')
  const videoRef = useRef<HTMLVideoElement>(null)
  const hlsRef = useRef<Hls | null>(null)
  const { preferences: prefs } = usePlayerPreferences()
  const containerRef = useRef<HTMLDivElement>(null)
  const controlsTimerRef = useRef<number>(0)
  const progressReportRef = useRef<number>(0)

  const {
    isPlaying,
    currentTime,
    duration,
    volume,
    isMuted,
    isFullscreen,
    showControls,
    setPlaying,
    setCurrentTime,
    setDuration,
    setVolume,
    setMuted,
    setFullscreen,
    setShowControls,
    reset,
  } = usePlayerStore()

  const [showQuality, setShowQuality] = useState(false)
  const [qualities, setQualities] = useState<{ index: number; label: string; bitrate?: number; height?: number }[]>([])
  const [currentQuality, setCurrentQuality] = useState(-1)
  const [loadError, setLoadError] = useState<{ detail: string; kind?: PlaybackFailureKind } | null>(null)
  const [buffering, setBuffering] = useState(false)
  const bufferingTimerRef = useRef<number>(0)
  const [currentBitrate, setCurrentBitrate] = useState(0)
  const [bandwidthEstimate, setBandwidthEstimate] = useState(0)

  const [showSubtitleMenu, setShowSubtitleMenu] = useState(false)
  const [embeddedSubs, setEmbeddedSubs] = useState<SubtitleTrack[]>([])
  const [externalSubs, setExternalSubs] = useState<ExternalSubtitle[]>([])
  const [activeSubtitle, setActiveSubtitle] = useState<string | null>(null)
  const [subtitleCues, setSubtitleCues] = useState<ParsedSubtitleCue[]>([])
  const subtitleLoadControllerRef = useRef<AbortController | null>(null)
  const userDisabledSubtitleRef = useRef(subtitleLanguage === 'off')
  const [autoReady, setAutoReady] = useState(false)
  const [failedDefaultSubtitles, setFailedDefaultSubtitles] = useState<Set<string>>(() => new Set())
  const [started, setStarted] = useState(false)
  const initialVolume = useRef<number | null>(prefs.webVolume / 100)
  const [manualSubtitle, setManualSubtitle] = useState(false)
  const subtitlePreferenceRef = useRef(subtitleLanguage)
  const [showCastPanel, setShowCastPanel] = useState(false)

  const [aiSubtitleStatus, setAiSubtitleStatus] = useState<ASRTask | null>(null)
  const [aiGenerating, setAiGenerating] = useState(false)
  const [subtitlePreprocessStatus, setSubtitlePreprocessStatus] = useState<SubtitlePreprocessTask | null>(null)

  const [translatedSubs, setTranslatedSubs] = useState<TranslatedSubtitle[]>([])
  const [translateStatus, setTranslateStatus] = useState<ASRTask | null>(null)
  const [translating, setTranslating] = useState(false)
  const [showTranslateMenu, setShowTranslateMenu] = useState(false)

  const [showSubtitleSearch, setShowSubtitleSearch] = useState(false)
  const [showContentSearch, setShowContentSearch] = useState(false)

  const [danmakuItems, setDanmakuItems] = useState<DanmakuComment[]>([])
  const [danmakuBinding, setDanmakuBinding] = useState<DanmakuBinding | null>(null)
  const [danmakuBaseOffset, setDanmakuBaseOffset] = useState(0)
  const [danmakuOffset, setDanmakuOffset] = useState(0)
  const [danmakuEnabled, setDanmakuEnabled] = useState(true)
  const [showDanmakuMenu, setShowDanmakuMenu] = useState(false)
  const [danmakuDraft, setDanmakuDraft] = useState('')
  const [danmakuDraftMode, setDanmakuDraftMode] = useState<'scroll' | 'top' | 'bottom'>('scroll')
  const [danmakuQuery, setDanmakuQuery] = useState('')
  const [danmakuSending, setDanmakuSending] = useState(false)
  const [danmakuError, setDanmakuError] = useState('')
  const [showDanmakuStyle, setShowDanmakuStyle] = useState(false)
  const [showSubtitleStyle, setShowSubtitleStyle] = useState(false)
  const [danmakuAppearance, setDanmakuAppearance] = useState<CaptionAppearance>(() =>
    loadCaptionAppearance(DANMAKU_STYLE_STORAGE_KEY, DEFAULT_DANMAKU_APPEARANCE),
  )
  const [danmakuLayout, setDanmakuLayout] = useState<DanmakuLayoutPreferences>(() => loadDanmakuLayout())
  const [subtitleAppearance, setSubtitleAppearance] = useState<CaptionAppearance>(() =>
    loadCaptionAppearance(SUBTITLE_STYLE_STORAGE_KEY, DEFAULT_SUBTITLE_APPEARANCE),
  )
  const danmakuListRef = useRef<HTMLDivElement>(null)
  const danmakuOffsetSaveTimerRef = useRef<number>(0)
  const danmakuMountedDelayRef = useRef<Map<string, number>>(new Map())
  const [danmakuSyncEpoch, setDanmakuSyncEpoch] = useState(0)
  const [danmakuStage, setDanmakuStage] = useState({ width: 1280, height: 720, frameTop: 56, videoHeight: 640 })

  const resetDanmakuClock = useCallback(() => {
    danmakuMountedDelayRef.current.clear()
    setDanmakuSyncEpoch((v) => v + 1)
  }, [])

  const recomputeDanmakuStage = useCallback(() => {
    const container = containerRef.current
    if (!container) return
    const rect = container.getBoundingClientRect()
    const w = Math.max(320, Math.round(rect.width))
    const h = Math.max(200, Math.round(rect.height))
    const video = videoRef.current
    let renderedH = h
    let letterboxTop = 0
    if (video && video.videoWidth > 0 && video.videoHeight > 0) {
      const videoRatio = video.videoWidth / video.videoHeight
      const containerRatio = w / h
      if (videoRatio > containerRatio) {
        renderedH = w / videoRatio
        letterboxTop = Math.max(0, (h - renderedH) / 2)
      }
    }
    const frameTop = Math.max(52, Math.round(letterboxTop) + 12)
    const videoHeight = Math.max(160, Math.round(renderedH))
    setDanmakuStage((prev) =>
      prev.width === w && prev.height === h && prev.frameTop === frameTop && prev.videoHeight === videoHeight
        ? prev
        : { width: w, height: h, frameTop, videoHeight },
    )
  }, [])

  useEffect(() => {
    const container = containerRef.current
    if (!container) return
    recomputeDanmakuStage()
    const ro = new ResizeObserver(() => recomputeDanmakuStage())
    ro.observe(container)
    const video = videoRef.current
    video?.addEventListener('loadedmetadata', recomputeDanmakuStage)
    return () => {
      ro.disconnect()
      video?.removeEventListener('loadedmetadata', recomputeDanmakuStage)
    }
  }, [recomputeDanmakuStage, src])

  const updateDanmakuAppearance = useCallback((next: CaptionAppearance) => {
    setDanmakuAppearance(next)
    saveCaptionAppearance(DANMAKU_STYLE_STORAGE_KEY, next)
  }, [])

  const updateDanmakuLayout = useCallback((next: DanmakuLayoutPreferences) => {
    setDanmakuLayout((prev) => {
      if (prev.speedScale !== next.speedScale || prev.areaRatio !== next.areaRatio || prev.fontScale !== next.fontScale) {
        resetDanmakuClock()
      }
      return next
    })
    saveDanmakuLayout(next)
  }, [resetDanmakuClock])

  const applyDanmakuResponse = useCallback((res?: DanmakuListResponse) => {
    const items = (res?.data || []).filter((item) => item.content)
    const offset = typeof res?.offset_seconds === 'number'
      ? res.offset_seconds
      : (res?.binding?.offset_seconds ?? 0)
    resetDanmakuClock()
    setDanmakuItems(items)
    setDanmakuBinding(res?.binding ?? null)
    setDanmakuBaseOffset(offset)
    setDanmakuOffset(offset)
  }, [resetDanmakuClock])

  const handleDanmakuOffsetChange = useCallback((nextOffset: number) => {
    setDanmakuOffset(nextOffset)
    resetDanmakuClock()
    clearTimeout(danmakuOffsetSaveTimerRef.current)
    danmakuOffsetSaveTimerRef.current = window.setTimeout(() => {
      mediaApi.updateDanmakuOffset(mediaId, nextOffset)
        .then((res) => {
          if (res.data?.binding) {
            setDanmakuBinding(res.data.binding)
          }
        })
        .catch(() => {})
    }, 350)
  }, [mediaId, resetDanmakuClock])

  useEffect(() => () => clearTimeout(danmakuOffsetSaveTimerRef.current), [])

  const updateSubtitleAppearance = useCallback((next: CaptionAppearance) => {
    setSubtitleAppearance(next)
    saveCaptionAppearance(SUBTITLE_STYLE_STORAGE_KEY, next)
  }, [])

  const danmakuHasMagnet = (text: string) =>
    /(?:magnet:\?|xt=urn:btih:|\bbtih:[0-9a-z]{20,40}\b|ed2k:\/\/|thunder:\/\/)/i.test(text) ||
    /(?:^|[\s:：/|(\[【,;，；])[0-9a-f]{40}(?:$|[\s/|)\]】.,;，。；])/i.test(text)

  const danmakuSourceLabel = (source?: string) => {
    switch ((source || '').toLowerCase()) {
      case 'builtin':
        return '内置弹幕'
      case 'dandanplay':
        return '弹幕库'
      case 'xml':
        return 'XML'
      case 'browser':
        return '扩展直采'
      case 'webhook':
        return '外部源'
      case 'douban':
        return '豆瓣短评'
      case 'javdb':
        return 'JavDB'
      case 'comment':
        return '站内评论'
      case 'local':
        return '实时'
      default:
        return '弹幕'
    }
  }

  const danmakuDeltaOffset = danmakuOffset - danmakuBaseOffset
  const danmakuFontPx = Math.round(Math.max(17, Math.min(23, danmakuStage.width * 0.0155)) * danmakuLayout.fontScale)
  const danmakuLanePx = Math.round(danmakuFontPx * 1.46)
  const danmakuOverlayHeightPx = Math.max(
    danmakuLanePx * 3,
    Math.min(
      danmakuStage.height - danmakuStage.frameTop - 64,
      Math.round(danmakuStage.videoHeight * danmakuLayout.areaRatio),
    ),
  )
  const danmakuScrollLanes = Math.max(3, Math.floor(danmakuOverlayHeightPx / danmakuLanePx))

  const preparedDanmaku = useMemo(
    () =>
      prepareDanmakuTimeline(
        danmakuItems.filter((item) => {
          if (!item.content || danmakuHasMagnet(item.content)) return false
          if (item.source !== 'local' && isLowQualityDanmaku(item.content)) return false
          const grp = danmakuSourceGroup(item.source)
          return !danmakuLayout.disabledGroups.includes(grp)
        }),
        danmakuDeltaOffset,
        danmakuScrollLanes,
        4,
        danmakuLayout.speedScale,
      ),
    [danmakuItems, danmakuLayout.disabledGroups, danmakuLayout.speedScale, danmakuDeltaOffset, danmakuScrollLanes],
  )

  const sortedDanmakuItems = useMemo(
    () =>
      preparedDanmaku.map((entry) =>
        entry.effectivePos === entry.item.position
          ? entry.item
          : { ...entry.item, position: entry.effectivePos },
      ),
    [preparedDanmaku],
  )

  const filteredDanmakuItems = useMemo(() => {
    const q = danmakuQuery.trim().toLowerCase()
    if (!q) return sortedDanmakuItems
    return sortedDanmakuItems.filter((item) => {
      const content = item.content.toLowerCase()
      const author = (item.author || '').toLowerCase()
      const posSec = Math.max(0, Math.floor(item.position || 0))
      const mm = Math.floor(posSec / 60)
      const ss = posSec % 60
      const hh = Math.floor(mm / 60)
      const timeLabel = hh > 0
        ? `${hh}:${String(mm % 60).padStart(2, '0')}:${String(ss).padStart(2, '0')}`
        : `${String(mm).padStart(2, '0')}:${String(ss).padStart(2, '0')}`
      return content.includes(q) || author.includes(q) || timeLabel.includes(q)
    })
  }, [sortedDanmakuItems, danmakuQuery])

  const visibleDanmakuWindow = useMemo(() => {
    const MAX_RENDERED_LIST = 200
    if (filteredDanmakuItems.length <= MAX_RENDERED_LIST) {
      return { items: filteredDanmakuItems, sliced: false }
    }
    if (danmakuQuery.trim()) {
      return { items: filteredDanmakuItems.slice(0, MAX_RENDERED_LIST), sliced: true }
    }
    let anchor = filteredDanmakuItems.findIndex((item) => (item.position || 0) >= currentTime - 5)
    if (anchor < 0) anchor = Math.max(0, filteredDanmakuItems.length - MAX_RENDERED_LIST)
    const start = Math.max(0, Math.min(anchor - 40, filteredDanmakuItems.length - MAX_RENDERED_LIST))
    return { items: filteredDanmakuItems.slice(start, start + MAX_RENDERED_LIST), sliced: true }
  }, [filteredDanmakuItems, danmakuQuery, currentTime])

  const scrollDanmakuToCurrent = useCallback(() => {
    const container = danmakuListRef.current
    if (!container || visibleDanmakuWindow.items.length === 0) return
    let targetIdx = visibleDanmakuWindow.items.findIndex((item) => item.position >= currentTime - 2)
    if (targetIdx < 0) targetIdx = visibleDanmakuWindow.items.length - 1
    const targetEl = container.querySelector<HTMLElement>(`[data-danmaku-idx="${targetIdx}"]`)
    if (targetEl) {
      targetEl.scrollIntoView({ behavior: 'smooth', block: 'center' })
    }
  }, [visibleDanmakuWindow.items, currentTime])

  const handleSendDanmaku = async () => {
    const content = danmakuDraft.trim()
    if (!content || danmakuSending) return
    if (danmakuHasMagnet(content)) {
      setDanmakuError('包含磁力链接的评论将自动忽略，不作为弹幕发送')
      return
    }
    setDanmakuSending(true)
    setDanmakuError('')
    try {
      const res = await mediaApi.sendDanmaku(mediaId, {
        content,
        position: Math.max(0, Math.floor(currentTime)),
        mode: danmakuDraftMode,
      })
      const created = res.data?.data
      if (created) {
        setDanmakuItems((prev) => [...prev, created])
        setDanmakuEnabled(true)
      }
      setDanmakuDraft('')
    } catch (e: unknown) {
      const msg = (e as { response?: { data?: { error?: string } } })?.response?.data?.error || '发送弹幕失败'
      setDanmakuError(msg)
    } finally {
      setDanmakuSending(false)
    }
  }

  const [showSpeedMenu, setShowSpeedMenu] = useState(false)
  const [playbackRate, setPlaybackRate] = useState(1)
  const speedTriggerRef = useRef<HTMLButtonElement>(null)

  const displayDuration = (knownDuration && knownDuration > 0 && knownDuration > duration) ? knownDuration : duration
  const progress = displayDuration > 0 ? (currentTime / displayDuration) * 100 : 0

  const [nextCountdown, setNextCountdown] = useState<number | null>(null)
  const nextCountdownTimerRef = useRef<number>(0)
  const activeDanmaku = useMemo(
    () => (danmakuEnabled ? queryActiveDanmaku(preparedDanmaku, currentTime, danmakuLayout.maxVisible) : []),
    [danmakuEnabled, preparedDanmaku, currentTime, danmakuLayout.maxVisible],
  )
  const activeSubtitleCues = activeSubtitle
    ? subtitleCues.filter(cue => currentTime >= cue.startTime && currentTime < cue.endTime)
    : []

  const [seekHint, setSeekHint] = useState<{ text: string; visible: boolean }>({ text: '', visible: false })
  const seekHintTimer = useRef<number>(0)
  const [hoverProgress, setHoverProgress] = useState<number | null>(null)
  const [hoverTime, setHoverTime] = useState('')
  const [spriteVttCues, setSpriteVttCues] = useState<Array<{ start: number; end: number; x: number; y: number; w: number; h: number }>>([])
  const [hoverSprite, setHoverSprite] = useState<{ x: number; y: number; w: number; h: number } | null>(null)

  const [audioTracks, setAudioTracks] = useState<Array<{ id: number; name: string; lang: string }>>([])
  const [currentAudioTrack, setCurrentAudioTrack] = useState(-1)
  const [showAudioMenu, setShowAudioMenu] = useState(false)

  const [gestureOverlay, setGestureOverlay] = useState<{ type: string; value: string } | null>(null)
  const gestureRef = useRef<{
    startX: number
    startY: number
    startTime: number
    startVolume: number
    direction: 'none' | 'horizontal' | 'vertical'
    side: 'left' | 'right'
  } | null>(null)
  const gestureOverlayTimer = useRef<number>(0)

  const { on, off } = useWebSocket()

  useEffect(() => {
    const handleASRProgress = (data: any) => {
      if (data.media_id === mediaId) {
        setAiSubtitleStatus(data as ASRTask)
        if (data.status === 'completed' || data.status === 'failed') setAiGenerating(false)
      }
    }
    const handleASRCompleted = (data: any) => {
      if (data.media_id === mediaId) {
        setAiSubtitleStatus(data as ASRTask)
        setAiGenerating(false)
      }
    }
    const handleASRFailed = (data: any) => {
      if (data.media_id === mediaId) {
        setAiSubtitleStatus(data as ASRTask)
        setAiGenerating(false)
      }
    }
    const handlePreprocessCompleted = (data: any) => {
      if (data.media_id === mediaId && onPreprocessReady) onPreprocessReady()
    }
    const handleSubPreprocessCompleted = (data: any) => {
      if (data.media_id === mediaId) {
        setSubtitlePreprocessStatus(data as SubtitlePreprocessTask)
        subtitleApi.getAIStatus(mediaId).then((res) => {
          const data = res.data.data
          if (data && data.status !== 'none') setAiSubtitleStatus(data)
        }).catch(() => {})
        subtitleApi.listTranslated(mediaId).then((res) => {
          if (Array.isArray(res.data.data)) setTranslatedSubs(res.data.data)
        }).catch(() => {})
      }
    }
    const handleSubPreprocessProgress = (data: any) => {
      if (data.media_id === mediaId) setSubtitlePreprocessStatus(data as SubtitlePreprocessTask)
    }
    const handleSubPreprocessFailed = (data: any) => {
      if (data.media_id === mediaId) setSubtitlePreprocessStatus(data as SubtitlePreprocessTask)
    }

    on(WS_EVENTS.PREPROCESS_COMPLETED, handlePreprocessCompleted)
    on(WS_EVENTS.ASR_PROGRESS, handleASRProgress)
    on(WS_EVENTS.ASR_COMPLETED, handleASRCompleted)
    on(WS_EVENTS.ASR_FAILED, handleASRFailed)
    on(WS_EVENTS.SUB_PREPROCESS_COMPLETED, handleSubPreprocessCompleted)
    on(WS_EVENTS.SUB_PREPROCESS_PROGRESS, handleSubPreprocessProgress)
    on(WS_EVENTS.SUB_PREPROCESS_FAILED, handleSubPreprocessFailed)

    const handleTranslateProgress = (data: any) => {
      if (data.media_id === mediaId) setTranslateStatus(data as ASRTask)
    }
    const handleTranslateCompleted = (data: any) => {
      if (data.media_id === mediaId) {
        setTranslateStatus(data as ASRTask)
        setTranslating(false)
        subtitleApi.listTranslated(mediaId).then((res) => {
          if (Array.isArray(res.data.data)) setTranslatedSubs(res.data.data)
        }).catch(() => {})
      }
    }
    const handleTranslateFailed = (data: any) => {
      if (data.media_id === mediaId) {
        setTranslateStatus(data as ASRTask)
        setTranslating(false)
      }
    }

    on(WS_EVENTS.TRANSLATE_PROGRESS, handleTranslateProgress)
    on(WS_EVENTS.TRANSLATE_COMPLETED, handleTranslateCompleted)
    on(WS_EVENTS.TRANSLATE_FAILED, handleTranslateFailed)

    return () => {
      off(WS_EVENTS.PREPROCESS_COMPLETED, handlePreprocessCompleted)
      off(WS_EVENTS.ASR_PROGRESS, handleASRProgress)
      off(WS_EVENTS.ASR_COMPLETED, handleASRCompleted)
      off(WS_EVENTS.ASR_FAILED, handleASRFailed)
      off(WS_EVENTS.SUB_PREPROCESS_COMPLETED, handleSubPreprocessCompleted)
      off(WS_EVENTS.SUB_PREPROCESS_PROGRESS, handleSubPreprocessProgress)
      off(WS_EVENTS.SUB_PREPROCESS_FAILED, handleSubPreprocessFailed)
      off(WS_EVENTS.TRANSLATE_PROGRESS, handleTranslateProgress)
      off(WS_EVENTS.TRANSLATE_COMPLETED, handleTranslateCompleted)
      off(WS_EVENTS.TRANSLATE_FAILED, handleTranslateFailed)
    }
  }, [mediaId, on, off, onPreprocessReady])

  useEffect(() => {
    if (!mediaId) return
    let active = true
    const tracks = subtitleApi.getTracks(mediaId).then((res) => {
      const data = res.data.data
      if (!active || !data) return false
      setEmbeddedSubs(data.embedded || [])
      setExternalSubs(data.external || [])
      return true
    }).catch(() => false)

    const ai = subtitleApi.getAIStatus(mediaId).then((res) => {
      const data = res.data.data
      if (active && data && data.status !== 'none') {
        setAiSubtitleStatus(data)
        if (data.status === 'extracting' || data.status === 'transcribing' || data.status === 'converting') setAiGenerating(true)
      }
    }).catch(() => {})

    const translations = subtitleApi.listTranslated(mediaId).then((res) => {
      if (active && Array.isArray(res.data.data)) setTranslatedSubs(res.data.data)
    }).catch(() => {})
    void Promise.all([tracks, ai, translations]).then(() => { if (active) setAutoReady(true) })

    subtitlePreprocessApi.getMediaStatus(mediaId).then((res) => {
      if (active && res.data.data) setSubtitlePreprocessStatus(res.data.data)
    }).catch(() => {})
    return () => { active = false }
  }, [mediaId])

  useEffect(() => {
    if (!mediaId) return
    let active = true
    setDanmakuItems([])
    setDanmakuBinding(null)
    setDanmakuBaseOffset(0)
    setDanmakuOffset(0)
    mediaApi.danmaku(mediaId, { limit: 5000, auto_match: true })
      .then((res) => {
        if (active) applyDanmakuResponse(res.data)
      })
      .catch(() => {
        if (active) applyDanmakuResponse(undefined)
      })
    return () => { active = false }
  }, [mediaId, applyDanmakuResponse])

  const loadSubtitle = useCallback((type: string, id: string, manual = true) => {
    if (manual) setManualSubtitle(true)
    const video = videoRef.current
    if (!video) return
    subtitleLoadControllerRef.current?.abort()
    subtitleLoadControllerRef.current = null
    video.querySelectorAll('track').forEach(track => track.remove())
    for (let i = 0; i < video.textTracks.length; i++) video.textTracks[i].mode = 'disabled'
    setSubtitleCues([])

    if (type === 'off') {
      userDisabledSubtitleRef.current = true
      try {
        if (hlsRef.current) {
          hlsRef.current.subtitleTrack = -1
          hlsRef.current.subtitleDisplay = false
        }
      } catch { /* ignore */ }
      setActiveSubtitle(null)
      return
    }

    userDisabledSubtitleRef.current = false
    let subtitleUrl = ''
    let label = '字幕'
    if (type === 'embedded') {
      const index = parseInt(id)
      subtitleUrl = subtitleApi.getExtractUrl(mediaId, index)
      const track = embeddedSubs.find(subtitle => subtitle.index === index)
      label = track?.title || track?.language || `轨道 ${index}`
    } else if (type === 'external') {
      subtitleUrl = subtitleApi.getExternalUrl(mediaId, id)
      const subtitle = externalSubs.find(item => item.path === id)
      label = subtitle?.language || subtitle?.filename || '外挂字幕'
    } else if (type === 'ai') {
      subtitleUrl = subtitleApi.getAISubtitleUrl(mediaId)
      label = 'AI 生成字幕'
    } else if (type === 'translated') {
      subtitleUrl = subtitleApi.getTranslatedSubtitleUrl(mediaId, id)
      const langNames: Record<string, string> = {
        zh: '中文', en: '英文', ja: '日文', ko: '韩文',
        fr: '法文', de: '德文', es: '西班牙文', pt: '葡萄牙文',
        ru: '俄文', it: '意大利文', ar: '阿拉伯文', th: '泰文',
      }
      label = `翻译字幕（${langNames[id] || id}）`
    }

    if (!subtitleUrl) return
    const trackEl = document.createElement('track')
    trackEl.kind = 'subtitles'
    trackEl.label = label
    trackEl.srclang = 'und'
    trackEl.src = subtitleUrl
    video.appendChild(trackEl)
    // Keep a hidden native track for subtitle-content search and accessibility,
    // while the visible overlay follows the player's absolute timeline. This
    // matters for remux seeks, where video.currentTime restarts at the new
    // fragment but the displayed playback position retains a seek offset.
    trackEl.track.mode = 'hidden'

    const controller = new AbortController()
    subtitleLoadControllerRef.current = controller
    fetch(subtitleUrl, { signal: controller.signal })
      .then(response => {
        if (!response.ok) throw new Error(`HTTP ${response.status}`)
        return response.text()
      })
      .then(vttText => {
        if (controller.signal.aborted) return
        const cues = parseWebVtt(vttText)
        if (cues.length === 0) throw new Error('字幕中没有可显示的时间轴内容')
        setSubtitleCues(cues)
        setActiveSubtitle(`${type}:${id}`)
      })
      .catch(error => {
        if (controller.signal.aborted || subtitleLoadControllerRef.current !== controller) return
        subtitleLoadControllerRef.current = null
        if (!manual) setFailedDefaultSubtitles(previous => new Set([...previous, `${type}:${id}`]))
        if (trackEl.parentNode) trackEl.parentNode.removeChild(trackEl)
        setSubtitleCues([])
        setActiveSubtitle(null)
        console.error('字幕加载失败:', error)
      })
  }, [mediaId, embeddedSubs, externalSubs])

  useEffect(() => () => subtitleLoadControllerRef.current?.abort(), [])

  useEffect(() => {
    if (subtitlePreferenceRef.current === subtitleLanguage) return
    subtitlePreferenceRef.current = subtitleLanguage
    if (manualSubtitle) return
    setFailedDefaultSubtitles(new Set())
    // Account preferences may arrive after the player has mounted. Clear the
    // previous request and track before applying the newly loaded language.
    loadSubtitle('off', '', false)
    userDisabledSubtitleRef.current = subtitleLanguage === 'off'
  }, [subtitleLanguage, manualSubtitle, loadSubtitle])

  const localSubtitle = useMemo(() => defaultSubtitleCandidates(
    embeddedSubs, externalSubs, aiSubtitleStatus?.status === 'completed', translatedSubs, subtitleLanguage,
  ).find(track => !failedDefaultSubtitles.has(`${track.type}:${track.id}`)),
  [embeddedSubs, externalSubs, aiSubtitleStatus?.status, translatedSubs, subtitleLanguage, failedDefaultSubtitles])

  useEffect(() => {
    if (!mediaId || !autoReady || activeSubtitle || manualSubtitle || userDisabledSubtitleRef.current || !localSubtitle) return
    const current = subtitleLoadControllerRef.current
    if (current && !current.signal.aborted) return
    loadSubtitle(localSubtitle.type, localSubtitle.id, false)
  }, [mediaId, autoReady, activeSubtitle, manualSubtitle, localSubtitle, loadSubtitle])

  const downloaded = useAutoSubtitle(mediaId, started && autoReady && subtitleLanguage !== 'off' && !isStrm && !manualSubtitle
    && !activeSubtitle && !localSubtitle && !showSubtitleSearch)
  useEffect(() => {
    if (!downloaded || manualSubtitle || userDisabledSubtitleRef.current) return
    setExternalSubs(items => items.some(item => item.path === downloaded.path) ? items : [downloaded, ...items])
  }, [downloaded, manualSubtitle])

  const remuxOffsetRef = useRef(0)

  useEffect(() => {
    const video = videoRef.current
    if (!video || !src) return
    reset()
    if (initialVolume.current !== null) {
      video.volume = initialVolume.current
      initialVolume.current = null
    }
    setVolume(video.volume)
    setMuted(video.muted)
    setLoadError(null)
    if (hlsRef.current) {
      hlsRef.current.destroy()
      hlsRef.current = null
    }

    if (mode === 'direct' || mode === 'remux' || mode === 'smart_remux') {
      setQualities([])
      const isRemuxMode = mode === 'remux' || mode === 'smart_remux'
      let cancelled = false

      const attachInitialRemuxOrDirect = async () => {
        if (isRemuxMode && startPosition > 1) {
          const baseUrl = src.replace(/[&?]start=[^&]*/g, '')
          const separator = baseUrl.includes('?') ? '&' : '?'
          let actualStart = startPosition
          let seekStart = startPosition
          try {
            const ctrl = new AbortController()
            const timer = window.setTimeout(() => ctrl.abort(), 1500)
            const resp = await fetch(`${baseUrl}${separator}probe_anchor=1&start=${startPosition.toFixed(3)}`, {
              signal: ctrl.signal,
            }).finally(() => clearTimeout(timer))
            if (resp.ok) {
              const payload = await resp.json() as { actual_start?: number; seek_start?: number }
              if (typeof payload.actual_start === 'number' && payload.actual_start >= 0) {
                actualStart = payload.actual_start
                seekStart = typeof payload.seek_start === 'number' ? payload.seek_start : startPosition
              }
            }
          } catch {
            // fallback to requested startPosition
          }
          if (cancelled) return
          remuxOffsetRef.current = actualStart
          setCurrentTime(actualStart)
          resetDanmakuClock()
          video.src = `${baseUrl}${separator}start=${seekStart.toFixed(3)}`
        } else {
          remuxOffsetRef.current = 0
          video.src = src
        }
        video.addEventListener('loadedmetadata', () => {
          if (!isRemuxMode && startPosition > 0) video.currentTime = startPosition
          video.play().catch(() => {})
        }, { once: true })
      }

      void attachInitialRemuxOrDirect()
      video.addEventListener('error', () => {
        const error = video.error
        if (error && error.code === error.MEDIA_ERR_ABORTED) return
        if (isRemuxMode && onRemuxFallback) {
          console.warn('Remux 播放失败，自动降级到 HLS 转码:', error?.message)
          onRemuxFallback()
          return
        }
        setLoadError({ detail: `播放失败: ${error?.message || '未知错误'}` })
      }, { once: true })
      return () => {
        cancelled = true
      }
    } else if (Hls.isSupported()) {
      const hls = new Hls({
        enableWorker: true,
        startLevel: -1,
        capLevelToPlayerSize: true,
        maxBufferLength: 30,
        maxMaxBufferLength: 60,
        maxBufferSize: 60 * 1000 * 1000,
        abrBandWidthFactor: 0.95,
        abrBandWidthUpFactor: 0.7,
        testBandwidth: true,
        xhrSetup: (xhr: XMLHttpRequest) => {
          const token = useAuthStore.getState().token
          if (token) xhr.setRequestHeader('Authorization', `Bearer ${token}`)
        },
      })
      hls.loadSource(src)
      hls.attachMedia(video)
      hls.on(Hls.Events.MANIFEST_PARSED, (_event, data) => {
        // Subtitles use the selected custom cue renderer. Do not let a default
        // HLS track display a second language or bypass the account's Off setting.
        hls.subtitleDisplay = false
        hls.subtitleTrack = -1
        const levels = data.levels.map((level, index) => ({
          index,
          label: `${level.height}p`,
          bitrate: level.bitrate,
          height: level.height,
        }))
        setQualities([{ index: -1, label: '自动' }, ...levels])
        if (startPosition > 0) video.currentTime = startPosition
        video.play().catch(() => {})
      })
      hls.on(Hls.Events.LEVEL_SWITCHED, (_event, data) => {
        setCurrentQuality(data.level)
        const level = hls.levels?.[data.level]
        if (level?.bitrate) setCurrentBitrate(level.bitrate)
      })
      hls.on(Hls.Events.AUDIO_TRACKS_UPDATED, (_event, data) => {
        const tracks = data.audioTracks.map((track, index) => ({
          id: index,
          name: track.name || `音轨 ${index + 1}`,
          lang: track.lang || '',
        }))
        setAudioTracks(tracks)
        setCurrentAudioTrack(hls.audioTrack)
      })
      hls.on(Hls.Events.AUDIO_TRACK_SWITCHED, (_event, data) => setCurrentAudioTrack(data.id))
      const updateBandwidthEstimate = () => {
        const estimate = Math.round((hls as unknown as { bandwidthEstimate: number }).bandwidthEstimate || 0)
        if (estimate > 0) setBandwidthEstimate(estimate)
      }
      hls.on(Hls.Events.FRAG_LOADED, updateBandwidthEstimate)
      let lastNetworkRecovery = -Infinity
      let lastDecodeRecovery = -Infinity
      hls.on(Hls.Events.ERROR, (_event, data) => {
        if (!data.fatal) return
        const now = performance.now()
        const network = data.type === Hls.ErrorTypes.NETWORK_ERROR
        const decode = data.type === Hls.ErrorTypes.MEDIA_ERROR
        // Recover a transient error once; repeated fatal errors in the same
        // 30-second window become actionable instead of spinning indefinitely.
        if (network && now - lastNetworkRecovery >= 30_000) {
          lastNetworkRecovery = now
          hls.startLoad()
          return
        }
        if (decode && now - lastDecodeRecovery >= 30_000) {
          lastDecodeRecovery = now
          hls.recoverMediaError()
          return
        }
        const kind: PlaybackFailureKind = !navigator.onLine ? 'offline' : network ? 'network' : decode ? 'decode' : 'unknown'
        reportPlayerError({
          mediaId,
          mediaTitle: title,
          mode,
          errorCode: `HLS_${String(data.details || data.type || 'FATAL').toUpperCase()}`,
          title: `HLS 兼容播放失败（${data.details}）`,
          message: `HLS fatal error: type=${data.type}, details=${data.details}${data.response?.code ? `, http=${data.response.code}` : ''}`,
          videoElement: video,
          context: {
            hls_type: data.type,
            hls_details: data.details,
            hls_fatal: data.fatal,
            hls_response: data.response ? { code: data.response.code, text: data.response.text } : undefined,
            hls_url: data.url,
            failure_kind: kind,
          },
        })
        setLoadError({ detail: `兼容播放失败（${data.details}）`, kind })
        hls.destroy()
      })
      hlsRef.current = hls
    } else if (video.canPlayType('application/vnd.apple.mpegurl')) {
      video.addEventListener('error', () => {
        const error = video.error
        if (error && error.code === error.MEDIA_ERR_ABORTED) return
        const kind: PlaybackFailureKind = !navigator.onLine ? 'offline'
          : error?.code === 2 ? 'network' : error?.code === 3 ? 'decode' : 'unsupported'
        reportPlayerError({
          mediaId,
          mediaTitle: title,
          mode,
          errorCode: `NATIVE_HLS_ERR_${error?.code ?? 0}`,
          title: '浏览器原生 HLS 播放失败',
          message: error?.message || `原生 HLS 播放出错 (code=${error?.code ?? 'unknown'})`,
          videoElement: video,
          context: { failure_kind: kind },
        })
        setLoadError({ detail: '浏览器原生 HLS 播放失败', kind })
      }, { once: true })
      video.src = src
      if (startPosition > 0) video.currentTime = startPosition
      video.play().catch(() => {})
    } else {
      reportPlayerError({
        mediaId,
        mediaTitle: title,
        mode,
        errorCode: 'HLS_UNSUPPORTED',
        title: '当前浏览器不支持 HLS 播放',
        message: 'Hls.isSupported() 为 false 且不支持原生 application/vnd.apple.mpegurl',
        videoElement: video,
      })
      setLoadError({ detail: '当前浏览器不支持 HLS 播放', kind: 'unsupported' })
    }

    return () => {
      hlsRef.current?.destroy()
      hlsRef.current = null
    }
  }, [src, mode, startPosition, reset, onRemuxFallback, setVolume, setMuted, setCurrentTime, resetDanmakuClock])

  useEffect(() => {
    const video = videoRef.current
    if (!video) return
    const onPlay = () => {
      // The child grant controller may synchronously pause an unauthorized play
      // before this listener runs, then resume once the server grants time.
      if (video.paused) return
      if (useAuthStore.getState().user?.child_mode) hlsRef.current?.startLoad()
      setPlaying(true)
    }
    const onPause = () => {
      if (useAuthStore.getState().user?.child_mode) hlsRef.current?.stopLoad()
      setPlaying(false)
    }
    const onTimeUpdate = () => setCurrentTime(video.currentTime + remuxOffsetRef.current)
    const onDurationChange = () => setDuration(video.duration)
    const onVolumeChange = () => {
      setVolume(video.volume)
      setMuted(video.muted)
    }
    const onEnded = () => {
      setPlaying(false)
      if (onNext && autoPlayNext) setNextCountdown(5)
    }
    const onSeeked = () => {
      resetDanmakuClock()
      const position = video.currentTime + remuxOffsetRef.current
      if (position > 0) {
        // Playback position is consumed by the reporting interval below.
      }
    }
    video.addEventListener('play', onPlay)
    video.addEventListener('pause', onPause)
    video.addEventListener('timeupdate', onTimeUpdate)
    video.addEventListener('durationchange', onDurationChange)
    video.addEventListener('volumechange', onVolumeChange)
    video.addEventListener('ended', onEnded)
    video.addEventListener('seeked', onSeeked)
    return () => {
      video.removeEventListener('play', onPlay)
      video.removeEventListener('pause', onPause)
      video.removeEventListener('timeupdate', onTimeUpdate)
      video.removeEventListener('durationchange', onDurationChange)
      video.removeEventListener('volumechange', onVolumeChange)
      video.removeEventListener('ended', onEnded)
      video.removeEventListener('seeked', onSeeked)
    }
  }, [setPlaying, setCurrentTime, setDuration, setVolume, setMuted, onNext, mediaId, autoPlayNext])

  useEffect(() => {
    if (nextCountdown === null) return
    if (nextCountdown <= 0) {
      setNextCountdown(null)
      onNext?.()
      return
    }
    nextCountdownTimerRef.current = window.setTimeout(() => {
      setNextCountdown(prev => (prev !== null ? prev - 1 : null))
    }, 1000)
    return () => clearTimeout(nextCountdownTimerRef.current)
  }, [nextCountdown, onNext])

  useEffect(() => {
    let tick = 0
    progressReportRef.current = window.setInterval(() => {
      const video = videoRef.current
      if (!video || video.paused || video.currentTime <= 0) return
      const actualTime = video.currentTime + remuxOffsetRef.current
      const actualDuration = displayDuration > 0 ? displayDuration : video.duration
      tick++
      if (tick % 5 === 0) userApi.updateProgress(mediaId, actualTime, actualDuration).catch(() => {})
    }, 3000)
    return () => clearInterval(progressReportRef.current)
  }, [mediaId, displayDuration])

  useEffect(() => {
    const onFullscreenChange = () => setFullscreen(!!document.fullscreenElement)
    document.addEventListener('fullscreenchange', onFullscreenChange)
    return () => document.removeEventListener('fullscreenchange', onFullscreenChange)
  }, [setFullscreen])

  const resetControlsTimer = useCallback(() => {
    setShowControls(true)
    clearTimeout(controlsTimerRef.current)
    controlsTimerRef.current = window.setTimeout(() => {
      if (videoRef.current && !videoRef.current.paused) setShowControls(false)
    }, 3000)
  }, [setShowControls])

  useEffect(() => () => clearTimeout(controlsTimerRef.current), [])

  const stopBufferingFeedback = () => {
    clearTimeout(bufferingTimerRef.current)
    setBuffering(false)
  }

  const startBufferingFeedback = () => {
    clearTimeout(bufferingTimerRef.current)
    bufferingTimerRef.current = window.setTimeout(() => setBuffering(true), 240)
  }

  useEffect(() => () => clearTimeout(bufferingTimerRef.current), [])

  const togglePlay = () => {
    const video = videoRef.current
    if (!video) return
    if (nextCountdown !== null) setNextCountdown(null)
    if (video.paused) video.play()
    else video.pause()
  }

  const remuxSeekSeqRef = useRef(0)
  const remuxSeek = useCallback(async (targetTime: number) => {
    const video = videoRef.current
    if (!video || (mode !== 'remux' && mode !== 'smart_remux') || !src) return
    if (!await prepareChildViewing(mediaId)) return
    const seq = ++remuxSeekSeqRef.current
    const baseUrl = src.replace(/[&?]start=[^&]*/g, '')
    const separator = baseUrl.includes('?') ? '&' : '?'

    let actualStart = Math.max(0, targetTime)
    let seekStart = actualStart
    if (actualStart > 0) {
      try {
        const ctrl = new AbortController()
        const timer = window.setTimeout(() => ctrl.abort(), 1500)
        const resp = await fetch(`${baseUrl}${separator}probe_anchor=1&start=${actualStart.toFixed(3)}`, {
          signal: ctrl.signal,
        }).finally(() => clearTimeout(timer))
        if (resp.ok) {
          const payload = await resp.json() as { actual_start?: number; seek_start?: number }
          if (typeof payload.actual_start === 'number' && payload.actual_start >= 0) {
            actualStart = payload.actual_start
            seekStart = typeof payload.seek_start === 'number' ? payload.seek_start : targetTime
          }
        }
      } catch {
        // 超时或失败时降级使用原始目标时间
      }
    }
    if (seq !== remuxSeekSeqRef.current) return
    remuxOffsetRef.current = actualStart
    setCurrentTime(actualStart)
    resetDanmakuClock()
    video.src = seekStart > 0 ? `${baseUrl}${separator}start=${seekStart.toFixed(3)}` : baseUrl
    video.play().catch(() => {})
  }, [src, mode, setCurrentTime, mediaId, resetDanmakuClock])

  const seek = async (seconds: number) => {
    const video = videoRef.current
    if (!video) return
    if (!await prepareChildViewing(mediaId)) return
    if (mode === 'remux' || mode === 'smart_remux') {
      const currentPos = remuxOffsetRef.current + (video.currentTime || 0)
      remuxSeek(Math.max(0, Math.min(displayDuration, currentPos + seconds)))
    } else {
      video.currentTime = Math.max(0, Math.min(video.duration || displayDuration, video.currentTime + seconds))
      if (useAuthStore.getState().user?.child_mode && video.paused) void video.play().catch(() => {})
    }
    clearTimeout(seekHintTimer.current)
    setSeekHint({ text: seconds > 0 ? `+${seconds}s` : `${seconds}s`, visible: true })
    seekHintTimer.current = window.setTimeout(() => setSeekHint(prev => ({ ...prev, visible: false })), 800)
  }

  const seekToTimelinePosition = async (targetTime: number) => {
    const video = videoRef.current
    if (!video) return
    if (!await prepareChildViewing(mediaId)) return
    if (mode === 'remux' || mode === 'smart_remux') {
      remuxSeek(targetTime)
      return
    }
    if (video.duration > 0 && targetTime <= video.duration) video.currentTime = targetTime
    else if (video.duration > 0) video.currentTime = video.duration - 0.5
    if (useAuthStore.getState().user?.child_mode && video.paused) void video.play().catch(() => {})
  }

  const handleProgressClick = (event: React.MouseEvent<HTMLDivElement>) => {
    const rect = event.currentTarget.getBoundingClientRect()
    const ratio = Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width))
    void seekToTimelinePosition(ratio * displayDuration)
  }

  const handleProgressKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    const target = timelineKeyPosition(event.key, currentTime, displayDuration, prefs.seekStep)
    if (target === null) return
    event.preventDefault()
    void seekToTimelinePosition(target)
  }

  const handleProgressHover = (event: React.MouseEvent<HTMLDivElement>) => {
    const rect = event.currentTarget.getBoundingClientRect()
    const position = (event.clientX - rect.left) / rect.width
    setHoverProgress(position * 100)
    const hoverSeconds = position * displayDuration
    setHoverTime(formatTime(hoverSeconds))
    if (spriteVttCues.length > 0) {
      const cue = spriteVttCues.find(item => hoverSeconds >= item.start && hoverSeconds < item.end) || spriteVttCues[spriteVttCues.length - 1]
      setHoverSprite(cue ? { x: cue.x, y: cue.y, w: cue.w, h: cue.h } : null)
    }
  }

  const handleVolumeChange = (event: React.ChangeEvent<HTMLInputElement>) => {
    const video = videoRef.current
    if (!video) return
    const nextVolume = parseFloat(event.target.value)
    video.volume = nextVolume
    video.muted = nextVolume === 0
  }

  const changeSpeed = useCallback((rate: number, keepMenuOpen = false) => {
    const video = videoRef.current
    if (!video) return
    video.playbackRate = rate
    setPlaybackRate(rate)
    resetDanmakuClock()
    if (keepMenuOpen) return
    setShowSpeedMenu(false)
    clearTimeout(seekHintTimer.current)
    setSeekHint({ text: rate === 1 ? '正常速度' : `${rate}x 倍速`, visible: true })
    seekHintTimer.current = window.setTimeout(() => setSeekHint(prev => ({ ...prev, visible: false })), 800)
  }, [])

  const toggleFullscreen = () => {
    if (document.fullscreenElement) document.exitFullscreen()
    else containerRef.current?.requestFullscreen()
  }

  const switchQuality = (index: number) => {
    if (hlsRef.current) {
      hlsRef.current.currentLevel = index
      setCurrentQuality(index)
    }
    setShowQuality(false)
  }

  const switchAudioTrack = (id: number) => {
    if (hlsRef.current) {
      hlsRef.current.audioTrack = id
      setCurrentAudioTrack(id)
    }
    setShowAudioMenu(false)
  }

  useEffect(() => {
    if (!spriteVttUrl) {
      setSpriteVttCues([])
      return
    }
    const token = useAuthStore.getState().token
    const url = token
      ? `${spriteVttUrl}${spriteVttUrl.includes('?') ? '&' : '?'}token=${encodeURIComponent(token)}`
      : spriteVttUrl
    fetch(url)
      .then(response => response.text())
      .then((text) => {
        const cues: Array<{ start: number; end: number; x: number; y: number; w: number; h: number }> = []
        for (const block of text.split(/\n\n+/)) {
          const lines = block.trim().split('\n')
          const timeLine = lines.find(line => line.includes('-->'))
          const coordLine = lines.find(line => line.includes('#xywh='))
          if (!timeLine || !coordLine) continue
          const [startStr, endStr] = timeLine.split('-->').map(value => value.trim())
          const parseVTTTime = (value: string) => {
            const parts = value.split(':').map(Number)
            return parts[0] * 3600 + parts[1] * 60 + parts[2]
          }
          const match = coordLine.match(/#xywh=(\d+),(\d+),(\d+),(\d+)/)
          if (!match) continue
          cues.push({
            start: parseVTTTime(startStr),
            end: parseVTTTime(endStr),
            x: parseInt(match[1]),
            y: parseInt(match[2]),
            w: parseInt(match[3]),
            h: parseInt(match[4]),
          })
        }
        setSpriteVttCues(cues)
      })
      .catch(() => setSpriteVttCues([]))
  }, [spriteVttUrl])

  const formatTime = (seconds: number) => {
    if (isNaN(seconds)) return '0:00'
    const hours = Math.floor(seconds / 3600)
    const minutes = Math.floor((seconds % 3600) / 60)
    const secs = Math.floor(seconds % 60)
    if (hours > 0) return `${hours}:${minutes.toString().padStart(2, '0')}:${secs.toString().padStart(2, '0')}`
    return `${minutes}:${secs.toString().padStart(2, '0')}`
  }

  useEffect(() => {
    const handleKeydown = (event: KeyboardEvent) => {
      if (shouldIgnorePlaybackShortcut(event)) return
      if ((event.ctrlKey || event.metaKey) && event.key === 'f') {
        event.preventDefault()
        setShowContentSearch(prev => !prev)
        return
      }
      if (event.altKey || event.ctrlKey || event.metaKey) return
      const action = playerAction(event, prefs.bindings)
      if (action) {
        event.preventDefault()
        const video = videoRef.current
        if (!video) return
        switch (action) {
          case 'play': togglePlay(); break
          case 'rewind': void seek(-prefs.seekStep); break
          case 'forward': void seek(prefs.seekStep); break
          case 'louder': video.volume = Math.min(1, video.volume + 0.1); break
          case 'quieter': video.volume = Math.max(0, video.volume - 0.1); break
          case 'fullscreen': toggleFullscreen(); break
          case 'mute': video.muted = !video.muted; break
        }
        return
      }
      const speed = playbackSpeedForKey(playbackRate, event)
      if (speed !== undefined && speed !== playbackRate) {
        event.preventDefault()
        changeSpeed(speed, showSpeedMenu)
        return
      }
      switch (event.key) {
        case 'Escape':
          if (showSpeedMenu) setShowSpeedMenu(false)
          else if (showContentSearch) setShowContentSearch(false)
          else if (showSubtitleSearch) setShowSubtitleSearch(false)
          else if (onBack) onBack()
          break
        case 'n':
        case 'N':
          if (onNext) {
            event.preventDefault()
            setNextCountdown(null)
            onNext()
          }
          break
      }
    }
    window.addEventListener('keydown', handleKeydown)
    return () => window.removeEventListener('keydown', handleKeydown)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [playbackRate, onNext, showContentSearch, showSubtitleSearch, showSpeedMenu, prefs, mediaId, mode, displayDuration, onBack])

  const handleTouchStart = useCallback((event: React.TouchEvent) => {
    const touch = event.touches[0]
    const rect = containerRef.current?.getBoundingClientRect()
    if (!rect) return
    gestureRef.current = {
      startX: touch.clientX,
      startY: touch.clientY,
      startTime: currentTime,
      startVolume: volume,
      direction: 'none',
      side: touch.clientX < rect.width / 2 ? 'left' : 'right',
    }
  }, [currentTime, volume])

  const handleTouchMove = useCallback((event: React.TouchEvent) => {
    const gesture = gestureRef.current
    if (!gesture) return
    const touch = event.touches[0]
    const deltaX = touch.clientX - gesture.startX
    const deltaY = touch.clientY - gesture.startY
    const rect = containerRef.current?.getBoundingClientRect()
    if (!rect) return

    if (gesture.direction === 'none') {
      if (Math.abs(deltaX) > 10 || Math.abs(deltaY) > 10) gesture.direction = Math.abs(deltaX) > Math.abs(deltaY) ? 'horizontal' : 'vertical'
      else return
    }

    if (gesture.direction === 'horizontal') {
      const effectiveDuration = (knownDuration && knownDuration > 0 && knownDuration > duration) ? knownDuration : duration
      const seekDelta = (deltaX / rect.width) * effectiveDuration * 0.3
      const newTime = Math.max(0, Math.min(effectiveDuration, gesture.startTime + seekDelta))
      const diff = newTime - gesture.startTime
      setGestureOverlay({
        type: 'seek',
        value: `${diff >= 0 ? '+' : '-'}${formatTime(Math.abs(diff))} / ${formatTime(newTime)}`,
      })
    } else if (gesture.side === 'right') {
      const nextVolume = Math.max(0, Math.min(1, gesture.startVolume - deltaY / rect.height))
      setVolume(nextVolume)
      setGestureOverlay({ type: 'volume', value: `${Math.round(nextVolume * 100)}%` })
    } else {
      const brightness = Math.max(0.3, Math.min(1.5, 1 - deltaY / rect.height))
      if (videoRef.current) videoRef.current.style.filter = `brightness(${brightness})`
      setGestureOverlay({ type: 'brightness', value: `${Math.round(brightness * 100)}%` })
    }
  }, [duration, knownDuration, setVolume])

  const handleTouchEnd = useCallback(() => {
    const gesture = gestureRef.current
    if (!gesture) return
    if (gesture.direction === 'horizontal') {
      const video = videoRef.current
      const rect = containerRef.current?.getBoundingClientRect()
      if (video && rect) {
        // Preserve existing behavior: gesture overlay previews the seek delta.
      }
    }
    gestureRef.current = null
    clearTimeout(gestureOverlayTimer.current)
    gestureOverlayTimer.current = window.setTimeout(() => setGestureOverlay(null), 500)
  }, [])

  const closeAllMenus = () => {
    setShowQuality(false)
    setShowSubtitleMenu(false)
    setShowCastPanel(false)
    setShowSpeedMenu(false)
    setShowTranslateMenu(false)
    setShowContentSearch(false)
    setShowAudioMenu(false)
    setShowDanmakuMenu(false)
  }

  const openExclusive = (menu: 'speed' | 'subtitle' | 'cast' | 'audio' | 'quality' | 'danmaku') => {
    setShowSpeedMenu(menu === 'speed' ? !showSpeedMenu : false)
    setShowSubtitleMenu(menu === 'subtitle' ? !showSubtitleMenu : false)
    setShowCastPanel(menu === 'cast' ? !showCastPanel : false)
    setShowAudioMenu(menu === 'audio' ? !showAudioMenu : false)
    setShowQuality(menu === 'quality' ? !showQuality : false)
    setShowDanmakuMenu(menu === 'danmaku' ? !showDanmakuMenu : false)
    if (menu !== 'subtitle') setShowTranslateMenu(false)
    setShowContentSearch(false)
  }

  const menuItemClass = (active = false, disabled = false) => clsx(
    PLAYER_MENU_ITEM,
    active && PLAYER_MENU_ACTIVE,
    disabled && 'cursor-not-allowed opacity-40 hover:bg-transparent hover:text-[var(--nv-player-text-secondary)]',
  )


  const menuOpen = showQuality || showSubtitleMenu || showCastPanel || showSpeedMenu || showContentSearch || showAudioMenu || showDanmakuMenu
  const controlsVisible = showControls || menuOpen || !isPlaying

  const playerCaptionVars = useMemo(
    () =>
      ({
        '--nv-subtitle-color':
          subtitleAppearance.textColor === 'auto' ? '#ffffff' : subtitleAppearance.textColor,
        '--nv-subtitle-bg': hexToRgba(subtitleAppearance.bgColor, subtitleAppearance.bgOpacity),
        '--nv-subtitle-pad-x': subtitleAppearance.bgOpacity > 0.01 ? '12px' : '0px',
        '--nv-subtitle-pad-y': subtitleAppearance.bgOpacity > 0.01 ? '4px' : '0px',
      }) as React.CSSProperties,
    [subtitleAppearance],
  )

  return (
    <div
      ref={containerRef}
      style={playerCaptionVars}
      className="nv-player-web group/player relative h-full w-full bg-[var(--nv-player-canvas)]"
      onMouseMove={resetControlsTimer}
      onMouseLeave={() => { if (isPlaying) setShowControls(false) }}
    >
      <video
        ref={videoRef}
        className="h-full w-full cursor-pointer"
        onClick={togglePlay}
        onDoubleClick={toggleFullscreen}
        onTouchStart={(event) => {
          resetControlsTimer()
          handleTouchStart(event)
        }}
        onTouchMove={handleTouchMove}
        onTouchEnd={handleTouchEnd}
        onTouchCancel={handleTouchEnd}
        onLoadStart={startBufferingFeedback}
        onWaiting={startBufferingFeedback}
        onCanPlay={stopBufferingFeedback}
        onPlaying={() => { setStarted(true); stopBufferingFeedback() }}
        onPause={stopBufferingFeedback}
        onError={stopBufferingFeedback}
        playsInline
        crossOrigin="anonymous"
      />

      <ShortcutHint playing={isPlaying} />
      {activeSubtitleCues.length > 0 && (
        <div
          className={clsx(
            'player-subtitle-overlay pointer-events-none absolute inset-x-4 z-20 flex flex-col items-center gap-1 text-center transition-[bottom] duration-200',
            controlsVisible ? 'is-controls-visible' : undefined,
          )}
          aria-live="off"
          data-testid="player-subtitle-overlay"
        >
          {activeSubtitleCues.map(cue => (
            <span key={`${cue.startTime}-${cue.endTime}`} className="max-w-[min(92%,1200px)] whitespace-pre-line">
              {cue.text}
            </span>
          ))}
        </div>
      )}

      {activeDanmaku.length > 0 && (() => {
        const mounted = danmakuMountedDelayRef.current
        const activeIds = new Set(activeDanmaku.map((e) => e.item.id))
        if (mounted.size > activeIds.size + 40) {
          for (const key of mounted.keys()) {
            if (!activeIds.has(key)) mounted.delete(key)
          }
        }
        const safeRate = Math.max(0.25, playbackRate || 1)
        const hasBg = danmakuAppearance.bgOpacity > 0.01
        const stageStyle = {
          top: `${danmakuStage.frameTop}px`,
          height: `${danmakuOverlayHeightPx}px`,
          opacity: danmakuLayout.opacity,
          '--nv-dm-stage-w': `${danmakuStage.width}px`,
        } as CSSProperties

        return (
          <div
            className="pointer-events-none absolute left-0 right-0 z-10 overflow-hidden"
            style={stageStyle}
            data-testid="player-danmaku-overlay"
          >
            {activeDanmaku.map((entry) => {
              const { item, lane, mode: dmMode, elapsed, duration: dmDuration } = entry
              if (!mounted.has(item.id)) {
                mounted.set(item.id, elapsed)
              }
              const initialElapsed = mounted.get(item.id) ?? elapsed
              const animDuration = dmDuration / safeRate
              const animDelay = -(initialElapsed / safeRate)
              const resolvedTextColor =
                danmakuAppearance.textColor === 'auto'
                  ? item.color || '#ffffff'
                  : danmakuAppearance.textColor

              if (dmMode === 'top' || dmMode === 'bottom') {
                return (
                  <div
                    key={`${danmakuSyncEpoch}:${item.id}`}
                    className={clsx(
                      'danmaku-fixed absolute whitespace-nowrap font-semibold',
                      hasBg ? 'rounded-md px-2.5 py-0.5' : 'danmaku-stroke',
                    )}
                    style={{
                      ...(dmMode === 'top'
                        ? { top: `${lane * danmakuLanePx}px` }
                        : { bottom: `${lane * danmakuLanePx}px` }),
                      fontSize: `${danmakuFontPx}px`,
                      color: resolvedTextColor,
                      background: hasBg ? hexToRgba(danmakuAppearance.bgColor, danmakuAppearance.bgOpacity) : 'transparent',
                      animationDuration: `${animDuration.toFixed(2)}s`,
                      animationDelay: `${animDelay.toFixed(2)}s`,
                      animationPlayState: isPlaying ? 'running' : 'paused',
                    }}
                  >
                    {item.content}
                  </div>
                )
              }

              return (
                <div
                  key={`${danmakuSyncEpoch}:${item.id}`}
                  className={clsx(
                    'danmaku-item absolute left-full whitespace-nowrap font-semibold',
                    hasBg ? 'rounded-md px-2.5 py-0.5' : 'danmaku-stroke',
                  )}
                  style={{
                    top: `${lane * danmakuLanePx}px`,
                    fontSize: `${danmakuFontPx}px`,
                    color: resolvedTextColor,
                    background: hasBg ? hexToRgba(danmakuAppearance.bgColor, danmakuAppearance.bgOpacity) : 'transparent',
                    animationDuration: `${animDuration.toFixed(2)}s`,
                    animationDelay: `${animDelay.toFixed(2)}s`,
                    animationPlayState: isPlaying ? 'running' : 'paused',
                  }}
                >
                  {item.content}
                </div>
              )
            })}
          </div>
        )
      })()}

      {loadError && (
        <div className="absolute inset-0 z-40 flex items-center justify-center bg-[color-mix(in_srgb,var(--nv-player-canvas)_90%,transparent)] p-4 backdrop-blur-sm">
          <PlaybackFailure detail={loadError.detail} kind={loadError.kind} directOnly={mode === 'direct'} onRetry={onRetry} onBack={onBack} />
        </div>
      )}

      {buffering && !loadError && (
        <div className="nv-player-buffer absolute z-20 flex items-center gap-2 rounded-[var(--nv-player-radius-panel)] border border-[var(--nv-player-border)] bg-[var(--nv-player-surface)] px-4 py-2 text-sm text-[var(--nv-player-text-primary)]" role="status">
          <Loader2 size={18} className="animate-spin text-[var(--nv-player-accent)]" aria-hidden="true" />
          <span>正在缓冲…</span>
        </div>
      )}

      {gestureOverlay && (
        <div className="pointer-events-none absolute inset-0 z-30 flex items-center justify-center">
          <div className="rounded-[var(--nv-player-radius-panel)] border border-[var(--nv-player-border)] bg-[var(--nv-player-surface)] px-8 py-4 text-center shadow-[var(--nv-player-shadow)] backdrop-blur-xl">
            <p className="mb-1 text-xs text-[var(--nv-player-text-tertiary)]">
              {gestureOverlay.type === 'seek' ? '⏩ 进度' : gestureOverlay.type === 'volume' ? '🔊 音量' : '☀️ 亮度'}
            </p>
            <p className="font-mono text-xl font-bold tabular-nums text-[var(--nv-player-text-primary)]">{gestureOverlay.value}</p>
          </div>
        </div>
      )}

      {nextCountdown !== null && onNext && (
        <div className="absolute inset-0 z-30 flex items-center justify-center bg-[color-mix(in_srgb,var(--nv-player-canvas)_64%,transparent)] p-4 backdrop-blur-sm">
          <div className="flex w-full max-w-sm flex-col items-center gap-5 rounded-[var(--nv-player-radius-panel)] border border-[var(--nv-player-border)] bg-[var(--nv-player-surface)] p-8 text-center shadow-[var(--nv-player-shadow)]">
            <div className="relative flex h-20 w-20 items-center justify-center">
              <svg className="absolute inset-0 -rotate-90" viewBox="0 0 80 80" aria-hidden="true">
                <circle cx="40" cy="40" r="36" fill="none" stroke="var(--nv-player-border)" strokeWidth="3" />
                <circle
                  cx="40"
                  cy="40"
                  r="36"
                  fill="none"
                  stroke="var(--nv-player-accent)"
                  strokeWidth="3"
                  strokeDasharray={`${2 * Math.PI * 36}`}
                  strokeDashoffset={`${2 * Math.PI * 36 * (1 - nextCountdown / 5)}`}
                  strokeLinecap="round"
                  className="transition-all duration-1000 ease-linear"
                />
              </svg>
              <span className="font-mono text-3xl font-bold tabular-nums text-[var(--nv-player-text-primary)]">{nextCountdown}</span>
            </div>
            <div>
              <p className="text-sm text-[var(--nv-player-text-tertiary)]">即将播放下一集</p>
              {nextTitle && <p className="mt-1 font-display text-base font-medium tracking-tight text-[var(--nv-player-text-primary)]">{nextTitle}</p>}
            </div>
            <div className="flex items-center gap-3">
              <button type="button" onClick={() => setNextCountdown(null)} className="rounded-[var(--nv-player-radius-control)] border border-[var(--nv-player-border)] bg-[var(--nv-player-surface-soft)] px-5 py-2.5 text-sm font-medium text-[var(--nv-player-text-secondary)] transition-colors hover:bg-[var(--nv-player-surface-hover)] hover:text-[var(--nv-player-text-primary)]">
                取消
              </button>
              <button type="button" onClick={() => { setNextCountdown(null); onNext() }} className="rounded-[var(--nv-player-radius-control)] border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent)] px-5 py-2.5 text-sm font-bold text-[var(--nv-text-on-brand)] transition-[background-color,transform] hover:bg-[var(--nv-action-primary-hover)] active:scale-[0.98]">
                立即播放
              </button>
            </div>
          </div>
        </div>
      )}

      <div className={clsx(
        'pointer-events-none absolute left-1/2 top-1/2 z-20 -translate-x-1/2 -translate-y-1/2 transition-[opacity,transform] duration-200',
        seekHint.visible && !showSpeedMenu ? 'scale-100 opacity-100' : 'scale-[0.96] opacity-0',
      )}>
        <div className="rounded-[var(--nv-player-radius-panel)] border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-surface)] px-6 py-3 font-mono text-2xl font-bold tabular-nums text-[var(--nv-player-text-primary)] shadow-[var(--nv-player-shadow)] backdrop-blur-xl">
          {seekHint.text}
        </div>
      </div>

      {!showSpeedMenu && !isPlaying && !buffering && !loadError && nextCountdown === null && (
        <button
          type="button"
          className="absolute left-1/2 top-1/2 z-10 flex h-20 w-20 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-text-primary)] shadow-[var(--nv-player-shadow)] backdrop-blur-xl transition-[background-color,border-color,transform] hover:bg-[var(--nv-player-accent-soft-hover)] active:scale-[0.98]"
          onClick={togglePlay}
          aria-label="播放"
        >
          <Play size={40} className="ml-1" fill="currentColor" aria-hidden="true" />
        </button>
      )}

      <div className={clsx('player-controls', controlsVisible ? 'opacity-100' : 'pointer-events-none opacity-0')}>
        {title && (
          <div className="nv-player-top-chrome absolute z-20 flex items-center">
            {onBack && (
              <button type="button" onClick={onBack} className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full border border-[var(--nv-player-border)] bg-[var(--nv-player-surface-soft)] text-[var(--nv-player-text-primary)] shadow-[var(--nv-shadow-card)] backdrop-blur-md transition-[background-color,border-color,transform] hover:border-[var(--nv-player-border-hover)] hover:bg-[var(--nv-player-surface-hover)] active:scale-[0.98]" aria-label="返回">
                <SkipBack size={18} aria-hidden="true" />
              </button>
            )}
            <h2 className="min-w-0 truncate font-display text-base font-medium tracking-tight text-[var(--nv-player-text-primary)] drop-shadow-lg">{title}</h2>
            {(modeLabel || playbackRate !== 1) && (
              <div className="nv-player-mode flex shrink-0 items-center gap-1">
                {modeLabel && <span data-testid="player-status-pill"><Tag tone="brand" className="text-xs">{modeLabel}</Tag></span>}
                {playbackRate !== 1 && <Tag tone="quality" className="text-[10px]">{playbackRate}x</Tag>}
              </div>
            )}
          </div>
        )}

        <div
          className="progress-bar group/progress"
          onClick={handleProgressClick}
          onKeyDown={handleProgressKeyDown}
          onMouseMove={handleProgressHover}
          onMouseLeave={() => { setHoverProgress(null); setHoverSprite(null) }}
          role="slider"
          tabIndex={displayDuration > 0 ? 0 : -1}
          aria-label="播放进度"
          aria-valuemin={0}
          aria-valuemax={Math.max(displayDuration, 0)}
          aria-valuenow={Math.min(Math.max(currentTime, 0), Math.max(displayDuration, 0))}
          aria-valuetext={`${formatTime(currentTime)} / ${formatTime(displayDuration)}`}
        >
          {hoverProgress !== null && (
            <div className="pointer-events-none absolute flex -translate-x-1/2 flex-col items-center gap-1" style={{ left: `${hoverProgress}%`, bottom: '100%', marginBottom: 8 }}>
              {hoverSprite && spriteVttUrl && (
                <div
                  className="overflow-hidden rounded-[var(--nv-player-radius-control)] border border-[var(--nv-player-border)] shadow-[var(--nv-player-shadow)]"
                  style={{
                    width: hoverSprite.w,
                    height: hoverSprite.h,
                    backgroundImage: `url(${spriteVttUrl.replace('sprite.vtt', 'sprite.jpg')}${spriteVttUrl.includes('?') ? '&' : '?'}token=${useAuthStore.getState().token || ''})`,
                    backgroundPosition: `-${hoverSprite.x}px -${hoverSprite.y}px`,
                    backgroundSize: 'auto',
                    backgroundRepeat: 'no-repeat',
                  }}
                />
              )}
              <div className="rounded-[var(--nv-radius-sm)] border border-[var(--nv-player-border)] bg-[var(--nv-player-surface)] px-2 py-1 font-mono text-xs tabular-nums text-[var(--nv-player-text-primary)] shadow-[var(--nv-shadow-card)] backdrop-blur-md">
                {hoverTime}
              </div>
            </div>
          )}
          {knownDuration && knownDuration > 0 && duration > 0 && duration < knownDuration && (
            <div className="absolute left-0 top-0 h-full rounded-full bg-[var(--nv-player-accent)] opacity-30" style={{ width: `${(duration / knownDuration) * 100}%` }} />
          )}
          <div className="progress-bar-fill" style={{ width: `${progress}%` }} />
          <div className="progress-bar-thumb" style={{ left: `${progress}%` }} />
        </div>

        <div className="nv-player-dock relative flex items-center text-[var(--nv-player-text-primary)]">
          <button type="button" onClick={togglePlay} className={PLAYER_CONTROL_CLASS} aria-label={isPlaying ? '暂停' : '播放'}>{isPlaying ? <Pause size={22} aria-hidden="true" /> : <Play size={22} aria-hidden="true" />}</button>
          <button type="button" onClick={() => seek(-prefs.seekStep)} className={PLAYER_CONTROL_CLASS} aria-label={`后退 ${prefs.seekStep} 秒`}><SkipBack size={18} aria-hidden="true" /></button>
          <button type="button" onClick={() => seek(prefs.seekStep)} className={PLAYER_CONTROL_CLASS} aria-label={`前进 ${prefs.seekStep} 秒`}><SkipForward size={18} aria-hidden="true" /></button>

          {onNext && (
            <button type="button" onClick={() => { setNextCountdown(null); onNext() }} className={clsx(PLAYER_CONTROL_CLASS, 'gap-1 px-2')} title={nextTitle ? `下一集: ${nextTitle}` : '下一集'} aria-label="下一集">
              <ChevronRight size={18} aria-hidden="true" />
              <span className="hidden text-xs sm:inline">下一集</span>
            </button>
          )}

          <div className="group/vol flex items-center">
            <button type="button" onClick={() => { if (videoRef.current) videoRef.current.muted = !videoRef.current.muted }} className={PLAYER_CONTROL_CLASS} aria-label={isMuted ? '取消静音' : '静音'}>
              {isMuted || volume === 0 ? <VolumeX size={18} aria-hidden="true" /> : <Volume2 size={18} aria-hidden="true" />}
            </button>
            <input
              type="range"
              min="0"
              max="1"
              step="0.05"
              value={isMuted ? 0 : volume}
              onChange={handleVolumeChange}
              className="player-volume-slider w-20 cursor-pointer appearance-none"
              style={{ background: `linear-gradient(to right, var(--nv-player-accent) ${(isMuted ? 0 : volume) * 100}%, color-mix(in srgb, var(--nv-player-text-primary) 15%, transparent) ${(isMuted ? 0 : volume) * 100}%)` }}
              aria-label="音量"
            />
          </div>

          <span className="nv-player-time ml-2 whitespace-nowrap font-mono text-xs tabular-nums text-[var(--nv-player-text-tertiary)]">
            {formatTime(currentTime)} <span className="mx-1 text-[var(--nv-player-text-faint)]">/</span> {formatTime(displayDuration)}
          </span>

          <div className="nv-player-dock-spacer flex-1" />

          <div className="relative">
            <button ref={speedTriggerRef} type="button" onClick={() => openExclusive('speed')}
              onKeyDown={(event) => {
                if (event.nativeEvent.isComposing || event.altKey || event.ctrlKey || event.metaKey) return
                if (event.key === 'Escape' && showSpeedMenu) {
                  event.preventDefault()
                  event.stopPropagation()
                  setShowSpeedMenu(false)
                  return
                }
                const speed = playbackSpeedForKey(playbackRate, event)
                if (speed !== undefined && speed !== playbackRate) {
                  event.preventDefault()
                  event.stopPropagation()
                  changeSpeed(speed, showSpeedMenu)
                }
              }}
              className={clsx(PLAYER_CONTROL_CLASS, 'px-2 text-xs font-semibold tabular-nums', playbackRate !== 1 && 'border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]')}
              title="播放速度" aria-label="播放速度" aria-expanded={showSpeedMenu} aria-controls={showSpeedMenu ? 'nv-playback-speed' : undefined}>
              {playbackRate !== 1 ? `${playbackRate}×` : <Gauge size={18} aria-hidden="true" />}
            </button>
            {showSpeedMenu && (
              <PlaybackSpeedPanel
                id="nv-playback-speed" rate={playbackRate}
                onSelect={(speed) => { changeSpeed(speed); speedTriggerRef.current?.focus({ preventScroll: true }) }}
                onStep={(speed) => changeSpeed(speed, true)}
                onClose={() => { setShowSpeedMenu(false); speedTriggerRef.current?.focus({ preventScroll: true }) }}
              />
            )}
          </div>

          <div className="relative">
            <button
              type="button"
              onClick={() => openExclusive('danmaku')}
              className={clsx(
                PLAYER_CONTROL_CLASS,
                'gap-1 px-2',
                danmakuEnabled && danmakuItems.length > 0 && 'border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]',
              )}
              title={danmakuEnabled ? `弹幕总数（${sortedDanmakuItems.length} 条）` : '评论弹幕已关闭'}
              aria-expanded={showDanmakuMenu}
            >
              <MessageCircle size={17} aria-hidden="true" />
              {sortedDanmakuItems.length > 0 && (
                <span className="text-[11px] font-semibold tabular-nums">{sortedDanmakuItems.length}</span>
              )}
            </button>
            {showDanmakuMenu && (
              <div
                className={clsx(PLAYER_MENU_CLASS, 'w-[min(368px,calc(100vw-24px))] space-y-2.5 p-3')}
                role="menu"
                onClick={(e) => e.stopPropagation()}
                onWheel={(e) => e.stopPropagation()}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <span className="text-xs font-semibold text-[var(--nv-player-text-primary)]">
                      全部弹幕（{danmakuQuery.trim() ? `${filteredDanmakuItems.length} / ${sortedDanmakuItems.length}` : sortedDanmakuItems.length} 条）
                    </span>
                  </div>
                  <div className="flex items-center gap-1.5">
                    {sortedDanmakuItems.length > 0 && (
                      <button
                        type="button"
                        onClick={scrollDanmakuToCurrent}
                        className="rounded-full border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] px-2 py-0.5 text-[11px] text-[var(--nv-player-text-secondary)] transition-colors hover:border-[var(--nv-player-accent-border)] hover:text-[var(--nv-player-text-primary)]"
                        title={`定位到当前进度 ${formatTime(currentTime)}`}
                      >
                        定位 {formatTime(currentTime)}
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => setShowDanmakuStyle((v) => !v)}
                      className={clsx(
                        'inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] transition-colors',
                        showDanmakuStyle
                          ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                          : 'border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] text-[var(--nv-player-text-secondary)] hover:text-[var(--nv-player-text-primary)]',
                      )}
                      aria-expanded={showDanmakuStyle}
                      title="自定义弹幕颜色与背景"
                    >
                      <Palette size={11} aria-hidden="true" />
                      样式
                    </button>
                    <button
                      type="button"
                      onClick={() => setDanmakuEnabled((v) => !v)}
                      className={clsx(
                        'rounded-full px-2.5 py-0.5 text-[11px] font-semibold transition-colors',
                        danmakuEnabled
                          ? 'bg-[var(--nv-player-accent)] text-white'
                          : 'bg-[var(--nv-player-control-bg)] text-[var(--nv-player-text-muted)]',
                      )}
                    >
                      {danmakuEnabled ? '已开启' : '已关闭'}
                    </button>
                  </div>
                </div>

                <DanmakuSourceControls
                  mediaId={mediaId}
                  defaultKeyword={title}
                  binding={danmakuBinding}
                  offsetSeconds={danmakuOffset}
                  hasDanmaku={sortedDanmakuItems.length > 0}
                  onApplied={(res) => {
                    applyDanmakuResponse(res)
                    if ((res.data || []).length > 0) setDanmakuEnabled(true)
                  }}
                  onOffsetChange={handleDanmakuOffsetChange}
                />

                {showDanmakuStyle && (
                  <div className="space-y-2">
                    <CaptionStyleEditor
                      value={danmakuAppearance}
                      defaultValue={DEFAULT_DANMAKU_APPEARANCE}
                      allowAutoText
                      previewText="弹幕样式预览 · 效果实时生效"
                      onChange={updateDanmakuAppearance}
                    />
                    <div className="space-y-1.5 rounded-lg border border-[var(--nv-player-border-subtle)] bg-[var(--nv-player-surface-soft)] p-2 text-[11px]">
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[var(--nv-player-text-faint)]">显示区域</span>
                        <div className="flex items-center gap-1">
                          {[
                            { label: '1/3屏', value: 0.35 },
                            { label: '半屏', value: 0.55 },
                            { label: '3/4屏', value: 0.78 },
                            { label: '全屏', value: 0.95 },
                          ].map((opt) => (
                            <button
                              key={opt.label}
                              type="button"
                              onClick={() => updateDanmakuLayout({ ...danmakuLayout, areaRatio: opt.value })}
                              className={clsx(
                                'rounded border px-1.5 py-0.5 text-[10px]',
                                Math.abs(danmakuLayout.areaRatio - opt.value) < 0.05
                                  ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                                  : 'border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] text-[var(--nv-player-text-secondary)]',
                              )}
                            >
                              {opt.label}
                            </button>
                          ))}
                        </div>
                      </div>
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[var(--nv-player-text-faint)]">同屏上限</span>
                        <div className="flex items-center gap-1">
                          {[15, 30, 45, 65].map((cap) => (
                            <button
                              key={cap}
                              type="button"
                              onClick={() => updateDanmakuLayout({ ...danmakuLayout, maxVisible: cap })}
                              className={clsx(
                                'rounded border px-1.5 py-0.5 text-[10px] tabular-nums',
                                danmakuLayout.maxVisible === cap
                                  ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                                  : 'border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] text-[var(--nv-player-text-secondary)]',
                              )}
                            >
                              {cap}
                            </button>
                          ))}
                          <button
                            type="button"
                            onClick={() => updateDanmakuLayout(DEFAULT_DANMAKU_LAYOUT)}
                            className="rounded border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] px-1.5 py-0.5 text-[10px] text-[var(--nv-player-text-faint)] hover:text-[var(--nv-player-text-primary)]"
                          >
                            重置
                          </button>
                        </div>
                      </div>
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[var(--nv-player-text-faint)]">字号 / 速度</span>
                        <div className="flex items-center gap-1">
                          {[
                            { label: '小', value: 0.85 },
                            { label: '标准', value: 1 },
                            { label: '大', value: 1.2 },
                          ].map((opt) => (
                            <button
                              key={opt.label}
                              type="button"
                              onClick={() => updateDanmakuLayout({ ...danmakuLayout, fontScale: opt.value })}
                              className={clsx(
                                'rounded border px-1.5 py-0.5 text-[10px]',
                                Math.abs(danmakuLayout.fontScale - opt.value) < 0.06
                                  ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                                  : 'border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] text-[var(--nv-player-text-secondary)]',
                              )}
                            >
                              {opt.label}
                            </button>
                          ))}
                          <span className="mx-0.5 text-[var(--nv-player-border)]">|</span>
                          {[
                            { label: '慢', value: 0.8 },
                            { label: '中', value: 1 },
                            { label: '快', value: 1.25 },
                          ].map((opt) => (
                            <button
                              key={opt.label}
                              type="button"
                              onClick={() => updateDanmakuLayout({ ...danmakuLayout, speedScale: opt.value })}
                              className={clsx(
                                'rounded border px-1.5 py-0.5 text-[10px]',
                                Math.abs(danmakuLayout.speedScale - opt.value) < 0.08
                                  ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                                  : 'border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] text-[var(--nv-player-text-secondary)]',
                              )}
                            >
                              {opt.label}
                            </button>
                          ))}
                        </div>
                      </div>
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[var(--nv-player-text-faint)]">透明度</span>
                        <div className="flex items-center gap-1">
                          {[0.4, 0.65, 0.85, 1].map((op) => (
                            <button
                              key={op}
                              type="button"
                              onClick={() => updateDanmakuLayout({ ...danmakuLayout, opacity: op })}
                              className={clsx(
                                'rounded border px-1.5 py-0.5 text-[10px] tabular-nums',
                                Math.abs(danmakuLayout.opacity - op) < 0.08
                                  ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                                  : 'border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] text-[var(--nv-player-text-secondary)]',
                              )}
                            >
                              {Math.round(op * 100)}%
                            </button>
                          ))}
                        </div>
                      </div>
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[var(--nv-player-text-faint)]">展示来源</span>
                        <div className="flex items-center gap-1">
                          {([
                            { id: 'external', label: '外部弹幕' },
                            { id: 'review', label: '短评/影评' },
                            { id: 'local', label: '站内实时' },
                          ] as Array<{ id: DanmakuSourceGroup; label: string }>).map((grp) => {
                            const active = !danmakuLayout.disabledGroups.includes(grp.id)
                            return (
                              <button
                                key={grp.id}
                                type="button"
                                onClick={() => {
                                  const nextDisabled = active
                                    ? [...danmakuLayout.disabledGroups, grp.id]
                                    : danmakuLayout.disabledGroups.filter((g) => g !== grp.id)
                                  updateDanmakuLayout({ ...danmakuLayout, disabledGroups: nextDisabled })
                                }}
                                className={clsx(
                                  'rounded border px-1.5 py-0.5 text-[10px]',
                                  active
                                    ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                                    : 'border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] text-[var(--nv-player-text-faint)] line-through',
                                )}
                              >
                                {grp.label}
                              </button>
                            )
                          })}
                        </div>
                      </div>
                    </div>
                  </div>
                )}

                {sortedDanmakuItems.length > 0 && (
                  <div className="relative">
                    <Search size={13} className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-[var(--nv-player-text-faint)]" aria-hidden="true" />
                    <input
                      type="text"
                      value={danmakuQuery}
                      onChange={(e) => setDanmakuQuery(e.target.value)}
                      onKeyDown={(e) => e.stopPropagation()}
                      placeholder="搜索弹幕内容、作者或时间点..."
                      className="w-full rounded-lg border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] py-1.5 pl-8 pr-7 text-xs text-[var(--nv-player-text-primary)] placeholder:text-[var(--nv-player-text-faint)] focus:border-[var(--nv-player-accent)] focus:outline-none"
                    />
                    {danmakuQuery && (
                      <button
                        type="button"
                        onClick={() => setDanmakuQuery('')}
                        className="absolute right-2 top-1/2 -translate-y-1/2 text-xs text-[var(--nv-player-text-faint)] hover:text-[var(--nv-player-text-primary)]"
                        aria-label="清空弹幕搜索"
                      >
                        ×
                      </button>
                    )}
                  </div>
                )}

                <div
                  ref={danmakuListRef}
                  className="max-h-[min(230px,32vh)] space-y-1 overflow-y-auto pr-1"
                  data-testid="player-danmaku-list"
                >
                  {visibleDanmakuWindow.items.length === 0 ? (
                    <div className="rounded-lg border border-dashed border-[var(--nv-player-border)] px-3 py-5 text-center text-xs text-[var(--nv-player-text-faint)]">
                      {sortedDanmakuItems.length === 0
                        ? '暂无可播放弹幕，可点击上方“匹配 / 搜源 / 导入 XML”或在下方直接发送实时弹幕。'
                        : '未找到匹配的弹幕内容'}
                    </div>
                  ) : (
                    <>
                      {visibleDanmakuWindow.sliced && (
                        <div className="rounded bg-[var(--nv-player-surface-soft)] px-2 py-1 text-center text-[10px] text-[var(--nv-player-text-faint)]">
                          共 {filteredDanmakuItems.length} 条，当前展示进度附近 {visibleDanmakuWindow.items.length} 条（可搜索过滤全部）
                        </div>
                      )}
                      {visibleDanmakuWindow.items.map((item, idx) => {
                        const pos = Math.max(0, item.position || 0)
                        const isActive = currentTime >= pos && currentTime < pos + 10
                        return (
                          <button
                            key={item.id}
                            type="button"
                            data-danmaku-idx={idx}
                            onClick={async () => {
                              if (!await prepareChildViewing(mediaId)) return
                              const target = Math.max(0, pos - 0.5)
                              if (mode === 'remux' || mode === 'smart_remux') {
                                remuxSeek(target)
                              } else if (videoRef.current) {
                                videoRef.current.currentTime = target
                                if (videoRef.current.paused) void videoRef.current.play().catch(() => {})
                              }
                              setDanmakuEnabled(true)
                            }}
                            className={clsx(
                              'group flex w-full items-start gap-2 rounded-lg border px-2 py-1.5 text-left transition-colors',
                              isActive
                                ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)]'
                                : 'border-transparent hover:border-[var(--nv-player-border)] hover:bg-[var(--nv-player-surface-hover)]',
                            )}
                            title={`点击跳转到 ${formatTime(pos)}`}
                          >
                            <span
                              className={clsx(
                                'mt-0.5 shrink-0 rounded px-1.5 py-0.5 font-mono text-[11px] tabular-nums',
                                isActive
                                  ? 'bg-[var(--nv-player-accent)] text-white'
                                  : 'bg-[var(--nv-player-control-bg)] text-[var(--nv-player-text-secondary)] group-hover:text-[var(--nv-player-text-primary)]',
                              )}
                            >
                              {formatTime(pos)}
                            </span>
                            <div className="min-w-0 flex-1">
                              <div className="flex items-start gap-1.5">
                                <span
                                  className="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full"
                                  style={{ backgroundColor: item.color || '#ffffff' }}
                                  aria-hidden="true"
                                />
                                <p className="line-clamp-2 break-words text-xs leading-relaxed text-[var(--nv-player-text-primary)]">
                                  {item.content}
                                </p>
                              </div>
                              <div className="mt-0.5 flex flex-wrap items-center gap-1.5 pl-3 text-[10px] text-[var(--nv-player-text-faint)]">
                                <span>{danmakuSourceLabel(item.source)}</span>
                                {formatDanmakuAuthor(item.author) && (
                                  <span className="truncate max-w-[110px]">· {formatDanmakuAuthor(item.author)}</span>
                                )}
                                {item.rating > 0 && <span>· ★ {item.rating.toFixed(item.rating % 1 === 0 ? 0 : 1)}</span>}
                                {isActive && <span className="font-medium text-[var(--nv-player-accent)]">· 正在播放</span>}
                              </div>
                            </div>
                          </button>
                        )
                      })}
                    </>
                  )}
                </div>

                <div className="space-y-1.5 border-t border-[var(--nv-player-border-subtle)] pt-2">
                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() =>
                        setDanmakuDraftMode((prev) =>
                          prev === 'scroll' ? 'top' : prev === 'top' ? 'bottom' : 'scroll',
                        )
                      }
                      className="shrink-0 rounded-lg border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] px-2 py-1.5 text-[11px] text-[var(--nv-player-text-secondary)] hover:text-[var(--nv-player-text-primary)]"
                      title="切换发送弹幕位置（滚动 / 顶部 / 底部）"
                    >
                      {danmakuDraftMode === 'top' ? '顶' : danmakuDraftMode === 'bottom' ? '底' : '滚'}
                    </button>
                    <input
                      type="text"
                      value={danmakuDraft}
                      onChange={(e) => {
                        setDanmakuDraft(e.target.value)
                        if (danmakuError) setDanmakuError('')
                      }}
                      onKeyDown={(e) => {
                        e.stopPropagation()
                        if (e.key === 'Enter') {
                          e.preventDefault()
                          void handleSendDanmaku()
                        }
                      }}
                      placeholder={`在 ${formatTime(currentTime)} 发一条实时弹幕...`}
                      className="min-w-0 flex-1 rounded-lg border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] px-2.5 py-1.5 text-xs text-[var(--nv-player-text-primary)] placeholder:text-[var(--nv-player-text-faint)] focus:border-[var(--nv-player-accent)] focus:outline-none"
                    />
                    <button
                      type="button"
                      disabled={danmakuSending || !danmakuDraft.trim()}
                      onClick={() => void handleSendDanmaku()}
                      className="shrink-0 rounded-lg bg-[var(--nv-player-accent)] px-2.5 py-1.5 text-xs font-semibold text-white disabled:opacity-50"
                    >
                      发送
                    </button>
                  </div>
                  {danmakuError ? (
                    <p className="text-[11px] text-[var(--nv-player-danger)]">{danmakuError}</p>
                  ) : (
                    <p className="text-[10px] text-[var(--nv-player-text-faint)]">
                      点击任意弹幕可跳转到对应时间点 · 含磁力链接评论已自动忽略
                    </p>
                  )}
                </div>
              </div>
            )}
          </div>

          {!isStrm && (
            <div className="relative">
              <button type="button" onClick={() => openExclusive('subtitle')} className={clsx(PLAYER_CONTROL_CLASS, activeSubtitle && 'border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]')} title="字幕" aria-expanded={showSubtitleMenu}>
                <Subtitles size={18} aria-hidden="true" />
              </button>
              {showSubtitleMenu && (
                <div
                  className={clsx(
                    PLAYER_MENU_CLASS,
                    'max-h-[min(520px,calc(100vh-120px))] overflow-y-auto',
                    showSubtitleStyle ? 'w-[min(320px,calc(100vw-24px))]' : 'min-w-[270px]',
                  )}
                  role="menu"
                  onWheel={(e) => e.stopPropagation()}
                >
                  <button type="button" onClick={() => { loadSubtitle('off', ''); setShowSubtitleMenu(false) }} className={menuItemClass(!activeSubtitle)}>关闭字幕</button>

                  {embeddedSubs.length > 0 && (
                    <>
                      <div className={PLAYER_DIVIDER} />
                      <div className={PLAYER_MENU_LABEL}>内嵌字幕</div>
                      {embeddedSubs.map((sub) => (
                        <button
                          key={sub.index}
                          type="button"
                          onClick={() => {
                            if (sub.bitmap) return
                            loadSubtitle('embedded', String(sub.index))
                            setShowSubtitleMenu(false)
                          }}
                          disabled={sub.bitmap}
                          className={menuItemClass(activeSubtitle === `embedded:${sub.index}`, sub.bitmap)}
                        >
                          <span className="min-w-0 flex-1 truncate">{sub.title || sub.language || `轨道 ${sub.index}`}</span>
                          {sub.codec && <span className="text-xs text-[var(--nv-player-text-faint)]">[{sub.codec}]</span>}
                          {sub.bitmap && <span className="text-xs text-[var(--nv-player-danger)]">不可用</span>}
                          {!sub.bitmap && sub.default && <Tag tone="brand">默认</Tag>}
                        </button>
                      ))}
                    </>
                  )}

                  {externalSubs.length > 0 && (
                    <>
                      <div className={PLAYER_DIVIDER} />
                      <div className={PLAYER_MENU_LABEL}>外挂字幕</div>
                      {externalSubs.map((sub) => (
                        <button key={sub.path} type="button" onClick={() => { loadSubtitle('external', sub.path); setShowSubtitleMenu(false) }} className={menuItemClass(activeSubtitle === `external:${sub.path}`)}>
                          <span className="min-w-0 flex-1 truncate">{sub.language || sub.filename}</span>
                          <span className="text-xs text-[var(--nv-player-text-faint)]">[{sub.format}]</span>
                        </button>
                      ))}
                    </>
                  )}

                  {(aiSubtitleStatus?.status === 'completed' || aiGenerating || subtitlePreprocessStatus?.status === 'running' || subtitlePreprocessStatus?.status === 'pending') && (
                    <>
                      <div className={PLAYER_DIVIDER} />
                      <div className={PLAYER_MENU_LABEL}><Sparkles size={10} className="mr-1 inline" aria-hidden="true" />AI 字幕</div>
                      {aiSubtitleStatus?.status === 'completed' ? (
                        <button type="button" onClick={() => { loadSubtitle('ai', ''); setShowSubtitleMenu(false) }} className={menuItemClass(activeSubtitle === 'ai:')}>
                          <Sparkles size={12} aria-hidden="true" /><span className="flex-1">AI 生成字幕</span><span className="text-xs text-[var(--nv-player-success)]">✓ 已就绪</span>
                        </button>
                      ) : aiGenerating ? (
                        <div className="px-3 py-2.5 text-sm text-[var(--nv-player-text-tertiary)]">
                          <div className="flex items-center gap-2"><Loader2 size={14} className="animate-spin text-[var(--nv-player-accent)]" aria-hidden="true" /><span>{aiSubtitleStatus?.message || '正在生成...'}</span></div>
                          {aiSubtitleStatus?.progress != null && aiSubtitleStatus.progress > 0 && (
                            <div className="mt-2 h-1 overflow-hidden rounded-full bg-[var(--nv-player-surface-hover)]"><div className="h-full rounded-full bg-[var(--nv-player-accent)] transition-[width] duration-500" style={{ width: `${aiSubtitleStatus.progress}%` }} /></div>
                          )}
                        </div>
                      ) : (subtitlePreprocessStatus?.status === 'running' || subtitlePreprocessStatus?.status === 'pending') ? (
                        <div className="px-3 py-2.5 text-sm text-[var(--nv-player-text-tertiary)]">
                          <div className="flex items-center gap-2"><Loader2 size={14} className="animate-spin text-[var(--nv-player-warning)]" aria-hidden="true" /><span>{subtitlePreprocessStatus.status === 'pending' ? '字幕预处理排队中...' : (subtitlePreprocessStatus.message || '字幕预处理中...')}</span></div>
                          {subtitlePreprocessStatus.progress > 0 && (
                            <div className="mt-2 h-1 overflow-hidden rounded-full bg-[var(--nv-player-surface-hover)]"><div className="h-full rounded-full bg-[var(--nv-player-warning)] transition-[width] duration-500" style={{ width: `${subtitlePreprocessStatus.progress}%` }} /></div>
                          )}
                        </div>
                      ) : null}
                    </>
                  )}

                  {(translatedSubs.length > 0 || aiSubtitleStatus?.status === 'completed' || translating) && (
                    <>
                      <div className={PLAYER_DIVIDER} />
                      <div className={PLAYER_MENU_LABEL}><Languages size={10} className="mr-1 inline" aria-hidden="true" />字幕翻译</div>
                      {translatedSubs.map((sub) => {
                        const langNames: Record<string, string> = {
                          zh: '中文', en: '英文', ja: '日文', ko: '韩文', fr: '法文', de: '德文', es: '西班牙文', pt: '葡萄牙文', ru: '俄文', it: '意大利文', ar: '阿拉伯文', th: '泰文',
                        }
                        return (
                          <button key={sub.language} type="button" onClick={() => { loadSubtitle('translated', sub.language); setShowSubtitleMenu(false) }} className={menuItemClass(activeSubtitle === `translated:${sub.language}`)}>
                            <Languages size={12} aria-hidden="true" /><span className="flex-1">{langNames[sub.language] || sub.language}</span><span className="text-xs text-[var(--nv-player-success)]">✓</span>
                          </button>
                        )
                      })}

                      {translating && translateStatus && (
                        <div className="px-3 py-2.5 text-sm text-[var(--nv-player-text-tertiary)]">
                          <div className="flex items-center gap-2"><Loader2 size={14} className="animate-spin text-[var(--nv-player-accent)]" aria-hidden="true" /><span>{translateStatus.message || '正在翻译...'}</span></div>
                          {translateStatus.progress > 0 && (
                            <div className="mt-2 h-1 overflow-hidden rounded-full bg-[var(--nv-player-surface-hover)]"><div className="h-full rounded-full bg-[var(--nv-player-accent)] transition-[width] duration-500" style={{ width: `${translateStatus.progress}%` }} /></div>
                          )}
                        </div>
                      )}

                      {!translating && aiSubtitleStatus?.status === 'completed' && (
                        <div className="relative">
                          <button type="button" onClick={() => setShowTranslateMenu(!showTranslateMenu)} className={PLAYER_MENU_ITEM} aria-expanded={showTranslateMenu}><Languages size={12} aria-hidden="true" />翻译为其他语言...</button>
                          {showTranslateMenu && (
                            <div className="mx-2 mb-1 rounded-[var(--nv-player-radius-control)] border border-[var(--nv-player-border-subtle)] bg-[var(--nv-player-surface-soft)] p-1">
                              {[
                                { code: 'zh', name: '中文' }, { code: 'en', name: '英文' }, { code: 'ja', name: '日文' }, { code: 'ko', name: '韩文' },
                                { code: 'fr', name: '法文' }, { code: 'de', name: '德文' }, { code: 'es', name: '西班牙文' }, { code: 'ru', name: '俄文' },
                              ].filter(lang => !translatedSubs.some(sub => sub.language === lang.code)).map((lang) => (
                                <button
                                  key={lang.code}
                                  type="button"
                                  onClick={() => {
                                    setTranslating(true)
                                    setShowTranslateMenu(false)
                                    subtitleApi.translate(mediaId, lang.code).catch(() => setTranslating(false))
                                  }}
                                  className={clsx(PLAYER_MENU_ITEM, 'min-h-9 text-xs')}
                                >
                                  {lang.name}
                                </button>
                              ))}
                            </div>
                          )}
                        </div>
                      )}
                    </>
                  )}

                  <div className={PLAYER_DIVIDER} />
                  <button
                    type="button"
                    onClick={() => setShowSubtitleStyle((v) => !v)}
                    className={menuItemClass(showSubtitleStyle)}
                    aria-expanded={showSubtitleStyle}
                  >
                    <Palette size={12} className="text-[var(--nv-player-accent)]" aria-hidden="true" />
                    <span className="flex-1">字幕颜色与背景...</span>
                    <ChevronRight
                      size={12}
                      className={clsx('transition-transform', showSubtitleStyle && 'rotate-90')}
                      aria-hidden="true"
                    />
                  </button>
                  {showSubtitleStyle && (
                    <div className="px-2 pb-2" onClick={(e) => e.stopPropagation()}>
                      <CaptionStyleEditor
                        value={subtitleAppearance}
                        defaultValue={DEFAULT_SUBTITLE_APPEARANCE}
                        previewText="字幕样式预览 · 实时应用到画面"
                        onChange={updateSubtitleAppearance}
                      />
                    </div>
                  )}

                  <div className={PLAYER_DIVIDER} />
                  <button type="button" onClick={() => { setShowSubtitleSearch(true); setShowContentSearch(false); setShowSubtitleMenu(false) }} className={PLAYER_MENU_ITEM}><Search size={12} className="text-[var(--nv-player-accent)]" aria-hidden="true" />在线搜索字幕...</button>
                  <button type="button" onClick={() => { setShowContentSearch(true); setShowSubtitleSearch(false); setShowSubtitleMenu(false) }} className={PLAYER_MENU_ITEM}><Search size={12} aria-hidden="true" /><span className="flex-1">搜索当前字幕内容...</span><span className="text-[10px] text-[var(--nv-player-text-faint)]">Ctrl+F</span></button>
                </div>
              )}
            </div>
          )}

          {!isStrm && (
            <div className="relative">
              <button
                type="button"
                onClick={() => {
                  setShowSubtitleSearch(true)
                  setShowContentSearch(false)
                  setShowQuality(false)
                  setShowSubtitleMenu(false)
                  setShowCastPanel(false)
                  setShowSpeedMenu(false)
                }}
                className={clsx(PLAYER_CONTROL_CLASS, showSubtitleSearch && 'border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]')}
                title="在线字幕搜索"
                aria-pressed={showSubtitleSearch}
              >
                <Search size={18} aria-hidden="true" />
              </button>
              {showContentSearch && (
                <SubtitleContentSearch
                  videoRef={videoRef}
                  cues={subtitleCues}
                  onSeek={async (time) => {
                    if (!await prepareChildViewing(mediaId)) return
                    if (mode === 'remux' || mode === 'smart_remux') remuxSeek(time)
                    else if (videoRef.current) {
                      videoRef.current.currentTime = time
                      if (useAuthStore.getState().user?.child_mode && videoRef.current.paused) void videoRef.current.play().catch(() => {})
                    }
                  }}
                  onClose={() => setShowContentSearch(false)}
                  hasActiveSubtitle={!!activeSubtitle}
                />
              )}
            </div>
          )}

          {import.meta.env.MODE !== 'cloudflare' && <div className="relative">
            <button type="button" onClick={() => openExclusive('cast')} className={clsx(PLAYER_CONTROL_CLASS, showCastPanel && 'border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]')} title="投屏" aria-expanded={showCastPanel}>
              <Monitor size={18} aria-hidden="true" />
            </button>
            {showCastPanel && <CastPanel mediaId={mediaId} mediaTitle={title} onClose={() => setShowCastPanel(false)} />}
          </div>}

          {audioTracks.length > 1 && (
            <div className="relative">
              <button type="button" onClick={() => openExclusive('audio')} className={clsx(PLAYER_CONTROL_CLASS, showAudioMenu && 'border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]')} title="音轨" aria-expanded={showAudioMenu}><Languages size={18} aria-hidden="true" /></button>
              {showAudioMenu && (
                <div className={clsx(PLAYER_MENU_CLASS, 'min-w-[180px]')} role="menu">
                  <div className={PLAYER_MENU_LABEL}>音轨</div>
                  {audioTracks.map((track) => (
                    <button key={track.id} type="button" onClick={() => switchAudioTrack(track.id)} className={menuItemClass(track.id === currentAudioTrack)} role="menuitemradio" aria-checked={track.id === currentAudioTrack}>
                      {track.name}{track.lang ? ` (${track.lang})` : ''}
                    </button>
                  ))}
                </div>
              )}
            </div>
          )}

          {qualities.length > 1 && (
            <div className="relative">
              <button type="button" onClick={() => openExclusive('quality')} className={clsx(PLAYER_CONTROL_CLASS, showQuality && 'border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]')} title="画质" aria-expanded={showQuality}><Settings size={18} aria-hidden="true" /></button>
              {showQuality && (
                <div className={clsx(PLAYER_MENU_CLASS, 'min-w-[240px]')} role="menu">
                  <div className={PLAYER_MENU_LABEL}>画质</div>
                  {qualities.map((quality) => (
                    <button key={quality.index} type="button" onClick={() => switchQuality(quality.index)} className={menuItemClass(quality.index === currentQuality)} role="menuitemradio" aria-checked={quality.index === currentQuality}>
                      <span className="flex-1">{quality.label}</span>
                      {quality.bitrate ? <span className="text-[11px] text-[var(--nv-player-text-faint)]">{(quality.bitrate / 1_000_000).toFixed(1)} Mbps</span> : null}
                    </button>
                  ))}
                  {mode !== 'direct' && mode !== 'remux' && mode !== 'smart_remux' && (
                    <div className="mt-2 border-t border-[var(--nv-player-border-subtle)] px-3 py-2.5 text-[11px] leading-relaxed text-[var(--nv-player-text-tertiary)]">
                      <div className="mb-1 font-medium text-[var(--nv-player-text-secondary)]">实时状态</div>
                      {currentBitrate > 0 && <div className="flex justify-between gap-4"><span>当前码率</span><span className="text-[var(--nv-player-text-primary)]">{(currentBitrate / 1_000_000).toFixed(2)} Mbps</span></div>}
                      {bandwidthEstimate > 0 && <div className="flex justify-between gap-4"><span>带宽评估</span><span className="text-[var(--nv-player-text-primary)]">{(bandwidthEstimate / 1_000_000).toFixed(2)} Mbps</span></div>}
                    </div>
                  )}
                </div>
              )}
            </div>
          )}

          <button
            type="button"
            onClick={() => {
              const video = videoRef.current
              if (!video) return
              if (document.pictureInPictureElement) document.exitPictureInPicture().catch(() => {})
              else video.requestPictureInPicture().catch(() => {})
            }}
            className={PLAYER_CONTROL_CLASS}
            title="画中画"
            aria-label="画中画"
          >
            <PictureInPicture2 size={18} aria-hidden="true" />
          </button>

          <button type="button" onClick={toggleFullscreen} className={PLAYER_CONTROL_CLASS} aria-label={isFullscreen ? '退出全屏' : '进入全屏'}>
            {isFullscreen ? <Minimize size={18} aria-hidden="true" /> : <Maximize size={18} aria-hidden="true" />}
          </button>
        </div>
      </div>

      {menuOpen && (
        <button type="button" className="absolute inset-0 z-[-1]" onClick={closeAllMenus} aria-label="关闭播放器菜单" />
      )}

      {showSubtitleSearch && (
        <SubtitleSearchPanel
          mediaId={mediaId}
          title={title}
          onClose={() => setShowSubtitleSearch(false)}
          onDownloaded={async (downloaded) => {
            await subtitleApi.getTracks(mediaId).then((res) => {
              const info = res.data.data
              if (info) setExternalSubs(info.external || [])
            }).catch(() => {})
            if (downloaded?.file_path) loadSubtitle('external', downloaded.file_path)
          }}
        />
      )}
    </div>
  )
}
