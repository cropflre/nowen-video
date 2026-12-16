import { useCallback, useEffect, useState } from 'react'
import {
  Check,
  Copy,
  Database,
  Globe,
  Loader2,
  Pencil,
  Radio,
  ShieldCheck,
  Trash2,
  Wifi,
  X,
} from 'lucide-react'
import { adminApi } from '@/api'
import { javAdminApi } from '@/api/jav'
import { AdminPanel, AdminStatus } from '@/components/admin/AdminPrimitives'
import { Button, Input, Tag } from '@/components/design-system'
import { useToast } from '@/components/Toast'
import { useServerProfileStore } from '@/stores/serverProfile'
import type { NetworkProxyMode, SystemSettings, TMDbConfigStatus } from '@/types'

type ResultItem = { ok: boolean; message: string; target: string }
type TestResult = {
  api: ResultItem
  image: ResultItem
  network: ResultItem & { configured: boolean }
}

const PROXY_MODES: Array<{ id: NetworkProxyMode; label: string; description: string }> = [
  {
    id: 'auto',
    label: '自动检测',
    description: '自动读取系统代理或环境变量（HTTP_PROXY / HTTPS_PROXY / ALL_PROXY）配置。',
  },
  {
    id: 'manual',
    label: '手动设置',
    description: '指定 HTTP / HTTPS / SOCKS5 代理地址，同步生效于 TMDb 与 JAV 刮削器。',
  },
  {
    id: 'none',
    label: '不使用代理',
    description: '强制直连目标站点，忽略系统环境变量中的代理配置。',
  },
]

const PROXY_PRESETS = [
  { label: 'Clash HTTP', value: 'http://127.0.0.1:7890' },
  { label: 'Clash SOCKS5', value: 'socks5://127.0.0.1:7891' },
  { label: 'v2rayN', value: 'http://127.0.0.1:10809' },
] as const

const validateReverseBase = (raw: string) => {
  const value = raw.trim()
  if (!value) return null
  try {
    const url = new URL(value)
    if (!['http:', 'https:'].includes(url.protocol)) return '必须以 http:// 或 https:// 开头'
    return url.hostname ? null : '缺少主机'
  } catch {
    return '地址格式不正确'
  }
}

const validateNetworkProxy = (raw: string) => {
  const value = raw.trim()
  if (!value) return null
  try {
    const url = new URL(value)
    if (!['http:', 'https:', 'socks5:', 'socks5h:'].includes(url.protocol)) {
      return '仅支持 http、https、socks5 或 socks5h'
    }
    if (!url.hostname) return '缺少主机或端口'
    if (url.pathname && url.pathname !== '/') return '不能包含路径'
    return null
  } catch {
    return '地址格式不正确'
  }
}

