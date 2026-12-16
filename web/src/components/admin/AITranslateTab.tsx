import { useCallback, useEffect, useRef, useState } from 'react'
import {
  ArrowRight,
  ChevronDown,
  ChevronUp,
  Languages,
  Layers,
  Loader2,
  Play,
  RefreshCw,
  Sparkles,
  Square,
  Wand2,
  Zap,
} from 'lucide-react'
import {
  javAdminApi,
  type JavTranslateConfigData,
  type JavTranslateEngineMode,
  type JavTranslateJobState,
  type JavTranslateTestResult,
} from '@/api/jav'
import { AdminPanel, AdminStatus } from '@/components/admin/AdminPrimitives'
import { Button, Input, Tag } from '@/components/design-system'
import { useToast } from '@/components/Toast'
import { useJavTranslatePrefsStore } from '@/stores/javTranslatePrefs'
import { invalidateMediaListCaches } from '@/utils/invalidateMediaCaches'

const ENGINE_OPTIONS: Array<{ id: JavTranslateEngineMode; label: string; description: string }> = [
  {
    id: 'auto',
    label: '智能模式（推荐）',
    description: '开启 AI 时优先由大模型精翻；未开 AI 或调用失败时，自动使用免费翻译接口（Google / MyMemory）。',
  },
  {
    id: 'free',
    label: '仅免费翻译接口',
    description: '始终使用免费接口翻译（Google 免费翻译 → MyMemory 兜底），零 API Key、不消耗 AI 额度。',
  },
  {
    id: 'ai',
    label: '仅 AI 大模型',
    description: '仅使用「AI 设置」中已启用的大模型进行翻译，未开启 AI 时不会降级。',
  },
]

function engineLabel(engine?: string) {
  switch (engine) {
    case 'ai':
      return 'AI 大模型'
    case 'free_google':
      return 'Google 免费翻译'
    case 'free_mymemory':
      return 'MyMemory 免费翻译'
    case 'deeplx':
      return 'DeepLX'
    case 'baidu':
      return '百度翻译'
    default:
      return engine || '免费翻译'
  }
}

