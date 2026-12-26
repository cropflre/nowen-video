import { useAutoSubtitle } from '@/hooks/useAutoSubtitle'
import { useAuthStore } from '@/stores/auth'
import { usePlayerPreferences } from '@/stores/playerPreferences'
import { mediaApi, subtitleApi } from '@/api'
import { reportPlayerError } from '@/lib/errorReporter'
import type { DanmakuBinding, DanmakuComment, DanmakuListResponse, ExternalSubtitle, SubtitleDownloadResult } from '@/types'
import { subtitleMatchesLanguage } from '@/utils/viewing'
import { playerAction } from '@/utils/playerPreferences'
import { shouldIgnorePlaybackShortcut } from '@/utils/playbackShortcuts'
import PlaybackSpeedPanel, { playbackSpeedForKey } from '@/components/player/PlaybackSpeedPanel'
import DanmakuSourceControls from '@/components/player/DanmakuSourceControls'
import SubtitleSearchPanel from '@/components/SubtitleSearchPanel'
import {
  danmakuSourceGroup,
  loadDanmakuLayout,
  prepareDanmakuTimeline,
  queryActiveDanmaku,
  saveDanmakuLayout,
  type DanmakuLayoutPreferences,
} from '@/utils/danmakuEngine'
import {
  DANMAKU_STYLE_STORAGE_KEY,
  DEFAULT_DANMAKU_APPEARANCE,
  hexToRgba,
  loadCaptionAppearance,
} from '@/utils/playerCaptionStyle'
import { forwardRef, useCallback, useEffect, useImperativeHandle, useMemo, useRef, useState, type CSSProperties } from 'react'
import {
  AudioLines,
  Check,
  ChevronRight,
  ChevronUp,
  Gauge,
  ListVideo,
  Loader2,
  Maximize,
  MessageCircle,
  Minimize,
  Pause,
  PictureInPicture2,
  Play,
  RotateCcw,
  RotateCw,
  Search,
  Send,
  SkipForward,
  Sparkles,
  Subtitles,
  Volume2,
  VolumeX,
} from 'lucide-react'
import {
  desktop,
  type AudioDeviceInfo,
  type EnhancementPatch,
  type PlayOptions,
  type PlayerMediaInfo,
  type PlayerTrack,
  type PlayerVideoInfo,
} from './bridge'
import { usePlayerStore } from '@/stores/player'

interface Props {
  streamUrl: string
  mediaId?: string
  mediaYear?: number
  mediaType?: string
  sessionId?: string
  title?: string
  playOptions?: PlayOptions
  initialVolume?: number
  autoDestroy?: boolean
  className?: string
  onReady?: () => void
  onError?: (error: string) => void
  onBack?: () => void
  onNext?: () => void
  nextTitle?: string
}

export interface DesktopPlayerHandle {
  play(): Promise<void>
  pause(): Promise<void>
  togglePause(): Promise<void>
  seek(seconds: number, absolute?: boolean): Promise<void>
  setVolume(value: number): Promise<void>
  setMute(muted: boolean): Promise<void>
  setSpeed(rate: number): Promise<void>
  setSubtitle(sid: number | 'no'): Promise<void>
  setAudioTrack(aid: number | 'no'): Promise<void>
  loadFile(url: string): Promise<void>
}

type PickerKind = 'audio' | 'subtitle' | 'chapter' | 'speed' | 'danmaku' | 'enhance'
type EnhanceLevel = 'off' | 'low' | 'medium' | 'high'

const DEBAND_OPTIONS: Array<{ value: EnhanceLevel; label: string }> = [
  { value: 'off', label: '关闭' },
  { value: 'low', label: '柔和' },
  { value: 'medium', label: '标准' },
  { value: 'high', label: '强力' },
]

const SHARPEN_OPTIONS: Array<{ value: EnhanceLevel; label: string }> = [
  { value: 'off', label: '关闭' },
  { value: 'low', label: '柔和' },
  { value: 'medium', label: '标准' },
  { value: 'high', label: '锐利' },
]

function normalizeEnhanceLevel(value?: string): EnhanceLevel {
  if (value === 'low' || value === 'medium' || value === 'high') return value
  return 'off'
}

function formatHwdecLabel(hwdec?: string): string {
  const raw = (hwdec || '').trim().toLowerCase()
  if (!raw || raw === 'no') return 'CPU 软解'
  if (raw.includes('videotoolbox')) return raw.includes('copy') ? 'VideoToolbox (Copy)' : 'VideoToolbox 硬解'
  if (raw.includes('d3d11va')) return raw.includes('copy') ? 'D3D11VA (Copy)' : 'D3D11VA 零拷贝'
  if (raw.includes('vaapi')) return 'VAAPI 硬解'
  if (raw.includes('nvdec')) return 'NVDEC 硬解'
  return `${raw.toUpperCase()} 硬解`
}

const EMPTY_MEDIA_INFO: PlayerMediaInfo = {
  tracks: [],
  chapters: [],
  current_chapter: -1,
}

const DANMAKU_ENABLED_KEY = 'nowen-desktop-danmaku-enabled'

function loadDanmakuEnabled(): boolean {
  try {
    const raw = localStorage.getItem(DANMAKU_ENABLED_KEY)
    return raw === null ? true : raw !== '0'
  } catch {
    return true
  }
}

const CONTROL_CLASS =
  'flex h-9 w-9 items-center justify-center rounded-full border border-transparent bg-[var(--nv-player-surface-subtle)] text-[var(--nv-player-text-primary)] transition-[background-color,border-color,color,transform] hover:bg-[var(--nv-player-surface-hover)] active:scale-[0.98]'
const PICKER_PANEL_CLASS =
  'absolute bottom-[5.75rem] right-4 z-30 max-h-[min(62vh,32rem)] w-[min(24rem,calc(100vw-2rem))] overflow-hidden rounded-[var(--nv-radius-lg)] border border-[var(--nv-player-border)] bg-[color-mix(in_srgb,var(--nv-player-canvas)_92%,transparent)] shadow-[var(--nv-shadow-elevated)] backdrop-blur-xl'

