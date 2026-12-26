import { useEffect, useState, useCallback } from 'react'
import { HardDrive, Server, Wifi, X } from 'lucide-react'
import { desktop } from './bridge'
import { Button, Input, Surface } from '@/components/design-system'

const LS_KEY = 'nowen_server_url'

async function probe(base: string, timeoutMs = 1500): Promise<boolean> {
  try {
    const controller = new AbortController()
    const timer = window.setTimeout(() => controller.abort(), timeoutMs)
    const url = `${base.replace(/\/+$/, '')}/api/health`
    const response = await fetch(url, { signal: controller.signal, cache: 'no-store' })
    window.clearTimeout(timer)
    return response.ok
  } catch {
    return false
  }
}

/**
 * Desktop 2.0 服务器连接引导。
 *
 * 与 Rust `settings.json` 双向同步：
 * - 保存远程地址时同时写入 Rust `server.mode = 'remote'`，避免下次启动白跑本地 Go Sidecar；
 * - 支持一键切回“本地内嵌模式”，清空远程覆盖并自动拉起本地 Sidecar。
 */
export default function DesktopServerPicker() {
  const [need, setNeed] = useState(false)
  const [dismissible, setDismissible] = useState(false)
  const [input, setInput] = useState('http://127.0.0.1:28888')
  const [submitting, setSubmitting] = useState(false)
  const [switchingLocal, setSwitchingLocal] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!desktop.isDesktop) return
    let cancelled = false

    ;(async () => {
      let configured: string | null = null
      try {
        configured = localStorage.getItem(LS_KEY)
      } catch {
        // ignore
      }

      if (configured) {
        if (await probe(configured, 2500)) return
        if (!cancelled) {
          setInput(configured)
          setNeed(true)
          setError('已保存的服务器当前无法连接，请检查地址或切回本地内嵌模式')
        }
        return
      }

      const runtimeBase = await desktop.serverBaseUrl()
      if (cancelled) return
      if (runtimeBase && (await probe(runtimeBase, 3000))) return

      if (!cancelled) setNeed(true)
    })()

    return () => {
      cancelled = true
    }
  }, [])

  useEffect(() => {
    if (!desktop.isDesktop) return
    const onOpen = async () => {
      try {
        const cur = localStorage.getItem(LS_KEY)
        if (cur) {
          setInput(cur)
        } else {
          const cfg = await desktop.getSettings()
          if (cfg?.server.remote_url) setInput(cfg.server.remote_url)
        }
      } catch {
        // ignore
      }
      setError(null)
      setDismissible(true)
      setNeed(true)
    }
    const listener = () => {
      void onOpen()
    }
    window.addEventListener('nowen:open-server-picker', listener)
    return () => window.removeEventListener('nowen:open-server-picker', listener)
  }, [])

  const handleUseEmbedded = useCallback(async () => {
    setError(null)
    setSwitchingLocal(true)
    try {
      try {
        localStorage.removeItem(LS_KEY)
      } catch {
        // ignore
      }
      desktop.clearServerCache()
      const current = await desktop.getSettings()
      if (current) {
        await desktop.saveSettings({
          ...current,
          server: {
            ...current.server,
            mode: 'embedded',
          },
        })
      }
      window.location.reload()
    } catch {
      setError('切换本地内嵌模式失败，请稍后重试')
      setSwitchingLocal(false)
    }
  }, [])

  const handleSubmit = useCallback(
    async (event: React.FormEvent) => {
      event.preventDefault()
      setError(null)
      const value = input.trim().replace(/\/+$/, '')
      if (!/^https?:\/\//i.test(value)) {
        setError('请输入完整地址，例如 http://192.168.1.10:28888')
        return
      }

      setSubmitting(true)
      const ok = await probe(value, 3000)
      if (!ok) {
        setSubmitting(false)
        setError('无法连接到该服务器，请检查地址与网络')
        return
      }

      try {
        localStorage.setItem(LS_KEY, value)
      } catch {
        setSubmitting(false)
        setError('写入本地配置失败')
        return
      }

      // 同步写入 Rust 持久化设置，避免下次启动继续空跑本地 Sidecar。
      const current = await desktop.getSettings()
      if (current) {
        await desktop.saveSettings({
          ...current,
          server: {
            mode: 'remote',
            remote_url: value,
          },
        })
      }
      desktop.clearServerCache()
      setSubmitting(false)
      window.location.reload()
    },
    [input],
  )

  if (!need) return null

  return (
    <div className="fixed inset-0 z-[var(--nv-z-modal)] flex items-center justify-center bg-[var(--nv-bg-overlay)] p-6">
      <form onSubmit={handleSubmit} className="w-full max-w-[30rem]">
        <Surface className="border-[var(--nv-border-default)] bg-[var(--nv-bg-elevated)] p-6 shadow-[var(--nv-shadow-elevated)] sm:p-7">
          <div className="mb-5 flex items-start gap-3">
            <div className="grid h-9 w-9 shrink-0 place-items-center rounded-[var(--nv-radius-control)] bg-[var(--nv-fill-hover)] text-[var(--nv-text-tertiary)]">
              <Server size={18} aria-hidden="true" />
            </div>
            <div className="min-w-0 flex-1">
              <h2 className="text-lg font-semibold tracking-[-0.015em] text-[var(--nv-text-primary)]">
                连接到 Nowen Video 服务器
              </h2>
              <p className="mt-1 text-sm leading-6 text-[var(--nv-text-tertiary)]">
                {dismissible
                  ? '输入局域网、NAS 或本地运行的 Nowen Video 服务器地址，或一键切回本地内嵌模式。'
                  : '内嵌 Media Core 当前不可用。你可以连接局域网、NAS 或远程运行的 Nowen Video Server。'}
              </p>
            </div>
            {dismissible && (
              <button
                type="button"
                onClick={() => setNeed(false)}
                className="rounded-lg p-1 text-[var(--nv-text-tertiary)] hover:bg-[var(--nv-bg-hover)] hover:text-[var(--nv-text-primary)]"
                aria-label="关闭"
              >
                <X size={16} />
              </button>
            )}
          </div>

          <label htmlFor="desktop-server-url" className="mb-1.5 block text-xs font-medium text-[var(--nv-text-secondary)]">
            服务器地址
          </label>
          <Input
            id="desktop-server-url"
            autoFocus
            type="text"
            value={input}
            onChange={(event) => setInput(event.target.value)}
            placeholder="http://192.168.1.10:28888"
            className="font-mono"
          />

          {error && (
            <div
              className="mt-3 border-y border-[color-mix(in_srgb,var(--nv-status-danger)_24%,transparent)] py-2 text-xs text-[var(--nv-status-danger)]"
              role="alert"
            >
              {error}
            </div>
          )}

          <div className="mt-5 flex flex-wrap justify-end gap-2">
            <Button
              type="button"
              variant="secondary"
              loading={switchingLocal}
              disabled={submitting || switchingLocal}
              onClick={() => void handleUseEmbedded()}
            >
              {!switchingLocal && <HardDrive size={14} aria-hidden="true" />}
              切回本地内嵌模式
            </Button>
            <Button type="submit" variant="primary" loading={submitting} disabled={submitting || switchingLocal}>
              {!submitting && <Wifi size={15} aria-hidden="true" />}
              {submitting ? '连接中...' : '连接并保存'}
            </Button>
          </div>

          <p className="mt-4 border-t border-[var(--nv-border-subtle)] pt-3 text-xs leading-5 text-[var(--nv-text-tertiary)]">
            之后随时可在“设置 → 桌面客户端”或顶部标题栏切换服务器模式。
          </p>
        </Surface>
      </form>
    </div>
  )
}