function PlayfulSwitch({
  checked,
  disabled,
  ariaLabel,
  onChange,
}: {
  checked: boolean
  disabled?: boolean
  ariaLabel: string
  onChange: () => void
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={ariaLabel}
      disabled={disabled}
      onClick={onChange}
      className="relative inline-flex h-6 w-11 shrink-0 rounded-full border transition-[background-color,border-color,opacity] duration-200 focus:outline-none disabled:opacity-50"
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

function BatchProgressBar({
  job,
  onCancel,
}: {
  job: JavTranslateJobState
  onCancel: () => void
}) {
  const pct = job.total > 0 ? Math.min(100, Math.round((job.done / job.total) * 100)) : 100
  return (
    <div className="rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface)] p-3 space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <div className="flex items-center gap-2">
          {job.running ? (
            <Loader2 size={13} className="animate-spin text-[var(--nv-action-primary)]" />
          ) : (
            <Sparkles size={13} className="text-[var(--nv-status-success)]" />
          )}
          <span className="font-semibold text-[var(--nv-text-primary)]">
            {job.running ? '正在批量翻译...' : '批量翻译已完成'}
          </span>
          {job.engine_used && <Tag tone="brand">{engineLabel(job.engine_used)}</Tag>}
        </div>
        <div className="flex items-center gap-2">
          <span className="font-mono text-[11px] text-[var(--nv-text-secondary)]">
            {job.done} / {job.total}（成功 {job.succeeded}{job.failed > 0 ? ` · 失败 ${job.failed}` : ''}）
          </span>
          {job.running && (
            <Button type="button" size="sm" variant="ghost" onClick={onCancel}>
              <Square size={11} />
              停止
            </Button>
          )}
        </div>
      </div>
      <div className="h-1.5 overflow-hidden rounded-full bg-[var(--nv-bg-control)]">
        <div
          className="h-full rounded-full transition-[width] duration-300"
          style={{
            width: `${pct}%`,
            background: job.running
              ? 'linear-gradient(90deg, var(--color-primary), var(--color-playful))'
              : 'var(--nv-status-success)',
          }}
        />
      </div>
      {job.last_error && (
        <p className="text-[11px] text-[var(--nv-status-danger)]">{job.last_error}</p>
      )}
    </div>
  )
}

export default function AITranslateTab({
  onOpenAISettings,
  onOpenNetworkSettings,
}: {
  onOpenAISettings?: () => void
  onOpenNetworkSettings?: () => void
}) {
  const toast = useToast()
  const applyPrefs = useJavTranslatePrefsStore((state) => state.applyPrefs)
  const bumpRevision = useJavTranslatePrefsStore((state) => state.bumpRevision)
  const wasRunningRef = useRef(false)

  const [config, setConfig] = useState<JavTranslateConfigData | null>(null)
  const [loading, setLoading] = useState(true)
  const [savingKey, setSavingKey] = useState('')
  const [titleBatchOpen, setTitleBatchOpen] = useState(false)
  const [seriesBatchOpen, setSeriesBatchOpen] = useState(false)
  const [startingBatch, setStartingBatch] = useState<'works' | 'series' | ''>('')

  const [sampleText, setSampleText] = useState('新人 専属 20歳 爽やか美少女 AVデビュー')
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState<JavTranslateTestResult | null>(null)

  const loadConfig = useCallback(async (silent = false) => {
    if (!silent) setLoading(true)
    try {
      const res = await javAdminApi.getTranslateConfig()
      const data = res.data?.data
      if (data) {
        setConfig(data)
        applyPrefs({
          title_enabled: data.title_enabled,
          title_auto: data.title_auto,
          series_enabled: data.series_enabled,
          series_auto: data.series_auto,
          engine: data.engine,
        })
      }
    } catch {
      if (!silent) toast.error('读取 AI 翻译配置失败，请确认服务端已更新重启')
    } finally {
      if (!silent) setLoading(false)
    }
  }, [applyPrefs, toast])

  useEffect(() => {
    void loadConfig()
  }, [loadConfig])

  const anyJobRunning = Boolean(config?.title_job?.running || config?.series_job?.running)

  useEffect(() => {
    if (wasRunningRef.current && !anyJobRunning) {
      invalidateMediaListCaches()
      bumpRevision()
    }
    wasRunningRef.current = anyJobRunning
  }, [anyJobRunning, bumpRevision])

  useEffect(() => {
    if (!anyJobRunning) return
    const timer = window.setInterval(() => {
      void loadConfig(true)
    }, 1500)
    return () => window.clearInterval(timer)
  }, [anyJobRunning, loadConfig])

  const updatePatch = async (
    key: string,
    patch: Parameters<typeof javAdminApi.updateTranslateConfig>[0],
    msg?: string,
  ) => {
    setSavingKey(key)
    try {
      const res = await javAdminApi.updateTranslateConfig(patch)
      const data = res.data?.data
      if (data) {
        setConfig(data)
        applyPrefs({
          title_enabled: data.title_enabled,
          title_auto: data.title_auto,
          series_enabled: data.series_enabled,
          series_auto: data.series_auto,
          engine: data.engine,
        })
        if (patch.title_enabled !== undefined || patch.series_enabled !== undefined) {
          invalidateMediaListCaches()
          bumpRevision()
        }
      }
      if (msg) toast.success(msg)
    } catch (error: unknown) {
      const errMsg = (error as { response?: { data?: { error?: string } } })?.response?.data?.error
      toast.error(errMsg || '保存翻译设置失败')
    } finally {
      setSavingKey('')
    }
  }

  const handleStartBatchWorks = async (mode: 'missing' | 'all') => {
    setStartingBatch('works')
    setTitleBatchOpen(true)
    try {
      const res = await javAdminApi.startBatchTranslateWorks(mode)
      toast.success(res.data?.message || '已开始批量翻译影片库标题')
      await loadConfig(true)
    } catch (error: unknown) {
      const errMsg = (error as { response?: { data?: { error?: string } } })?.response?.data?.error
      toast.error(errMsg || '启动标题批量翻译失败')
    } finally {
      setStartingBatch('')
    }
  }

  const handleStartBatchSeries = async (mode: 'missing' | 'all') => {
    setStartingBatch('series')
    setSeriesBatchOpen(true)
    try {
      const res = await javAdminApi.startBatchTranslateSeries(mode)
      toast.success(res.data?.message || '已开始批量翻译系列名称')
      await loadConfig(true)
    } catch (error: unknown) {
      const errMsg = (error as { response?: { data?: { error?: string } } })?.response?.data?.error
      toast.error(errMsg || '启动系列批量翻译失败')
    } finally {
      setStartingBatch('')
    }
  }

  const handleCancelBatch = async (kind: 'works' | 'series') => {
    try {
      await javAdminApi.cancelBatchTranslate(kind)
      toast.info('已请求停止批量翻译')
      await loadConfig(true)
    } catch {
      toast.error('停止任务失败')
    }
  }

  const handleTestTranslate = async () => {
    setTesting(true)
    setTestResult(null)
    try {
      const res = await javAdminApi.testTranslate({
        text: sampleText.trim() || undefined,
        engine: config?.engine || 'auto',
      })
      setTestResult(res.data.data)
      toast.success(`翻译成功（${engineLabel(res.data.data.engine_used)} · ${res.data.data.elapsed_ms}ms）`)
    } catch (error: unknown) {
      const errMsg = (error as { response?: { data?: { error?: string } } })?.response?.data?.error
      toast.error(errMsg || '翻译测试失败，若网络受限可在「网络与代理」中配置代理')
    } finally {
      setTesting(false)
    }
  }

  if (loading) {
    return (
      <div className="flex min-h-48 items-center justify-center gap-2.5 text-sm text-[var(--nv-text-tertiary)]">
        <Loader2 size={18} className="animate-spin text-[var(--nv-action-primary)]" />
        <span>正在读取翻译配置...</span>
      </div>
    )
  }

  if (!config) {
    return (
      <AdminPanel title="AI 翻译" icon={<Languages size={18} />}>
        <div className="flex flex-wrap items-center justify-between gap-3 text-sm text-[var(--nv-text-secondary)]">
          <span>无法加载翻译接口，请重启后端服务后重试。</span>
          <Button type="button" size="sm" variant="secondary" onClick={() => void loadConfig()}>
            <RefreshCw size={13} />
            重试
          </Button>
        </div>
      </AdminPanel>
    )
  }

  const activeEngineOption = ENGINE_OPTIONS.find((item) => item.id === config.engine) ?? ENGINE_OPTIONS[0]

  return (
    <div className="space-y-5">
      {/* 1. JAV 标题翻译（参考 JavBoss 3 行结构） */}
      <AdminPanel bodyClassName="divide-y divide-[var(--nv-border-subtle)] !py-1">
        <div className="flex items-center justify-between gap-4 py-4">
          <div className="flex min-w-0 items-start gap-3">
            <span
              className="mt-0.5 grid h-9 w-9 shrink-0 place-items-center rounded-xl"
              style={{
                background: 'color-mix(in srgb, var(--color-primary) 14%, transparent)',
                color: 'var(--color-primary)',
              }}
              aria-hidden="true"
            >
              <Languages size={17} />
            </span>
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="text-sm font-semibold text-[var(--nv-text-primary)]">JAV 标题翻译</h3>
                <Tag tone="neutral">
                  已译 {config.stats.works_translated} / {config.stats.works_total}
                </Tag>
              </div>
              <p className="mt-0.5 text-xs text-[var(--nv-text-tertiary)]">
                开启后优先展示已有中文译文，没有译文时显示原文。
              </p>
            </div>
          </div>
          <PlayfulSwitch
            checked={config.title_enabled}
            disabled={savingKey === 'title_enabled'}
            ariaLabel="JAV 标题翻译"
            onChange={() =>
              void updatePatch(
                'title_enabled',
                { title_enabled: !config.title_enabled },
                !config.title_enabled ? '已开启 JAV 标题优先显示中文译文' : '已切换为显示原始标题',
              )
            }
          />
        </div>

        <div className="flex items-center justify-between gap-4 py-4">
          <div className="min-w-0 pl-12">
            <h4 className="text-sm font-semibold text-[var(--nv-text-primary)]">自动翻译</h4>
            <p className="mt-0.5 text-xs text-[var(--nv-text-tertiary)]">
              浏览作品列表时，自动补齐当前页缺失的中文译文（未开 AI 默认用免费接口）。
            </p>
          </div>
          <PlayfulSwitch
            checked={config.title_auto}
            disabled={savingKey === 'title_auto' || !config.title_enabled}
            ariaLabel="自动翻译 JAV 标题"
            onChange={() =>
              void updatePatch(
                'title_auto',
                { title_auto: !config.title_auto },
                !config.title_auto ? '已开启当前页标题自动补译' : '已关闭标题自动补译',
              )
            }
          />
        </div>

        <div className="py-3.5">
          <button
            type="button"
            onClick={() => setTitleBatchOpen((v) => !v)}
            className="flex w-full items-center justify-between gap-3 rounded-xl px-1 py-1 text-left transition-colors hover:bg-[var(--nv-fill-hover)]"
          >
            <div className="min-w-0 pl-11">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-sm font-semibold text-[var(--nv-text-primary)]">批量翻译</span>
                {config.stats.works_missing > 0 && (
                  <Tag tone="warning">待补齐 {config.stats.works_missing} 部</Tag>
                )}
              </div>
              <p className="mt-0.5 text-xs text-[var(--nv-text-tertiary)]">
                按需补齐或重新翻译整个影片库。
              </p>
            </div>
            {titleBatchOpen ? (
              <ChevronUp size={16} className="shrink-0 text-[var(--nv-text-tertiary)]" />
            ) : (
              <ChevronDown size={16} className="shrink-0 text-[var(--nv-text-tertiary)]" />
            )}
          </button>

          {(titleBatchOpen || config.title_job?.running) && (
            <div className="mt-3 space-y-3 rounded-2xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-3.5 sm:ml-12">
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="primary"
                  loading={startingBatch === 'works'}
                  disabled={Boolean(config.title_job?.running) || config.stats.works_missing === 0}
                  onClick={() => void handleStartBatchWorks('missing')}
                >
                  <Play size={13} />
                  补齐缺失译文（{config.stats.works_missing}）
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  loading={startingBatch === 'works'}
                  disabled={Boolean(config.title_job?.running) || config.stats.works_total === 0}
                  onClick={() => void handleStartBatchWorks('all')}
                >
                  <RefreshCw size={13} />
                  重新翻译全部（{config.stats.works_total}）
                </Button>
              </div>
              {config.title_job && (
                <BatchProgressBar job={config.title_job} onCancel={() => void handleCancelBatch('works')} />
              )}
            </div>
          )}
        </div>
      </AdminPanel>

      {/* 2. JAV 系列翻译（参考 JavBoss 3 行结构） */}
      <AdminPanel bodyClassName="divide-y divide-[var(--nv-border-subtle)] !py-1">
        <div className="flex items-center justify-between gap-4 py-4">
          <div className="flex min-w-0 items-start gap-3">
            <span
              className="mt-0.5 grid h-9 w-9 shrink-0 place-items-center rounded-xl"
              style={{
                background: 'color-mix(in srgb, var(--color-playful) 15%, transparent)',
                color: 'var(--color-playful)',
              }}
              aria-hidden="true"
            >
              <Layers size={17} />
            </span>
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="text-sm font-semibold text-[var(--nv-text-primary)]">JAV 系列翻译</h3>
                <Tag tone="neutral">
                  已译 {config.stats.series_translated} / {config.stats.series_total}
                </Tag>
              </div>
              <p className="mt-0.5 text-xs text-[var(--nv-text-tertiary)]">
                开启后优先展示已有中文译文，没有译文时显示原文。
              </p>
            </div>
          </div>
          <PlayfulSwitch
            checked={config.series_enabled}
            disabled={savingKey === 'series_enabled'}
            ariaLabel="JAV 系列翻译"
            onChange={() =>
              void updatePatch(
                'series_enabled',
                { series_enabled: !config.series_enabled },
                !config.series_enabled ? '已开启 JAV 系列优先显示中文译名' : '已切换为显示系列原名',
              )
            }
          />
        </div>

        <div className="flex items-center justify-between gap-4 py-4">
          <div className="min-w-0 pl-12">
            <h4 className="text-sm font-semibold text-[var(--nv-text-primary)]">自动翻译</h4>
            <p className="mt-0.5 text-xs text-[var(--nv-text-tertiary)]">
              打开系列页时，自动补齐当前页缺失的中文系列名。
            </p>
          </div>
          <PlayfulSwitch
            checked={config.series_auto}
            disabled={savingKey === 'series_auto' || !config.series_enabled}
            ariaLabel="自动翻译 JAV 系列"
            onChange={() =>
              void updatePatch(
                'series_auto',
                { series_auto: !config.series_auto },
                !config.series_auto ? '已开启系列自动补译' : '已关闭系列自动补译',
              )
            }
          />
        </div>

        <div className="py-3.5">
          <button
            type="button"
            onClick={() => setSeriesBatchOpen((v) => !v)}
            className="flex w-full items-center justify-between gap-3 rounded-xl px-1 py-1 text-left transition-colors hover:bg-[var(--nv-fill-hover)]"
          >
            <div className="min-w-0 pl-11">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-sm font-semibold text-[var(--nv-text-primary)]">批量翻译</span>
                {config.stats.series_missing > 0 && (
                  <Tag tone="warning">待补齐 {config.stats.series_missing} 个</Tag>
                )}
              </div>
              <p className="mt-0.5 text-xs text-[var(--nv-text-tertiary)]">
                按需补齐或重新翻译全部系列名称。
              </p>
            </div>
            {seriesBatchOpen ? (
              <ChevronUp size={16} className="shrink-0 text-[var(--nv-text-tertiary)]" />
            ) : (
              <ChevronDown size={16} className="shrink-0 text-[var(--nv-text-tertiary)]" />
            )}
          </button>

          {(seriesBatchOpen || config.series_job?.running) && (
            <div className="mt-3 space-y-3 rounded-2xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-3.5 sm:ml-12">
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="primary"
                  loading={startingBatch === 'series'}
                  disabled={Boolean(config.series_job?.running) || config.stats.series_missing === 0}
                  onClick={() => void handleStartBatchSeries('missing')}
                >
                  <Play size={13} />
                  补齐缺失系列（{config.stats.series_missing}）
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  loading={startingBatch === 'series'}
                  disabled={Boolean(config.series_job?.running) || config.stats.series_total === 0}
                  onClick={() => void handleStartBatchSeries('all')}
                >
                  <RefreshCw size={13} />
                  重新翻译全部（{config.stats.series_total}）
                </Button>
              </div>
              {config.series_job && (
                <BatchProgressBar job={config.series_job} onCancel={() => void handleCancelBatch('series')} />
              )}
            </div>
          )}
        </div>
      </AdminPanel>

      {/* 3. 翻译引擎与服务商配置（未开 AI 自动免费翻译） */}
      <AdminPanel
        icon={<Wand2 size={18} className="text-[var(--nv-action-primary)]" />}
        title="翻译引擎与服务商配置"
        description="未开启 AI 时默认走免费翻译接口，开箱即用；开启 AI 后自动升级大模型精翻。"
        actions={
          onOpenAISettings ? (
            <Button type="button" size="sm" variant="secondary" onClick={onOpenAISettings}>
              配置 AI 服务商
              <ArrowRight size={13} />
            </Button>
          ) : undefined
        }
        bodyClassName="space-y-4"
      >
        {/* 当前生效引擎胶囊状态 */}
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] px-4 py-3">
          <div className="flex flex-wrap items-center gap-2.5 text-xs">
            <AdminStatus
              tone={
                config.effective_engine === 'ai'
                  ? 'active'
                  : config.effective_engine === 'free'
                    ? 'success'
                    : 'warning'
              }
            >
              <Zap size={12} />
              {config.effective_engine === 'ai'
                ? `当前生效：AI 大模型（${config.ai_provider || 'AI'}${config.ai_model ? ` · ${config.ai_model}` : ''}）`
                : config.effective_engine === 'free'
                  ? '当前生效：免费翻译接口（Google / MyMemory · 免 Key）'
                  : 'AI 未启用（当前模式需要启用 AI）'}
            </AdminStatus>
            {!config.ai_enabled && config.engine === 'auto' && (
              <span className="text-[var(--nv-text-tertiary)]">
                你尚未开启 AI，系统已自动切换为免费翻译，无需任何额外费用。
              </span>
            )}
          </div>
          {onOpenNetworkSettings && (
            <button
              type="button"
              onClick={onOpenNetworkSettings}
              className="text-xs font-medium text-[var(--nv-action-primary)] hover:underline"
            >
              网络与代理设置 →
            </button>
          )}
        </div>

        {/* 三档模式单选 */}
        <div className="space-y-2.5">
          <div className="flex flex-wrap items-center gap-2.5" role="radiogroup" aria-label="翻译引擎模式">
            {ENGINE_OPTIONS.map((option) => {
              const selected = config.engine === option.id
              return (
                <button
                  key={option.id}
                  type="button"
                  role="radio"
                  aria-checked={selected}
                  disabled={savingKey === 'engine'}
                  onClick={() => void updatePatch('engine', { engine: option.id }, `已切换为「${option.label}」`)}
                  className={`nv-proxy-mode-pill${selected ? ' is-selected' : ''}`}
                >
                  <span className="nv-proxy-radio-dot" aria-hidden="true" />
                  <span>{option.label}</span>
                </button>
              )
            })}
          </div>
          <p className="text-xs leading-5 text-[var(--nv-text-tertiary)]">{activeEngineOption.description}</p>
        </div>

        {/* 快速试译 */}
        <div className="space-y-2.5 border-t border-[var(--nv-border-subtle)] pt-4">
          <label className="block text-xs font-semibold text-[var(--nv-text-secondary)]">
            快速试译（验证当前免费接口 / AI 模型连通性）
          </label>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              type="text"
              value={sampleText}
              onChange={(event) => setSampleText(event.target.value)}
              className="min-w-0 flex-1"
              placeholder="输入任意日文标题或系列名测试..."
            />
            <Button type="button" size="sm" variant="primary" loading={testing} onClick={() => void handleTestTranslate()}>
              <Sparkles size={13} />
              测试翻译
            </Button>
          </div>
          {testResult && (
            <div className="rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-3 text-xs space-y-1.5">
              <div className="flex flex-wrap items-center gap-2">
                <Tag tone="success">{engineLabel(testResult.engine_used)}</Tag>
                <span className="font-mono text-[11px] text-[var(--nv-text-tertiary)]">{testResult.elapsed_ms}ms</span>
              </div>
              <div className="font-semibold text-[var(--nv-text-primary)]">{testResult.translated}</div>
              <div className="text-[11px] text-[var(--nv-text-tertiary)]">原文：{testResult.source}</div>
            </div>
          )}
        </div>
      </AdminPanel>
    </div>
  )
}
