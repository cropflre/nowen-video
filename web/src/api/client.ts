import axios, { AxiosError, AxiosRequestConfig } from 'axios'
import { useAuthStore } from '@/stores/auth'
import { desktop } from '@/platform/desktop/bridge'
import {
  addBreadcrumb,
  generateClientId,
  getClientPlatform,
  reportApiError,
  sanitizeUrlForLog,
} from '@/lib/errorReporter'

const APP_VERSION = import.meta.env.VITE_APP_VERSION || '0.1.0'

let currentApiBaseURL = '/api'

function publishApiBaseURL(baseURL: string) {
  currentApiBaseURL = baseURL
  if (typeof window !== 'undefined') {
    ;(window as Window & { __NOWEN_API_BASE__?: string }).__NOWEN_API_BASE__ = baseURL
  }
}

/**
 * 返回当前平台真实 API 地址。
 *
 * Web 始终使用同源 /api；Desktop 从 Tauri Runtime 获取远程服务器配置或
 * 当前动态 Sidecar 端口，不再假设 localhost:21114。
 */
export async function resolveApiBaseURL(): Promise<string> {
  if (typeof window === 'undefined' || !desktop.isDesktop) {
    publishApiBaseURL('/api')
    return '/api'
  }

  const serverBase = await desktop.serverBaseUrl()
  if (!serverBase) {
    throw new Error('Desktop Media Core 尚未就绪')
  }

  const baseURL = `${serverBase.replace(/\/+$/, '')}/api`
  publishApiBaseURL(baseURL)
  return baseURL
}

/**
 * 同步读取最近一次已解析的 API 地址。
 * 用于 pagehide / keepalive 等无法等待异步 Tauri IPC 的生命周期场景。
 */
export function getResolvedApiBaseURL(): string {
  return currentApiBaseURL
}

const api = axios.create({
  baseURL: '/api',
  timeout: 60000,
  headers: {
    'Content-Type': 'application/json',
  },
})

type AuthRequestConfig = AxiosRequestConfig & {
  _retry?: boolean
  _authToken?: string | null
  _requestId?: string
  _startedAt?: number
}

api.interceptors.request.use(async (config) => {
  if (import.meta.env.MODE === 'demo') {
    config.adapter = (await import('@/demo/api')).demoAdapter
    return config
  }
  config.baseURL = await resolveApiBaseURL()

  const token = useAuthStore.getState().token
  const authConfig = config as AuthRequestConfig
  authConfig._authToken = token
  authConfig._startedAt = performance.now()
  if (!authConfig._requestId) {
    authConfig._requestId = generateClientId('req')
  }
  config.headers = config.headers || {}
  config.headers['X-Request-ID'] = authConfig._requestId
  config.headers['X-Client-Version'] = APP_VERSION
  config.headers['X-Client-Platform'] = getClientPlatform()
  if (desktop.isDesktop) {
    const desktopToken = desktop.getCachedRuntimeToken() || await desktop.runtimeToken()
    if (desktopToken) {
      config.headers['X-Nowen-Desktop-Token'] = desktopToken
    } else {
      delete config.headers['X-Nowen-Desktop-Token']
    }
  }
  if (token && import.meta.env.MODE !== 'cloudflare') {
    config.headers.Authorization = `Bearer ${token}`
  } else if (config.headers) {
    delete config.headers.Authorization
  }
  return config
})

const AUTH_SAFE_PATHS = ['/auth/login', '/auth/register', '/auth/status', '/auth/refresh', '/auth/device-pairing']

let refreshState: { token: string; promise: Promise<string | null> } | null = null
let loggingOut = false

async function refreshAccessToken(expectedToken: string): Promise<string | null> {
  const currentToken = useAuthStore.getState().token
  if (currentToken !== expectedToken) return currentToken
  if (refreshState?.token === expectedToken) return refreshState.promise

  const promise = (async () => {
    try {
      const baseURL = await resolveApiBaseURL()
      const response = await axios.post<{ token: string; user: unknown; expires_at: number }>(
        `${baseURL}/auth/refresh`,
        {},
        { headers: { Authorization: `Bearer ${expectedToken}` }, timeout: 10000 },
      )
      const { token, user } = response.data as { token: string; user: any }
      if (!token || !user) return null

      const tokenBeforeApply = useAuthStore.getState().token
      if (tokenBeforeApply !== expectedToken) return tokenBeforeApply

      useAuthStore.getState().setAuth(token, user)
      return token
    } catch {
      return null
    } finally {
      window.setTimeout(() => {
        if (refreshState?.token === expectedToken) refreshState = null
      }, 0)
    }
  })()

  refreshState = { token: expectedToken, promise }
  return promise
}

