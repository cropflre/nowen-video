import { useAuthStore } from '@/stores/auth'
import { desktop } from '@/platform/desktop/bridge'
import type { ErrorBreadcrumb, ErrorLogLevel } from '@/types/errorLogs'

const APP_VERSION = import.meta.env.VITE_APP_VERSION || '0.1.0'
const DISABLED_MODES = new Set(['demo', 'cloudflare'])
const SESSION_ID_KEY = 'nowen-error-session-id'
const MAX_BREADCRUMBS = 35
const MAX_QUEUE_SIZE = 30
const FLUSH_DELAY_MS = 600
const DEDUPE_WINDOW_MS = 5000

export interface ClientErrorReportInput {
  source?: 'frontend' | 'player'
  category?: string
  level?: ErrorLogLevel
  error_code?: string
  title?: string
  message: string
  stack_trace?: string
  component_stack?: string
  caller?: string
  function_name?: string
  request_id?: string
  method?: string
  path?: string
  query?: string
  status_code?: number
  latency_ms?: number
  request_body?: string
  response_body?: string
  media_id?: string
  media_title?: string
  library_id?: string
  context?: Record<string, unknown>
}

interface OutgoingEvent extends ClientErrorReportInput {
  session_id: string
  client_platform: string
  app_version: string
  page_url: string
  breadcrumbs: ErrorBreadcrumb[]
  client_env: Record<string, unknown>
  occurred_at: string
}

const breadcrumbs: ErrorBreadcrumb[] = []
const queue: OutgoingEvent[] = []
const recentDedupe = new Map<string, number>()

let flushTimer: number | null = null
let installed = false
let sending = false
let cachedSessionId = ''

export function isErrorReportingEnabled(): boolean {
  return typeof window !== 'undefined' && !DISABLED_MODES.has(import.meta.env.MODE)
}

export function getClientPlatform(): string {
  if (typeof window === 'undefined') return 'web'
  if (desktop.isDesktop) return 'desktop'
  const ua = navigator.userAgent || ''
  if (/Android/i.test(ua)) return 'android'
  if (/iPhone|iPad|iPod|Mobile/i.test(ua)) return 'mobile'
  return 'web'
}

export function getErrorSessionId(): string {
  if (cachedSessionId) return cachedSessionId
  try {
    const existing = sessionStorage.getItem(SESSION_ID_KEY)
    if (existing) {
      cachedSessionId = existing
      return existing
    }
    const next = generateClientId('sess')
    sessionStorage.setItem(SESSION_ID_KEY, next)
    cachedSessionId = next
    return next
  } catch {
    cachedSessionId = generateClientId('sess')
    return cachedSessionId
  }
}

export function generateClientId(prefix = 'req'): string {
  const rand = typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
    ? crypto.randomUUID().replace(/-/g, '').slice(0, 16)
    : `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10)}`
  return `${prefix}_${rand}`
}

export function sanitizeUrlForLog(rawUrl: string): string {
  if (!rawUrl) return ''
  try {
    const base = typeof window !== 'undefined' ? window.location.origin : 'http://localhost'
    const parsed = new URL(rawUrl, base)
    const sensitive = ['token', 'api_key', 'apikey', 'password', 'pwd', 'secret', 'cookie', 'sig', 'authorization']
    for (const key of Array.from(parsed.searchParams.keys())) {
      const lower = key.toLowerCase()
      if (sensitive.some((frag) => lower.includes(frag))) {
        parsed.searchParams.set(key, '[REDACTED]')
      }
    }
    if (rawUrl.startsWith('/')) {
      return `${parsed.pathname}${parsed.search}`
    }
    return `${parsed.origin}${parsed.pathname}${parsed.search}`
  } catch {
    return rawUrl.replace(/((?:token|api_key|password|secret|cookie)=)[^&]+/gi, '$1[REDACTED]')
  }
}