function DesktopPlayerInner(
  {
    streamUrl,
    mediaId,
    mediaYear,
    mediaType,
    sessionId = 'main-player',
    title,
    playOptions,
    initialVolume = 80,
    autoDestroy = true,
    className = '',
    onReady,
    onError,
    onBack,
    onNext,
    nextTitle,
  }: Props,
  ref: React.Ref<DesktopPlayerHandle>,
) {
  const { preferences: prefs } = usePlayerPreferences()
  const subtitleLanguage = useAuthStore((state) => state.user?.viewing_preferences?.subtitle_language || 'auto')
  const autoPlayNext = useAuthStore((state) => state.user?.viewing_preferences?.auto_play_next ?? true)
  const childMode = useAuthStore((state) => state.user?.child_mode ?? false)

  const [manualSubtitle, setManualSubtitle] = useState(false)
  const manualSubtitleRef = useRef(false)
  const automaticSubtitleRef = useRef('')
  const [localSidecars, setLocalSidecars] = useState<ExternalSubtitle[] | null>(null)
  const [subtitleDelay, setSubtitleDelay] = useState(0)
  const [showSubtitleSearch, setShowSubtitleSearch] = useState(false)

  const surfaceRef = useRef<HTMLDivElement>(null)
  const syncSurfaceRef = useRef<(() => void) | null>(null)
  const autoEnteredFullscreenRef = useRef(false)
  const fitModeRef = useRef<'fit' | 'fill' | 'stretch'>('fit')
  const hideTimer = useRef<number | null>(null)
  const mediaInfoTimer = useRef<number | null>(null)
  const osdTimer = useRef<number | null>(null)
  const autoNextTimer = useRef<number | null>(null)
  const seekingRef = useRef(false)
  const seekPreviewRef = useRef<number | null>(null)

  const [ready, setReady] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [paused, setPaused] = useState(false)
  const [muted, setMuted] = useState(false)
  const [volume, setVolume] = useState(initialVolume)
  const [speed, setSpeed] = useState(1)
  const [isFullscreen, setIsFullscreen] = useState(false)
  const [isPip, setIsPip] = useState(false)
  const [controlsVisible, setControlsVisible] = useState(true)
  const [videoInfo, setVideoInfo] = useState<PlayerVideoInfo | null>(null)
  const [mediaInfo, setMediaInfo] = useState<PlayerMediaInfo>(EMPTY_MEDIA_INFO)
  const [picker, setPicker] = useState<PickerKind | null>(null)
  const [fitMode, setFitMode] = useState<'fit' | 'fill' | 'stretch'>('fit')
  const [seeking, setSeeking] = useState(false)
  const [seekPreview, setSeekPreview] = useState<number | null>(null)
  const [osdHint, setOsdHint] = useState<string | null>(null)
  const [autoNextPending, setAutoNextPending] = useState(false)
  const [retrySeed, setRetrySeed] = useState(0)

  // 画质与音效增强实时状态
  const [renderBackend, setRenderBackend] = useState<string>('')
  const [debandLevel, setDebandLevel] = useState<EnhanceLevel>('off')
  const [sharpenLevel, setSharpenLevel] = useState<EnhanceLevel>('off')
  const [nightMode, setNightMode] = useState(false)
  const [audioPassthrough, setAudioPassthrough] = useState(false)
  const [audioExclusive, setAudioExclusive] = useState(false)
  const [audioDevice, setAudioDevice] = useState('auto')
  const [audioDevices, setAudioDevices] = useState<AudioDeviceInfo[]>([])

  // 弹幕状态
  const [danmakuItems, setDanmakuItems] = useState<DanmakuComment[]>([])
  const [danmakuBinding, setDanmakuBinding] = useState<DanmakuBinding | null>(null)
  const [danmakuBaseOffset, setDanmakuBaseOffset] = useState(0)
  const [danmakuOffset, setDanmakuOffset] = useState(0)
  const [danmakuEnabled, setDanmakuEnabledState] = useState<boolean>(() => loadDanmakuEnabled())
  const [danmakuLayout, setDanmakuLayout] = useState<DanmakuLayoutPreferences>(() => loadDanmakuLayout())
  const [danmakuAppearance] = useState(() => loadCaptionAppearance(DANMAKU_STYLE_STORAGE_KEY, DEFAULT_DANMAKU_APPEARANCE))
  const [danmakuDraft, setDanmakuDraft] = useState('')
  const [danmakuSending, setDanmakuSending] = useState(false)
  const [danmakuSyncEpoch, setDanmakuSyncEpoch] = useState(0)
  const [stageSize, setStageSize] = useState<{ width: number; height: number }>({ width: 1280, height: 720 })
  const danmakuMountedDelayRef = useRef<Map<string, number>>(new Map())
  const danmakuLastPosRef = useRef<number | null>(null)
  const danmakuFloorTimeRef = useRef<number | null>(null)

  const setDanmakuEnabled = useCallback((enabled: boolean) => {
    setDanmakuEnabledState(enabled)
    try {
      localStorage.setItem(DANMAKU_ENABLED_KEY, enabled ? '1' : '0')
    } catch {
      // ignore
    }
    if (enabled) {
      danmakuMountedDelayRef.current.clear()
      danmakuFloorTimeRef.current = null
      setDanmakuSyncEpoch((v) => v + 1)
    }
  }, [])

  const showOsd = useCallback((text: string) => {
    setOsdHint(text)
    if (osdTimer.current) window.clearTimeout(osdTimer.current)
    osdTimer.current = window.setTimeout(() => setOsdHint(null), 1100)
  }, [])

  const command = useCallback(
    (name: string, args?: string[]) => desktop.playerCommand({ sessionId, command: name, args }),
    [sessionId],
  )
  const setProperty = useCallback(
    (name: string, value: string) => desktop.playerSetProperty({ sessionId, name, value }),
    [sessionId],
  )

  const applyVideoInfo = useCallback((info: PlayerVideoInfo, event = 'state') => {
    setVideoInfo(info)
    setPaused(info.paused)
    setMuted(info.mute)
    setVolume(info.volume)
    if (info.render_backend) {
      setRenderBackend(info.render_backend)
    }
    if (typeof info.speed === 'number' && Number.isFinite(info.speed) && info.speed > 0) {
      setSpeed(info.speed)
    }

    const store = usePlayerStore.getState()
    store.setCurrentTime(info.position)
    store.setDuration(info.duration)
    store.setPlaying(event === 'end-file' ? false : !info.paused)
    store.setMuted(info.mute)
    store.setVolume(Math.max(0, Math.min(1, info.volume / 100)))
  }, [])

  const refreshMediaInfo = useCallback(async () => {
    const info = await desktop.playerMediaInfo(sessionId)
    if (info) setMediaInfo(info)
  }, [sessionId])

  const scheduleMediaInfoRefresh = useCallback(() => {
    if (mediaInfoTimer.current) window.clearTimeout(mediaInfoTimer.current)
    mediaInfoTimer.current = window.setTimeout(() => {
      void refreshMediaInfo()
    }, 60)
  }, [refreshMediaInfo])

  const audioTracks = useMemo(
    () => mediaInfo.tracks.filter((track) => track.kind === 'audio'),
    [mediaInfo.tracks],
  )
  const subtitleTracks = useMemo(
    () => mediaInfo.tracks.filter((track) => track.kind === 'sub'),
    [mediaInfo.tracks],
  )

  const reloadLocalSidecars = useCallback(async () => {
    if (!mediaId) return
    try {
      const response = await subtitleApi.getTracks(mediaId)
      setLocalSidecars(response.data.data?.external || [])
    } catch {
      setLocalSidecars([])
    }
  }, [mediaId])

  useEffect(() => {
    if (!ready || !mediaId || subtitleLanguage === 'off') return
    let active = true
    void subtitleApi
      .getTracks(mediaId)
      .then((response) => {
        if (active) setLocalSidecars(response.data.data?.external || [])
      })
      .catch(() => {
        if (active) setLocalSidecars([])
      })
    return () => {
      active = false
    }
  }, [ready, mediaId, subtitleLanguage])

  // 加载弹幕
  const applyDanmakuResponse = useCallback((res: DanmakuListResponse) => {
    setDanmakuItems(Array.isArray(res.data) ? res.data : [])
    setDanmakuBinding(res.binding ?? null)
    const offset = Number(res.offset_seconds ?? res.binding?.offset_seconds ?? 0)
    const safeOffset = Number.isFinite(offset) ? offset : 0
    setDanmakuBaseOffset(safeOffset)
    setDanmakuOffset(safeOffset)
  }, [])

  useEffect(() => {
    if (!mediaId) {
      setDanmakuItems([])
      setDanmakuBinding(null)
      return
    }
    let active = true
    void mediaApi
      .danmaku(mediaId, { limit: 3000, auto_match: true })
      .then((res) => {
        if (active && res.data) applyDanmakuResponse(res.data)
      })
      .catch(() => {
        if (active) setDanmakuItems([])
      })
    return () => {
      active = false
    }
  }, [applyDanmakuResponse, mediaId])

  const filteredDanmaku = useMemo(() => {
    if (!danmakuEnabled || danmakuItems.length === 0) return []
    const disabled = new Set(danmakuLayout.disabledGroups)
    if (disabled.size === 0) return danmakuItems
    return danmakuItems.filter((item) => !disabled.has(danmakuSourceGroup(item.source)))
  }, [danmakuEnabled, danmakuItems, danmakuLayout.disabledGroups])

  const preparedDanmaku = useMemo(() => {
    if (!danmakuEnabled || filteredDanmaku.length === 0) return []
    const scrollLanes = Math.max(4, Math.round(12 * danmakuLayout.areaRatio))
    return prepareDanmakuTimeline(
      filteredDanmaku,
      danmakuOffset - danmakuBaseOffset,
      scrollLanes,
      4,
      danmakuLayout.speedScale,
    )
  }, [danmakuBaseOffset, danmakuEnabled, danmakuLayout.areaRatio, danmakuLayout.speedScale, danmakuOffset, filteredDanmaku])

  const currentDanmakuTime = seeking && seekPreview !== null ? seekPreview : videoInfo?.position || 0

  // 首帧定位与拖动跳点防突发：只让当前时间点之后自然到达的新弹幕从右侧平滑飘入，
  // 避免刚打开续播或 seek 后瞬间在屏幕中央闪现一大批历史弹幕。
  useEffect(() => {
    if (!ready || !danmakuEnabled) return
    if (seeking) {
      danmakuMountedDelayRef.current.clear()
      danmakuFloorTimeRef.current = currentDanmakuTime - 0.15
      danmakuLastPosRef.current = currentDanmakuTime
      return
    }
    const last = danmakuLastPosRef.current
    if (last === null) {
      if (currentDanmakuTime > 0) {
        danmakuFloorTimeRef.current = currentDanmakuTime - 0.15
        danmakuLastPosRef.current = currentDanmakuTime
      }
      return
    }
    if (Math.abs(currentDanmakuTime - last) > 1.8) {
      danmakuMountedDelayRef.current.clear()
      danmakuFloorTimeRef.current = currentDanmakuTime - 0.15
      setDanmakuSyncEpoch((v) => v + 1)
    }
    danmakuLastPosRef.current = currentDanmakuTime
  }, [currentDanmakuTime, danmakuEnabled, ready, seeking])

  const activeDanmaku = useMemo(() => {
    if (!danmakuEnabled || seeking || preparedDanmaku.length === 0) return []
    const queried = queryActiveDanmaku(preparedDanmaku, currentDanmakuTime, danmakuLayout.maxVisible)
    const floor = danmakuFloorTimeRef.current
    if (floor === null) return queried
    return queried.filter((entry) => entry.effectivePos >= floor)
  }, [currentDanmakuTime, danmakuEnabled, danmakuLayout.maxVisible, preparedDanmaku, seeking])

  const handleDanmakuOffsetChange = useCallback(
    (nextOffset: number) => {
      setDanmakuOffset(nextOffset)
      danmakuMountedDelayRef.current.clear()
      setDanmakuSyncEpoch((v) => v + 1)
      if (!mediaId) return
      void mediaApi.updateDanmakuOffset(mediaId, nextOffset).catch(() => {})
    },
    [mediaId],
  )

  const handleSendDanmaku = useCallback(async () => {
    const content = danmakuDraft.trim()
    if (!mediaId || !content || danmakuSending) return
    setDanmakuSending(true)
    try {
      const pos = videoInfo?.position || 0
      const res = await mediaApi.sendDanmaku(mediaId, {
        position: pos,
        content,
        mode: 'scroll',
        color: '#ffffff',
      })
      if (res.data?.data) {
        setDanmakuItems((prev) => [...prev, res.data.data])
      }
      setDanmakuDraft('')
      showOsd('弹幕已发送')
    } catch {
      showOsd('弹幕发送失败')
    } finally {
      setDanmakuSending(false)
    }
  }, [danmakuDraft, danmakuSending, mediaId, showOsd, videoInfo?.position])

  const firstNativeTrack = subtitleTracks.find(
    (track) =>
      subtitleLanguage !== 'auto' &&
      subtitleMatchesLanguage(track.language + ' ' + track.title, subtitleLanguage),
  )
  const firstMatchingSidecar = localSidecars?.find(
    (track) =>
      subtitleLanguage !== 'auto' &&
      subtitleMatchesLanguage(track.language + ' ' + track.filename, subtitleLanguage),
  )
  const nativeChoice = firstNativeTrack || (!firstMatchingSidecar ? subtitleTracks[0] : undefined)
  const localSidecar = !nativeChoice ? firstMatchingSidecar || localSidecars?.[0] : undefined
  const autoSubtitle = useAutoSubtitle(
    mediaId,
    ready && !!videoInfo?.duration && localSidecars !== null && !nativeChoice && !localSidecar && !manualSubtitle,
  )

  const resolveExternalSubtitleUrl = useCallback(
    (filePath: string): string | null => {
      if (!mediaId) return null
      const rel = subtitleApi.getExternalUrl(mediaId, filePath)
      const withRaw = rel.includes('format=') ? rel : `${rel}${rel.includes('?') ? '&' : '?'}format=raw`
      if (/^https?:\/\//i.test(withRaw)) return withRaw
      try {
        return new URL(withRaw, streamUrl).toString()
      } catch {
        return withRaw
      }
    },
    [mediaId, streamUrl],
  )

  useEffect(() => {
    if (!ready || manualSubtitle || manualSubtitleRef.current) return
    if (subtitleLanguage === 'off') {
      automaticSubtitleRef.current = 'off'
      void setProperty('sid', 'no')
      return
    }
    if (!videoInfo?.duration || (mediaId && localSidecars === null && (subtitleLanguage !== 'auto' || !nativeChoice))) return
    const sidecar = localSidecar || autoSubtitle
    const key = nativeChoice ? `track:${nativeChoice.id}` : sidecar ? `external:${sidecar.path}` : ''
    if (!key || automaticSubtitleRef.current === key || (automaticSubtitleRef.current.startsWith('external:') && !sidecar)) {
      return
    }
    automaticSubtitleRef.current = key
    if (nativeChoice) {
      void setProperty('sid', String(nativeChoice.id)).then(scheduleMediaInfoRefresh)
    } else if (sidecar && mediaId) {
      const url = resolveExternalSubtitleUrl(sidecar.path)
      if (url) {
        void command('sub-add', [url, 'select', sidecar.filename, sidecar.language]).then(scheduleMediaInfoRefresh)
      }
    }
  }, [
    autoSubtitle,
    ready,
    manualSubtitle,
    subtitleLanguage,
    setProperty,
    command,
    scheduleMediaInfoRefresh,
    mediaId,
    localSidecars,
    localSidecar,
    nativeChoice,
    resolveExternalSubtitleUrl,
    videoInfo?.duration,
  ])

  const resetHideTimer = useCallback(() => {
    setControlsVisible(true)
    if (hideTimer.current) window.clearTimeout(hideTimer.current)
    hideTimer.current = window.setTimeout(() => {
      setControlsVisible(false)
      setPicker(null)
    }, 2800)
  }, [])

  const applySpeed = useCallback(
    async (rate: number) => {
      const clamped = Math.max(0.25, Math.min(8, Math.round(rate * 100) / 100))
      setSpeed(clamped)
      danmakuMountedDelayRef.current.clear()
      setDanmakuSyncEpoch((v) => v + 1)
      await setProperty('speed', String(clamped))
      showOsd(`${clamped}× 倍速`)
      resetHideTimer()
    },
    [resetHideTimer, setProperty, showOsd],
  )

  const seekRelative = useCallback(
    async (delta: number) => {
      await command('seek', [String(delta), 'relative'])
      showOsd(delta >= 0 ? `快进 +${delta}s` : `快退 ${delta}s`)
      resetHideTimer()
    },
    [command, resetHideTimer, showOsd],
  )

  const seekAbsolute = useCallback(
    async (seconds: number) => {
      const clamped = Math.max(0, seconds)
      await command('seek', [String(clamped), 'absolute'])
      resetHideTimer()
    },
    [command, resetHideTimer],
  )

  const togglePause = useCallback(async () => {
    await command('cycle', ['pause'])
    setPaused((value) => {
      const next = !value
      showOsd(next ? '已暂停' : '继续播放')
      return next
    })
    resetHideTimer()
  }, [command, resetHideTimer, showOsd])

  const toggleMute = useCallback(async () => {
    const next = !muted
    await setProperty('mute', next ? 'yes' : 'no')
    setMuted(next)
    showOsd(next ? '已静音' : `音量 ${Math.round(volume)}%`)
    resetHideTimer()
  }, [muted, resetHideTimer, setProperty, showOsd, volume])

  const onVolumeChange = useCallback(
    async (value: number) => {
      const clamped = Math.max(0, Math.min(100, Math.round(value)))
      setVolume(clamped)
      await setProperty('volume', String(clamped))
      if (clamped > 0 && muted) {
        await setProperty('mute', 'no')
        setMuted(false)
      }
      showOsd(`音量 ${clamped}%`)
      resetHideTimer()
    },
    [muted, resetHideTimer, setProperty, showOsd],
  )

  const toggleFullscreen = useCallback(async () => {
    autoEnteredFullscreenRef.current = false
    if (isPip) {
      await desktop.windowPipExit()
      setIsPip(false)
    }
    const fullscreen = await desktop.windowToggleFullscreen()
    setIsFullscreen(fullscreen)
    usePlayerStore.getState().setFullscreen(fullscreen)
    ;[60, 220, 520, 900].forEach((delay) => window.setTimeout(() => syncSurfaceRef.current?.(), delay))
    resetHideTimer()
  }, [isPip, resetHideTimer])

  const togglePip = useCallback(async () => {
    const active = await desktop.windowPipIsActive()
    if (active) {
      await desktop.windowPipExit()
      setIsPip(false)
      showOsd('已退出画中画')
    } else {
      autoEnteredFullscreenRef.current = false
      await desktop.windowPipEnter()
      setIsPip(true)
      setIsFullscreen(false)
      usePlayerStore.getState().setFullscreen(false)
      showOsd('已进入画中画')
    }
    ;[60, 220, 500].forEach((delay) => window.setTimeout(() => syncSurfaceRef.current?.(), delay))
    resetHideTimer()
  }, [resetHideTimer, showOsd])

  useImperativeHandle(
    ref,
    (): DesktopPlayerHandle => ({
      async play() {
        await setProperty('pause', 'no')
        setPaused(false)
      },
      async pause() {
        await setProperty('pause', 'yes')
        setPaused(true)
      },
      async togglePause() {
        await togglePause()
      },
      async seek(seconds, absolute = false) {
        await command('seek', [String(seconds), absolute ? 'absolute' : 'relative'])
      },
      async setVolume(value) {
        await onVolumeChange(value)
      },
      async setMute(value) {
        await setProperty('mute', value ? 'yes' : 'no')
        setMuted(value)
      },
      async setSpeed(rate) {
        await applySpeed(rate)
      },
      async setSubtitle(sid) {
        manualSubtitleRef.current = true
        setManualSubtitle(true)
        await setProperty('sid', String(sid))
        scheduleMediaInfoRefresh()
      },
      async setAudioTrack(aid) {
        await setProperty('aid', String(aid))
        scheduleMediaInfoRefresh()
      },
      async loadFile(url) {
        await command('loadfile', [url, 'replace'])
      },
    }),
    [applySpeed, command, onVolumeChange, scheduleMediaInfoRefresh, setProperty, togglePause],
  )

  useEffect(() => {
    if (!desktop.isDesktop || !streamUrl) return
    let canceled = false
    setReady(false)
    setError(null)
    setAutoNextPending(false)

    ;(async () => {
      const result = await desktop.playerStart({ sessionId, url: streamUrl, options: playOptions })
      if (canceled) return

      if (!result) {
        const message = '原生播放器启动失败，请检查 Desktop Player Core 运行资源。'
        setError(message)
        if (mediaId) {
          reportPlayerError({
            mediaId,
            mode: 'desktop',
            errorCode: 'DESKTOP_PLAYER_START_FAILED',
            title: '桌面原生播放器启动失败',
            message,
          })
        }
        onError?.(message)
        return
      }

      if (result.render_backend) {
        setRenderBackend(result.render_backend)
      }
      await setProperty('volume', String(initialVolume))
      setReady(true)
      usePlayerStore.getState().setPlaying(true)
      onReady?.()
    })().catch((cause: unknown) => {
      if (canceled) return
      const message = cause instanceof Error ? cause.message : String(cause)
      setError(message)
      if (mediaId) {
        reportPlayerError({
          mediaId,
          mode: 'desktop',
          errorCode: 'DESKTOP_PLAYER_START_EXCEPTION',
          title: '桌面原生播放器异常',
          message,
        })
      }
      onError?.(message)
    })

    return () => {
      canceled = true
      if (autoNextTimer.current) {
        window.clearTimeout(autoNextTimer.current)
        autoNextTimer.current = null
      }
      usePlayerStore.getState().setPlaying(false)
      void desktop.windowPipIsActive().then((active) => {
        if (active) void desktop.windowPipExit()
      })
      if (autoDestroy) {
        // 使用 session-aware playerDestroy：在 Rust 侧原子停止本会话，
        // 仅当无其他新会话时才销毁 Surface 并恢复窗口毛玻璃特效，彻底消除切集竞态。
        desktop.playerDestroy(sessionId).catch(() => {})
      }
    }
    // 播放会话只由媒体 URL / sessionId / 手动重试决定；父级进度更新不得触发 Player Core 重启。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [streamUrl, sessionId, retrySeed])

  const applyFitMode = useCallback(
    async (mode: 'fit' | 'fill' | 'stretch') => {
      fitModeRef.current = mode
      if (mode === 'fit') {
        await desktop.playerSetProperty({ sessionId, name: 'keepaspect', value: 'yes' })
        await desktop.playerSetProperty({ sessionId, name: 'panscan', value: '0' })
      } else if (mode === 'fill') {
        await desktop.playerSetProperty({ sessionId, name: 'keepaspect', value: 'yes' })
        await desktop.playerSetProperty({ sessionId, name: 'panscan', value: '1.0' })
      } else {
        await desktop.playerSetProperty({ sessionId, name: 'keepaspect', value: 'no' })
        await desktop.playerSetProperty({ sessionId, name: 'panscan', value: '0' })
      }
    },
    [sessionId],
  )

  useEffect(() => {
    if (!desktop.isDesktop || !prefs.mpvOnTop || !ready) return
    void desktop.windowSetAlwaysOnTop(true)
    return () => {
      void desktop.windowSetAlwaysOnTop(false)
    }
  }, [prefs.mpvOnTop, ready])

  useEffect(() => {
    if (!desktop.isDesktop) return
    let active = true
    void desktop.windowIsFullscreen().then((fs) => {
      if (active) setIsFullscreen(fs)
    })
    void desktop.getSettings().then((cfg) => {
      if (!active || !cfg) return
      setDebandLevel(normalizeEnhanceLevel(cfg.player.deband_level))
      setSharpenLevel(normalizeEnhanceLevel(cfg.player.sharpen_level))
      setNightMode(Boolean(cfg.player.night_mode))
      setAudioPassthrough(Boolean(cfg.player.audio_passthrough))
      setAudioExclusive(Boolean(cfg.player.audio_exclusive))
      setAudioDevice(cfg.player.audio_device || 'auto')
    })
    return () => {
      active = false
    }
  }, [])

  const refreshAudioDevices = useCallback(async () => {
    if (!ready) return
    const list = await desktop.playerAudioDevices(sessionId)
    if (list.length > 0) {
      setAudioDevices(list)
    }
  }, [ready, sessionId])

  useEffect(() => {
    if (ready && picker === 'enhance') {
      void refreshAudioDevices()
    }
  }, [picker, ready, refreshAudioDevices])

  const applyEnhancement = useCallback(
    async (patch: EnhancementPatch, osdText: string) => {
      if (patch.deband_level !== undefined) {
        setDebandLevel(normalizeEnhanceLevel(patch.deband_level))
      }
      if (patch.sharpen_level !== undefined) {
        setSharpenLevel(normalizeEnhanceLevel(patch.sharpen_level))
      }
      if (patch.night_mode !== undefined) {
        setNightMode(patch.night_mode)
      }
      if (patch.audio_device !== undefined) {
        setAudioDevice(patch.audio_device)
      }
      const ok = await desktop.playerApplyEnhancements({ sessionId, patch })
      showOsd(ok ? osdText : '画质/音效调节失败')
      resetHideTimer()
    },
    [resetHideTimer, sessionId, showOsd],
  )

  useEffect(() => {
    if (!desktop.isDesktop || !prefs.mpvFullscreen) return
    let active = true

    ;(async () => {
      const current = await desktop.windowIsFullscreen()
      if (!active) return
      if (current) {
        setIsFullscreen(true)
        usePlayerStore.getState().setFullscreen(true)
        return
      }
      const entered = await desktop.windowSetFullscreen(true)
      if (!active) return
      if (entered) {
        autoEnteredFullscreenRef.current = true
        setIsFullscreen(true)
        usePlayerStore.getState().setFullscreen(true)
      }
    })().catch(() => {})

    return () => {
      active = false
      if (autoEnteredFullscreenRef.current) {
        autoEnteredFullscreenRef.current = false
        void desktop.windowSetFullscreen(false).catch(() => {})
        usePlayerStore.getState().setFullscreen(false)
      }
    }
  }, [prefs.mpvFullscreen])

  useEffect(() => {
    if (!ready || !surfaceRef.current || !desktop.isDesktop) return
    const element = surfaceRef.current
    let rafId = 0

    const sync = () => {
      const rect = element.getBoundingClientRect()
      const dpr = window.devicePixelRatio || 1
      if (rect.width > 0 && rect.height > 0) {
        setStageSize((prev) =>
          Math.abs(prev.width - rect.width) > 1 || Math.abs(prev.height - rect.height) > 1
            ? { width: Math.round(rect.width), height: Math.round(rect.height) }
            : prev,
        )
      }
      desktop
        .playerSyncSurface({
          x: Math.round(rect.left * dpr),
          y: Math.round(rect.top * dpr),
          width: Math.max(1, Math.round(rect.width * dpr)),
          height: Math.max(1, Math.round(rect.height * dpr)),
          visible: rect.width > 0 && rect.height > 0,
        })
        .catch(() => {})
    }
    syncSurfaceRef.current = sync

    const scheduleSync = () => {
      cancelAnimationFrame(rafId)
      rafId = requestAnimationFrame(sync)
    }

    const observer = new ResizeObserver(scheduleSync)
    observer.observe(element)
    window.addEventListener('resize', scheduleSync)
    window.addEventListener('scroll', scheduleSync, true)
    sync()
    const retryTimers = [60, 200, 500, 900].map((delay) => window.setTimeout(sync, delay))

    return () => {
      syncSurfaceRef.current = null
      cancelAnimationFrame(rafId)
      retryTimers.forEach((timer) => window.clearTimeout(timer))
      observer.disconnect()
      window.removeEventListener('resize', scheduleSync)
      window.removeEventListener('scroll', scheduleSync, true)
      desktop.playerSyncSurface({ x: 0, y: 0, width: 1, height: 1, visible: false }).catch(() => {})
    }
  }, [ready])

  // Player Core 事件驱动状态同步
  useEffect(() => {
    if (!ready || !desktop.isDesktop) return
    let active = true
    let unlisten: (() => void) | undefined

    ;(async () => {
      unlisten = await desktop.onPlayerState((event) => {
        if (!active || event.session_id !== sessionId) return
        applyVideoInfo(event.state, event.event)
        if (event.event === 'file-loaded' || event.event === 'video-reconfig') {
          syncSurfaceRef.current?.()
          window.setTimeout(() => syncSurfaceRef.current?.(), 120)
          void applyFitMode(fitModeRef.current)
        }
        if (
          event.event === 'file-loaded' ||
          event.event === 'media-info-change' ||
          event.event === 'queue-overflow'
        ) {
          scheduleMediaInfoRefresh()
        }
        if (event.event === 'end-file') {
          if (event.end_reason === 'error') {
            const msg = `媒体解码或拉流异常结束（mpv 错误码 ${event.end_error ?? 'unknown'}）`
            setError(msg)
            if (mediaId) {
              reportPlayerError({
                mediaId,
                mode: 'desktop',
                errorCode: `DESKTOP_MPV_END_ERROR_${event.end_error ?? 'UNKNOWN'}`,
                title: '桌面播放器播放中断',
                message: msg,
              })
            }
            onError?.(msg)
          } else if (event.end_reason === 'eof' && onNext && autoPlayNext && !childMode) {
            setAutoNextPending(true)
            if (autoNextTimer.current) window.clearTimeout(autoNextTimer.current)
            autoNextTimer.current = window.setTimeout(() => {
              setAutoNextPending(false)
              onNext()
            }, 3000)
          }
        }
      })

      if (!active) {
        unlisten()
        return
      }

      const [bootstrap, navigation] = await Promise.all([
        desktop.playerVideoInfo(sessionId),
        desktop.playerMediaInfo(sessionId),
      ])
      if (!active) return
      if (bootstrap) applyVideoInfo(bootstrap, 'bootstrap')
      if (navigation) setMediaInfo(navigation)
    })().catch((cause) => {
      console.warn('[desktop] Player Core 状态订阅失败:', cause)
    })

    return () => {
      active = false
      unlisten?.()
    }
  }, [applyFitMode, applyVideoInfo, autoPlayNext, childMode, mediaId, onError, onNext, ready, scheduleMediaInfoRefresh, sessionId])

  useEffect(
    () => () => {
      if (mediaInfoTimer.current) window.clearTimeout(mediaInfoTimer.current)
      if (osdTimer.current) window.clearTimeout(osdTimer.current)
      if (autoNextTimer.current) window.clearTimeout(autoNextTimer.current)
    },
    [],
  )

  useEffect(() => {
    if (!ready) return
    resetHideTimer()
    return () => {
      if (hideTimer.current) clearTimeout(hideTimer.current)
    }
  }, [ready, resetHideTimer])

  // 全局 pointerup 兜底，防止鼠标拖出进度条范围松开后卡死在 seeking 状态
  useEffect(() => {
    const commitSeek = () => {
      if (!seekingRef.current) return
      const target = seekPreviewRef.current
      seekingRef.current = false
      seekPreviewRef.current = null
      setSeeking(false)
      setSeekPreview(null)
      if (target !== null) {
        void seekAbsolute(target)
      }
    }
    window.addEventListener('pointerup', commitSeek)
    window.addEventListener('pointercancel', commitSeek)
    return () => {
      window.removeEventListener('pointerup', commitSeek)
      window.removeEventListener('pointercancel', commitSeek)
    }
  }, [seekAbsolute])

  // 响应菜单栏“播放/暂停”事件
  useEffect(() => {
    if (!ready) return
    const handler = () => {
      void togglePause()
    }
    window.addEventListener('nowen:desktop-play-pause', handler)
    return () => window.removeEventListener('nowen:desktop-play-pause', handler)
  }, [ready, togglePause])

  // 完整桌面端快捷键系统（接入用户自定义键位与快进步长）
  useEffect(() => {
    if (!desktop.isDesktop || !ready) return
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        if (showSubtitleSearch) {
          event.preventDefault()
          setShowSubtitleSearch(false)
          return
        }
        if (picker) {
          event.preventDefault()
          setPicker(null)
          return
        }
        void (async () => {
          const isFs = await desktop.windowIsFullscreen()
          if (isFs) {
            autoEnteredFullscreenRef.current = false
            const next = await desktop.windowSetFullscreen(false)
            setIsFullscreen(next)
            usePlayerStore.getState().setFullscreen(next)
            ;[60, 220, 520, 900].forEach((delay) => window.setTimeout(() => syncSurfaceRef.current?.(), delay))
          }
        })()
        return
      }

      if (shouldIgnorePlaybackShortcut(event)) return

      const nextSpeed = playbackSpeedForKey(speed, event)
      if (nextSpeed !== undefined && nextSpeed !== speed) {
        event.preventDefault()
        void applySpeed(nextSpeed)
        return
      }

      if (!event.ctrlKey && !event.metaKey && !event.altKey && event.key.toLowerCase() === 'n' && onNext) {
        event.preventDefault()
        onNext()
        return
      }

      const action = playerAction(event, prefs.bindings)
      if (!action) return
      event.preventDefault()

      switch (action) {
        case 'play':
          void togglePause()
          break
        case 'rewind':
          void seekRelative(-prefs.seekStep)
          break
        case 'forward':
          void seekRelative(prefs.seekStep)
          break
        case 'louder':
          void onVolumeChange(volume + 5)
          break
        case 'quieter':
          void onVolumeChange(volume - 5)
          break
        case 'mute':
          void toggleMute()
          break
        case 'fullscreen':
          void toggleFullscreen()
          break
      }
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [
    applySpeed,
    onNext,
    onVolumeChange,
    picker,
    prefs.bindings,
    prefs.seekStep,
    ready,
    seekRelative,
    showSubtitleSearch,
    speed,
    toggleFullscreen,
    toggleMute,
    togglePause,
    volume,
  ])

  const cycleFitMode = useCallback(() => {
    const order: Array<'fit' | 'fill' | 'stretch'> = ['fit', 'fill', 'stretch']
    const next = order[(order.indexOf(fitMode) + 1) % order.length]
    setFitMode(next)
    void applyFitMode(next)
    showOsd(next === 'fit' ? '画面：适应' : next === 'fill' ? '画面：填充' : '画面：拉伸')
    resetHideTimer()
  }, [applyFitMode, fitMode, resetHideTimer, showOsd])

  const selectTrack = useCallback(
    async (kind: 'audio' | 'subtitle', trackId: number | 'no') => {
      if (kind === 'subtitle') {
        manualSubtitleRef.current = true
        setManualSubtitle(true)
      }
      await setProperty(kind === 'audio' ? 'aid' : 'sid', String(trackId))
      scheduleMediaInfoRefresh()
      setPicker(null)
      resetHideTimer()
    },
    [resetHideTimer, scheduleMediaInfoRefresh, setProperty],
  )

  const selectExternalSidecar = useCallback(
    async (sidecar: ExternalSubtitle) => {
      manualSubtitleRef.current = true
      setManualSubtitle(true)
      // 若 mpv 已加载过该外挂字幕，直接切到对应 sid，避免重复 sub-add 产生重复轨道
      const existing = subtitleTracks.find(
        (track) => track.external && track.title === sidecar.filename,
      )
      if (existing) {
        const ok = await setProperty('sid', String(existing.id))
        if (!ok) {
          showOsd(`切换字幕失败：${sidecar.filename}`)
          return
        }
        scheduleMediaInfoRefresh()
        setPicker(null)
        showOsd(`已切换字幕：${sidecar.filename}`)
        resetHideTimer()
        return
      }

      const url = resolveExternalSubtitleUrl(sidecar.path)
      if (!url) {
        showOsd('无法解析外挂字幕地址')
        return
      }
      const args = sidecar.language
        ? [url, 'select', sidecar.filename, sidecar.language]
        : [url, 'select', sidecar.filename]
      const ok = await command('sub-add', args)
      if (!ok) {
        showOsd(`加载字幕失败：${sidecar.filename}`)
        return
      }
      scheduleMediaInfoRefresh()
      window.setTimeout(() => void refreshMediaInfo(), 350)
      setPicker(null)
      showOsd(`已加载字幕：${sidecar.filename}`)
      resetHideTimer()
    },
    [
      command,
      refreshMediaInfo,
      resetHideTimer,
      resolveExternalSubtitleUrl,
      scheduleMediaInfoRefresh,
      setProperty,
      showOsd,
      subtitleTracks,
    ],
  )

  const shiftSubtitleDelay = useCallback(
    async (delta: number | null) => {
      const next = delta === null ? 0 : Math.round((subtitleDelay + delta) * 10) / 10
      setSubtitleDelay(next)
      await setProperty('sub-delay', String(next))
      showOsd(next === 0 ? '字幕偏移已归零' : `字幕偏移 ${next > 0 ? '+' : ''}${next.toFixed(1)}s`)
      resetHideTimer()
    },
    [resetHideTimer, setProperty, showOsd, subtitleDelay],
  )

  const selectChapter = useCallback(
    async (chapterIndex: number) => {
      await setProperty('chapter', String(chapterIndex))
      scheduleMediaInfoRefresh()
      setPicker(null)
      resetHideTimer()
    },
    [resetHideTimer, scheduleMediaInfoRefresh, setProperty],
  )

  const togglePicker = useCallback(
    (kind: PickerKind) => {
      setPicker((current) => (current === kind ? null : kind))
      resetHideTimer()
    },
    [resetHideTimer],
  )

  const updateDanmakuLayout = useCallback((patch: Partial<DanmakuLayoutPreferences>) => {
    setDanmakuLayout((prev) => {
      const next = { ...prev, ...patch }
      saveDanmakuLayout(next)
      return next
    })
  }, [])

  if (!desktop.isDesktop) return null

  if (error) {
    return (
      <div
        className={`group/player flex flex-col items-center justify-center gap-3 bg-[var(--nv-player-canvas)] text-[var(--nv-player-danger)] ${className}`}
      >
        <span className="text-sm font-medium">播放器启动失败</span>
        <code className="max-w-[80%] rounded-[var(--nv-radius-sm)] border border-[var(--nv-player-danger-border)] bg-[var(--nv-player-danger-soft)] px-3 py-1.5 text-center text-xs">
          {error}
        </code>
        <div className="mt-2 flex items-center gap-2">
          <button
            type="button"
            onClick={() => setRetrySeed((v) => v + 1)}
            className="rounded-[var(--nv-player-radius-control)] border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] px-4 py-1.5 text-xs font-medium text-[var(--nv-player-accent)] transition-colors hover:bg-[var(--nv-player-accent-soft-hover)]"
          >
            重试
          </button>
          {onBack && (
            <button
              type="button"
              onClick={onBack}
              className="rounded-[var(--nv-player-radius-control)] border border-[var(--nv-player-border)] bg-[var(--nv-player-surface-soft)] px-4 py-1.5 text-xs text-[var(--nv-player-text-secondary)] transition-colors hover:bg-[var(--nv-player-surface-hover)] hover:text-[var(--nv-player-text-primary)]"
            >
              返回
            </button>
          )}
        </div>
      </div>
    )
  }

  const currentPosition = seeking && seekPreview !== null ? seekPreview : videoInfo?.position || 0
  const progressPercent = videoInfo && videoInfo.duration > 0 ? Math.min(100, Math.max(0, (currentPosition / videoInfo.duration) * 100)) : 0

  // 计算弹幕安全舞台：对齐真实视频画面区域，避开顶部黑边与标题栏，防止突兀压字
  const danmakuStage = useMemo(() => {
    const sw = Math.max(320, stageSize.width)
    const sh = Math.max(200, stageSize.height)
    let frameTop = 0
    let frameHeight = sh
    if (fitMode === 'fit' && videoInfo && videoInfo.width > 0 && videoInfo.height > 0) {
      const videoAspect = videoInfo.width / videoInfo.height
      const stageAspect = sw / sh
      if (videoAspect > stageAspect) {
        frameHeight = sw / videoAspect
        frameTop = Math.max(0, (sh - frameHeight) / 2)
      }
    }
    const safeTop = Math.max(Math.round(frameTop) + 10, 54)
    const overlayHeight = Math.max(120, Math.round(Math.min(frameHeight, sh - safeTop - 72) * danmakuLayout.areaRatio))
    const fontPx = Math.round(Math.max(16, Math.min(26, sw * 0.0155)) * danmakuLayout.fontScale)
    const lanePx = Math.round(fontPx * 1.48)
    return { width: sw, top: safeTop, height: overlayHeight, fontPx, lanePx }
  }, [danmakuLayout.areaRatio, danmakuLayout.fontScale, fitMode, stageSize.height, stageSize.width, videoInfo])

  return (
    <div
      className={`group/player relative overflow-hidden ${ready ? 'bg-transparent' : 'bg-[var(--nv-player-canvas)]'} ${className}`}
      onMouseMove={resetHideTimer}
      onClick={(event) => {
        if (event.target === event.currentTarget || (event.target as HTMLElement).dataset.desktopPlayerSurface !== undefined) {
          if (picker) {
            setPicker(null)
          } else if (ready) {
            void togglePause()
          }
        }
      }}
      onDoubleClick={(event) => {
        if (event.target === event.currentTarget || (event.target as HTMLElement).dataset.desktopPlayerSurface !== undefined) {
          void toggleFullscreen()
        }
      }}
    >
      {/* Windows & macOS 统一使用底层 App-Owned Render Surface，视频永远铺满整个区域且零画面跳动 */}
      <div ref={surfaceRef} className="absolute inset-0 bg-transparent" data-desktop-player-surface />

      {/* 透明弹幕渲染层：使用 GPU 关键帧动画从右侧淡入平滑飘过，避开标题栏与黑边 */}
      {ready && danmakuEnabled && activeDanmaku.length > 0 && (() => {
        const mounted = danmakuMountedDelayRef.current
        const activeIds = new Set(activeDanmaku.map((e) => e.item.id))
        if (mounted.size > activeIds.size + 40) {
          for (const key of mounted.keys()) {
            if (!activeIds.has(key)) mounted.delete(key)
          }
        }
        const safeRate = Math.max(0.25, speed || 1)
        const hasBg = danmakuAppearance.bgOpacity > 0.01
        const stageStyle = {
          top: `${danmakuStage.top}px`,
          height: `${danmakuStage.height}px`,
          opacity: danmakuLayout.opacity,
          '--nv-dm-stage-w': `${danmakuStage.width}px`,
        } as CSSProperties

        return (
          <div
            className="pointer-events-none absolute left-0 right-0 z-10 overflow-hidden select-none"
            style={stageStyle}
            aria-hidden="true"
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
                    className={`danmaku-fixed absolute whitespace-nowrap font-semibold ${hasBg ? 'rounded-md px-2.5 py-0.5' : 'danmaku-stroke'}`}
                    style={{
                      ...(dmMode === 'top'
                        ? { top: `${lane * danmakuStage.lanePx}px` }
                        : { bottom: `${lane * danmakuStage.lanePx}px` }),
                      fontSize: `${danmakuStage.fontPx}px`,
                      color: resolvedTextColor,
                      background: hasBg ? hexToRgba(danmakuAppearance.bgColor, danmakuAppearance.bgOpacity) : 'transparent',
                      animationDuration: `${animDuration.toFixed(2)}s`,
                      animationDelay: `${animDelay.toFixed(2)}s`,
                      animationPlayState: paused ? 'paused' : 'running',
                    }}
                  >
                    {item.content}
                  </div>
                )
              }

              return (
                <div
                  key={`${danmakuSyncEpoch}:${item.id}`}
                  className={`danmaku-item absolute left-full whitespace-nowrap font-semibold ${hasBg ? 'rounded-md px-2.5 py-0.5' : 'danmaku-stroke'}`}
                  style={{
                    top: `${lane * danmakuStage.lanePx}px`,
                    fontSize: `${danmakuStage.fontPx}px`,
                    color: resolvedTextColor,
                    background: hasBg ? hexToRgba(danmakuAppearance.bgColor, danmakuAppearance.bgOpacity) : 'transparent',
                    animationDuration: `${animDuration.toFixed(2)}s`,
                    animationDelay: `${animDelay.toFixed(2)}s`,
                    animationPlayState: paused ? 'paused' : 'running',
                  }}
                >
                  {item.content}
                </div>
              )
            })}
          </div>
        )
      })()}

      {/* 快捷键 / 操作 OSD 提示 */}
      {ready && osdHint && (
        <div className="pointer-events-none absolute left-1/2 top-16 z-30 -translate-x-1/2 rounded-full border border-[var(--nv-player-border)] bg-[color-mix(in_srgb,var(--nv-player-canvas)_82%,transparent)] px-4 py-1.5 text-xs font-medium text-[var(--nv-player-text-primary)] shadow-[var(--nv-shadow-elevated)] backdrop-blur-md">
          {osdHint}
        </div>
      )}

      {/* 自动连播下一集浮层 */}
      {ready && autoNextPending && onNext && (
        <div className="absolute bottom-24 right-6 z-30 flex items-center gap-3 rounded-[var(--nv-radius-lg)] border border-[var(--nv-player-border)] bg-[color-mix(in_srgb,var(--nv-player-canvas)_90%,transparent)] px-4 py-3 shadow-[var(--nv-shadow-elevated)] backdrop-blur-xl">
          <div className="min-w-0">
            <div className="text-xs text-[var(--nv-player-text-tertiary)]">即将播放下一集</div>
            {nextTitle && <div className="max-w-[16rem] truncate text-sm font-medium text-[var(--nv-player-text-primary)]">{nextTitle}</div>}
          </div>
          <button
            type="button"
            onClick={() => {
              if (autoNextTimer.current) window.clearTimeout(autoNextTimer.current)
              setAutoNextPending(false)
              onNext()
            }}
            className="rounded-full bg-[var(--nv-player-accent)] px-3 py-1.5 text-xs font-medium text-white"
          >
            立即播放
          </button>
          <button
            type="button"
            onClick={() => {
              if (autoNextTimer.current) window.clearTimeout(autoNextTimer.current)
              setAutoNextPending(false)
            }}
            className="rounded-full border border-[var(--nv-player-border)] px-3 py-1.5 text-xs text-[var(--nv-player-text-secondary)]"
          >
            取消
          </button>
        </div>
      )}

      {!ready && (
        <div className="pointer-events-none absolute inset-0 z-20 flex flex-col items-center justify-center gap-3 bg-[var(--nv-player-canvas)] text-[var(--nv-player-text-tertiary)]">
          <Loader2 className="h-10 w-10 animate-spin text-[var(--nv-player-accent)]" aria-hidden="true" />
          <span className="text-sm">正在启动原生播放器...</span>
        </div>
      )}

      {/* 顶部栏 */}
      {ready && (
        <div
          className={`absolute left-0 right-0 top-0 z-20 flex items-center gap-3 px-4 py-3 transition-opacity duration-300 ${controlsVisible ? 'opacity-100' : 'pointer-events-none opacity-0'}`}
          style={{ background: 'linear-gradient(to bottom, color-mix(in srgb, var(--nv-player-canvas) 76%, transparent), transparent)' }}
          onDoubleClick={(event) => event.stopPropagation()}
        >
          {onBack && (
            <button type="button" onClick={onBack} className={CONTROL_CLASS} title="返回" aria-label="返回">
              ←
            </button>
          )}
          {title && (
            <div className="min-w-0 flex-1 truncate text-sm font-medium text-[var(--nv-player-text-primary)] drop-shadow">
              {title}
            </div>
          )}
          {videoInfo && videoInfo.width > 0 && (
            <div className="flex items-center gap-2">
              {videoInfo.hdr && videoInfo.hdr !== 'SDR' && (
                <span className="rounded-full border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] px-2 py-0.5 text-xs text-[var(--nv-player-accent)]">
                  {videoInfo.hdr}
                  {videoInfo.hdr_passthrough ? ' · 原色' : ''}
                </span>
              )}
              {(videoInfo.render_backend || renderBackend) && (
                <span className="hidden rounded-full border border-[var(--nv-player-border)] bg-[var(--nv-player-surface-subtle)] px-2 py-0.5 font-mono text-[11px] text-[var(--nv-player-text-tertiary)] sm:inline-flex">
                  {(videoInfo.render_backend || renderBackend).startsWith('gpu-next') ? 'gpu-next' : 'OpenGL'}
                </span>
              )}
              {speed !== 1 && (
                <span className="rounded-full border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] px-2 py-0.5 font-mono text-xs text-[var(--nv-player-accent)]">
                  {speed}×
                </span>
              )}
              <span className="rounded-full border border-[var(--nv-player-border)] bg-[var(--nv-player-surface-subtle)] px-2 py-0.5 font-mono text-xs text-[var(--nv-player-text-secondary)]">
                {videoInfo.height >= 2160 ? '4K' : videoInfo.height >= 1440 ? '2K' : videoInfo.height >= 1080 ? '1080p' : `${videoInfo.height}p`}
              </span>
            </div>
          )}
        </div>
      )}

      {/* 浮层选择器：音轨 / 字幕 / 章节 / 倍速 / 弹幕 */}
      {ready && picker === 'speed' && (
        <div
          className="absolute bottom-[5.75rem] right-4 z-30"
          onDoubleClick={(event) => event.stopPropagation()}
        >
          <div className="relative">
            <PlaybackSpeedPanel
              id="desktop-speed-panel"
              rate={speed}
              onSelect={(rate) => {
                void applySpeed(rate)
                setPicker(null)
              }}
              onStep={(rate) => void applySpeed(rate)}
              onClose={() => setPicker(null)}
            />
          </div>
        </div>
      )}

      {ready && (picker === 'audio' || picker === 'subtitle' || picker === 'chapter') && (
        <PlayerPicker
          kind={picker}
          audioTracks={audioTracks}
          subtitleTracks={subtitleTracks}
          localSidecars={localSidecars || []}
          mediaInfo={mediaInfo}
          subtitleDelay={subtitleDelay}
          canSearchSubtitle={Boolean(mediaId)}
          onAudio={(id) => void selectTrack('audio', id)}
          onSubtitle={(id) => void selectTrack('subtitle', id)}
          onExternalSubtitle={(sidecar) => void selectExternalSidecar(sidecar)}
          onShiftSubtitleDelay={(delta) => void shiftSubtitleDelay(delta)}
          onOpenSubtitleSearch={() => {
            setPicker(null)
            setShowSubtitleSearch(true)
          }}
          onChapter={(index) => void selectChapter(index)}
        />
      )}

      {ready && picker === 'enhance' && (
        <div
          className={PICKER_PANEL_CLASS}
          role="dialog"
          aria-label="画质与音效增强"
          onDoubleClick={(event) => event.stopPropagation()}
        >
          <div className="flex items-center justify-between border-b border-[var(--nv-player-border)] px-4 py-3">
            <div className="flex items-center gap-2 text-sm font-medium text-[var(--nv-player-text-primary)]">
              <Sparkles className="h-4 w-4 text-[var(--nv-player-accent)]" aria-hidden="true" />
              <span>画质与音效</span>
            </div>
            <span className="rounded-full border border-[var(--nv-player-border)] bg-[var(--nv-player-surface-soft)] px-2 py-0.5 font-mono text-[11px] text-[var(--nv-player-text-secondary)]">
              {videoInfo?.render_backend || renderBackend || 'libmpv'}
            </span>
          </div>

          <div className="max-h-[min(52vh,26rem)] space-y-3 overflow-y-auto p-3 text-xs">
            {/* 实时管线遥测 */}
            <div className="grid grid-cols-2 gap-1.5 rounded-lg border border-[var(--nv-player-border-subtle)] bg-[var(--nv-player-surface-soft)] p-2.5">
              <div>
                <div className="text-[10px] text-[var(--nv-player-text-faint)]">解码管线</div>
                <div className="mt-0.5 truncate font-mono text-[11px] text-[var(--nv-player-text-primary)]">
                  {formatHwdecLabel(videoInfo?.hwdec_current)}
                </div>
              </div>
              <div>
                <div className="text-[10px] text-[var(--nv-player-text-faint)]">动态范围</div>
                <div className="mt-0.5 truncate font-mono text-[11px] text-[var(--nv-player-text-primary)]">
                  {videoInfo?.hdr && videoInfo.hdr !== 'SDR'
                    ? `${videoInfo.hdr}${videoInfo.hdr_passthrough ? ' · 10-bit 原色' : ' · 色调映射'}`
                    : 'SDR · 精准色彩'}
                </div>
              </div>
            </div>

            {/* 暗部去色带 */}
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="font-medium text-[var(--nv-player-text-primary)]">暗部去色带 (Deband)</span>
                <span className="text-[11px] text-[var(--nv-player-text-tertiary)]">消除暗场断层与色块</span>
              </div>
              <div className="grid grid-cols-4 gap-1 rounded-lg border border-[var(--nv-player-border-subtle)] bg-[var(--nv-player-surface-soft)] p-1">
                {DEBAND_OPTIONS.map((opt) => (
                  <button
                    key={opt.value}
                    type="button"
                    onClick={() =>
                      void applyEnhancement(
                        { deband_level: opt.value },
                        opt.value === 'off' ? '暗部去色带：已关闭' : `暗部去色带：${opt.label}`,
                      )
                    }
                    className={`rounded-md py-1 text-[11px] font-medium transition-colors ${
                      debandLevel === opt.value
                        ? 'bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                        : 'text-[var(--nv-player-text-secondary)] hover:bg-[var(--nv-player-surface-hover)] hover:text-[var(--nv-player-text-primary)]'
                    }`}
                  >
                    {opt.label}
                  </button>
                ))}
              </div>
            </div>

            {/* 实时清晰度增强 */}
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="font-medium text-[var(--nv-player-text-primary)]">实时清晰度增强</span>
                <span className="text-[11px] text-[var(--nv-player-text-tertiary)]">EWA Lanczos + 边缘锐化</span>
              </div>
              <div className="grid grid-cols-4 gap-1 rounded-lg border border-[var(--nv-player-border-subtle)] bg-[var(--nv-player-surface-soft)] p-1">
                {SHARPEN_OPTIONS.map((opt) => (
                  <button
                    key={opt.value}
                    type="button"
                    onClick={() =>
                      void applyEnhancement(
                        { sharpen_level: opt.value },
                        opt.value === 'off' ? '清晰度增强：已关闭' : `清晰度增强：${opt.label}`,
                      )
                    }
                    className={`rounded-md py-1 text-[11px] font-medium transition-colors ${
                      sharpenLevel === opt.value
                        ? 'bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                        : 'text-[var(--nv-player-text-secondary)] hover:bg-[var(--nv-player-surface-hover)] hover:text-[var(--nv-player-text-primary)]'
                    }`}
                  >
                    {opt.label}
                  </button>
                ))}
              </div>
            </div>

            {/* 夜间人声增强 */}
            <div className="flex items-center justify-between gap-3 rounded-lg border border-[var(--nv-player-border-subtle)] bg-[var(--nv-player-surface-soft)] px-3 py-2.5">
              <div className="min-w-0">
                <div className="font-medium text-[var(--nv-player-text-primary)]">夜间人声增强</div>
                <div className="mt-0.5 text-[11px] text-[var(--nv-player-text-tertiary)]">
                  {audioPassthrough
                    ? '音频源码直通开启时将自动跳过滤镜'
                    : '抑制大动态爆炸轰鸣，温和提亮中频对白'}
                </div>
              </div>
              <button
                type="button"
                role="switch"
                aria-checked={nightMode}
                aria-label="夜间人声增强"
                onClick={() =>
                  void applyEnhancement(
                    { night_mode: !nightMode },
                    !nightMode ? '夜间人声增强：已开启' : '夜间人声增强：已关闭',
                  )
                }
                className={`relative inline-flex h-6 w-11 shrink-0 items-center rounded-full border transition-colors ${
                  nightMode
                    ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent)]'
                    : 'border-[var(--nv-player-border)] bg-[var(--nv-player-surface-subtle)]'
                }`}
              >
                <span
                  className={`inline-block h-4 w-4 rounded-full bg-white transition-transform ${
                    nightMode ? 'translate-x-5' : 'translate-x-1'
                  }`}
                />
              </button>
            </div>

            {/* 音频输出设备 */}
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="font-medium text-[var(--nv-player-text-primary)]">音频输出设备</span>
                {(audioPassthrough || audioExclusive) && (
                  <span className="rounded-full border border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] px-1.5 py-0.5 text-[10px] text-[var(--nv-player-accent)]">
                    {audioExclusive ? 'WASAPI 独占' : '源码直通'}
                  </span>
                )}
              </div>
              <select
                aria-label="音频输出设备"
                value={audioDevice}
                onChange={(e) => {
                  const nextDev = e.target.value
                  const label =
                    audioDevices.find((item) => item.name === nextDev)?.description ||
                    (nextDev === 'auto' ? '系统默认' : nextDev)
                  void applyEnhancement({ audio_device: nextDev }, `音频设备：${label}`)
                }}
                className="w-full rounded-lg border border-[var(--nv-player-border)] bg-[var(--nv-player-surface-soft)] px-2.5 py-1.5 text-xs text-[var(--nv-player-text-primary)] focus:border-[var(--nv-player-accent)] focus:outline-none"
              >
                {audioDevices.length > 0 ? (
                  audioDevices.map((dev) => (
                    <option key={dev.name} value={dev.name} className="bg-[var(--nv-player-canvas)] text-[var(--nv-player-text-primary)]">
                      {dev.description || dev.name}
                    </option>
                  ))
                ) : (
                  <option value="auto" className="bg-[var(--nv-player-canvas)] text-[var(--nv-player-text-primary)]">
                    自动选择系统默认设备
                  </option>
                )}
              </select>
            </div>
          </div>
        </div>
      )}

      {ready && picker === 'danmaku' && mediaId && (
        <div
          className={PICKER_PANEL_CLASS}
          role="dialog"
          aria-label="弹幕设置"
          onDoubleClick={(event) => event.stopPropagation()}
        >
          <div className="flex items-center justify-between border-b border-[var(--nv-player-border)] px-4 py-3">
            <div className="flex items-center gap-2 text-sm font-medium text-[var(--nv-player-text-primary)]">
              <MessageCircle className="h-4 w-4" aria-hidden="true" />
              <span>弹幕 ({danmakuItems.length})</span>
            </div>
            <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-[var(--nv-player-text-secondary)]">
              <span>{danmakuEnabled ? '已开启' : '已关闭'}</span>
              <input
                type="checkbox"
                checked={danmakuEnabled}
                onChange={(e) => setDanmakuEnabled(e.target.checked)}
              />
            </label>
          </div>

          <div className="max-h-[min(52vh,26rem)] space-y-3 overflow-y-auto p-3">
            <form
              className="flex items-center gap-1.5"
              onSubmit={(e) => {
                e.preventDefault()
                void handleSendDanmaku()
              }}
            >
              <input
                type="text"
                value={danmakuDraft}
                onChange={(e) => setDanmakuDraft(e.target.value)}
                onKeyDown={(e) => e.stopPropagation()}
                placeholder="发一条实时弹幕..."
                className="min-w-0 flex-1 rounded-lg border border-[var(--nv-player-border)] bg-[var(--nv-player-surface-soft)] px-2.5 py-1.5 text-xs text-[var(--nv-player-text-primary)] placeholder:text-[var(--nv-player-text-faint)] focus:border-[var(--nv-player-accent)] focus:outline-none"
              />
              <button
                type="submit"
                disabled={danmakuSending || !danmakuDraft.trim()}
                className="inline-flex h-7 items-center gap-1 rounded-lg bg-[var(--nv-player-accent)] px-2.5 text-xs font-medium text-white disabled:opacity-50"
              >
                <Send className="h-3 w-3" aria-hidden="true" />
                发送
              </button>
            </form>

            <DanmakuSourceControls
              mediaId={mediaId}
              defaultKeyword={title || ''}
              binding={danmakuBinding}
              offsetSeconds={danmakuOffset}
              hasDanmaku={danmakuItems.length > 0}
              onApplied={applyDanmakuResponse}
              onOffsetChange={handleDanmakuOffsetChange}
            />

            <div className="space-y-2 rounded-lg border border-[var(--nv-player-border-subtle)] bg-[var(--nv-player-surface-soft)] p-2.5 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[var(--nv-player-text-secondary)]">不透明度</span>
                <input
                  type="range"
                  min={0.3}
                  max={1}
                  step={0.05}
                  value={danmakuLayout.opacity}
                  onChange={(e) => updateDanmakuLayout({ opacity: Number(e.target.value) })}
                  className="w-32"
                />
                <span className="w-9 text-right font-mono text-[11px] text-[var(--nv-player-text-tertiary)]">
                  {Math.round(danmakuLayout.opacity * 100)}%
                </span>
              </div>
              <div className="flex items-center justify-between gap-2">
                <span className="text-[var(--nv-player-text-secondary)]">显示区域</span>
                <div className="flex gap-1">
                  {[
                    { label: '1/3', val: 0.35 },
                    { label: '半屏', val: 0.55 },
                    { label: '3/4', val: 0.78 },
                    { label: '满屏', val: 0.95 },
                  ].map((opt) => (
                    <button
                      key={opt.label}
                      type="button"
                      onClick={() => updateDanmakuLayout({ areaRatio: opt.val })}
                      className={`rounded px-2 py-0.5 text-[11px] ${
                        Math.abs(danmakuLayout.areaRatio - opt.val) < 0.08
                          ? 'bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                          : 'text-[var(--nv-player-text-secondary)] hover:bg-[var(--nv-player-surface-hover)]'
                      }`}
                    >
                      {opt.label}
                    </button>
                  ))}
                </div>
              </div>
              <div className="flex items-center justify-between gap-2">
                <span className="text-[var(--nv-player-text-secondary)]">字号</span>
                <div className="flex gap-1">
                  {[
                    { label: '小', val: 0.85 },
                    { label: '标准', val: 1 },
                    { label: '大', val: 1.2 },
                  ].map((opt) => (
                    <button
                      key={opt.label}
                      type="button"
                      onClick={() => updateDanmakuLayout({ fontScale: opt.val })}
                      className={`rounded px-2 py-0.5 text-[11px] ${
                        Math.abs(danmakuLayout.fontScale - opt.val) < 0.05
                          ? 'bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                          : 'text-[var(--nv-player-text-secondary)] hover:bg-[var(--nv-player-surface-hover)]'
                      }`}
                    >
                      {opt.label}
                    </button>
                  ))}
                </div>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* 在线搜索字幕弹窗 */}
      {ready && showSubtitleSearch && mediaId && (
        <div
          className="absolute inset-0 z-40 flex items-center justify-center p-4"
          onDoubleClick={(event) => event.stopPropagation()}
        >
          <SubtitleSearchPanel
            mediaId={mediaId}
            title={title}
            year={mediaYear}
            type={mediaType}
            onClose={() => setShowSubtitleSearch(false)}
            onDownloaded={async (downloaded?: SubtitleDownloadResult) => {
              await reloadLocalSidecars()
              if (downloaded?.file_path) {
                const absUrl = resolveExternalSubtitleUrl(downloaded.file_path)
                if (absUrl) {
                  manualSubtitleRef.current = true
                  setManualSubtitle(true)
                  await command('sub-add', [
                    absUrl,
                    'select',
                    downloaded.file_name || '在线字幕',
                    downloaded.language || 'und',
                  ])
                  scheduleMediaInfoRefresh()
                  showOsd('已加载下载的字幕')
                }
              }
              setShowSubtitleSearch(false)
            }}
          />
        </div>
      )}

      {/* 底部控制栏 */}
      {ready && (
        <div
          className={`absolute bottom-0 left-0 right-0 z-20 px-4 py-3 transition-opacity duration-300 ${controlsVisible ? 'opacity-100' : 'pointer-events-none opacity-0'}`}
          style={{ background: 'linear-gradient(to top, color-mix(in srgb, var(--nv-player-canvas) 82%, transparent), transparent)' }}
          onDoubleClick={(event) => event.stopPropagation()}
        >
          {videoInfo && videoInfo.duration > 0 && (
            <div className="mb-2 flex select-none items-center gap-3 font-mono text-xs text-[var(--nv-player-text-secondary)]">
              <span className="w-14 text-right tabular-nums">{formatTime(currentPosition)}</span>
              <input
                type="range"
                min={0}
                max={Math.max(1, videoInfo.duration)}
                step={0.1}
                value={currentPosition}
                onPointerDown={() => {
                  seekingRef.current = true
                  setSeeking(true)
                }}
                onChange={(event) => {
                  const val = Number(event.target.value)
                  seekPreviewRef.current = val
                  setSeekPreview(val)
                  if (!seekingRef.current) {
                    // 键盘方向键或直接点击跳点时立即生效
                    void seekAbsolute(val)
                  }
                }}
                onPointerUp={async (event) => {
                  const val = Number((event.target as HTMLInputElement).value)
                  seekingRef.current = false
                  seekPreviewRef.current = null
                  await seekAbsolute(val)
                  setSeeking(false)
                  setSeekPreview(null)
                }}
                className="player-volume-slider h-1.5 flex-1 cursor-pointer appearance-none"
                style={{
                  background: `linear-gradient(to right, var(--nv-player-accent) 0%, var(--nv-player-accent) ${progressPercent}%, color-mix(in srgb, var(--nv-player-text-primary) 18%, transparent) ${progressPercent}%, color-mix(in srgb, var(--nv-player-text-primary) 18%, transparent) 100%)`,
                }}
                aria-label="播放进度"
              />
              <span className="w-14 tabular-nums text-[var(--nv-player-text-tertiary)]">{formatTime(videoInfo.duration)}</span>
            </div>
          )}

          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => void togglePause()}
              className={`${CONTROL_CLASS} h-10 w-10`}
              title={paused ? '播放' : '暂停'}
              aria-label={paused ? '播放' : '暂停'}
            >
              {paused ? <Play className="h-5 w-5" aria-hidden="true" /> : <Pause className="h-5 w-5" aria-hidden="true" />}
            </button>

            <button
              type="button"
              onClick={() => void seekRelative(-prefs.seekStep)}
              className={CONTROL_CLASS}
              title={`快退 ${prefs.seekStep} 秒`}
              aria-label={`快退 ${prefs.seekStep} 秒`}
            >
              <RotateCcw className="h-4 w-4" aria-hidden="true" />
            </button>

            <button
              type="button"
              onClick={() => void seekRelative(prefs.seekStep)}
              className={CONTROL_CLASS}
              title={`快进 ${prefs.seekStep} 秒`}
              aria-label={`快进 ${prefs.seekStep} 秒`}
            >
              <RotateCw className="h-4 w-4" aria-hidden="true" />
            </button>

            {onNext && (
              <button
                type="button"
                onClick={onNext}
                className={CONTROL_CLASS}
                title={nextTitle ? `下一集：${nextTitle}` : '下一集 (N)'}
                aria-label="下一集"
              >
                <SkipForward className="h-4 w-4" aria-hidden="true" />
              </button>
            )}

            <button
              type="button"
              onClick={() => void toggleMute()}
              className={CONTROL_CLASS}
              title={muted ? '取消静音' : '静音'}
              aria-label={muted ? '取消静音' : '静音'}
            >
              {muted ? <VolumeX className="h-4 w-4" aria-hidden="true" /> : <Volume2 className="h-4 w-4" aria-hidden="true" />}
            </button>
            <input
              type="range"
              min={0}
              max={100}
              value={muted ? 0 : volume}
              onChange={(event) => void onVolumeChange(Number(event.target.value))}
              className="player-volume-slider w-24 cursor-pointer appearance-none"
              style={{
                background: `linear-gradient(to right, var(--nv-player-accent) ${muted ? 0 : volume}%, color-mix(in srgb, var(--nv-player-text-primary) 18%, transparent) ${muted ? 0 : volume}%)`,
              }}
              aria-label="音量"
            />

            <div className="flex-1" />

            {mediaId && (
              <button
                type="button"
                onClick={() => togglePicker('danmaku')}
                className={`${CONTROL_CLASS} ${picker === 'danmaku' || (danmakuEnabled && danmakuItems.length > 0) ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]' : ''}`}
                title="弹幕"
                aria-label="弹幕设置"
                aria-expanded={picker === 'danmaku'}
              >
                <MessageCircle className="h-4 w-4" aria-hidden="true" />
              </button>
            )}

            {audioTracks.length > 0 && (
              <button
                type="button"
                onClick={() => togglePicker('audio')}
                className={`${CONTROL_CLASS} ${picker === 'audio' ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]' : ''}`}
                title="音轨"
                aria-label="选择音轨"
                aria-expanded={picker === 'audio'}
              >
                <AudioLines className="h-4 w-4" aria-hidden="true" />
              </button>
            )}

            <button
              type="button"
              onClick={() => togglePicker('subtitle')}
              className={`${CONTROL_CLASS} ${picker === 'subtitle' ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]' : ''}`}
              title="字幕"
              aria-label="选择字幕"
              aria-expanded={picker === 'subtitle'}
            >
              <Subtitles className="h-4 w-4" aria-hidden="true" />
            </button>

            {mediaInfo.chapters.length > 0 && (
              <button
                type="button"
                onClick={() => togglePicker('chapter')}
                className={`${CONTROL_CLASS} ${picker === 'chapter' ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]' : ''}`}
                title="章节"
                aria-label="选择章节"
                aria-expanded={picker === 'chapter'}
              >
                <ListVideo className="h-4 w-4" aria-hidden="true" />
              </button>
            )}

            <button
              type="button"
              onClick={() => togglePicker('enhance')}
              className={`${CONTROL_CLASS} ${
                picker === 'enhance' || debandLevel !== 'off' || sharpenLevel !== 'off' || nightMode
                  ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                  : ''
              }`}
              title="画质与音效增强"
              aria-label="画质与音效增强"
              aria-expanded={picker === 'enhance'}
            >
              <Sparkles className="h-4 w-4" aria-hidden="true" />
            </button>

            <button
              type="button"
              onClick={() => togglePicker('speed')}
              className={`inline-flex h-9 items-center gap-1 rounded-full border px-2.5 text-xs font-medium backdrop-blur-md transition ${
                picker === 'speed' || speed !== 1
                  ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                  : 'border-[var(--nv-player-border)] bg-[var(--nv-player-surface-soft)] text-[var(--nv-player-text-primary)] hover:bg-[var(--nv-player-surface-hover)]'
              }`}
              title="播放倍速 (, / .)"
              aria-label="播放倍速"
              aria-expanded={picker === 'speed'}
            >
              <Gauge className="h-3.5 w-3.5" aria-hidden="true" />
              <span className="font-mono">{speed === 1 ? '倍速' : `${speed}×`}</span>
            </button>

            <button
              type="button"
              onClick={cycleFitMode}
              className="inline-flex h-9 items-center rounded-full border border-[var(--nv-player-border)] bg-[var(--nv-player-surface-soft)] px-3 text-xs font-medium text-[var(--nv-player-text-primary)] backdrop-blur-md transition hover:bg-[var(--nv-player-surface-hover)]"
              title="切换画面适配模式（适应 / 填充 / 拉伸）"
              aria-label="切换画面适配模式"
            >
              {fitMode === 'fit' ? '适应' : fitMode === 'fill' ? '填充' : '拉伸'}
            </button>

            <button
              type="button"
              onClick={() => void togglePip()}
              className={`${CONTROL_CLASS} ${isPip ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]' : ''}`}
              title={isPip ? '退出画中画' : '画中画'}
              aria-label={isPip ? '退出画中画' : '画中画'}
            >
              <PictureInPicture2 className="h-4 w-4" aria-hidden="true" />
            </button>

            <button
              type="button"
              onClick={() => void toggleFullscreen()}
              className={CONTROL_CLASS}
              title={isFullscreen ? '退出全屏' : '全屏'}
              aria-label={isFullscreen ? '退出全屏' : '全屏'}
            >
              {isFullscreen ? <Minimize className="h-4 w-4" aria-hidden="true" /> : <Maximize className="h-4 w-4" aria-hidden="true" />}
            </button>
          </div>
        </div>
      )}
    </div>
  )
}

