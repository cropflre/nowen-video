import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  ArrowDown,
  ArrowUp,
  Check,
  ChevronDown,
  Loader2,
  Plus,
  Save,
  Settings2,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Wifi,
  X,
  Zap,
} from 'lucide-react'
import { adminApi } from '@/api'
import type {
  DanmakuProviderInput,
  DanmakuProviderTestResult,
  DanmakuProviderView,
  DanmakuSettingsView,
} from '@/types'
import { Button, Input } from '@/components/design-system'
import { AdminPanel, AdminStatus } from './AdminPrimitives'

type EditableProvider = DanmakuProviderInput & {
  _localKey: string
  has_token?: boolean
  has_app_secret?: boolean
}

type Feedback = { type: 'success' | 'error'; text: string }

const DENSITY_PRESETS = [
  { label: '清爽', value: 10, hint: '少遮画面' },
  { label: '适中', value: 18, hint: '刚刚好' },
  { label: '热闹', value: 32, hint: '弹幕护体' },
  { label: '不限', value: 0, hint: '全量狂欢' },
] as const

const REVIEW_MODES = [
  { value: 'always' as const, label: '混着看' },
  { value: 'fallback' as const, label: '没弹幕再上' },
  { value: 'off' as const, label: '只要真弹幕' },
] as const

function viewToEditable(p: DanmakuProviderView): EditableProvider {
  return {
    _localKey: p.id || Math.random().toString(36).slice(2),
    id: p.id,
    name: p.name,
    type: p.type || 'dandanplay_v2',
    base_url: p.base_url,
    token: '',
    clear_token: false,
    app_id: p.app_id || '',
    app_secret: '',
    clear_app_secret: false,
    enabled: p.enabled,
    priority: p.priority,
    use_proxy: p.use_proxy,
    timeout_sec: p.timeout_sec || 15,
    has_token: p.has_token,
    has_app_secret: p.has_app_secret,
  }
}

function guessProviderName(rawUrl: string): string {
  const lower = rawUrl.toLowerCase()
  if (lower.includes('dandanplay')) return '弹弹play 官方'
  try {
    const u = new URL(rawUrl.trim())
    return u.hostname === '127.0.0.1' || u.hostname === 'localhost'
      ? `本机弹幕源 (${u.port || '80'})`
      : u.hostname
  } catch {
    return '聚合弹幕源'
  }
}

function ToggleSwitch({
  checked,
  onChange,
  label,
}: {
  checked: boolean
  onChange: (next: boolean) => void
  label: string
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      onClick={() => onChange(!checked)}
      className="nv-danmaku-toggle"
    >
      <span className="nv-danmaku-toggle-knob" />
    </button>
  )
}