export function addBreadcrumb(
  type: ErrorBreadcrumb['type'],
  category: string,
  message: string,
  data?: Record<string, unknown>,
  level: ErrorBreadcrumb['level'] = 'info',
): void {
  const entry: ErrorBreadcrumb = {
    timestamp: new Date().toISOString(),
    type,
    category,
    message: truncate(message, 260),
    level,
    ...(data ? { data } : {}),
  }
  breadcrumbs.push(entry)
  if (breadcrumbs.length > MAX_BREADCRUMBS) {
    breadcrumbs.splice(0, breadcrumbs.length - MAX_BREADCRUMBS)
  }
}

export function getRecentBreadcrumbs(): ErrorBreadcrumb[] {
  return breadcrumbs.slice()
}

export function collectClientEnv(): Record<string, unknown> {
  if (typeof window === 'undefined') return {}
  const nav = navigator as Navigator & {
    connection?: { effectiveType?: string; downlink?: number; rtt?: number; saveData?: boolean }
    deviceMemory?: number
    standalone?: boolean
  }
  const perf = performance as Performance & {
    memory?: { usedJSHeapSize: number; totalJSHeapSize: number; jsHeapSizeLimit: number }
  }
  const env: Record<string, unknown> = {
    app_version: APP_VERSION,
    mode: import.meta.env.MODE,
    platform: getClientPlatform(),
    language: nav.language,
    languages: Array.isArray(nav.languages) ? nav.languages.slice(0, 4) : undefined,
    online: nav.onLine,
    cookie_enabled: nav.cookieEnabled,
    hardware_concurrency: nav.hardwareConcurrency,
    device_memory_gb: nav.deviceMemory,
    viewport: `${window.innerWidth}x${window.innerHeight}`,
    screen: `${window.screen?.width || 0}x${window.screen?.height || 0}`,
    dpr: window.devicePixelRatio || 1,
    visibility_state: document.visibilityState,
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
    standalone_pwa: Boolean(nav.standalone || window.matchMedia?.('(display-mode: standalone)').matches),
    theme: document.documentElement.getAttribute('data-theme') || '',
  }
  if (nav.connection) {
    env.network = {
      effective_type: nav.connection.effectiveType,
      downlink_mbps: nav.connection.downlink,
      rtt_ms: nav.connection.rtt,
      save_data: nav.connection.saveData,
    }
  }
  if (perf.memory) {
    env.js_heap = {
      used_mb: Math.round((perf.memory.usedJSHeapSize / 1048576) * 100) / 100,
      total_mb: Math.round((perf.memory.totalJSHeapSize / 1048576) * 100) / 100,
      limit_mb: Math.round((perf.memory.jsHeapSizeLimit / 1048576) * 100) / 100,
    }
  }
  return env
}

export function reportClientError(input: ClientErrorReportInput): void {
  if (!isErrorReportingEnabled()) return
  const message = truncate((input.message || '').trim(), 4000)
  const title = truncate((input.title || '').trim(), 240)
  if (!message && !title) return

  // 客户端短时间防重复刷屏
  const dedupeKey = `${input.source || 'frontend'}|${input.error_code || ''}|${input.status_code || 0}|${input.path || ''}|${message.slice(0, 120)}`
  const now = Date.now()
  const prev = recentDedupe.get(dedupeKey)
  if (prev && now - prev < DEDUPE_WINDOW_MS) {
    return
  }
  recentDedupe.set(dedupeKey, now)
  if (recentDedupe.size > 120) {
    for (const [k, ts] of recentDedupe.entries()) {
      if (now - ts > DEDUPE_WINDOW_MS * 2) recentDedupe.delete(k)
    }
  }

  const pageUrl = typeof window !== 'undefined'
    ? sanitizeUrlForLog(`${window.location.pathname}${window.location.search}${window.location.hash}`)
    : ''

  const event: OutgoingEvent = {
    ...input,
    source: input.source || 'frontend',
    level: input.level || 'error',
    title: title || message.split('\n')[0].slice(0, 160),
    message: message || title,
    path: input.path ? sanitizeUrlForLog(input.path) : pageUrl,
    session_id: getErrorSessionId(),
    client_platform: getClientPlatform(),
    app_version: APP_VERSION,
    page_url: pageUrl,
    breadcrumbs: getRecentBreadcrumbs(),
    client_env: collectClientEnv(),
    occurred_at: new Date().toISOString(),
  }

  queue.push(event)
  if (queue.length > MAX_QUEUE_SIZE) {
    queue.splice(0, queue.length - MAX_QUEUE_SIZE)
  }

  if (event.level === 'fatal' || queue.length >= 8) {
    void flushErrorQueue(event.level === 'fatal')
    return
  }
  if (flushTimer === null) {
    flushTimer = window.setTimeout(() => {
      flushTimer = null
      void flushErrorQueue(false)
    }, FLUSH_DELAY_MS)
  }
}