function PlayerPicker({
  kind,
  audioTracks,
  subtitleTracks,
  localSidecars,
  mediaInfo,
  subtitleDelay,
  canSearchSubtitle,
  onAudio,
  onSubtitle,
  onExternalSubtitle,
  onShiftSubtitleDelay,
  onOpenSubtitleSearch,
  onChapter,
}: {
  kind: 'audio' | 'subtitle' | 'chapter'
  audioTracks: PlayerTrack[]
  subtitleTracks: PlayerTrack[]
  localSidecars: ExternalSubtitle[]
  mediaInfo: PlayerMediaInfo
  subtitleDelay: number
  canSearchSubtitle: boolean
  onAudio: (id: number) => void
  onSubtitle: (id: number | 'no') => void
  onExternalSubtitle: (sidecar: ExternalSubtitle) => void
  onShiftSubtitleDelay: (delta: number | null) => void
  onOpenSubtitleSearch: () => void
  onChapter: (index: number) => void
}) {
  const title = kind === 'audio' ? '音轨' : kind === 'subtitle' ? '字幕' : '章节'

  return (
    <div className={PICKER_PANEL_CLASS} role="dialog" aria-label={`选择${title}`} onDoubleClick={(event) => event.stopPropagation()}>
      <div className="flex items-center justify-between border-b border-[var(--nv-player-border)] px-4 py-3">
        <div className="flex items-center gap-2 text-sm font-medium text-[var(--nv-player-text-primary)]">
          {kind === 'audio' ? (
            <AudioLines className="h-4 w-4" aria-hidden="true" />
          ) : kind === 'subtitle' ? (
            <Subtitles className="h-4 w-4" aria-hidden="true" />
          ) : (
            <ListVideo className="h-4 w-4" aria-hidden="true" />
          )}
          {title}
        </div>
        <ChevronUp className="h-4 w-4 text-[var(--nv-player-text-tertiary)]" aria-hidden="true" />
      </div>

      <div className="max-h-[min(52vh,26rem)] overflow-y-auto p-2">
        {kind === 'audio' &&
          audioTracks.map((track, index) => (
            <TrackOption
              key={`audio-${track.id}-${index}`}
              track={track}
              index={index}
              fallback="音轨"
              onClick={() => onAudio(track.id)}
            />
          ))}

        {kind === 'subtitle' && (
          <>
            <PickerOption
              selected={!subtitleTracks.some((track) => track.selected)}
              title="关闭字幕"
              subtitle="不显示字幕"
              onClick={() => onSubtitle('no')}
            />
            {subtitleTracks.map((track, index) => (
              <TrackOption
                key={`sub-${track.id}-${index}`}
                track={track}
                index={index}
                fallback="字幕"
                onClick={() => onSubtitle(track.id)}
              />
            ))}

            {localSidecars.length > 0 && (
              <div className="mt-2 border-t border-[var(--nv-player-border-subtle)] pt-2">
                <div className="px-3 py-1 text-[10px] font-semibold uppercase tracking-wider text-[var(--nv-player-text-faint)]">
                  服务端外挂字幕
                </div>
                {localSidecars.map((sidecar) => {
                  const matchedTrack = subtitleTracks.find(
                    (track) => track.external && track.title === sidecar.filename,
                  )
                  return (
                    <PickerOption
                      key={`sidecar-${sidecar.path}`}
                      selected={Boolean(matchedTrack?.selected)}
                      title={sidecar.filename}
                      subtitle={formatLanguage(sidecar.language) || '外挂字幕'}
                      onClick={() => onExternalSubtitle(sidecar)}
                    />
                  )
                })}
              </div>
            )}

            <div className="mt-2 space-y-2 border-t border-[var(--nv-player-border-subtle)] px-2 pt-2.5">
              <div className="flex items-center justify-between gap-2 text-xs">
                <span className="text-[var(--nv-player-text-secondary)]">时间偏移</span>
                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    onClick={() => onShiftSubtitleDelay(-0.5)}
                    className="rounded border border-[var(--nv-player-border)] px-2 py-0.5 font-mono text-[11px] text-[var(--nv-player-text-secondary)] hover:text-[var(--nv-player-text-primary)]"
                  >
                    -0.5s
                  </button>
                  <button
                    type="button"
                    onClick={() => onShiftSubtitleDelay(null)}
                    className="min-w-[46px] rounded border border-[var(--nv-player-border)] px-2 py-0.5 font-mono text-[11px] text-[var(--nv-player-accent)]"
                    title="归零偏移"
                  >
                    {subtitleDelay > 0 ? `+${subtitleDelay.toFixed(1)}s` : `${subtitleDelay.toFixed(1)}s`}
                  </button>
                  <button
                    type="button"
                    onClick={() => onShiftSubtitleDelay(0.5)}
                    className="rounded border border-[var(--nv-player-border)] px-2 py-0.5 font-mono text-[11px] text-[var(--nv-player-text-secondary)] hover:text-[var(--nv-player-text-primary)]"
                  >
                    +0.5s
                  </button>
                </div>
              </div>

              {canSearchSubtitle && (
                <button
                  type="button"
                  onClick={onOpenSubtitleSearch}
                  className="flex w-full items-center justify-between rounded-[var(--nv-radius-control)] border border-[var(--nv-player-border)] bg-[var(--nv-player-surface-soft)] px-3 py-2 text-xs text-[var(--nv-player-text-primary)] transition hover:bg-[var(--nv-player-surface-hover)]"
                >
                  <span className="flex items-center gap-2">
                    <Search className="h-3.5 w-3.5 text-[var(--nv-player-accent)]" aria-hidden="true" />
                    在线搜索并下载字幕
                  </span>
                  <ChevronRight className="h-3.5 w-3.5 text-[var(--nv-player-text-tertiary)]" aria-hidden="true" />
                </button>
              )}
            </div>
          </>
        )}

        {kind === 'chapter' &&
          mediaInfo.chapters.map((chapter) => (
            <PickerOption
              key={`chapter-${chapter.index}`}
              selected={chapter.index === mediaInfo.current_chapter}
              title={chapter.title}
              subtitle={formatTime(chapter.time)}
              onClick={() => onChapter(chapter.index)}
            />
          ))}

        {kind === 'audio' && audioTracks.length === 0 && <EmptyPicker text="没有可用音轨" />}
        {kind === 'chapter' && mediaInfo.chapters.length === 0 && <EmptyPicker text="当前视频没有章节" />}
      </div>
    </div>
  )
}