function doLogout(reason: string, expectedToken: string | null) {
  const currentToken = useAuthStore.getState().token
  if (currentToken !== expectedToken) {
    console.warn('[auth] ignored stale 401 from an older session:', reason)
    return
  }
  if (loggingOut) return
  loggingOut = true
  console.warn('[auth] forced logout:', reason)
  try {
    useAuthStore.getState().logout()
  } catch {
    /* ignore */
  }
  if (!window.location.pathname.startsWith('/login')) {
    window.location.replace('/login')
  }
  window.setTimeout(() => {
    loggingOut = false
  }, 3000)
}

api.interceptors.response.use(
  (response) => {
    const cfg = response.config as AuthRequestConfig | undefined
    const method = (cfg?.method || 'GET').toUpperCase()
    const rawUrl = cfg?.url || ''
    if (rawUrl && !rawUrl.includes('/error-logs')) {
      const latencyMs = cfg?._startedAt ? Math.round(performance.now() - cfg._startedAt) : 0
      const reqId = (response.headers?.['x-request-id'] as string | undefined) || cfg?._requestId
      addBreadcrumb('http', 'api', `${method} ${sanitizeUrlForLog(rawUrl)} → ${response.status} (${latencyMs}ms)`, reqId ? { request_id: reqId } : undefined)
    }
    return response
  },
  async (error: AxiosError) => {
    const status = error.response?.status
    const url = error.config?.url || ''
    const isSafe = AUTH_SAFE_PATHS.some((path) => url.includes(path))
    const cfg = error.config as AuthRequestConfig | undefined

    const reportFailure = () => {
      // 取消的请求（如页面切换 AbortController）不作为报错上报
      if (axios.isCancel(error) || error.code === 'ERR_CANCELED') return
      if (url.includes('/error-logs/report')) return
      const latencyMs = cfg?._startedAt ? Math.round(performance.now() - cfg._startedAt) : 0
      const headerReqId = (error.response?.headers as Record<string, string> | undefined)?.['x-request-id']
      const requestId = headerReqId || cfg?._requestId
      const respData = error.response?.data as Record<string, unknown> | string | undefined
      let serverMsg = ''
      let responseBody = ''
      if (typeof respData === 'string') {
        serverMsg = respData.slice(0, 300)
        responseBody = respData
      } else if (respData && typeof respData === 'object') {
        serverMsg = String(respData.error || respData.message || '')
        try {
          responseBody = JSON.stringify(respData)
        } catch {
          /* ignore */
        }
      }
      reportApiError({
        method: (cfg?.method || 'GET').toUpperCase(),
        url,
        status,
        latencyMs,
        requestId,
        errorCode: (typeof respData === 'object' && respData && typeof respData.code === 'string' ? respData.code : '') || error.code || (status ? `HTTP_${status}` : 'NETWORK_ERROR'),
        message: serverMsg || error.message || '网络请求失败',
        responseBody,
        context: {
          axios_code: error.code || '',
          timeout_ms: cfg?.timeout,
          online: typeof navigator !== 'undefined' ? navigator.onLine : true,
        },
      })
      ;(error as AxiosError & { __nowenReported?: boolean }).__nowenReported = true
    }

    if (status !== 401 || isSafe) {
      reportFailure()
      return Promise.reject(error)
    }

    const config = cfg
    const failedToken = config?._authToken ?? null
    const currentToken = useAuthStore.getState().token
    const serverError = (error.response?.data as any)?.error || ''
    console.warn(`[auth] 401 on ${url}: ${serverError}`)

    if (config && currentToken && failedToken !== currentToken) {
      if (config._retry) {
        reportFailure()
        return Promise.reject(error)
      }
      config._retry = true
      config._authToken = currentToken
      config.headers = { ...(config.headers || {}), Authorization: `Bearer ${currentToken}` }
      return api.request(config)
    }

    if (!config || config._retry) {
      reportFailure()
      doLogout(serverError || '令牌无效', failedToken)
      return Promise.reject(error)
    }

    if (!currentToken) {
      reportFailure()
      doLogout(serverError || '缺少登录凭证', failedToken)
      return Promise.reject(error)
    }

    const newToken = await refreshAccessToken(currentToken)
    if (!newToken) {
      reportFailure()
      doLogout(serverError || '令牌刷新失败', currentToken)
      return Promise.reject(error)
    }

    config._retry = true
    config._authToken = newToken
    config.headers = { ...(config.headers || {}), Authorization: `Bearer ${newToken}` }
    return api.request(config)
  },
)

export default api