export function reportApiError(info: {
  method: string
  url: string
  status?: number
  latencyMs?: number
  requestId?: string
  errorCode?: string
  message: string
  responseBody?: string
  context?: Record<string, unknown>
}): void {
  const cleanUrl = sanitizeUrlForLog(info.url)
  if (cleanUrl.includes('/error-logs/report')) return

  const status = info.status || 0
  const level: ErrorLogLevel = status === 0 || status >= 500 ? 'error' : 'warn'
  addBreadcrumb(
    'http',
    'api',
    `${info.method.toUpperCase()} ${cleanUrl} → ${status || 'NETWORK_ERROR'} (${info.latencyMs ?? 0}ms)`,
    { request_id: info.requestId, error: info.message },
    level === 'error' ? 'error' : 'warn',
  )

  reportClientError({
    source: 'frontend',
    category: status === 0 ? 'network' : 'api',
    level,
    error_code: info.errorCode || (status ? `HTTP_${status}` : 'NETWORK_ERROR'),
    title: `接口请求失败 ${info.method.toUpperCase()} ${cleanUrl}${status ? ` (HTTP ${status})` : ''}`,
    message: info.message,
    request_id: info.requestId,
    method: info.method.toUpperCase(),
    path: cleanUrl,
    status_code: status,
    latency_ms: info.latencyMs,
    response_body: info.responseBody ? truncate(info.responseBody, 3000) : undefined,
    context: info.context,
  })
}

export function reportPlayerError(info: {
  mediaId?: string
  mediaTitle?: string
  mode?: string
  errorCode: string
  title: string
  message: string
  level?: ErrorLogLevel
  videoElement?: HTMLVideoElement | null
  context?: Record<string, unknown>
}): void {
  const videoState = info.videoElement ? snapshotVideoElement(info.videoElement) : undefined
  const mergedContext: Record<string, unknown> = {
    playback_mode: info.mode || '',
    ...(videoState ? { video_element: videoState } : {}),
    ...(info.context || {}),
  }

  addBreadcrumb(
    'player',
    'playback',
    `[${info.mode || 'player'}] ${info.title}: ${info.message}`,
    { media_id: info.mediaId, error_code: info.errorCode },
    'error',
  )

  reportClientError({
    source: 'player',
    category: 'playback',
    level: info.level || 'error',
    error_code: info.errorCode,
    title: info.title,
    message: info.message,
    media_id: info.mediaId,
    media_title: info.mediaTitle,
    context: mergedContext,
  })
}

function snapshotVideoElement(video: HTMLVideoElement): Record<string, unknown> {
  const buffered: string[] = []
  try {
    for (let i = 0; i < Math.min(video.buffered.length, 6); i += 1) {
      buffered.push(`${video.buffered.start(i).toFixed(1)}-${video.buffered.end(i).toFixed(1)}s`)
    }
  } catch {
    /* ignore */
  }
  return {
    current_src: sanitizeUrlForLog(video.currentSrc || video.src || ''),
    ready_state: video.readyState,
    network_state: video.networkState,
    current_time: Number.isFinite(video.currentTime) ? Number(video.currentTime.toFixed(2)) : 0,
    duration: Number.isFinite(video.duration) ? Number(video.duration.toFixed(2)) : 0,
    paused: video.paused,
    ended: video.ended,
    muted: video.muted,
    playback_rate: video.playbackRate,
    video_width: video.videoWidth,
    video_height: video.videoHeight,
    buffered,
    media_error: video.error ? { code: video.error.code, message: video.error.message || '' } : null,
  }
}