export default function NetworkProxyTab() {
  const toast = useToast()
  const manifest = useServerProfileStore((state) => state.manifest)
  const adultScraperAvailable = manifest?.capabilities?.adult_scraper?.available === true

  const [loading, setLoading] = useState(true)
  const [sysSettings, setSysSettings] = useState<SystemSettings | null>(null)
  const [tmdbConfig, setTmdbConfig] = useState<TMDbConfigStatus | null>(null)

  const [lanSaving, setLanSaving] = useState(false)
  const [copiedUrl, setCopiedUrl] = useState('')

  const [proxyMode, setProxyMode] = useState<NetworkProxyMode>('auto')
  const [manualProxy, setManualProxy] = useState('')
  const [editingProxy, setEditingProxy] = useState(false)
  const [proxySaving, setProxySaving] = useState(false)

  const [apiBase, setApiBase] = useState('')
  const [imageBase, setImageBase] = useState('')
  const [mirrorSaving, setMirrorSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState<TestResult | null>(null)

  const [javProxy, setJavProxy] = useState('')
  const [javProxySaved, setJavProxySaved] = useState('')
  const [javProxySaving, setJavProxySaving] = useState(false)
  const [javLoaded, setJavLoaded] = useState(false)

  const loadAll = useCallback(async () => {
    setLoading(true)
    const tasks: Promise<unknown>[] = [
      adminApi.getSystemSettings(),
      adminApi.getTMDbConfig(),
    ]
    if (adultScraperAvailable) {
      tasks.push(javAdminApi.getConfig())
    }
    const results = await Promise.allSettled(tasks)

    let nextSys: SystemSettings | null = null
    let nextTmdb: TMDbConfigStatus | null = null

    if (results[0].status === 'fulfilled') {
      const res = results[0].value as { data: { data: SystemSettings } }
      nextSys = res.data.data
      setSysSettings(nextSys)
    }

    if (results[1].status === 'fulfilled') {
      const res = results[1].value as { data: { data: TMDbConfigStatus } }
      nextTmdb = res.data.data
      setTmdbConfig(nextTmdb)
      setApiBase(nextTmdb.api_proxy || '')
      setImageBase(nextTmdb.image_proxy || '')
      setManualProxy(nextTmdb.network_proxy || '')
    }

    const inferredMode: NetworkProxyMode =
      nextSys?.network_proxy_mode || (nextTmdb?.network_proxy ? 'manual' : 'auto')
    setProxyMode(inferredMode)

    if (adultScraperAvailable && results[2]?.status === 'fulfilled') {
      const res = results[2].value as { data: { data: { proxy_url?: string } } }
      const url = res.data?.data?.proxy_url || ''
      setJavProxy(url)
      setJavProxySaved(url)
      setJavLoaded(true)
    }

    setLoading(false)
  }, [adultScraperAvailable])

  useEffect(() => {
    void loadAll()
  }, [loadAll])

  const allowLan = sysSettings?.allow_lan_access ?? true
  const lanAddresses = sysSettings?.lan_addresses || []
  const envProxyDetected = sysSettings?.env_proxy_detected || ''
  const isLocalRequest = sysSettings?.is_local_request ?? true

  const handleToggleLan = async () => {
    if (lanSaving) return
    const next = !allowLan
    if (!next && !isLocalRequest) {
      toast.warning('请在本机（localhost）访问时再关闭局域网设备访问，避免断开当前连接')
      return
    }
    setLanSaving(true)
    try {
      const { data } = await adminApi.updateSystemSettings({ allow_lan_access: next })
      setSysSettings(data.data)
      toast.success(next ? '已开启局域网设备访问' : '已关闭局域网设备访问，仅限本机访问')
    } catch (error: unknown) {
      const msg = (error as { response?: { data?: { error?: string } } })?.response?.data?.error
      toast.error(msg || '更新局域网访问设置失败')
    } finally {
      setLanSaving(false)
    }
  }

  const handleCopyLanUrl = async (url: string) => {
    try {
      await navigator.clipboard.writeText(url)
      setCopiedUrl(url)
      toast.success(`已复制 ${url}`)
      window.setTimeout(() => setCopiedUrl(''), 1800)
    } catch {
      toast.error('复制失败，请手动选中复制')
    }
  }

  const persistProxyMode = async (nextMode: NetworkProxyMode, nextProxyUrl?: string) => {
    setProxySaving(true)
    try {
      const proxyValue = (nextProxyUrl ?? manualProxy).trim()
      if (nextMode === 'manual') {
        const err = validateNetworkProxy(proxyValue)
        if (err) {
          toast.error(`代理地址无效：${err}`)
          return
        }
      }

      const targetNetworkProxy = nextMode === 'manual' ? proxyValue : ''
      const tmdbRes = await adminApi.updateTMDbProxy(
        (tmdbConfig?.api_proxy || apiBase).trim(),
        (tmdbConfig?.image_proxy || imageBase).trim(),
        targetNetworkProxy,
      )
      setTmdbConfig((prev) => ({
        ...(prev || { configured: false, masked_key: '' }),
        api_proxy: tmdbRes.data.data.api_proxy,
        image_proxy: tmdbRes.data.data.image_proxy,
        network_proxy: tmdbRes.data.data.network_proxy,
        network_proxy_configured: Boolean(tmdbRes.data.data.network_proxy),
      }))

      try {
        const sysRes = await adminApi.updateSystemSettings({ network_proxy_mode: nextMode })
        setSysSettings(sysRes.data.data)
      } catch {
        // 兼容旧版未重启后端：TMDb 网络代理已完成持久化
      }

      setProxyMode(nextMode)
      if (nextMode !== 'manual') {
        setEditingProxy(false)
      }
      toast.success(
        nextMode === 'auto'
          ? '已切换为自动检测系统代理'
          : nextMode === 'none'
            ? '已切换为不使用代理（强制直连）'
            : proxyValue
              ? '手动代理已保存并立即生效'
              : '已保存代理模式',
      )
    } catch (error: unknown) {
      const msg = (error as { response?: { data?: { error?: string } } })?.response?.data?.error
      toast.error(msg || '保存代理设置失败')
    } finally {
      setProxySaving(false)
    }
  }

  const handleSelectMode = (nextMode: NetworkProxyMode) => {
    if (proxySaving) return
    setProxyMode(nextMode)
    setTestResult(null)
    if (nextMode === 'manual') {
      setEditingProxy(true)
      return
    }
    setEditingProxy(false)
    void persistProxyMode(nextMode)
  }

  const handleSaveMirrors = async () => {
    const apiErr = validateReverseBase(apiBase)
    if (apiErr) {
      toast.error(`API 反向代理：${apiErr}`)
      return
    }
    const imgErr = validateReverseBase(imageBase)
    if (imgErr) {
      toast.error(`图片反向代理：${imgErr}`)
      return
    }
    setMirrorSaving(true)
    try {
      const effectiveNetworkProxy = proxyMode === 'manual' ? manualProxy.trim() : ''
      const response = await adminApi.updateTMDbProxy(apiBase.trim(), imageBase.trim(), effectiveNetworkProxy)
      const data = response.data.data
      setApiBase(data.api_proxy)
      setImageBase(data.image_proxy)
      setTmdbConfig((prev) => ({
        ...(prev || { configured: false, masked_key: '' }),
        api_proxy: data.api_proxy,
        image_proxy: data.image_proxy,
        network_proxy: data.network_proxy,
        network_proxy_configured: Boolean(data.network_proxy),
      }))
      toast.success('TMDb 反向代理镜像已保存，立即生效')
    } catch (error: unknown) {
      const msg = (error as { response?: { data?: { error?: string } } })?.response?.data?.error
      toast.error(msg || '保存反向代理失败')
    } finally {
      setMirrorSaving(false)
    }
  }

  const handleClearMirrors = async () => {
    setMirrorSaving(true)
    try {
      const effectiveNetworkProxy = proxyMode === 'manual' ? manualProxy.trim() : ''
      const response = await adminApi.updateTMDbProxy('', '', effectiveNetworkProxy)
      const data = response.data.data
      setApiBase('')
      setImageBase('')
      setTestResult(null)
      setTmdbConfig((prev) => ({
        ...(prev || { configured: false, masked_key: '' }),
        api_proxy: data.api_proxy,
        image_proxy: data.image_proxy,
        network_proxy: data.network_proxy,
        network_proxy_configured: Boolean(data.network_proxy),
      }))
      toast.success('已恢复 TMDb 官方镜像地址')
    } catch {
      toast.error('恢复官方镜像失败')
    } finally {
      setMirrorSaving(false)
    }
  }

  const handleTestConnection = async () => {
    const apiErr = validateReverseBase(apiBase)
    if (apiErr) {
      toast.error(`API 反向代理：${apiErr}`)
      return
    }
    const imgErr = validateReverseBase(imageBase)
    if (imgErr) {
      toast.error(`图片反向代理：${imgErr}`)
      return
    }
    if (proxyMode === 'manual') {
      const proxyErr = validateNetworkProxy(manualProxy)
      if (proxyErr) {
        toast.error(`网络出口代理：${proxyErr}`)
        return
      }
    }
    setTesting(true)
    setTestResult(null)
    try {
      const targetProxy = proxyMode === 'manual' ? manualProxy.trim() : ''
      const response = await adminApi.testTMDbProxy(apiBase.trim(), imageBase.trim(), targetProxy, proxyMode)
      const data = response.data.data
      setTestResult(data)
      if (data.api.ok && data.image.ok && data.network.ok) {
        toast.success('网络与代理连通测试通过')
      } else if (data.api.ok || data.image.ok) {
        toast.info('部分目标可达，请查看测试明细')
      } else {
        toast.error('TMDb API 与图片均不可达，请检查代理配置')
      }
    } catch (error: unknown) {
      const msg = (error as { response?: { data?: { error?: string } } })?.response?.data?.error
      toast.error(msg || '连接测试失败')
    } finally {
      setTesting(false)
    }
  }

  const handleSaveJavProxy = async (nextUrl: string) => {
    const trimmed = nextUrl.trim()
    if (trimmed) {
      const err = validateNetworkProxy(trimmed)
      if (err) {
        toast.error(`JAV 专用代理：${err}`)
        return
      }
    }
    setJavProxySaving(true)
    try {
      const res = await javAdminApi.updateConfig({ proxy_url: trimmed })
      const saved = res.data?.data?.proxy_url || ''
      setJavProxy(saved)
      setJavProxySaved(saved)
      toast.success(saved ? 'JAV 专用代理已更新' : '已清除独立代理，恢复跟随全局代理')
    } catch (error: unknown) {
      const msg = (error as { response?: { data?: { error?: string } } })?.response?.data?.error
      toast.error(msg || '保存 JAV 专用代理失败')
    } finally {
      setJavProxySaving(false)
    }
  }

  if (loading) {
    return (
      <div className="flex min-h-48 items-center justify-center gap-2.5 text-sm text-[var(--nv-text-tertiary)]">
        <Loader2 size={18} className="animate-spin text-[var(--nv-action-primary)]" />
        <span>正在读取网络与代理配置...</span>
      </div>
    )
  }

  const activeModeInfo = PROXY_MODES.find((item) => item.id === proxyMode) ?? PROXY_MODES[0]
  const mirrorsConfigured = Boolean(apiBase.trim() || imageBase.trim())

  return (
    <div className="space-y-5">
      {/* 1. 局域网设备访问（参考 JavBoss 顶栏开关卡片） */}
      <AdminPanel bodyClassName="space-y-4">
        <div className="flex items-start justify-between gap-4">
          <div className="flex min-w-0 items-start gap-3">
            <span
              className="mt-0.5 grid h-10 w-10 shrink-0 place-items-center rounded-xl"
              style={{
                background: 'color-mix(in srgb, var(--color-accent) 15%, transparent)',
                color: 'var(--color-accent)',
              }}
              aria-hidden="true"
            >
              <Radio size={18} />
            </span>
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="text-sm font-semibold text-[var(--nv-text-primary)]">允许局域网设备访问</h3>
                <Tag tone={allowLan ? 'success' : 'neutral'}>{allowLan ? '已开启' : '仅本机'}</Tag>
              </div>
              <p className="mt-1 text-xs leading-5 text-[var(--nv-text-tertiary)]">
                开启后，同一局域网内的手机、电视、平板等设备可以通过本机 IP 地址访问 Nowen Video。
              </p>
            </div>
          </div>
          <button
            type="button"
            role="switch"
            aria-checked={allowLan}
            aria-label="允许局域网设备访问"
            disabled={lanSaving}
            onClick={() => void handleToggleLan()}
            className="relative mt-1 inline-flex h-6 w-11 shrink-0 rounded-full border transition-[background-color,border-color,opacity] duration-200 focus:outline-none disabled:opacity-50"
            style={{
              background: allowLan ? 'var(--nv-action-primary)' : 'var(--nv-bg-control)',
              borderColor: allowLan ? 'var(--nv-action-primary)' : 'var(--nv-border-default)',
            }}
          >
            <span
              className="pointer-events-none absolute top-[2px] h-[18px] w-[18px] rounded-full bg-[var(--nv-bg-elevated)] shadow-sm transition-transform duration-300"
              style={{
                transform: allowLan ? 'translateX(20px)' : 'translateX(2px)',
                transitionTimingFunction: 'var(--nowen-ease-playful)',
              }}
            />
          </button>
        </div>

        {allowLan && lanAddresses.length > 0 && (
          <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] px-3.5 py-2.5">
            <div className="mb-2 text-[11px] font-medium text-[var(--nv-text-tertiary)]">
              当前局域网访问地址（点击一键复制）
            </div>
            <div className="flex flex-wrap gap-2">
              {lanAddresses.map((addr) => (
                <button
                  key={addr}
                  type="button"
                  onClick={() => void handleCopyLanUrl(addr)}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-[var(--nv-border-default)] bg-[var(--nv-bg-surface)] px-2.5 py-1 font-mono text-xs text-[var(--nv-text-primary)] transition-transform duration-200 hover:-translate-y-0.5 hover:border-[var(--nv-border-hover)]"
                >
                  <span>{addr}</span>
                  {copiedUrl === addr ? (
                    <Check size={12} className="text-[var(--nv-status-success)]" />
                  ) : (
                    <Copy size={12} className="text-[var(--nv-text-tertiary)]" />
                  )}
                </button>
              ))}
            </div>
          </div>
        )}

        {!isLocalRequest && allowLan && (
          <div className="flex items-center gap-2 text-xs text-[var(--nv-text-tertiary)]">
            <ShieldCheck size={14} className="shrink-0 text-[var(--nv-action-primary)]" />
            <span>当前正通过局域网或远程地址访问，如需关闭局域网访问请在宿主机本机（localhost）操作。</span>
          </div>
        )}
      </AdminPanel>

      {/* 2. 全局代理设置（自动检测 / 手动设置 / 不使用代理） */}
      <AdminPanel
        icon={<Globe size={18} className="text-[var(--nv-action-primary)]" />}
        title="代理设置"
        description="统一管理服务端的网络出口代理，保存后无需重启，同步生效于 TMDb 与 JAV 刮削。"
        actions={(
          <div className="flex items-center gap-2">
            <Button
              type="button"
              size="sm"
              variant="secondary"
              onClick={() => void handleTestConnection()}
              loading={testing}
            >
              {!testing && <Wifi size={13} />}
              {testing ? '测试中...' : '测试连接'}
            </Button>
            {proxyMode === 'manual' && !editingProxy && (
              <Button
                type="button"
                size="sm"
                variant="secondary"
                onClick={() => setEditingProxy(true)}
              >
                <Pencil size={13} />
                修改
              </Button>
            )}
          </div>
        )}
        bodyClassName="space-y-4"
      >
        <div className="rounded-[14px] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-4 space-y-3">
          <div className="flex flex-wrap items-center gap-2.5" role="radiogroup" aria-label="代理模式">
            {PROXY_MODES.map((option) => {
              const selected = proxyMode === option.id
              return (
                <button
                  key={option.id}
                  type="button"
                  role="radio"
                  aria-checked={selected}
                  disabled={proxySaving}
                  onClick={() => handleSelectMode(option.id)}
                  className={`nv-proxy-mode-pill${selected ? ' is-selected' : ''}`}
                >
                  <span className="nv-proxy-radio-dot" aria-hidden="true" />
                  <span>{option.label}</span>
                </button>
              )
            })}
          </div>

          <p className="text-xs leading-5 text-[var(--nv-text-tertiary)]">
            {activeModeInfo.description}
          </p>

          {proxyMode === 'auto' && (
            <div className="flex flex-wrap items-center gap-2 pt-0.5 text-xs">
              <AdminStatus tone={envProxyDetected ? 'success' : 'neutral'}>
                {envProxyDetected ? `已检测到环境变量代理：${envProxyDetected}` : '未检测到系统环境变量代理，当前将直连'}
              </AdminStatus>
            </div>
          )}

          {proxyMode === 'manual' && !editingProxy && (
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--nv-border-default)] bg-[var(--nv-bg-surface)] px-3.5 py-2.5">
              <div className="min-w-0">
                <span className="text-[11px] text-[var(--nv-text-tertiary)]">当前手动代理</span>
                <div className="mt-0.5 truncate font-mono text-xs font-semibold text-[var(--nv-text-primary)]">
                  {manualProxy || '尚未填写代理地址'}
                </div>
              </div>
              <Button type="button" size="sm" variant="ghost" onClick={() => setEditingProxy(true)}>
                修改
              </Button>
            </div>
          )}

          {proxyMode === 'manual' && editingProxy && (
            <div className="space-y-3 border-t border-[var(--nv-border-subtle)] pt-3">
              <div>
                <label className="mb-1.5 block text-xs font-semibold text-[var(--nv-text-secondary)]">
                  HTTP / HTTPS / SOCKS5 代理地址
                </label>
                <Input
                  type="text"
                  value={manualProxy}
                  onChange={(event) => setManualProxy(event.target.value)}
                  className="font-mono"
                  placeholder="http://127.0.0.1:7890 或 socks5://127.0.0.1:7891"
                />
              </div>

              <div className="flex flex-wrap items-center gap-1.5">
                <span className="text-[11px] text-[var(--nv-text-tertiary)]">常用快捷填入：</span>
                {PROXY_PRESETS.map((preset) => (
                  <button
                    key={preset.value}
                    type="button"
                    onClick={() => setManualProxy(preset.value)}
                    className="rounded-lg border border-[var(--nv-border-default)] bg-[var(--nv-bg-surface)] px-2 py-1 text-[11px] font-medium text-[var(--nv-text-secondary)] transition-colors hover:border-[var(--nv-border-hover)] hover:text-[var(--nv-text-primary)]"
                  >
                    {preset.label}
                  </button>
                ))}
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="primary"
                  loading={proxySaving}
                  onClick={async () => {
                    await persistProxyMode('manual', manualProxy)
                    setEditingProxy(false)
                  }}
                >
                  <Check size={14} />
                  保存代理设置
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    setManualProxy(tmdbConfig?.network_proxy || '')
                    setEditingProxy(false)
                  }}
                >
                  取消
                </Button>
              </div>
            </div>
          )}
        </div>

        {testResult && (
          <div className="space-y-2 rounded-[14px] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-3.5 text-xs">
            {([['API', testResult.api], ['图片', testResult.image], ['网络出口', testResult.network]] as const).map(([label, item]) => (
              <div key={label} className="flex items-start gap-2">
                {item.ok ? (
                  <Check size={14} className="mt-0.5 shrink-0 text-[var(--nv-status-success)]" />
                ) : (
                  <X size={14} className="mt-0.5 shrink-0 text-[var(--nv-status-danger)]" />
                )}
                <span className="shrink-0 font-medium text-[var(--nv-text-tertiary)]">{label}：</span>
                <span className={item.ok ? 'break-all text-[var(--nv-status-success)]' : 'break-all text-[var(--nv-status-danger)]'}>
                  {item.message}
                </span>
              </div>
            ))}
          </div>
        )}
      </AdminPanel>

      {/* 3. TMDb 反向代理镜像（从原元数据设置迁移至此） */}
      <AdminPanel
        icon={<Wifi size={18} className="text-[var(--nv-action-primary)]" />}
        title="TMDb 反向代理镜像"
        description="适合自建 nginx 或 Cloudflare Worker 镜像，程序会自动拼接 /3/... 与 /t/p/...；可与上方全局出口代理叠加使用。"
        actions={(
          <Tag tone={mirrorsConfigured ? 'brand' : 'neutral'}>
            {mirrorsConfigured ? '已自定义镜像' : '官方直连'}
          </Tag>
        )}
        bodyClassName="space-y-4"
      >
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label className="mb-1.5 block text-xs font-semibold text-[var(--nv-text-secondary)]">
              API 反向代理 Base URL
            </label>
            <Input
              type="text"
              value={apiBase}
              onChange={(event) => setApiBase(event.target.value)}
              className="font-mono"
              placeholder="https://example.com/tmdbapi"
            />
            <p className="mt-1 text-[11px] text-[var(--nv-text-tertiary)]">程序自动请求 &#123;Base URL&#125;/3/...</p>
          </div>
          <div>
            <label className="mb-1.5 block text-xs font-semibold text-[var(--nv-text-secondary)]">
              图片反向代理 Base URL
            </label>
            <Input
              type="text"
              value={imageBase}
              onChange={(event) => setImageBase(event.target.value)}
              className="font-mono"
              placeholder="https://example.com/tmdbimg"
            />
            <p className="mt-1 text-[11px] text-[var(--nv-text-tertiary)]">程序自动请求 &#123;Base URL&#125;/t/p/...</p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" size="sm" variant="primary" loading={mirrorSaving} onClick={() => void handleSaveMirrors()}>
            <Check size={14} />
            保存镜像地址
          </Button>
          <Button type="button" size="sm" variant="secondary" loading={testing} onClick={() => void handleTestConnection()}>
            {!testing && <Wifi size={13} />}
            测试连通性
          </Button>
          {mirrorsConfigured && (
            <Button type="button" size="sm" variant="danger" disabled={mirrorSaving} onClick={() => void handleClearMirrors()}>
              <Trash2 size={13} />
              恢复官方地址
            </Button>
          )}
        </div>
      </AdminPanel>

      {/* 4. JAV 数据源独立代理覆盖（留空则自动跟随全局代理） */}
      {adultScraperAvailable && javLoaded && (
        <AdminPanel
          icon={<Database size={18} className="text-[var(--nv-action-primary)]" />}
          title="JAV 数据源专用代理（可选覆盖）"
          description="留空时自动跟随上方全局代理设置；仅在需要为番号刮削指定独立代理节点时填写。"
          actions={(
            <Tag tone={javProxySaved ? 'brand' : 'neutral'}>
              {javProxySaved ? '已单独指定' : '跟随全局'}
            </Tag>
          )}
          bodyClassName="space-y-3"
        >
          <div className="flex flex-wrap items-center gap-2">
            <Input
              type="text"
              value={javProxy}
              onChange={(event) => setJavProxy(event.target.value)}
              className="min-w-0 flex-1 font-mono"
              placeholder="留空则跟随全局代理，如 http://127.0.0.1:7890"
            />
            <Button
              type="button"
              size="sm"
              variant="primary"
              loading={javProxySaving}
              disabled={javProxy.trim() === javProxySaved}
              onClick={() => void handleSaveJavProxy(javProxy)}
            >
              保存
            </Button>
            {javProxySaved && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={javProxySaving}
                onClick={() => void handleSaveJavProxy('')}
              >
                恢复跟随全局
              </Button>
            )}
          </div>
        </AdminPanel>
      )}
    </div>
  )
}
