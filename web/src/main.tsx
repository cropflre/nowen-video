import React from 'react'
import ReactDOM from 'react-dom/client'
import { LazyMotion, MotionConfig, domAnimation } from 'framer-motion'
import App from './App'
import FluentAppProvider from './components/FluentAppProvider'
import GlobalErrorBoundary from './components/GlobalErrorBoundary'
import { installGlobalErrorCapture, reportClientError } from './lib/errorReporter'
import { initTheme } from './stores/theme'
import { initI18n } from './i18n'
import { installSubtitleTrackActivationGuard } from './utils/subtitleTrackActivation'
import './styles/global.css'
import './styles/fluent.css'
import './styles/design-system.css'
import './styles/admin-design-system.css'
import './styles/player.css'
import './styles/ui.css'

const SW_DEV_RELOAD_KEY = 'nowen-sw-dev-cleanup-reload'
const SW_UPDATE_RELOAD_KEY = 'nowen-sw-production-update-reload'

async function cleanupDevelopmentServiceWorker() {
  try {
    const registrations = await navigator.serviceWorker.getRegistrations()
    await Promise.all(
      registrations
        .filter((registration) => new URL(registration.scope).origin === window.location.origin)
        .map((registration) => registration.unregister()),
    )

    if ('caches' in window) {
      const keys = await window.caches.keys()
      await Promise.all(keys.filter((key) => key.startsWith('nowen-')).map((key) => window.caches.delete(key)))
    }

    if (navigator.serviceWorker.controller && sessionStorage.getItem(SW_DEV_RELOAD_KEY) !== '1') {
      sessionStorage.setItem(SW_DEV_RELOAD_KEY, '1')
      window.location.reload()
      return
    }

    sessionStorage.removeItem(SW_DEV_RELOAD_KEY)
  } catch (error) {
    console.warn('[PWA] Failed to cleanup development service worker state:', error)
  }
}

async function registerProductionServiceWorker() {
  try {
    const registration = await navigator.serviceWorker.register('/sw.js', { scope: '/' })

    const activateUpdate = (worker: ServiceWorker | null) => {
      if (!worker || worker.state !== 'installed' || !navigator.serviceWorker.controller) return
      worker.postMessage({ type: 'SKIP_WAITING' })
    }

    registration.addEventListener('updatefound', () => {
      const installing = registration.installing
      installing?.addEventListener('statechange', () => activateUpdate(installing))
    })

    if (registration.waiting && navigator.serviceWorker.controller) {
      registration.waiting.postMessage({ type: 'SKIP_WAITING' })
    }

    navigator.serviceWorker.addEventListener('controllerchange', () => {
      if (sessionStorage.getItem(SW_UPDATE_RELOAD_KEY) === '1') return
      sessionStorage.setItem(SW_UPDATE_RELOAD_KEY, '1')
      window.location.reload()
    })

    window.addEventListener('load', () => {
      sessionStorage.removeItem(SW_UPDATE_RELOAD_KEY)
      void registration.update()
    }, { once: true })
  } catch (error) {
    console.warn('[PWA] Failed to register service worker:', error)
  }
}

if (import.meta.env.MODE !== 'demo' && import.meta.env.MODE !== 'cloudflare' && 'serviceWorker' in navigator) {
  if (import.meta.env.DEV) void cleanupDevelopmentServiceWorker()
  else void registerProductionServiceWorker()
}

const CHUNK_RELOAD_AT_KEY = 'nowen-chunk-reload-at'

// 构建或版本升级后，旧标签页引用过期分包时触发一次自动刷新以获取最新资源清单
window.addEventListener('vite:preloadError', (event) => {
  const payload = (event as Event & { payload?: unknown }).payload
  reportClientError({
    source: 'frontend',
    category: 'network',
    level: 'warn',
    error_code: 'VITE_PRELOAD_ERROR',
    title: '前端分包资源加载失败（可能版本已更新）',
    message: payload instanceof Error ? payload.message : String(payload || 'vite:preloadError'),
    stack_trace: payload instanceof Error ? payload.stack || '' : '',
  })
  try {
    const last = Number(sessionStorage.getItem(CHUNK_RELOAD_AT_KEY) || 0)
    if (Date.now() - last > 10_000) {
      sessionStorage.setItem(CHUNK_RELOAD_AT_KEY, String(Date.now()))
      window.location.reload()
    }
  } catch {
    window.location.reload()
  }
})

installGlobalErrorCapture()
installSubtitleTrackActivationGuard()

initTheme()
initI18n()

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <LazyMotion features={domAnimation} strict>
      <MotionConfig reducedMotion="user">
        <FluentAppProvider>
          <GlobalErrorBoundary>
            <App />
          </GlobalErrorBoundary>
        </FluentAppProvider>
      </MotionConfig>
    </LazyMotion>
  </React.StrictMode>,
)
