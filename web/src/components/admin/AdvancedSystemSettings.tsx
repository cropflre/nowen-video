import { useEffect, useState, type CSSProperties } from 'react'
import type { SystemInfo, SystemSettings } from '@/types'
import { useWebSocket, WS_EVENTS, type TranscodeProgressData } from '@/hooks/useWebSocket'
import {
  Activity,
  AlertTriangle,
  Check,
  ChevronRight,
  Cpu,
  FolderCog,
  HardDrive,
  Link,
  Loader2,
  MonitorPlay,
  Play,
  Save,
  Scan,
  Server,
  Settings,
  ShieldAlert,
  Trash2,
  X,
  Zap,
} from 'lucide-react'
import { adminApi } from '@/api'
import { AdminPanel, AdminStatus } from '@/components/admin/AdminPrimitives'
import { Button, Input, Modal, ModalBody, ModalFooter, ModalHeader, Tag } from '@/components/design-system'

const webAppVersion = import.meta.env.VITE_APP_VERSION || '0.1.0'

type SystemSection = 'playback' | 'storage' | 'diagnostics'


type ClearResult = {
  status: string
  message: string
  total_cleared: number
  success_count: number
  error_count: number
  details: { table: string; cleared: number; status: string; message?: string }[]
}

export default function AdvancedSystemSettings({ section }: { section: SystemSection }) {
  const [systemInfo, setSystemInfo] = useState<SystemInfo | null>(null)
  const [sysSettings, setSysSettings] = useState<SystemSettings | null>(null)
  const [settingsPatch, setSettingsPatch] = useState<Partial<SystemSettings>>({})
  const [loadError, setLoadError] = useState(false)
  const [loadAttempt, setLoadAttempt] = useState(0)
  const [sysSettingsSaving, setSysSettingsSaving] = useState(false)
  const [sysSettingsMsg, setSysSettingsMsg] = useState<{ type: 'success' | 'error'; text: string } | null>(null)
  const [clearDialogOpen, setClearDialogOpen] = useState(false)
  const [clearConfirmText, setClearConfirmText] = useState('')
  const [clearLoading, setClearLoading] = useState(false)
  const [clearResult, setClearResult] = useState<ClearResult | null>(null)

  const hasSettings = section === 'playback' || section === 'storage'
  useEffect(() => {
    if (!hasSettings && section !== 'diagnostics') return
    let active = true
    setLoadError(false)
    const request = hasSettings
      ? adminApi.getSystemSettings().then(({ data }) => {
        if (active) setSysSettings(data.data)
      })
      : adminApi.systemInfo().then(({ data }) => {
        if (active) setSystemInfo(data.data)
      })
    void request.catch(() => { if (active) setLoadError(true) })
    return () => { active = false }
  }, [hasSettings, section, loadAttempt])

  const updateSettings = (patch: Partial<SystemSettings>) => {
    if (sysSettingsSaving) return
    setSysSettings((current) => current ? { ...current, ...patch } : current)
    setSettingsPatch((current) => ({ ...current, ...patch }))
  }

  const hwAccelLabel = (hw: string) => {
    switch (hw) {
      case 'qsv': return 'Intel QSV'
      case 'vaapi': return 'VAAPI'
      case 'nvenc': return 'NVIDIA NVENC'
      case 'none': return '软件编码'
      default: return hw
    }
  }

  const handleSaveSettings = async () => {
    if (!sysSettings || sysSettingsSaving || Object.keys(settingsPatch).length === 0) return
    setSysSettingsSaving(true)
    setSysSettingsMsg(null)
    try {
      const response = await adminApi.updateSystemSettings(settingsPatch)
      if (response.data.data) setSysSettings(response.data.data)
      setSettingsPatch({})
      setSysSettingsMsg({ type: 'success', text: '系统设置已保存' })
      window.setTimeout(() => setSysSettingsMsg(null), 4000)
    } catch (error: any) {
      setSysSettingsMsg({ type: 'error', text: error?.response?.data?.error || '保存失败，请稍后重试' })
    } finally {
      setSysSettingsSaving(false)
    }
  }

  const handleClearAllData = async () => {
    if (clearConfirmText !== '彻底清空') return
    setClearLoading(true)
    setClearResult(null)
    try {
      const res = await adminApi.clearAllData('CONFIRM_CLEAR_ALL')
      setClearResult(res.data.data)
      setClearDialogOpen(false)
      setClearConfirmText('')
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : '清空数据失败，请稍后重试'
      setClearResult({
        status: 'error',
        message: msg,
        total_cleared: 0,
        success_count: 0,
        error_count: 1,
        details: [],
      })
    } finally {
      setClearLoading(false)
    }
  }


  return (
    <div className="space-y-6">
      {loadError && (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
          暂时无法读取{hasSettings ? '系统设置' : '系统状态'}。
          <Button variant="secondary" size="sm" onClick={() => setLoadAttempt((attempt) => attempt + 1)}>重试</Button>
        </div>
      )}
      {hasSettings && !sysSettings && !loadError && <p role="status">正在读取设置…</p>}
      {section === 'diagnostics' && <TranscodingDiagnostics />}

      {section === 'diagnostics' && systemInfo && (
        <AdminPanel
          title="系统状态"
          description="当前服务运行环境与资源概览。"
          icon={<Server size={18} />}
        >
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <MetricCard icon={<Cpu size={16} />} label="CPU 核心数" value={`${systemInfo.cpus} 核`} detail="可用并行计算核心" accent="var(--color-primary)" />
            <MetricCard icon={<Activity size={16} />} label="Go 协程" value={String(systemInfo.goroutines)} detail="活跃 goroutine" accent="var(--color-accent)" />
            <MemoryMetric systemInfo={systemInfo} />
            <MetricCard
              icon={<Zap size={16} />}
              label="硬件加速"
              value={hwAccelLabel(systemInfo.hw_accel)}
              status={systemInfo.hw_accel !== 'none' ? 'success' : 'warning'}
              accent="var(--color-playful-warm)"
            />
            <MetricCard
              icon={<Server size={16} />}
              label="版本"
              value={`v${systemInfo.version}`}
              detail={`Web v${webAppVersion} · ${systemInfo.go_version} / ${systemInfo.os}_${systemInfo.arch}`}
              accent="var(--color-playful)"
            />
          </div>
        </AdminPanel>
      )}

      {hasSettings && sysSettings && (
        <AdminPanel
          title={section === 'storage' ? '本地数据目录' : '播放方式'}
          description="这些设置对整个服务器生效。"
          icon={<Settings size={18} />}
          bodyClassName="space-y-0"
        >
          {section === 'storage' ? (
            <>
              <SettingRow
                icon={<FolderCog size={16} />}
                title="媒体元数据存储位置"
                description="自定义媒体元数据的保存路径，留空使用默认。"
              >
                <Input
                  value={sysSettings.metadata_store_path}
                  onChange={(event) => updateSettings({ metadata_store_path: event.target.value })}
                  placeholder="留空使用默认路径"
                />
              </SettingRow>

              <SettingRow
                icon={<HardDrive size={16} />}
                title="播放缓存目录"
                description="自定义转码缓存目录，留空使用默认。"
              >
                <Input
                  value={sysSettings.play_cache_path}
                  onChange={(event) => updateSettings({ play_cache_path: event.target.value })}
                  placeholder="留空使用默认路径"
                />
              </SettingRow>
            </>
          ) : (
            <>
              <SettingRow
                icon={<Zap size={16} />}
                title="GPU 加速转码"
                description="启用 GPU 硬件加速转码，显著提升转码速度。"
                control={(
                  <ToggleButton
                    checked={sysSettings.enable_gpu_transcode}
                    onChange={() => updateSettings({ enable_gpu_transcode: !sysSettings.enable_gpu_transcode })}
                  />
                )}
              >
                {sysSettings.enable_gpu_transcode && (
                  <div className="mt-3 rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-3">
                    <div className="flex items-start justify-between gap-4">
                      <div>
                        <h4 className="text-xs font-semibold text-[var(--nv-text-secondary)]">GPU 不支持时自动回退 CPU</h4>
                        <p className="mt-1 text-xs leading-5 text-[var(--nv-text-tertiary)]">当 GPU 不支持特定格式解码时，系统自动切换至 CPU 转码。</p>
                      </div>
                      <ToggleButton
                        checked={sysSettings.gpu_fallback_cpu}
                        onChange={() => updateSettings({ gpu_fallback_cpu: !sysSettings.gpu_fallback_cpu })}
                      />
                    </div>
                  </div>
                )}
              </SettingRow>

              <SettingRow
                icon={<Link size={16} />}
                title="网盘优先直连播放"
                description="播放网盘文件时优先使用直链进行在线播放。"
                control={(
                  <ToggleButton
                    checked={sysSettings.enable_direct_link}
                    onChange={() => updateSettings({ enable_direct_link: !sysSettings.enable_direct_link })}
                  />
                )}
              />

              <SettingRow
                icon={<MonitorPlay size={16} />}
                title="优先直接播放"
                description="开启后播放器默认使用原始格式直接播放，不自动触发转码。"
                control={(
                  <ToggleButton
                    checked={sysSettings.prefer_direct_play}
                    onChange={() => updateSettings({ prefer_direct_play: !sysSettings.prefer_direct_play })}
                  />
                )}
              />

              <SettingRow
                icon={<Scan size={16} />}
                title="扫描后自动预处理"
                description="扫描媒体库完成时自动触发视频预处理和字幕预处理。"
                control={(
                  <ToggleButton
                    checked={sysSettings.auto_preprocess_on_scan}
                    onChange={() => updateSettings({ auto_preprocess_on_scan: !sysSettings.auto_preprocess_on_scan })}
                  />
                )}
              />

              <SettingRow
                icon={<Play size={16} />}
                title="播放时自动转码"
                description="播放不支持直接播放的格式时自动触发实时转码。"
                control={(
                  <ToggleButton
                    checked={sysSettings.auto_transcode_on_play}
                    onChange={() => updateSettings({ auto_transcode_on_play: !sysSettings.auto_transcode_on_play })}
                  />
                )}
              />
            </>
          )}

          <div className="border-t border-[var(--nv-border-subtle)] pt-4">
            {sysSettingsMsg && (
              <div className="mb-3">
                <AdminStatus tone={sysSettingsMsg.type === 'success' ? 'success' : 'danger'}>
                  {sysSettingsMsg.type === 'success' ? <Check size={13} /> : <X size={13} />}
                  {sysSettingsMsg.text}
                </AdminStatus>
              </div>
            )}
            <Button variant="primary" onClick={handleSaveSettings} loading={sysSettingsSaving} disabled={Object.keys(settingsPatch).length === 0}>
              {sysSettingsSaving ? <Loader2 size={15} className="animate-spin" /> : <Save size={15} />}
              {sysSettingsSaving ? '保存中...' : '保存设置'}
            </Button>
          </div>
        </AdminPanel>
      )}

      {section === 'diagnostics' && (
        <>
          <details className="nv-danger-disclosure group">
            <summary className="nv-danger-summary">
              <span className="nv-danger-summary-icon" aria-hidden="true">
                <ShieldAlert size={16} />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block text-sm font-semibold text-[var(--nv-status-danger)]">危险操作</span>
                <span className="block text-xs text-[var(--nv-text-tertiary)]">清空库记录、缓存与设置（磁盘影片文件不受影响）</span>
              </span>
              <ChevronRight size={16} aria-hidden="true" className="nv-danger-summary-chevron" />
            </summary>
            <AdminPanel
              className="mt-3 border-[color-mix(in_srgb,var(--nv-status-danger)_24%,var(--nv-border-subtle))]"
            >
              <div className="flex flex-col gap-4 sm:flex-row sm:items-start">
                <div className="flex h-11 w-11 shrink-0 items-center justify-center rounded-[var(--nv-radius-control)] bg-[color-mix(in_srgb,var(--nv-status-danger)_10%,transparent)] text-[var(--nv-status-danger)]">
                  <Trash2 size={20} />
                </div>
                <div className="min-w-0 flex-1">
                  <h4 className="text-sm font-semibold text-[var(--nv-text-primary)]">一键彻底清空所有数据</h4>
                  <p className="mt-1 text-xs leading-6 text-[var(--nv-text-tertiary)]">
                    清除用户数据、元数据、观看历史、收藏、播放列表、评论、缓存、媒体库配置和系统设置。
                    磁盘影视文件与当前管理员账号会保留，此操作不可撤销。
                  </p>
                </div>
                <Button variant="danger" size="sm" onClick={() => { setClearDialogOpen(true); setClearResult(null) }}>
                  <Trash2 size={14} />
                  清空数据
                </Button>
              </div>

              {clearResult && (
                <div className="mt-4 space-y-3 border-t border-[var(--nv-border-subtle)] pt-4">
                  <AdminStatus tone={clearResult.status === 'success' ? 'success' : clearResult.status === 'partial' ? 'warning' : 'danger'}>
                    {clearResult.status === 'success' ? <Check size={13} /> : clearResult.status === 'partial' ? <AlertTriangle size={13} /> : <X size={13} />}
                    {clearResult.message}
                  </AdminStatus>

                  {clearResult.details.length > 0 && (
                    <div className="max-h-64 overflow-auto rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)]">
                      <table className="w-full min-w-[520px] text-xs">
                        <thead className="sticky top-0 bg-[var(--nv-bg-elevated)] text-[var(--nv-text-tertiary)]">
                          <tr>
                            <th className="px-3 py-2 text-left font-semibold">数据类型</th>
                            <th className="px-3 py-2 text-right font-semibold">清理条数</th>
                            <th className="px-3 py-2 text-center font-semibold">状态</th>
                          </tr>
                        </thead>
                        <tbody>
                          {clearResult.details.map((detail) => (
                            <tr key={detail.table} className="border-t border-[var(--nv-border-subtle)]">
                              <td className="px-3 py-2 text-[var(--nv-text-primary)]">{detail.table}</td>
                              <td className="px-3 py-2 text-right font-mono text-[var(--nv-text-secondary)]">{detail.cleared}</td>
                              <td className="px-3 py-2 text-center">
                                <Tag tone={detail.status === 'success' ? 'success' : 'danger'} title={detail.message}>
                                  {detail.status === 'success' ? '成功' : '失败'}
                                </Tag>
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}

                  <div className="flex flex-wrap gap-2">
                    <Tag tone="success">成功 {clearResult.success_count} 项</Tag>
                    {clearResult.error_count > 0 && <Tag tone="danger">失败 {clearResult.error_count} 项</Tag>}
                    <Tag>共清理 {clearResult.total_cleared} 条记录</Tag>
                  </div>
                </div>
              )}
            </AdminPanel>
          </details>

          <Modal
            open={clearDialogOpen}
            onClose={() => {
              if (!clearLoading) {
                setClearDialogOpen(false)
                setClearConfirmText('')
              }
            }}
            size="sm"
            closeOnBackdrop={!clearLoading}
            closeOnEscape={!clearLoading}
            ariaLabel="确认彻底清空所有数据"
          >
            <ModalHeader
              title="确认彻底清空所有数据"
              description="此操作不可撤销，将彻底清除服务器业务数据。"
              icon={<AlertTriangle size={18} className="text-[var(--nv-status-danger)]" />}
              onClose={clearLoading ? undefined : () => {
                setClearDialogOpen(false)
                setClearConfirmText('')
              }}
            />
            <ModalBody className="space-y-4">
              <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-4 text-xs leading-6 text-[var(--nv-text-tertiary)]">
                <p className="font-semibold text-[var(--nv-text-secondary)]">将彻底清除：</p>
                <ul className="mt-2 list-disc space-y-1 pl-5">
                  <li>观看历史、收藏、播放列表、书签和评论</li>
                  <li>媒体与剧集记录、元数据、海报与缓存</li>
                  <li>刮削、转码、AI、分享、同步等业务数据</li>
                  <li>媒体库配置、系统设置和其他用户账号</li>
                </ul>
                <p className="mt-3 font-semibold text-[var(--nv-status-success)]">磁盘影视文件和当前管理员账号会保留。</p>
              </div>
              <div>
                <label htmlFor="clear-confirm" className="mb-2 block text-xs font-semibold text-[var(--nv-text-secondary)]">
                  请输入 <span className="text-[var(--nv-status-danger)]">彻底清空</span> 以确认
                </label>
                <Input
                  id="clear-confirm"
                  value={clearConfirmText}
                  onChange={(event) => setClearConfirmText(event.target.value)}
                  placeholder="彻底清空"
                  disabled={clearLoading}
                  invalid={clearConfirmText.length > 0 && clearConfirmText !== '彻底清空'}
                  autoFocus
                />
              </div>
            </ModalBody>
            <ModalFooter>
              <Button
                variant="secondary"
                onClick={() => {
                  setClearDialogOpen(false)
                  setClearConfirmText('')
                }}
                disabled={clearLoading}
              >
                取消
              </Button>
              <Button
                variant="danger"
                onClick={handleClearAllData}
                disabled={clearConfirmText !== '彻底清空' || clearLoading}
                loading={clearLoading}
              >
                {clearLoading ? <Loader2 size={14} className="animate-spin" /> : <Trash2 size={14} />}
                {clearLoading ? '正在清理...' : '彻底清空'}
              </Button>
            </ModalFooter>
          </Modal>
        </>
      )}
    </div>
  )
}

function TranscodingDiagnostics() {
  const [transcodeProgress, setTranscodeProgress] = useState<Record<string, TranscodeProgressData>>({})
  const { connected, on, off } = useWebSocket()
  useEffect(() => {
    const update = (data: TranscodeProgressData) => {
      setTranscodeProgress((current) => ({ ...current, [data.task_id]: data }))
    }
    const finish = (data: TranscodeProgressData) => {
      setTranscodeProgress(({ [data.task_id]: _finished, ...remaining }) => remaining)
    }
    on(WS_EVENTS.TRANSCODE_STARTED, update)
    on(WS_EVENTS.TRANSCODE_PROGRESS, update)
    on(WS_EVENTS.TRANSCODE_COMPLETED, finish)
    on(WS_EVENTS.TRANSCODE_FAILED, finish)
    return () => {
      off(WS_EVENTS.TRANSCODE_STARTED, update)
      off(WS_EVENTS.TRANSCODE_PROGRESS, update)
      off(WS_EVENTS.TRANSCODE_COMPLETED, finish)
      off(WS_EVENTS.TRANSCODE_FAILED, finish)
    }
  }, [on, off])

  return (
    <>
      <div className="nv-live-banner" data-connected={connected ? 'true' : 'false'}>
        <span className="nv-live-beacon" aria-hidden="true">
          <span className="nv-live-beacon-ring" />
          <span className="nv-live-beacon-core" />
        </span>
        <span className="text-sm font-semibold text-[var(--nv-text-primary)]">
          {connected ? '实时连接正常' : '实时连接未建立'}
        </span>
        <span className="text-xs text-[var(--nv-text-tertiary)]">
          {connected ? 'WebSocket 心跳在线，扫描与转码进度将实时推送' : '转码与扫描进度可能存在延迟'}
        </span>
      </div>
      {Object.keys(transcodeProgress).length > 0 && (
        <AdminPanel title="正在转码" icon={<Loader2 size={18} className="animate-spin" />} bodyClassName="space-y-3">
          {Object.entries(transcodeProgress).map(([taskId, data]) => (
            <ProgressItem
              key={`transcode-${taskId}`}
              title={`转码 · ${data.title} (${data.quality})`}
              meta={`${data.progress.toFixed(1)}%${data.speed ? ` · ${data.speed}` : ''}`}
              progress={data.progress}
              tone="warning"
            />
          ))}
        </AdminPanel>
      )}

    </>
  )
}

function ProgressItem({
  title,
  meta,
  message,
  progress,
  tone = 'active',
}: {
  title: string
  meta: string
  message?: string
  progress?: number
  tone?: 'active' | 'warning'
}) {
  const value = progress === undefined ? undefined : Math.max(0, Math.min(100, progress))
  return (
    <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm font-semibold text-[var(--nv-text-primary)]">{title}</span>
        <AdminStatus tone={tone}>{meta}</AdminStatus>
      </div>
      {value !== undefined && (
        <div className="mt-3 h-1.5 overflow-hidden rounded-full bg-[var(--nv-bg-control)]">
          <div
            className={`h-full rounded-full transition-[width] duration-300 ${tone === 'warning' ? 'bg-[var(--nv-status-warning)]' : 'bg-[var(--nv-action-primary)]'}`}
            style={{ width: `${value}%` }}
          />
        </div>
      )}
      {message && <p className="mt-2 text-xs leading-5 text-[var(--nv-text-tertiary)]">{message}</p>}
    </div>
  )
}

function MetricCard({
  icon,
  label,
  value,
  detail,
  status,
  accent = 'var(--color-primary)',
}: {
  icon: React.ReactNode
  label: string
  value: string
  detail?: string
  status?: 'success' | 'warning'
  accent?: string
}) {
  return (
    <div className="nv-metric-card" style={{ '--nv-metric-accent': accent } as CSSProperties}>
      <div className="flex items-center gap-2.5">
        <span className="nv-metric-icon" aria-hidden="true">{icon}</span>
        <span className="text-xs font-medium text-[var(--nv-text-tertiary)]">{label}</span>
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-2">
        <p className="whitespace-nowrap text-xl font-bold tracking-tight text-[var(--nv-text-primary)]">{value}</p>
        {status && <Tag tone={status} className="shrink-0 whitespace-nowrap">{status === 'success' ? '可用' : 'CPU'}</Tag>}
      </div>
      {detail && <p className="mt-1.5 text-xs leading-5 text-[var(--nv-text-tertiary)]">{detail}</p>}
    </div>
  )
}

function MemoryMetric({ systemInfo }: { systemInfo: SystemInfo }) {
  const processMB = systemInfo.memory.process_used_mb ?? systemInfo.memory.sys_mb ?? systemInfo.memory.alloc_mb
  const hostTotalMB = systemInfo.memory.system_total_mb
  const pct = systemInfo.memory.process_used_percent ?? (hostTotalMB ? (processMB / hostTotalMB) * 100 : 0)
  const pctText = pct < 1 ? pct.toFixed(2) : pct.toFixed(1)
  const fmt = (mb: number) => mb >= 1024 ? `${(mb / 1024).toFixed(2)} GB` : `${mb.toFixed(1)} MB`
  const tone = pct > 50 ? 'danger' : pct > 20 ? 'warning' : 'success'

  return (
    <div className="nv-metric-card" style={{ '--nv-metric-accent': '#10b981' } as CSSProperties}>
      <div className="flex items-center gap-2.5">
        <span className="nv-metric-icon" aria-hidden="true">
          <HardDrive size={16} />
        </span>
        <span className="text-xs font-medium text-[var(--nv-text-tertiary)]">进程内存</span>
      </div>
      <p className="mt-3 whitespace-nowrap text-xl font-bold tracking-tight text-[var(--nv-text-primary)]">{fmt(processMB)}</p>
      {hostTotalMB && (
        <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-[var(--nv-bg-control)]">
          <div
            className={`h-full rounded-full transition-[width] duration-500 ${tone === 'danger' ? 'bg-[var(--nv-status-danger)]' : tone === 'warning' ? 'bg-[var(--nv-status-warning)]' : 'bg-[var(--nv-status-success)]'}`}
            style={{ width: `${Math.min(Math.max(pct, 1.5), 100)}%` }}
          />
        </div>
      )}
      <p className="mt-1.5 text-xs text-[var(--nv-text-tertiary)]">
        {hostTotalMB ? `占主机 ${pctText}% · ` : ''}堆 {systemInfo.memory.alloc_mb.toFixed(1)} MB
      </p>
    </div>
  )
}

function SettingRow({
  icon,
  title,
  description,
  control,
  children,
}: {
  icon: React.ReactNode
  title: string
  description: string
  control?: React.ReactNode
  children?: React.ReactNode
}) {
  return (
    <div className="border-b border-[var(--nv-border-subtle)] py-5 last:border-b-0">
      <div className="flex items-start justify-between gap-4">
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2 text-[var(--nv-action-primary)]">
            {icon}
            <h4 className="text-sm font-semibold text-[var(--nv-text-primary)]">{title}</h4>
          </div>
          <p className="mt-1 text-xs leading-5 text-[var(--nv-text-tertiary)]">{description}</p>
        </div>
        {control && <div className="shrink-0">{control}</div>}
      </div>
      {children && <div className="mt-3">{children}</div>}
    </div>
  )
}

function ToggleButton({ checked, onChange }: { checked: boolean; onChange: () => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      onClick={onChange}
      className="relative inline-flex h-6 w-11 shrink-0 rounded-full border transition-[background-color,border-color] duration-200 focus:outline-none"
      style={{
        background: checked ? 'var(--nv-action-primary)' : 'var(--nv-bg-control)',
        borderColor: checked ? 'var(--nv-action-primary)' : 'var(--nv-border-default)',
      }}
    >
      <span
        className="pointer-events-none absolute top-[2px] h-[18px] w-[18px] rounded-full bg-[var(--nv-bg-elevated)] shadow-sm transition-transform duration-300"
        style={{
          transform: checked ? 'translateX(20px)' : 'translateX(2px)',
          transitionTimingFunction: 'var(--nowen-ease-playful)',
        }}
      />
    </button>
  )
}