function TrackOption({
  track,
  index,
  fallback,
  onClick,
}: {
  track: PlayerTrack
  index: number
  fallback: string
  onClick: () => void
}) {
  const details = [
    formatLanguage(track.language),
    track.codec_desc || track.codec?.toUpperCase(),
    track.external ? '外挂' : '',
    track.forced ? '强制' : '',
    track.is_default ? '默认' : '',
  ].filter(Boolean)

  return (
    <PickerOption
      selected={track.selected}
      title={track.title || `${fallback} ${index + 1}`}
      subtitle={details.join(' · ') || track.codec || undefined}
      onClick={onClick}
    />
  )
}

function PickerOption({
  selected,
  title,
  subtitle,
  onClick,
}: {
  selected: boolean
  title: string
  subtitle?: string
  onClick: () => void
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={`flex w-full items-center gap-3 rounded-[var(--nv-radius-control)] px-3 py-2.5 text-left transition-colors ${selected ? 'bg-[var(--nv-player-accent-soft)]' : 'hover:bg-[var(--nv-player-surface-hover)]'}`}
      aria-pressed={selected}
    >
      <span
        className={`grid h-5 w-5 shrink-0 place-items-center rounded-full border ${selected ? 'border-[var(--nv-player-accent-border)] text-[var(--nv-player-accent)]' : 'border-[var(--nv-player-border)] text-transparent'}`}
      >
        <Check className="h-3.5 w-3.5" aria-hidden="true" />
      </span>
      <span className="min-w-0 flex-1">
        <span
          className={`block truncate text-sm ${selected ? 'font-medium text-[var(--nv-player-text-primary)]' : 'text-[var(--nv-player-text-secondary)]'}`}
        >
          {title}
        </span>
        {subtitle && <span className="mt-0.5 block truncate text-xs text-[var(--nv-player-text-tertiary)]">{subtitle}</span>}
      </span>
    </button>
  )
}

