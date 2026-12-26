import { useCallback, useEffect, useState } from 'react'
import { Check, HardDrive, Loader2, RefreshCw, Server, Sparkles, Wifi } from 'lucide-react'
import { desktop, type DesktopSettings, type PlatformInfo, type SidecarStatus } from './bridge'
import { Button, Input, Select } from '@/components/design-system'
import { useToast } from '@/components/Toast'

const LS_SERVER_URL = 'nowen_server_url'

async function probeServer(base: string, timeoutMs = 2500): Promise<boolean> {
  try {
    const controller = new AbortController()
    const timer = window.setTimeout(() => controller.abort(), timeoutMs)
    const response = await fetch(`${base.replace(/\/+$/, '')}/api/health`, {
      signal: controller.signal,
      cache: 'no-store',
    })
    window.clearTimeout(timer)
    return response.ok
  } catch {
    return false
  }
}

export default function DesktopSettingsPanel() {
  const toast = useToast()
  const [settings, setSettings] = useState<DesktopSettings | null>(null)
  const [sidecar, setSidecar] = useState<SidecarStatus | null>(null)
  const [platform, setPlatform] = useState<PlatformInfo | null>(null)
  const [remoteInput, setRemoteInput] = useState('')
  const [saving, setSaving] = useState(false)
  const [restarting, setRestarting] = useState(false)
  const [checkingUpdate, setCheckingUpdate] = useState(false)

  const refreshState = useCallback(async () => {
    const [cfg, status, info] = await Promise.all([
      desktop.getSettings(),
      desktop.sidecarStatus(),
      desktop.platformInfo(),
    ])
    if (cfg) {
      setSettings(cfg)
      const lsRemote = (() => {
        try {
          return localStorage.getItem(LS_SERVER_URL) || ''
        } catch {
          return ''
        }
      })()
      setRemoteInput(lsRemote || cfg.server.remote_url || '')
    }
    if (status) setSidecar(status)
    if (info) setPlatform(info)
  }, [])

  useEffect(() => {
    if (!desktop.isDesktop) return
    void refreshState()
  }, [refreshState])

  if (!desktop.isDesktop) return null

  const persistSettings = async (next: DesktopSettings, reloadAfter = false) => {
    setSaving(true)
    try {
      const ok = await desktop.saveSettings(next)
      if (!ok) {
        toast.error('保存桌面端设置失败')
        return false
      }
      setSettings(next)
      toast.success('桌面端设置已保存')
      if (reloadAfter) {
        window.setTimeout(() => window.location.reload(), 250)
      } else {
        const status = await desktop.sidecarStatus()
        if (status) setSidecar(status)
      }
      return true
    } finally {
      setSaving(false)
    }
  }

  const handleUseEmbedded = async () => {
    if (!settings) return
    try {
      localStorage.removeItem(LS_SERVER_URL)
    } catch {
      // ignore
    }
    desktop.clearServerCache()
    const next: DesktopSettings = {
      ...settings,
      server: {
        ...settings.server,
        mode: 'embedded',
      },
    }
    await persistSettings(next, true)
  }

  const handleSaveRemote = async () => {
    if (!settings) return
    const normalized = remoteInput.trim().replace(/\/+$/, '')
    if (!/^https?:\/\//i.test(normalized)) {
      toast.error('请输入有效的 http:// 或 https:// 服务器地址')
      return
    }
    setSaving(true)
    const reachable = await probeServer(normalized)
    setSaving(false)
    if (!reachable) {
      toast.error('无法连接到该远程服务器，请检查地址和网络')
      return
    }
    try {
      localStorage.setItem(LS_SERVER_URL, normalized)
    } catch {
      // ignore
    }
    desktop.clearServerCache()
    const next: DesktopSettings = {
      ...settings,
      server: {
        mode: 'remote',
        remote_url: normalized,
      },
    }
    await persistSettings(next, true)
  }

  const handleRestartSidecar = async () => {
    setRestarting(true)
    try {
      const ok = await desktop.sidecarRestart()
      if (ok) {
        toast.success('本地 Media Core 已重启')
        const status = await desktop.sidecarStatus()
        if (status) setSidecar(status)
      } else {
        toast.error('重启本地 Media Core 失败')
      }
    } finally {
      setRestarting(false)
    }
  }

  const handleCheckUpdate = async () => {
    setCheckingUpdate(true)
    try {
      const info = await desktop.checkUpdate()
      if (info?.available) {
        toast.success(`发现新版本 v${info.version}`)
      } else {
        toast.info(`当前已是最新版本 v${info?.current_version || ''}`)
      }
    } finally {
      setCheckingUpdate(false)
    }
  }

  if (!settings) {
    return (
      <div className="flex items-center gap-2 py-8 text-sm text-[var(--nv-text-tertiary)]">
        <Loader2 size={16} className="animate-spin" aria-hidden="true" />
        <span>正在读取桌面客户端设置...</span>
      </div>
    )
  }

  const localOverride = (() => {
    try {
      return localStorage.getItem(LS_SERVER_URL)?.trim() || ''
    } catch {
      return ''
    }
  })()
  const activeMode: 'embedded' | 'remote' = localOverride || settings.server.mode === 'remote' ? 'remote' : 'embedded'
  const isMac = platform?.os === 'macos'
  const isWindows = platform?.os === 'windows'

  return (
    <div className="space-y-5">
      <div>
        <h3 className="text-base font-semibold text-[var(--nv-text-primary)]">桌面客户端</h3>
        <p className="mt-1 text-xs text-[var(--nv-text-tertiary)]">
          管理本地 Media Core、远程服务器切换、原生播放器硬件解码与窗口托盘行为。
        </p>
      </div>

      {/* 服务器连接 */}
      <div className="nv-preference-panel space-y-3">
        <div className="flex items-center justify-between gap-3">
          <div className="flex items-center gap-2 text-sm font-medium text-[var(--nv-text-primary)]">
            <Server size={15} aria-hidden="true" />
            <span>服务器连接模式</span>
          </div>
          <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--nv-border-default)] bg-[var(--nv-bg-control)] px-2.5 py-0.5 text-xs text-[var(--nv-text-secondary)]">
            <span
              className={`h-2 w-2 rounded-full ${activeMode === 'embedded' ? (sidecar?.running ? 'bg-[var(--nv-status-success)]' : 'bg-[var(--nv-status-warning)]') : 'bg-[var(--nv-action-primary)]'}`}
            />
            {activeMode === 'embedded'
              ? sidecar?.running
                ? `本地内嵌 · 127.0.0.1:${sidecar.port}`
                : '本地内嵌（未运行）'
              : `远程服务器 · ${localOverride || settings.server.remote_url}`}
          </span>
        </div>

        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            variant={activeMode === 'embedded' ? 'primary' : 'secondary'}
            size="sm"
            disabled={saving}
            onClick={() => void handleUseEmbedded()}
          >
            {activeMode === 'embedded' && <Check size={14} aria-hidden="true" />}
            <HardDrive size={14} aria-hidden="true" />
            使用本地内嵌服务
          </Button>
          {activeMode === 'embedded' && (
            <Button
              type="button"
              variant="secondary"
              size="sm"
              disabled={restarting}
              loading={restarting}
              onClick={() => void handleRestartSidecar()}
            >
              {!restarting && <RefreshCw size={14} aria-hidden="true" />}
              重启本地服务
            </Button>
          )}
        </div>

        <div className="space-y-2 border-t border-[var(--nv-border-subtle)] pt-3">
          <label htmlFor="desktop-settings-remote-url" className="block text-xs font-medium text-[var(--nv-text-secondary)]">
            连接远程 Nowen Video 服务器（NAS / Docker）
          </label>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              id="desktop-settings-remote-url"
              type="text"
              value={remoteInput}
              onChange={(e) => setRemoteInput(e.target.value)}
              placeholder="http://192.168.1.10:28888"
              className="min-w-[220px] flex-1 font-mono"
            />
            <Button
              type="button"
              variant="primary"
              size="sm"
              disabled={saving || !remoteInput.trim()}
              loading={saving}
              onClick={() => void handleSaveRemote()}
            >
              {!saving && <Wifi size={14} aria-hidden="true" />}
              测试并切换
            </Button>
          </div>
          <p className="text-[11px] text-[var(--nv-text-tertiary)]">
            切换到远程服务器后将自动停止本地内嵌 Go Media Core 以节省内存；随时可点击“使用本地内嵌服务”切回。
          </p>
        </div>
      </div>

      {/* 原生播放器渲染与画质增强 */}
      <div className="nv-preference-panel">
        <label className="nv-preference-row">
          <span>
            <strong>渲染引擎</strong>
            <small>优先使用 libmpv gpu-next（libplacebo 10-bit HDR 与零拷贝硬解）；若显卡驱动不兼容可切回 OpenGL Render API，下次起播生效。</small>
          </span>
          <Select
            aria-label="渲染引擎"
            className="!w-auto min-w-44"
            value={settings.player.render_backend || 'auto'}
            disabled={saving}
            onChange={(e) =>
              void persistSettings({
                ...settings,
                player: { ...settings.player, render_backend: e.target.value },
              })
            }
          >
            <option value="auto">自动（优先 gpu-next）</option>
            <option value="gpu-next">gpu-next（真 10-bit HDR）</option>
            <option value="opengl">OpenGL Render API（兼容）</option>
          </Select>
        </label>

        <label className="nv-preference-row">
          <span>
            <strong>硬件加速解码</strong>
            <small>优先使用 GPU 硬解（macOS VideoToolbox / Windows D3D11VA），关闭后回退 CPU 软件解码，下次起播生效。</small>
          </span>
          <input
            type="checkbox"
            role="switch"
            aria-label="硬件加速解码"
            checked={settings.player.hardware_accel}
            disabled={saving}
            onChange={(e) =>
              void persistSettings({
                ...settings,
                player: { ...settings.player, hardware_accel: e.target.checked },
              })
            }
          />
        </label>

        <label className="nv-preference-row">
          <span>
            <strong>10-bit HDR 原色输出（EDR / DXGI 10-bit）</strong>
            <small>向显示器直通 PQ / HLG / 杜比视界广色域色彩空间（target-colorspace-hint）；在 SDR 屏幕上自动回退高精度 BT.2446a 色调映射。</small>
          </span>
          <input
            type="checkbox"
            role="switch"
            aria-label="10-bit HDR 原色输出"
            checked={settings.player.hdr_passthrough ?? true}
            disabled={saving}
            onChange={(e) =>
              void persistSettings({
                ...settings,
                player: { ...settings.player, hdr_passthrough: e.target.checked },
              })
            }
          />
        </label>

        <label className="nv-preference-row">
          <span>
            <strong>默认暗部去色带（Deband）</strong>
            <small>减轻流媒体与低码率片源暗场区域的色块与梯度断层，播放中也可在播放器控制栏实时调整。</small>
          </span>
          <Select
            aria-label="默认暗部去色带"
            className="!w-auto min-w-36"
            value={settings.player.deband_level || 'off'}
            disabled={saving}
            onChange={(e) =>
              void persistSettings({
                ...settings,
                player: { ...settings.player, deband_level: e.target.value },
              })
            }
          >
            <option value="off">关闭</option>
            <option value="low">柔和</option>
            <option value="medium">标准</option>
            <option value="high">强力</option>
          </Select>
        </label>

        <label className="nv-preference-row">
          <span>
            <strong>默认实时清晰度增强</strong>
            <small>启用 EWA Lanczos 高质量缩放与自适应锐化，提升 1080p/低清片源在高分屏上的清晰度。</small>
          </span>
          <Select
            aria-label="默认实时清晰度增强"
            className="!w-auto min-w-36"
            value={settings.player.sharpen_level || 'off'}
            disabled={saving}
            onChange={(e) =>
              void persistSettings({
                ...settings,
                player: { ...settings.player, sharpen_level: e.target.value },
              })
            }
          >
            <option value="off">关闭</option>
            <option value="low">柔和</option>
            <option value="medium">标准</option>
            <option value="high">锐利</option>
          </Select>
        </label>

        <label className="nv-preference-row">
          <span>
            <strong>音频源码透传（SPDIF / HDMI Bitstream）</strong>
            <small>将 AC3 / DTS / E-AC3 / TrueHD / DTS-HD 原码直通至功放或回音壁。普通电脑音箱或耳机请保持关闭，以免无声或杂音。</small>
          </span>
          <input
            type="checkbox"
            role="switch"
            aria-label="音频源码透传"
            checked={Boolean(settings.player.audio_passthrough)}
            disabled={saving}
            onChange={(e) =>
              void persistSettings({
                ...settings,
                player: { ...settings.player, audio_passthrough: e.target.checked },
              })
            }
          />
        </label>

        {isWindows && (
          <label className="nv-preference-row">
            <span>
              <strong>WASAPI 音频独占模式</strong>
              <small>绕过 Windows 系统混音器直连功放/DAC，配合音频源码透传输出无损 TrueHD Atmos / DTS-HD MA。</small>
            </span>
            <input
              type="checkbox"
              role="switch"
              aria-label="WASAPI 音频独占模式"
              checked={Boolean(settings.player.audio_exclusive)}
              disabled={saving}
              onChange={(e) =>
                void persistSettings({
                  ...settings,
                  player: { ...settings.player, audio_exclusive: e.target.checked },
                })
              }
            />
          </label>
        )}

        <label className="nv-preference-row">
          <span>
            <strong>默认开启夜间人声增强</strong>
            <small>通过动态响度压缩抑制大动态爆炸轰鸣，同时温和提亮中频对白（源码直通开启时自动跳过）。</small>
          </span>
          <input
            type="checkbox"
            role="switch"
            aria-label="默认开启夜间人声增强"
            checked={Boolean(settings.player.night_mode)}
            disabled={saving}
            onChange={(e) =>
              void persistSettings({
                ...settings,
                player: { ...settings.player, night_mode: e.target.checked },
              })
            }
          />
        </label>

        {isMac && (
          <label className="nv-preference-row">
            <span>
              <strong>macOS 外部系统播放器</strong>
              <small>选择“系统播放器”播放时优先调用的本地应用，自动模式按 IINA → VLC → mpv → QuickTime 探测。</small>
            </span>
            <Select
              aria-label="macOS 外部系统播放器"
              className="!w-auto min-w-36"
              value={settings.player.external_player || 'auto'}
              disabled={saving}
              onChange={(e) =>
                void persistSettings({
                  ...settings,
                  player: { ...settings.player, external_player: e.target.value },
                })
              }
            >
              <option value="auto">自动检测</option>
              <option value="iina">IINA</option>
              <option value="vlc">VLC</option>
              <option value="mpv">mpv</option>
              <option value="quicktime">QuickTime Player</option>
            </Select>
          </label>
        )}
      </div>

      {/* 窗口与托盘 */}
      <div className="nv-preference-panel">
        <label className="nv-preference-row">
          <span>
            <strong>记住窗口大小</strong>
            <small>下次启动桌面端时自动恢复上次关闭前的窗口尺寸。</small>
          </span>
          <input
            type="checkbox"
            role="switch"
            aria-label="记住窗口大小"
            checked={settings.window.remember_size}
            disabled={saving}
            onChange={(e) =>
              void persistSettings({
                ...settings,
                window: { ...settings.window, remember_size: e.target.checked },
              })
            }
          />
        </label>

        <label className="nv-preference-row">
          <span>
            <strong>关闭窗口时最小化到托盘</strong>
            <small>开启后点击窗口关闭按钮将隐藏到系统托盘，保持后台本地服务运行。</small>
          </span>
          <input
            type="checkbox"
            role="switch"
            aria-label="关闭窗口时最小化到托盘"
            checked={settings.window.minimize_to_tray}
            disabled={saving}
            onChange={(e) =>
              void persistSettings({
                ...settings,
                window: { ...settings.window, minimize_to_tray: e.target.checked },
              })
            }
          />
        </label>
      </div>

      {/* 更新检查 */}
      <div className="nv-preference-panel flex items-center justify-between gap-3">
        <div className="text-xs text-[var(--nv-text-secondary)]">
          <div className="font-medium text-[var(--nv-text-primary)]">
            客户端运行环境：{platform ? `${platform.os} (${platform.arch})` : 'Desktop'}
          </div>
          <div className="mt-0.5 text-[var(--nv-text-tertiary)]">
            检查是否有新的 Nowen Video Desktop 发行版本。
          </div>
        </div>
        <Button
          type="button"
          variant="secondary"
          size="sm"
          loading={checkingUpdate}
          disabled={checkingUpdate}
          onClick={() => void handleCheckUpdate()}
        >
          {!checkingUpdate && <Sparkles size={14} aria-hidden="true" />}
          检查更新
        </Button>
      </div>
    </div>
  )
}