export default function DanmakuSettings({ onOpenNetwork }: { onOpenNetwork?: () => void } = {}) {
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [dirty, setDirty] = useState(false)
  const [feedback, setFeedback] = useState<Feedback | null>(null)

  const [autoMatchOnPlay, setAutoMatchOnPlay] = useState(true)
  const [autoScanSidecar, setAutoScanSidecar] = useState(true)
  const [builtinSourcesEnabled, setBuiltinSourcesEnabled] = useState(true)
  const [reviewDanmakuMode, setReviewDanmakuMode] = useState<'always' | 'fallback' | 'off'>('always')
  const [maxPerFiveSec, setMaxPerFiveSec] = useState(18)
  const [maxComments, setMaxComments] = useState(5000)
  const [blockKeywordsText, setBlockKeywordsText] = useState('')
  const [providers, setProviders] = useState<EditableProvider[]>([])

  const [quickUrl, setQuickUrl] = useState('')
  const [expandedKeys, setExpandedKeys] = useState<Record<string, boolean>>({})
  const [showAdvanced, setShowAdvanced] = useState(false)
  const [testingKey, setTestingKey] = useState<string | null>(null)
  const [testResults, setTestResults] = useState<Record<string, DanmakuProviderTestResult>>({})

  const applyView = useCallback((view: DanmakuSettingsView) => {
    setAutoMatchOnPlay(view.auto_match_on_play)
    setAutoScanSidecar(view.auto_scan_sidecar)
    setBuiltinSourcesEnabled(view.builtin_sources_enabled !== false)
    setReviewDanmakuMode(
      view.review_danmaku_mode === 'fallback' || view.review_danmaku_mode === 'off'
        ? view.review_danmaku_mode
        : 'always',
    )
    setMaxPerFiveSec(view.max_per_five_sec)
    setMaxComments(view.max_comments)
    setBlockKeywordsText((view.block_keywords || []).join(', '))
    setProviders((view.providers || []).map(viewToEditable))
    setDirty(false)
  }, [])

  const loadSettings = useCallback(async () => {
    setLoading(true)
    setFeedback(null)
    try {
      const { data } = await adminApi.getDanmakuSettings()
      if (data.data) applyView(data.data)
    } catch {
      setFeedback({ type: 'error', text: '弹幕配置暂时没拉到，稍后再试一下' })
    } finally {
      setLoading(false)
    }
  }, [applyView])

  useEffect(() => {
    void loadSettings()
  }, [loadSettings])

  const markDirty = () => {
    setDirty(true)
    if (feedback) setFeedback(null)
  }

  const runTest = async (p: EditableProvider) => {
    setTestingKey(p._localKey)
    try {
      const { data } = await adminApi.testDanmakuProvider({
        id: p.id,
        name: p.name,
        type: p.type,
        base_url: p.base_url,
        token: p.token,
        clear_token: p.clear_token,
        app_id: p.app_id,
        app_secret: p.app_secret,
        clear_app_secret: p.clear_app_secret,
        enabled: true,
        priority: p.priority,
        use_proxy: p.use_proxy,
        timeout_sec: p.timeout_sec,
      })
      setTestResults((prev) => ({ ...prev, [p._localKey]: data.data }))
    } catch (e: unknown) {
      const msg = (e as { response?: { data?: { error?: string } } })?.response?.data?.error || '没连上，检查下地址'
      setTestResults((prev) => ({
        ...prev,
        [p._localKey]: { ok: false, latency_ms: 0, message: msg, target: p.base_url },
      }))
    } finally {
      setTestingKey(null)
    }
  }

  const addPreset = (preset: 'danmu_api' | 'dandanplay' | 'webhook', customUrl?: string) => {
    const url = (customUrl || '').trim()
    const key = `new-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`
    const nextPriority = (providers.length + 1) * 10

    const item: EditableProvider =
      preset === 'dandanplay'
        ? {
            _localKey: key,
            name: '弹弹play 官方',
            type: 'dandanplay_v2',
            base_url: 'https://api.dandanplay.net',
            token: '',
            app_id: '',
            app_secret: '',
            enabled: true,
            priority: nextPriority,
            use_proxy: false,
            timeout_sec: 15,
          }
        : preset === 'webhook'
          ? {
              _localKey: key,
              name: '自定义 Webhook',
              type: 'webhook',
              base_url: url || 'http://127.0.0.1:8000/danmaku',
              token: '',
              app_id: '',
              app_secret: '',
              enabled: true,
              priority: nextPriority,
              use_proxy: false,
              timeout_sec: 15,
            }
          : {
              _localKey: key,
              name: url ? guessProviderName(url) : `弹幕源 ${providers.length + 1}`,
              type: 'dandanplay_v2',
              base_url: url || 'http://127.0.0.1:9321',
              token: '',
              app_id: '',
              app_secret: '',
              enabled: true,
              priority: nextPriority,
              use_proxy: false,
              timeout_sec: 15,
            }

    setProviders((prev) => [...prev, item])
    markDirty()

    // 弹弹play 官方需要填 AppId/AppSecret，自动帮用户展开小抽屉
    if (preset === 'dandanplay') {
      setExpandedKeys((prev) => ({ ...prev, [key]: true }))
    }
    // 如果用户通过快速输入框贴了现成地址，顺手帮他测一下
    if (url) {
      setQuickUrl('')
      void runTest(item)
    }
  }

  const handleQuickAdd = () => {
    const trimmed = quickUrl.trim()
    if (!trimmed) {
      addPreset('danmu_api')
      return
    }
    const normalized = /^https?:\/\//i.test(trimmed) ? trimmed : `http://${trimmed}`
    addPreset(normalized.toLowerCase().includes('dandanplay') ? 'dandanplay' : 'danmu_api', normalized)
  }

  const updateProvider = (localKey: string, patch: Partial<EditableProvider>) => {
    setProviders((prev) => prev.map((p) => (p._localKey === localKey ? { ...p, ...patch } : p)))
    markDirty()
  }

  const moveProvider = (index: number, delta: -1 | 1) => {
    const target = index + delta
    if (target < 0 || target >= providers.length) return
    setProviders((prev) => {
      const copy = [...prev]
      const [moved] = copy.splice(index, 1)
      copy.splice(target, 0, moved)
      return copy.map((item, idx) => ({ ...item, priority: (idx + 1) * 10 }))
    })
    markDirty()
  }

  const removeProvider = (localKey: string) => {
    setProviders((prev) => prev.filter((p) => p._localKey !== localKey))
    markDirty()
  }

  const handleSave = async () => {
    setSaving(true)
    setFeedback(null)
    try {
      const keywords = blockKeywordsText
        .split(/[\n,，]+/)
        .map((s) => s.trim())
        .filter(Boolean)

      const { data } = await adminApi.updateDanmakuSettings({
        auto_match_on_play: autoMatchOnPlay,
        auto_scan_sidecar: autoScanSidecar,
        builtin_sources_enabled: builtinSourcesEnabled,
        review_danmaku_mode: reviewDanmakuMode,
        max_per_five_sec: Number(maxPerFiveSec) || 0,
        max_comments: Number(maxComments) || 5000,
        block_keywords: keywords,
        providers: providers.map((p, idx) => ({
          id: p.id,
          name: p.name.trim() || `弹幕源 ${idx + 1}`,
          type: p.type,
          base_url: p.base_url.trim(),
          token: p.token?.trim() || '',
          clear_token: Boolean(p.clear_token),
          app_id: p.app_id?.trim() || '',
          app_secret: p.app_secret?.trim() || '',
          clear_app_secret: Boolean(p.clear_app_secret),
          enabled: p.enabled,
          priority: (idx + 1) * 10,
          use_proxy: p.use_proxy,
          timeout_sec: Number(p.timeout_sec) || 15,
        })),
      })
      if (data.data) applyView(data.data)
      setFeedback({ type: 'success', text: '保存好啦，马上生效 ✨' })
    } catch (e: unknown) {
      const msg = (e as { response?: { data?: { error?: string } } })?.response?.data?.error || '保存失败，请检查地址格式'
      setFeedback({ type: 'error', text: msg })
    } finally {
      setSaving(false)
    }
  }

  const enabledCount = useMemo(() => providers.filter((p) => p.enabled).length, [providers])
  const isReady = builtinSourcesEnabled || enabledCount > 0
  const keywordCount = useMemo(
    () => blockKeywordsText.split(/[\n,，]+/).map((s) => s.trim()).filter(Boolean).length,
    [blockKeywordsText],
  )
  const densityLabel = useMemo(() => {
    const preset = DENSITY_PRESETS.find((d) => d.value === maxPerFiveSec)
    return preset ? preset.label : `${maxPerFiveSec}条/5秒`
  }, [maxPerFiveSec])
  const reviewLabel = useMemo(
    () => REVIEW_MODES.find((m) => m.value === reviewDanmakuMode)?.label || '混着看',
    [reviewDanmakuMode],
  )

  const bannerDanmaku = isReady
    ? [
        { text: '前方高能预警 ⚡', top: '12%', delay: '0s', duration: '13s' },
        { text: '哈哈哈哈太真实了', top: '44%', delay: '-5.5s', duration: '16s' },
        { text: '弹幕护体，放心看片 🍿', top: '70%', delay: '-9.5s', duration: '14.5s' },
      ]
    : [
        { text: '打开内置直采或贴个地址就能开唠 🍿', top: '14%', delay: '0s', duration: '15s' },
        { text: '同目录 .xml 也能直接上墙 ~', top: '64%', delay: '-6.5s', duration: '17s' },
      ]

  if (loading) {
    return (
      <div className="flex items-center gap-2 py-8 text-sm text-[var(--nv-text-tertiary)]">
        <Loader2 size={16} className="animate-spin" />
        <span>弹幕频道加载中...</span>
      </div>
    )
  }

  return (
    <div className="space-y-4">
      {/* 顶部灵动弹幕飘窗 */}
      <div className="nv-danmaku-stage">
        <div className="nv-danmaku-marquee" aria-hidden="true">
          {bannerDanmaku.map((dm) => (
            <span
              key={dm.text}
              className="nv-danmaku-float"
              style={{ top: dm.top, animationDelay: dm.delay, animationDuration: dm.duration }}
            >
              {dm.text}
            </span>
          ))}
        </div>

        <div className="relative z-10 flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <span
                className="inline-flex h-2.5 w-2.5 rounded-full"
                style={{
                  background: isReady ? '#10b981' : '#ec4899',
                  boxShadow: isReady ? '0 0 0 4px rgba(16,185,129,0.16)' : '0 0 0 4px rgba(236,72,153,0.16)',
                }}
                aria-hidden="true"
              />
              <h3 className="text-base font-semibold text-[var(--nv-text-primary)]">
                {isReady
                  ? enabledCount > 0
                    ? `弹幕已就绪 · ${enabledCount} 个自建源${builtinSourcesEnabled ? ' + 内置直采' : ''}`
                    : '开箱即用 · 内置弹幕频道已就绪'
                  : '弹幕来源已暂停'}
              </h3>
            </div>
            <p className="mt-1 text-xs text-[var(--nv-text-tertiary)]">
              {isReady
                ? '不用折腾配置，点开电影自动抓弹幕并存本地，下次离线也能秒出。'
                : '打开下方“内置直采”或贴一个弹幕源地址即可马上恢复。'}
            </p>
          </div>

          <div className="flex items-center gap-2">
            {feedback && (
              <AdminStatus tone={feedback.type === 'success' ? 'success' : 'danger'}>
                {feedback.type === 'success' ? <Check size={12} /> : <X size={12} />}
                {feedback.text}
              </AdminStatus>
            )}
            <Button variant="primary" size="sm" onClick={() => void handleSave()} disabled={saving}>
              {saving ? <Loader2 size={14} className="animate-spin" /> : <Save size={14} />}
              {dirty ? '保存改动' : '保存'}
            </Button>
          </div>
        </div>
      </div>

      {/* 核心主区：开箱即用开关 + 可选自定义源 */}
      <AdminPanel
        title="弹幕来源"
        icon={<Sparkles size={16} aria-hidden="true" />}
        actions={
          providers.length > 0 && (
            <div className="flex items-center gap-1.5">
              <Button variant="secondary" size="sm" onClick={() => addPreset('danmu_api')}>
                <Plus size={13} />
                加一个源
              </Button>
            </div>
          )
        }
      >
        <div className="space-y-3">
          {/* 三个傻瓜式核心开关，开箱即默认全开 */}
          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
            <div className="flex items-center justify-between gap-3 rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] px-3.5 py-2.5">
              <div className="min-w-0">
                <div className="text-sm font-medium text-[var(--nv-text-primary)]">内置直采（免配置）</div>
                <div className="text-[11px] text-[var(--nv-text-tertiary)]">直连 B站 / 腾讯 / 爱奇艺</div>
              </div>
              <ToggleSwitch
                checked={builtinSourcesEnabled}
                onChange={(next) => {
                  setBuiltinSourcesEnabled(next)
                  markDirty()
                }}
                label="内置直采"
              />
            </div>

            <div className="flex items-center justify-between gap-3 rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] px-3.5 py-2.5">
              <div className="min-w-0">
                <div className="text-sm font-medium text-[var(--nv-text-primary)]">播片自动找弹幕</div>
                <div className="text-[11px] text-[var(--nv-text-tertiary)]">首次播放抓一次，存本地</div>
              </div>
              <ToggleSwitch
                checked={autoMatchOnPlay}
                onChange={(next) => {
                  setAutoMatchOnPlay(next)
                  markDirty()
                }}
                label="播片自动找弹幕"
              />
            </div>

            <div className="flex items-center justify-between gap-3 rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] px-3.5 py-2.5">
              <div className="min-w-0">
                <div className="text-sm font-medium text-[var(--nv-text-primary)]">读同目录 .xml</div>
                <div className="text-[11px] text-[var(--nv-text-tertiary)]">旁放同名弹幕，离线直放</div>
              </div>
              <ToggleSwitch
                checked={autoScanSidecar}
                onChange={(next) => {
                  setAutoScanSidecar(next)
                  markDirty()
                }}
                label="读同目录 .xml"
              />
            </div>
          </div>

          <div className="border-t border-[var(--nv-border-subtle)] pt-3">
          {providers.length === 0 ? (
            <div className="space-y-2.5">
              <div className="text-xs text-[var(--nv-text-tertiary)]">
                自定义扩展源（可选 · 填了会优先用，不填直接走内置三平台）
              </div>
              <div className="flex flex-col gap-2 sm:flex-row">
                <div className="min-w-0 flex-1">
                  <Input
                    value={quickUrl}
                    onChange={(e) => setQuickUrl(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault()
                        handleQuickAdd()
                      }
                    }}
                    placeholder="有自建 danmu_api / misaka？贴上地址一键接入"
                  />
                </div>
                <Button variant="secondary" size="sm" onClick={handleQuickAdd}>
                  <Zap size={14} />
                  接入扩展源
                </Button>
              </div>
              <div className="flex flex-wrap items-center gap-2 text-xs text-[var(--nv-text-tertiary)]">
                <span>快捷模板：</span>
                <button
                  type="button"
                  onClick={() => addPreset('danmu_api')}
                  className="rounded-full border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] px-2.5 py-1 text-xs text-[var(--nv-text-secondary)] transition-colors hover:border-[#ec4899] hover:text-[var(--nv-text-primary)]"
                >
                  + danmu_api / misaka
                </button>
                <button
                  type="button"
                  onClick={() => addPreset('dandanplay')}
                  className="rounded-full border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] px-2.5 py-1 text-xs text-[var(--nv-text-secondary)] transition-colors hover:border-[#ec4899] hover:text-[var(--nv-text-primary)]"
                >
                  + 弹弹play 官方
                </button>
                <button
                  type="button"
                  onClick={() => addPreset('webhook')}
                  className="rounded-full border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] px-2.5 py-1 text-xs text-[var(--nv-text-secondary)] transition-colors hover:border-[#ec4899] hover:text-[var(--nv-text-primary)]"
                >
                  + Webhook
                </button>
              </div>
            </div>
          ) : (
            <div className="space-y-2.5">
              {providers.map((p, idx) => {
                const tr = testResults[p._localKey]
                const isTesting = testingKey === p._localKey
                const isExpanded = Boolean(expandedKeys[p._localKey])
                const hasExtra = Boolean(p.has_token || p.has_app_secret || p.app_id || p.use_proxy || p.type === 'webhook')

                return (
                  <div key={p._localKey} className="nv-danmaku-card p-3">
                    <div className="flex flex-wrap items-center gap-2">
                      <ToggleSwitch
                        checked={p.enabled}
                        onChange={(next) => updateProvider(p._localKey, { enabled: next })}
                        label={`启用 ${p.name}`}
                      />

                      <div className="w-[130px] shrink-0">
                        <Input
                          value={p.name}
                          onChange={(e) => updateProvider(p._localKey, { name: e.target.value })}
                          placeholder="给它起个名"
                        />
                      </div>

                      <div className="min-w-[180px] flex-1">
                        <Input
                          value={p.base_url}
                          onChange={(e) => updateProvider(p._localKey, { base_url: e.target.value })}
                          placeholder="http://127.0.0.1:9321"
                        />
                      </div>

                      <div className="flex shrink-0 items-center gap-1">
                        <Button
                          variant="secondary"
                          size="sm"
                          disabled={isTesting}
                          onClick={() => void runTest(p)}
                        >
                          {isTesting ? <Loader2 size={13} className="animate-spin" /> : <Zap size={13} />}
                          测一下
                        </Button>
                        <Button
                          variant="secondary"
                          size="sm"
                          onClick={() =>
                            setExpandedKeys((prev) => ({ ...prev, [p._localKey]: !prev[p._localKey] }))
                          }
                          title="密钥、代理与高级设置"
                          aria-expanded={isExpanded}
                        >
                          <Settings2 size={13} />
                          {hasExtra && !isExpanded && (
                            <span className="h-1.5 w-1.5 rounded-full bg-[#ec4899]" aria-hidden="true" />
                          )}
                        </Button>
                        {providers.length > 1 && (
                          <>
                            <Button
                              variant="secondary"
                              size="sm"
                              disabled={idx === 0}
                              onClick={() => moveProvider(idx, -1)}
                              title="提高优先级"
                            >
                              <ArrowUp size={13} />
                            </Button>
                            <Button
                              variant="secondary"
                              size="sm"
                              disabled={idx === providers.length - 1}
                              onClick={() => moveProvider(idx, 1)}
                              title="降低优先级"
                            >
                              <ArrowDown size={13} />
                            </Button>
                          </>
                        )}
                        <Button
                          variant="secondary"
                          size="sm"
                          onClick={() => removeProvider(p._localKey)}
                          title="移除"
                        >
                          <Trash2 size={13} />
                        </Button>
                      </div>
                    </div>

                    {tr && (
                      <div className="mt-2 pl-12 text-xs">
                        <AdminStatus tone={tr.ok ? 'success' : 'danger'}>
                          {tr.ok ? <Check size={12} /> : <X size={12} />}
                          {tr.ok ? `通了！${tr.latency_ms} ms` : tr.message}
                        </AdminStatus>
                      </div>
                    )}

                    {/* 单个源的高级选项：默认收起，保持主界面清爽 */}
                    {isExpanded && (
                      <div className="mt-3 space-y-2.5 border-t border-[var(--nv-border-subtle)] pt-3">
                        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                          <div>
                            <label className="mb-1 block text-[11px] text-[var(--nv-text-tertiary)]">
                              Token {p.has_token && !p.clear_token ? '(已存，留空不变)' : '(选填)'}
                            </label>
                            <Input
                              type="password"
                              value={p.token || ''}
                              onChange={(e) => updateProvider(p._localKey, { token: e.target.value, clear_token: false })}
                              placeholder={p.has_token ? '••••••••' : '路径含 token 时无需填写'}
                            />
                          </div>
                          {p.type !== 'webhook' && (
                            <>
                              <div>
                                <label className="mb-1 block text-[11px] text-[var(--nv-text-tertiary)]">AppId（官方源才填）</label>
                                <Input
                                  value={p.app_id || ''}
                                  onChange={(e) => updateProvider(p._localKey, { app_id: e.target.value })}
                                  placeholder="选填"
                                />
                              </div>
                              <div>
                                <label className="mb-1 block text-[11px] text-[var(--nv-text-tertiary)]">
                                  AppSecret {p.has_app_secret && !p.clear_app_secret ? '(已存)' : '(选填)'}
                                </label>
                                <Input
                                  type="password"
                                  value={p.app_secret || ''}
                                  onChange={(e) => updateProvider(p._localKey, { app_secret: e.target.value, clear_app_secret: false })}
                                  placeholder={p.has_app_secret ? '••••••••' : '选填'}
                                />
                              </div>
                            </>
                          )}
                        </div>

                        <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-[var(--nv-text-secondary)]">
                          <div className="flex flex-wrap items-center gap-3">
                            <label className="inline-flex cursor-pointer items-center gap-1.5">
                              <input
                                type="checkbox"
                                checked={p.use_proxy}
                                onChange={(e) => updateProvider(p._localKey, { use_proxy: e.target.checked })}
                              />
                              走网络代理
                            </label>
                            <label className="inline-flex items-center gap-1.5">
                              <span>协议</span>
                              <select
                                value={p.type}
                                onChange={(e) => updateProvider(p._localKey, { type: e.target.value })}
                                className="rounded border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface)] px-1.5 py-0.5 text-xs text-[var(--nv-text-primary)]"
                              >
                                <option value="dandanplay_v2">弹弹play v2（通用）</option>
                                <option value="webhook">自定义 Webhook</option>
                              </select>
                            </label>
                            <label className="inline-flex items-center gap-1.5">
                              <span>超时</span>
                              <input
                                type="number"
                                min={3}
                                max={60}
                                value={p.timeout_sec || 15}
                                onChange={(e) => updateProvider(p._localKey, { timeout_sec: Number(e.target.value) || 15 })}
                                className="w-14 rounded border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface)] px-1.5 py-0.5 text-xs text-[var(--nv-text-primary)]"
                              />
                              <span>秒</span>
                            </label>
                          </div>
                        </div>
                      </div>
                    )}
                  </div>
                )
              })}

              <div className="flex flex-wrap items-center gap-2 pt-1 text-xs text-[var(--nv-text-tertiary)]">
                <button
                  type="button"
                  onClick={() => addPreset('dandanplay')}
                  className="hover:text-[var(--nv-text-primary)]"
                >
                  + 弹弹play 官方
                </button>
                <span aria-hidden="true">·</span>
                <button
                  type="button"
                  onClick={() => addPreset('webhook')}
                  className="hover:text-[var(--nv-text-primary)]"
                >
                  + Webhook 源
                </button>
              </div>
            </div>
          )}
          </div>
        </div>
      </AdminPanel>

      {/* 次要进阶项：默认收起，带摘要徽章 */}
      <section className="nv-admin-panel">
        <button
          type="button"
          onClick={() => setShowAdvanced((v) => !v)}
          aria-expanded={showAdvanced}
          className="flex w-full items-center justify-between gap-3 px-[18px] py-3.5 text-left transition-colors hover:bg-[var(--nv-bg-surface-soft)]"
        >
          <div className="flex items-center gap-2 text-sm font-semibold text-[var(--nv-text-primary)]">
            <SlidersHorizontal size={15} className="text-[var(--nv-text-tertiary)]" aria-hidden="true" />
            <span>更多玩法与防刷屏</span>
          </div>
          <div className="flex items-center gap-2 text-xs text-[var(--nv-text-tertiary)]">
            <span className="hidden sm:inline">
              {densityLabel} · {reviewLabel} · {keywordCount} 屏蔽词
            </span>
            <ChevronDown
              size={15}
              className={`transition-transform duration-200 ${showAdvanced ? 'rotate-180' : ''}`}
              aria-hidden="true"
            />
          </div>
        </button>

        {showAdvanced && (
          <div className="space-y-4 border-t border-[var(--nv-border-subtle)] px-[18px] py-4">
            {/* 防糊屏密度：傻瓜式四档 */}
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="text-xs font-medium text-[var(--nv-text-secondary)]">防糊屏密度</span>
                <span className="text-[11px] text-[var(--nv-text-tertiary)]">
                  单集上限
                  <input
                    type="number"
                    min={100}
                    max={15000}
                    value={maxComments}
                    onChange={(e) => {
                      setMaxComments(Number(e.target.value) || 5000)
                      markDirty()
                    }}
                    className="mx-1 w-16 rounded border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface)] px-1.5 py-0.5 text-center text-[11px] text-[var(--nv-text-primary)]"
                  />
                  条
                </span>
              </div>
              <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                {DENSITY_PRESETS.map((preset) => {
                  const active = maxPerFiveSec === preset.value
                  return (
                    <button
                      key={preset.label}
                      type="button"
                      onClick={() => {
                        setMaxPerFiveSec(preset.value)
                        markDirty()
                      }}
                      className={`rounded-xl border px-3 py-2 text-left transition-all ${
                        active
                          ? 'border-[#ec4899] bg-[color-mix(in_srgb,#ec4899_10%,var(--nv-bg-surface))] text-[var(--nv-text-primary)]'
                          : 'border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] text-[var(--nv-text-secondary)] hover:border-[var(--nv-border-strong)]'
                      }`}
                    >
                      <div className="text-xs font-semibold">{preset.label}</div>
                      <div className="text-[10px] text-[var(--nv-text-tertiary)]">{preset.hint}</div>
                    </button>
                  )
                })}
              </div>
            </div>

            {/* 冷门片短评策略 */}
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-xs font-medium text-[var(--nv-text-secondary)]">冷门片短评弹幕</span>
              <div className="flex flex-wrap items-center gap-1.5">
                {REVIEW_MODES.map((opt) => {
                  const active = reviewDanmakuMode === opt.value
                  return (
                    <button
                      key={opt.value}
                      type="button"
                      onClick={() => {
                        setReviewDanmakuMode(opt.value)
                        markDirty()
                      }}
                      className={`rounded-full border px-3 py-1 text-xs transition-colors ${
                        active
                          ? 'border-[#ec4899] bg-[color-mix(in_srgb,#ec4899_12%,var(--nv-bg-surface))] font-medium text-[var(--nv-text-primary)]'
                          : 'border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] text-[var(--nv-text-secondary)]'
                      }`}
                    >
                      {opt.label}
                    </button>
                  )
                })}
              </div>
            </div>

            {/* 屏蔽词 */}
            <div className="space-y-1.5">
              <label className="block text-xs font-medium text-[var(--nv-text-secondary)]">
                屏蔽词（逗号或换行隔开，磁力链接已默认拦截）
              </label>
              <Input
                value={blockKeywordsText}
                onChange={(e) => {
                  setBlockKeywordsText(e.target.value)
                  markDirty()
                }}
                placeholder="剧透, 广告, 加微..."
              />
            </div>

            {/* 极简兜底提示 + 网络代理直达 */}
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-dashed border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] px-3 py-2 text-[11px] text-[var(--nv-text-tertiary)]">
              <span>💡 小彩蛋：用配套浏览器扩展，逛 B站 / 豆瓣时也能顺手把弹幕和短评搬回来</span>
              {onOpenNetwork && (
                <button
                  type="button"
                  onClick={onOpenNetwork}
                  className="inline-flex items-center gap-1 font-medium text-[var(--nv-text-secondary)] hover:text-[var(--nv-text-primary)]"
                >
                  <Wifi size={12} />
                  网络代理
                </button>
              )}
            </div>
          </div>
        )}
      </section>
    </div>
  )
}