function EmptyPicker({ text }: { text: string }) {
  return <div className="px-3 py-8 text-center text-sm text-[var(--nv-player-text-tertiary)]">{text}</div>
}

const DesktopPlayer = forwardRef<DesktopPlayerHandle, Props>(DesktopPlayerInner)
DesktopPlayer.displayName = 'DesktopPlayer'

export default DesktopPlayer

function formatTime(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return '00:00'
  const s = Math.floor(seconds % 60)
  const m = Math.floor((seconds / 60) % 60)
  const h = Math.floor(seconds / 3600)
  const pad = (value: number) => String(value).padStart(2, '0')
  return h > 0 ? `${pad(h)}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`
}

function formatLanguage(language: string): string {
  const normalized = language.trim().toLowerCase()
  if (!normalized) return ''
  const known: Record<string, string> = {
    chi: '中文',
    zho: '中文',
    cmn: '中文',
    eng: '英语',
    en: '英语',
    jpn: '日语',
    ja: '日语',
    kor: '韩语',
    ko: '韩语',
    yue: '粤语',
    fra: '法语',
    fre: '法语',
    deu: '德语',
    ger: '德语',
    spa: '西班牙语',
  }
  return known[normalized] || language.toUpperCase()
}

export const desktopPlayerControl = {
  togglePause(sessionId = 'main-player') {
    return desktop.playerCommand({ sessionId, command: 'cycle', args: ['pause'] })
  },
  seek(sessionId: string, seconds: number, absolute = false) {
    return desktop.playerCommand({ sessionId, command: 'seek', args: [String(seconds), absolute ? 'absolute' : 'relative'] })
  },
  setVolume(sessionId: string, value: number) {
    return desktop.playerSetProperty({ sessionId, name: 'volume', value: String(value) })
  },
  setMute(sessionId: string, mute: boolean) {
    return desktop.playerSetProperty({ sessionId, name: 'mute', value: mute ? 'yes' : 'no' })
  },
  setSubtitle(sessionId: string, sid: number | 'no') {
    return desktop.playerSetProperty({ sessionId, name: 'sid', value: String(sid) })
  },
  setAudioTrack(sessionId: string, aid: number | 'no') {
    return desktop.playerSetProperty({ sessionId, name: 'aid', value: String(aid) })
  },
  setChapter(sessionId: string, chapter: number) {
    return desktop.playerSetProperty({ sessionId, name: 'chapter', value: String(chapter) })
  },
}