function getReportEndpoint(): string {
  const base = (window as Window & { __NOWEN_API_BASE__?: string }).__NOWEN_API_BASE__ || '/api'
  return `${base.replace(/\/+$/, '')}/error-logs/report`
}

export async function flushErrorQueue(keepalive = false): Promise<void> {
  if (!isErrorReportingEnabled() || queue.length === 0) return
  if (sending && !keepalive) return

  const batch = queue.splice(0, MAX_QUEUE_SIZE)
  const payload = JSON.stringify({ events: batch })
  const endpoint = getReportEndpoint()
  const token = useAuthStore.getState().token
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    'X-Client-Version': APP_VERSION,
    'X-Client-Platform': getClientPlatform(),
  }
  if (token) {
    headers.Authorization = `Bearer ${token}`
  }

  sending = true
  try {
    await fetch(endpoint, {
      method: 'POST',
      headers,
      body: payload,
      keepalive,
    })
  } catch {
    // 静默忽略上报失败，绝不触发递归报错
  } finally {
    sending = false
  }
}

export function installGlobalErrorCapture(): void {
  if (installed || typeof window === 'undefined') return
  installed = true

  addBreadcrumb('navigation', 'init', `应用启动 ${sanitizeUrlForLog(window.location.pathname + window.location.search)}`)

  // 1. 捕获全局 JS 运行时错误 & 静态资源加载失败
  window.addEventListener(
    'error',
    (event: Event) => {
      if (event instanceof ErrorEvent) {
        const err = event.error as Error | undefined
        const msg = event.message || err?.message || '未知运行时脚本错误'
        // 忽略浏览器无害 ResizeObserver loop 警告
        if (msg.includes('ResizeObserver loop')) return
        const caller = event.filename
          ? `${sanitizeUrlForLog(event.filename)}:${event.lineno || 0}:${event.colno || 0}`
          : ''
        reportClientError({
          source: 'frontend',
          category: 'ui',
          level: 'error',
          error_code: err?.name || 'WINDOW_ERROR',
          title: `前端脚本异常: ${msg.slice(0, 140)}`,
          message: msg,
          stack_trace: err?.stack || '',
          caller,
        })
        return
      }

      // 捕获 <script>/<link>/<img>/<video> 等资源加载失败
      const target = event.target as HTMLElement | null
      if (!target || target === (window as unknown as HTMLElement)) return
      const tag = target.tagName?.toLowerCase()
      if (!tag || !['script', 'link', 'img', 'source'].includes(tag)) return
      const resUrl = (target as HTMLImageElement | HTMLScriptElement).src || (target as HTMLLinkElement).href || ''
      if (!resUrl || resUrl.startsWith('data:') || resUrl.startsWith('blob:')) return
      // 忽略海报图片偶发 404，避免媒体库缺海报刷爆日志；记录关键脚本/样式失败
      if (tag === 'img' && (resUrl.includes('/poster') || resUrl.includes('/backdrop') || resUrl.includes('/logo') || resUrl.includes('/avatar'))) {
        return
      }
      reportClientError({
        source: 'frontend',
        category: 'network',
        level: tag === 'script' || tag === 'link' ? 'error' : 'warn',
        error_code: `RESOURCE_LOAD_${tag.toUpperCase()}`,
        title: `资源加载失败 <${tag}>: ${sanitizeUrlForLog(resUrl)}`,
        message: `页面资源加载失败 (${tag}): ${sanitizeUrlForLog(resUrl)}`,
        path: sanitizeUrlForLog(resUrl),
        context: { tag, resource_url: sanitizeUrlForLog(resUrl) },
      })
    },
    true,
  )

  // 2. 捕获未处理的 Promise Rejection
  window.addEventListener('unhandledrejection', (event: PromiseRejectionEvent) => {
    const reason = event.reason
    // Axios 拦截器已经捕获并上报过 HTTP 错，避免重复上报
    if (reason && typeof reason === 'object' && (reason as { __nowenReported?: boolean }).__nowenReported) {
      return
    }
    const err = reason instanceof Error ? reason : null
    const message = err
      ? err.message || err.name
      : typeof reason === 'string'
        ? reason
        : safeStringify(reason, 1200)
    if (!message || message === 'AbortError' || message.includes('The user aborted a request')) return

    reportClientError({
      source: 'frontend',
      category: 'ui',
      level: 'error',
      error_code: err?.name || 'UNHANDLED_REJECTION',
      title: `未处理的异步异常: ${message.slice(0, 140)}`,
      message,
      stack_trace: err?.stack || '',
    })
  })

  // 3. 记录点击交互面包屑（不含输入内容，完全脱敏）
  document.addEventListener(
    'click',
    (event: MouseEvent) => {
      const target = event.target as HTMLElement | null
      const clickable = target?.closest<HTMLElement>('button, a, [role="button"], [role="tab"], summary')
      if (!clickable) return
      const label = (
        clickable.getAttribute('aria-label')
        || clickable.getAttribute('title')
        || clickable.textContent
        || ''
      ).replace(/\s+/g, ' ').trim().slice(0, 60)
      const tag = clickable.tagName.toLowerCase()
      if (!label) return
      addBreadcrumb('ui.click', 'interaction', `点击 <${tag}> "${label}"`)
    },
    { capture: true, passive: true },
  )

  // 4. 记录路由导航面包屑
  const wrapHistory = (method: 'pushState' | 'replaceState') => {
    const original = history[method]
    history[method] = function wrappedHistory(this: History, ...args: Parameters<History['pushState']>) {
      const from = sanitizeUrlForLog(window.location.pathname + window.location.search)
      const result = original.apply(this, args)
      const to = sanitizeUrlForLog(window.location.pathname + window.location.search)
      if (from !== to) {
        addBreadcrumb('navigation', 'router', `路由跳转 ${from} → ${to}`)
      }
      return result
    }
  }
  wrapHistory('pushState')
  wrapHistory('replaceState')
  window.addEventListener('popstate', () => {
    addBreadcrumb('navigation', 'router', `历史导航 → ${sanitizeUrlForLog(window.location.pathname + window.location.search)}`)
  })

  // 5. 网络状态变化面包屑
  window.addEventListener('online', () => addBreadcrumb('network', 'connectivity', '浏览器网络已恢复在线'))
  window.addEventListener('offline', () => addBreadcrumb('network', 'connectivity', '浏览器进入离线状态', undefined, 'warn'))

  // 6. console.error / console.warn 记录为面包屑（不破坏原控制台输出）
  const origError = console.error.bind(console)
  const origWarn = console.warn.bind(console)
  console.error = (...args: unknown[]) => {
    try {
      const text = args.map((a) => (a instanceof Error ? a.message : typeof a === 'string' ? a : safeStringify(a, 180))).join(' ')
      if (text) addBreadcrumb('console', 'console.error', text, undefined, 'error')
    } catch {
      /* ignore */
    }
    origError(...args)
  }
  console.warn = (...args: unknown[]) => {
    try {
      const text = args.map((a) => (typeof a === 'string' ? a : safeStringify(a, 160))).join(' ')
      if (text) addBreadcrumb('console', 'console.warn', text, undefined, 'warn')
    } catch {
      /* ignore */
    }
    origWarn(...args)
  }

  // 7. 页面离开或隐藏时立即保活刷出剩余队列
  window.addEventListener('pagehide', () => {
    void flushErrorQueue(true)
  })
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'hidden') {
      void flushErrorQueue(true)
    }
  })
}

function truncate(s: string, maxLen: number): string {
  if (s.length <= maxLen) return s
  return `${s.slice(0, maxLen)}...(truncated)`
}

function safeStringify(value: unknown, maxLen: number): string {
  try {
    const raw = JSON.stringify(value)
    return raw ? truncate(raw, maxLen) : String(value)
  } catch {
    return truncate(String(value), maxLen)
  }
}
