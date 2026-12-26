import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  Activity,
  Bug,
  Check,
  CheckCircle2,
  ChevronRight,
  Copy,
  Download,
  FileText,
  Film,
  FlaskConical,
  MoreHorizontal,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  UserRound,
  X,
} from 'lucide-react'
import { errorLogsApi } from '@/api'
import { AdminStatus } from '@/components/admin/AdminPrimitives'
import ErrorLogDetailModal, {
  CATEGORY_LABELS,
  LEVEL_LABELS,
  SOURCE_LABELS,
  STATUS_LABELS,
  buildErrorMarkdown,
  levelTone,
  statusTone,
} from '@/components/admin/ErrorLogDetailModal'
import {
  Button,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Select,
  Tag,
} from '@/components/design-system'
import type {
  ErrorLogGroup,
  ErrorLogItem,
  ErrorLogListParams,
  ErrorLogStats,
} from '@/types/errorLogs'

type QuickPreset = 'all' | 'open' | 'severe' | 'resolved'

function relativeTime(iso?: string): string {
  if (!iso) return ''
  const diffSec = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000))
  if (diffSec < 10) return '刚刚'
  if (diffSec < 60) return `${diffSec} 秒前`
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)} 分钟前`
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)} 小时前`
  return `${Math.floor(diffSec / 86400)} 天前`
}

export default function ErrorLogsPanel() {
  const [preset, setPreset] = useState<QuickPreset>('all')
  const [grouped, setGrouped] = useState(false)
  const [stats, setStats] = useState<ErrorLogStats | null>(null)
  const [logs, setLogs] = useState<ErrorLogItem[]>([])
  const [groups, setGroups] = useState<ErrorLogGroup[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const pageSize = 20

  // 搜索与折叠高级筛选
  const [keyword, setKeyword] = useState('')
  const [debouncedKeyword, setDebouncedKeyword] = useState('')
  const [filtersOpen, setFiltersOpen] = useState(false)
  const [toolsOpen, setToolsOpen] = useState(false)
  const [source, setSource] = useState('all')
  const [category, setCategory] = useState('all')
  const [hours, setHours] = useState<number>(24 * 7)
  const [sort, setSort] = useState<'latest' | 'occurrences'>('latest')
  const [requestIdFilter, setRequestIdFilter] = useState('')
  const [fingerprintFilter, setFingerprintFilter] = useState('')

  // 状态与弹窗
  const [loading, setLoading] = useState(false)
  const [apiMissing, setApiMissing] = useState(false)
  const [errorMsg, setErrorMsg] = useState('')
  const [autoRefresh, setAutoRefresh] = useState(false)
  const [selectedLogId, setSelectedLogId] = useState<string | null>(null)
  const [copiedId, setCopiedId] = useState<string | null>(null)
  const [cleanupOpen, setCleanupOpen] = useState(false)
  const [cleanupMode, setCleanupMode] = useState<'30d' | '7d' | 'resolved' | 'all'>('30d')
  const [cleanupBusy, setCleanupBusy] = useState(false)
  const [testBusy, setTestBusy] = useState(false)
  const [exportBusy, setExportBusy] = useState(false)
  const [toastMsg, setToastMsg] = useState<{ tone: 'success' | 'danger'; text: string } | null>(null)

  const showToast = useCallback((tone: 'success' | 'danger', text: string) => {
    setToastMsg({ tone, text })
    window.setTimeout(() => setToastMsg((cur) => (cur?.text === text ? null : cur)), 3200)
  }, [])

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedKeyword(keyword.trim())
      setPage(1)
    }, 260)
    return () => window.clearTimeout(timer)
  }, [keyword])

  const queryParams = useMemo<ErrorLogListParams>(() => {
    const params: ErrorLogListParams = { page, size: pageSize, sort }
    if (preset === 'open') params.status = 'open'
    if (preset === 'resolved') params.status = 'resolved'
    if (preset === 'severe') params.level = 'severe'
    if (source !== 'all') params.source = source
    if (category !== 'all') params.category = category
    if (hours > 0) params.hours = hours
    if (debouncedKeyword) params.keyword = debouncedKeyword
    if (requestIdFilter) params.request_id = requestIdFilter
    if (fingerprintFilter) params.fingerprint = fingerprintFilter
    return params
  }, [page, pageSize, sort, preset, source, category, hours, debouncedKeyword, requestIdFilter, fingerprintFilter])

  const fetchAll = useCallback(async (silent = false) => {
    if (!silent) setLoading(true)
    setErrorMsg('')
    try {
      const [statsRes, listRes] = await Promise.all([
        errorLogsApi.stats(24),
        grouped ? errorLogsApi.listGroups(queryParams) : errorLogsApi.list(queryParams),
      ])
      setApiMissing(false)
      setStats(statsRes.data.data)
      setTotal(listRes.data.total || 0)
      if (grouped) {
        setGroups((listRes.data.data as ErrorLogGroup[]) || [])
      } else {
        setLogs((listRes.data.data as ErrorLogItem[]) || [])
      }
    } catch (err: any) {
      const httpStatus = err?.response?.status
      if (httpStatus === 404) {
        setApiMissing(true)
      } else {
        setApiMissing(false)
        setErrorMsg(err?.response?.data?.error || '暂时没连上报错日志接口，请稍后点刷新试试')
      }
    } finally {
      if (!silent) setLoading(false)
    }
  }, [queryParams, grouped])

  useEffect(() => {
    void fetchAll(false)
  }, [fetchAll])

  useEffect(() => {
    if (!autoRefresh) return
    const timer = window.setInterval(() => void fetchAll(true), 10_000)
    return () => window.clearInterval(timer)
  }, [autoRefresh, fetchAll])

  const handleQuickCopy = async (item: ErrorLogItem, e: React.MouseEvent) => {
    e.stopPropagation()
    try {
      await navigator.clipboard.writeText(buildErrorMarkdown(item))
      setCopiedId(item.id)
      showToast('success', '已复制这条报错的完整诊断包，直接发给开发者就行～')
      window.setTimeout(() => setCopiedId((cur) => (cur === item.id ? null : cur)), 2000)
    } catch {
      showToast('danger', '复制没成功，点开详情再试下')
    }
  }

  const handleQuickResolve = async (id: string, e: React.MouseEvent) => {
    e.stopPropagation()
    try {
      await errorLogsApi.updateStatus(id, 'resolved', '')
      showToast('success', '已标记搞定 ✓')
      void fetchAll(true)
    } catch {
      showToast('danger', '更新状态失败')
    }
  }

  const handleGroupResolve = async (fingerprint: string, e: React.MouseEvent) => {
    e.stopPropagation()
    try {
      await errorLogsApi.updateFingerprintStatus(fingerprint, 'resolved', '')
      showToast('success', '这一类问题都标记搞定啦 ✓')
      void fetchAll(true)
    } catch {
      showToast('danger', '批量更新失败')
    }
  }

  const handleTriggerTestError = async () => {
    if (testBusy) return
    setTestBusy(true)
    try {
      await errorLogsApi.createTestError()
      showToast('success', '抓到一条模拟报错啦！快点开看看现场细节～')
      setToolsOpen(false)
      void fetchAll(false)
    } catch {
      showToast('danger', '模拟报错失败，请确认服务端已更新重启')
    } finally {
      setTestBusy(false)
    }
  }

  const handleExport = async (format: 'markdown' | 'json') => {
    if (exportBusy) return
    setExportBusy(true)
    try {
      const res = await errorLogsApi.exportLogs({ ...queryParams, page: 1, size: 200, format })
      const url = URL.createObjectURL(res.data)
      const a = document.createElement('a')
      a.href = url
      const ts = new Date().toISOString().slice(0, 19).replace(/[:T]/g, '-')
      a.download = `nowen-error-logs-${ts}.${format === 'markdown' ? 'md' : 'json'}`
      document.body.appendChild(a)
      a.click()
      a.remove()
      URL.revokeObjectURL(url)
      showToast('success', `诊断包已下载（${format === 'markdown' ? 'Markdown' : 'JSON'}）`)
      setToolsOpen(false)
    } catch {
      showToast('danger', '导出失败')
    } finally {
      setExportBusy(false)
    }
  }

  const handleCleanup = async () => {
    setCleanupBusy(true)
    try {
      const payload = cleanupMode === 'all'
        ? { clear_all: true }
        : cleanupMode === 'resolved'
          ? { status: 'resolved' }
          : cleanupMode === '7d'
            ? { older_than_days: 7 }
            : { older_than_days: 30 }
      const res = await errorLogsApi.cleanup(payload)
      showToast('success', `大扫除完成，清掉了 ${res.data.deleted} 条记录`)
      setCleanupOpen(false)
      setPage(1)
      void fetchAll(false)
    } catch (err: any) {
      showToast('danger', err?.response?.data?.error || '清理失败')
    } finally {
      setCleanupBusy(false)
    }
  }

  const resetAllFilters = () => {
    setPreset('all')
    setKeyword('')
    setDebouncedKeyword('')
    setSource('all')
    setCategory('all')
    setHours(24 * 7)
    setSort('latest')
    setRequestIdFilter('')
    setFingerprintFilter('')
    setPage(1)
  }

  const extraFilterCount = (source !== 'all' ? 1 : 0)
    + (category !== 'all' ? 1 : 0)
    + (hours !== 24 * 7 ? 1 : 0)
    + (sort !== 'latest' ? 1 : 0)

  const hasAnyFilter = preset !== 'all' || Boolean(debouncedKeyword) || extraFilterCount > 0 || Boolean(requestIdFilter) || Boolean(fingerprintFilter)
  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const openIssues = stats?.open_issues ?? 0
  const severeCount = (stats?.fatal_last_24h ?? 0) + (stats?.error_last_24h ?? 0)
  const mood = apiMissing ? 'offline' : openIssues > 0 ? 'alert' : 'calm'

  const trendMax = useMemo(() => {
    if (!stats?.hourly_trend?.length) return 1
    return Math.max(1, ...stats.hourly_trend.map((b) => b.total))
  }, [stats?.hourly_trend])

  return (
    <div className="space-y-4">
      {/* 1. 灵动哨兵顶栏：情绪感知 + 精简 2 个主操作 */}
      <section className="nv-errlog-stage" data-mood={mood}>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex min-w-0 flex-1 items-start gap-3">
            <span
              className="nv-errlog-emblem"
              style={{
                color: mood === 'alert'
                  ? 'var(--nv-status-danger)'
                  : mood === 'offline'
                    ? 'var(--nv-status-warning)'
                    : 'var(--nv-status-success)',
              }}
              aria-hidden="true"
            >
              {mood === 'alert' && (
                <span className="nv-errlog-pulse" style={{ width: 10, height: 10, inset: 'auto', top: 5, right: 5 }} />
              )}
              <span className="nv-errlog-bob">
                {mood === 'calm' ? <Sparkles size={19} /> : <Bug size={19} />}
              </span>
            </span>

            <div className="min-w-0 flex-1">
              <h3 className="text-base font-bold tracking-tight text-[var(--nv-text-primary)]">
                {apiMissing
                  ? '后端小哨兵还没上班'
                  : openIssues > 0
                    ? `抓到 ${openIssues} 类小状况${severeCount > 0 ? `（含 ${severeCount} 条严重）` : ''}`
                    : '风平浪静，暂无新故障'}
              </h3>
              <p className="mt-0.5 text-xs leading-5 text-[var(--nv-text-secondary)]">
                {apiMissing
                  ? '当前运行的服务端还是旧版本，重启更新后的服务就能自动接住所有报错啦～'
                  : '后台默默替你盯梢播放、接口与页面异常；点任意一条都能一键打包发给开发者。'}
              </p>

              {/* 精简指标胶囊（不堆砌大卡片） */}
              {stats && !apiMissing && (
                <div className="mt-2.5 flex flex-wrap items-center gap-1.5 text-[11px]">
                  <Tag tone={stats.last_24h > 0 ? 'warning' : 'success'}>
                    24h 共 {stats.last_24h} 条
                  </Tag>
                  <Tag tone="neutral">端侧 {stats.client_last_24h} · 服务端 {stats.server_last_24h}</Tag>
                  <Tag tone="neutral">累计留存 {stats.total} 条</Tag>
                  {autoRefresh && (
                    <Tag tone="brand">
                      <Activity size={11} className="mr-1 inline" />
                      实时盯梢中
                    </Tag>
                  )}
                </div>
              )}
            </div>
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            {!apiMissing && (
              <Button variant="primary" size="sm" onClick={() => void handleExport('markdown')} loading={exportBusy}>
                <FileText size={14} />
                打包报告
              </Button>
            )}
            <Button variant="secondary" size="sm" iconOnly aria-label="刷新" title="刷新" onClick={() => void fetchAll(false)} loading={loading}>
              <RefreshCw size={14} className={loading ? 'animate-spin' : ''} />
            </Button>
            {!apiMissing && (
              <Button
                variant={toolsOpen ? 'primary' : 'secondary'}
                size="sm"
                iconOnly
                aria-label="更多工具"
                title="更多工具"
                onClick={() => setToolsOpen((v) => !v)}
              >
                <MoreHorizontal size={15} />
              </Button>
            )}
          </div>
        </div>

        {/* 折叠工具抽屉（把低频操作清爽收起来） */}
        {toolsOpen && !apiMissing && (
          <div className="mt-3 flex flex-wrap items-center gap-2 border-t border-[var(--nv-border-subtle)] pt-3">
            <Button
              variant={autoRefresh ? 'primary' : 'secondary'}
              size="sm"
              onClick={() => setAutoRefresh((v) => !v)}
            >
              <Activity size={13} />
              {autoRefresh ? '关闭自动刷新' : '每 10 秒自动刷新'}
            </Button>
            <Button variant="secondary" size="sm" onClick={handleTriggerTestError} loading={testBusy}>
              <FlaskConical size={13} />
              模拟一条测试报错
            </Button>
            <Button variant="secondary" size="sm" onClick={() => void handleExport('json')} loading={exportBusy}>
              <Download size={13} />
              导出 JSON
            </Button>
            <Button variant="danger" size="sm" onClick={() => setCleanupOpen(true)}>
              <Trash2 size={13} />
              清理旧日志
            </Button>
          </div>
        )}

        {toastMsg && (
          <div className="mt-2.5">
            <AdminStatus tone={toastMsg.tone}>
              {toastMsg.tone === 'success' ? <Check size={12} /> : <X size={12} />}
              {toastMsg.text}
            </AdminStatus>
          </div>
        )}
      </section>

      {/* 旧服务端 404 贴心引导 */}
      {apiMissing ? (
        <div className="rounded-2xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] px-5 py-8 text-center">
          <div className="mx-auto mb-3 flex h-11 w-11 items-center justify-center rounded-2xl bg-[color-mix(in_srgb,var(--nv-status-warning)_12%,transparent)] text-[var(--nv-status-warning)]">
            <Bug size={20} />
          </div>
          <p className="text-sm font-semibold text-[var(--nv-text-primary)]">前端已经准备好了，就等服务端重启啦</p>
          <p className="mx-auto mt-1.5 max-w-md text-xs leading-5 text-[var(--nv-text-tertiary)]">
            重新编译并重启后端服务后，点击下方按钮即可开始接收全链路报错记录。
          </p>
          <div className="mt-4">
            <Button variant="primary" size="sm" onClick={() => void fetchAll(false)} loading={loading}>
              <RefreshCw size={14} />
              重新连连看
            </Button>
          </div>
        </div>
      ) : (
        <>
          {/* 2. 极简两行工具栏（彻底避免重叠） */}
          <div className="space-y-2.5">
            {/* 第一行：傻瓜式快切药丸 + 合并同类开关 */}
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="快速筛选">
                {([
                  { id: 'all', label: '全部' },
                  { id: 'open', label: '待处理', count: stats?.open_events },
                  { id: 'severe', label: '只看严重', count: severeCount },
                  { id: 'resolved', label: '已搞定' },
                ] as { id: QuickPreset; label: string; count?: number }[]).map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    data-active={preset === item.id ? 'true' : 'false'}
                    className="nv-errlog-pill"
                    onClick={() => { setPreset(item.id); setPage(1) }}
                  >
                    <span>{item.label}</span>
                    {typeof item.count === 'number' && item.count > 0 && (
                      <span className="rounded-full bg-[color-mix(in_srgb,var(--nv-status-danger)_14%,transparent)] px-1.5 py-0.2 font-mono text-[10px] font-bold text-[var(--nv-status-danger)]">
                        {item.count}
                      </span>
                    )}
                  </button>
                ))}
              </div>

              <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-[var(--nv-text-secondary)]">
                <span>合并同类</span>
                <button
                  type="button"
                  role="switch"
                  aria-checked={grouped}
                  onClick={() => { setGrouped((v) => !v); setPage(1) }}
                  className="nv-danmaku-toggle"
                >
                  <span className="nv-danmaku-toggle-knob" />
                </button>
              </label>
            </div>

            {/* 第二行：单行弹性搜索框 + 折叠筛选按钮 */}
            <div className="flex items-center gap-2">
              <div className="nv-errlog-searchbox">
                <Search size={14} aria-hidden="true" className="shrink-0" />
                <input
                  type="search"
                  value={keyword}
                  onChange={(e) => setKeyword(e.target.value)}
                  placeholder="搜报错内容、用户名、影片名或路径…"
                  aria-label="搜索报错日志"
                />
                {keyword && (
                  <button
                    type="button"
                    onClick={() => setKeyword('')}
                    aria-label="清空搜索"
                    className="text-[var(--nv-text-tertiary)] hover:text-[var(--nv-text-primary)]"
                  >
                    <X size={13} />
                  </button>
                )}
              </div>

              <Button
                variant={filtersOpen || extraFilterCount > 0 ? 'primary' : 'secondary'}
                size="sm"
                onClick={() => setFiltersOpen((v) => !v)}
                className="shrink-0"
              >
                <SlidersHorizontal size={13} />
                筛选
                {extraFilterCount > 0 && (
                  <span className="ml-0.5 font-mono text-[11px]">({extraFilterCount})</span>
                )}
              </Button>
            </div>

            {/* 已锁定的追踪胶囊（Request ID / 指纹） */}
            {(requestIdFilter || fingerprintFilter) && (
              <div className="flex flex-wrap items-center gap-1.5">
                {requestIdFilter && (
                  <Tag tone="brand" className="inline-flex items-center gap-1.5">
                    追踪请求：{requestIdFilter.slice(0, 18)}
                    <button type="button" onClick={() => { setRequestIdFilter(''); setPage(1) }} aria-label="取消追踪">
                      <X size={11} />
                    </button>
                  </Tag>
                )}
                {fingerprintFilter && (
                  <Tag tone="quality" className="inline-flex items-center gap-1.5">
                    同类问题：{fingerprintFilter}
                    <button type="button" onClick={() => { setFingerprintFilter(''); setPage(1) }} aria-label="取消同类筛选">
                      <X size={11} />
                    </button>
                  </Tag>
                )}
              </div>
            )}

            {/* 折叠高级筛选 + 迷你趋势抽屉（默认隐藏！） */}
            {filtersOpen && (
              <div className="space-y-3 rounded-2xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-3.5">
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
                  <Select value={source} onChange={(e) => { setSource(e.target.value); setPage(1) }} aria-label="来源">
                    <option value="all">全部来源</option>
                    <option value="client">端侧（前端+播放器）</option>
                    <option value="server">服务端全部</option>
                    <option value="player">播放器</option>
                    <option value="frontend">前端界面</option>
                    <option value="http">HTTP 接口</option>
                    <option value="backend">后端服务</option>
                    <option value="database">数据库</option>
                    <option value="panic">服务端 Panic</option>
                  </Select>

                  <Select value={category} onChange={(e) => { setCategory(e.target.value); setPage(1) }} aria-label="模块">
                    <option value="all">全部模块</option>
                    {Object.entries(CATEGORY_LABELS).map(([k, label]) => (
                      <option key={k} value={k}>{label}</option>
                    ))}
                  </Select>

                  <Select value={String(hours)} onChange={(e) => { setHours(Number(e.target.value)); setPage(1) }} aria-label="时间范围">
                    <option value="1">最近 1 小时</option>
                    <option value="24">最近 24 小时</option>
                    <option value={String(24 * 7)}>最近 7 天</option>
                    <option value={String(24 * 30)}>最近 30 天</option>
                    <option value="0">全部时间</option>
                  </Select>

                  <Select value={sort} onChange={(e) => { setSort(e.target.value as 'latest' | 'occurrences'); setPage(1) }} aria-label="排序">
                    <option value="latest">最新发生优先</option>
                    <option value="occurrences">发生次数最多</option>
                  </Select>
                </div>

                {/* 热点模块 & 24h 迷你脉冲条 */}
                {stats && (stats.top_categories.length > 0 || stats.last_24h > 0) && (
                  <div className="grid grid-cols-1 gap-3 border-t border-[var(--nv-border-subtle)] pt-3 sm:grid-cols-2">
                    <div>
                      <div className="mb-1.5 text-[11px] font-medium text-[var(--nv-text-tertiary)]">近 24 小时趋势</div>
                      <div className="flex h-12 items-end gap-0.5">
                        {stats.hourly_trend.map((b, i) => {
                          const h = b.total > 0 ? Math.max(14, Math.round((b.total / trendMax) * 100)) : 0
                          return (
                            <div
                              key={`${b.hour}-${i}`}
                              className="flex h-full flex-1 items-end rounded-t bg-[var(--nv-bg-control)]"
                              title={`${b.hour}：${b.total} 条`}
                            >
                              {h > 0 && (
                                <div
                                  className="w-full rounded-t"
                                  style={{
                                    height: `${h}%`,
                                    background: b.fatal + b.error > 0 ? 'var(--nv-status-danger)' : 'var(--nv-status-warning)',
                                  }}
                                />
                              )}
                            </div>
                          )
                        })}
                      </div>
                    </div>

                    <div>
                      <div className="mb-1.5 text-[11px] font-medium text-[var(--nv-text-tertiary)]">热点模块（点选直达）</div>
                      <div className="flex flex-wrap gap-1">
                        {stats.top_categories.slice(0, 6).map((c) => (
                          <button
                            key={c.category}
                            type="button"
                            data-active={category === c.category ? 'true' : 'false'}
                            className="nv-errlog-pill"
                            onClick={() => { setCategory(category === c.category ? 'all' : c.category); setPage(1) }}
                          >
                            {CATEGORY_LABELS[c.category] || c.category}
                            <span className="font-mono text-[10px] opacity-70">{c.count}</span>
                          </button>
                        ))}
                      </div>
                    </div>
                  </div>
                )}

                {hasAnyFilter && (
                  <div className="flex justify-end">
                    <Button variant="ghost" size="sm" onClick={resetAllFilters}>
                      <X size={12} />
                      清空全部筛选
                    </Button>
                  </div>
                )}
              </div>
            )}
          </div>

          {errorMsg && (
            <div role="alert" className="rounded-xl border border-[color-mix(in_srgb,var(--nv-status-danger)_25%,transparent)] px-3.5 py-2.5 text-xs text-[var(--nv-status-danger)]">
              {errorMsg}
            </div>
          )}

          {/* 3. 精炼卡片列表 */}
          {!grouped ? (
            logs.length === 0 && !loading ? (
              <CalmEmptyState
                filtered={hasAnyFilter}
                onReset={resetAllFilters}
                onTest={handleTriggerTestError}
                testing={testBusy}
              />
            ) : (
              <div className="space-y-2">
                {logs.map((item) => (
                  <article
                    key={item.id}
                    role="button"
                    tabIndex={0}
                    onClick={() => setSelectedLogId(item.id)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault()
                        setSelectedLogId(item.id)
                      }
                    }}
                    className="nv-errlog-card"
                  >
                    <div className="flex items-start justify-between gap-2.5">
                      <div className="min-w-0 flex-1 space-y-1">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <Tag tone={levelTone(item.level)}>{LEVEL_LABELS[item.level] || item.level}</Tag>
                          <Tag>{SOURCE_LABELS[item.source] || item.source}</Tag>
                          <Tag tone="brand">{CATEGORY_LABELS[item.category] || item.category}</Tag>
                          {item.status_code >= 400 && (
                            <Tag tone={item.status_code >= 500 ? 'danger' : 'warning'}>{item.status_code}</Tag>
                          )}
                          {item.occurrence_count > 1 && <Tag tone="warning">×{item.occurrence_count}</Tag>}
                          <span className="text-[11px] text-[var(--nv-text-tertiary)]">{relativeTime(item.last_seen_at)}</span>
                        </div>

                        <div className="line-clamp-1 text-[13.5px] font-semibold text-[var(--nv-text-primary)]">
                          {item.title}
                        </div>

                        <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11.5px] text-[var(--nv-text-tertiary)]">
                          {(item.username || item.client_ip) && (
                            <span className="inline-flex items-center gap-1">
                              <UserRound size={11} />
                              {item.username || item.client_ip}
                            </span>
                          )}
                          {(item.media_title || item.media_id) && (
                            <span className="inline-flex max-w-[200px] items-center gap-1 truncate text-[var(--nv-text-secondary)]">
                              <Film size={11} className="shrink-0" />
                              <span className="truncate">{item.media_title || item.media_id}</span>
                            </span>
                          )}
                          {(item.path || item.page_url) && (
                            <span className="max-w-[260px] truncate font-mono text-[11px]">
                              {item.path || item.page_url}
                            </span>
                          )}
                        </div>
                      </div>

                      <div className="flex shrink-0 items-center gap-1">
                        {item.status !== 'open' && (
                          <AdminStatus tone={statusTone(item.status)}>
                            {STATUS_LABELS[item.status]}
                          </AdminStatus>
                        )}
                        <Button
                          variant="ghost"
                          size="sm"
                          iconOnly
                          aria-label="复制完整诊断"
                          title="一键复制发给开发者"
                          onClick={(e) => void handleQuickCopy(item, e)}
                        >
                          {copiedId === item.id ? <Check size={13} className="text-[var(--nv-status-success)]" /> : <Copy size={13} />}
                        </Button>
                        {item.status !== 'resolved' && (
                          <Button
                            variant="ghost"
                            size="sm"
                            iconOnly
                            aria-label="标记已搞定"
                            title="标记已搞定"
                            onClick={(e) => void handleQuickResolve(item.id, e)}
                          >
                            <Check size={14} />
                          </Button>
                        )}
                        <ChevronRight size={14} className="text-[var(--nv-text-tertiary)]" />
                      </div>
                    </div>
                  </article>
                ))}
              </div>
            )
          ) : (
            groups.length === 0 && !loading ? (
              <CalmEmptyState
                filtered={hasAnyFilter}
                onReset={resetAllFilters}
                onTest={handleTriggerTestError}
                testing={testBusy}
              />
            ) : (
              <div className="space-y-2">
                {groups.map((grp) => (
                  <article
                    key={grp.fingerprint}
                    role="button"
                    tabIndex={0}
                    onClick={() => setSelectedLogId(grp.latest.id)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault()
                        setSelectedLogId(grp.latest.id)
                      }
                    }}
                    className="nv-errlog-card"
                  >
                    <div className="flex items-start justify-between gap-2.5">
                      <div className="min-w-0 flex-1 space-y-1">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <Tag tone={levelTone(grp.latest.level)}>{LEVEL_LABELS[grp.latest.level] || grp.latest.level}</Tag>
                          <Tag>{SOURCE_LABELS[grp.latest.source] || grp.latest.source}</Tag>
                          <Tag tone="warning">共 {grp.total_occurrences} 次</Tag>
                          {grp.affected_users > 0 && <Tag>{grp.affected_users} 人遇到</Tag>}
                          <span className="text-[11px] text-[var(--nv-text-tertiary)]">{relativeTime(grp.last_seen_at)}</span>
                        </div>
                        <div className="line-clamp-1 text-[13.5px] font-semibold text-[var(--nv-text-primary)]">
                          {grp.latest.title}
                        </div>
                      </div>

                      <div className="flex shrink-0 items-center gap-1.5">
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={(e) => {
                            e.stopPropagation()
                            setFingerprintFilter(grp.fingerprint)
                            setGrouped(false)
                            setPage(1)
                          }}
                        >
                          看明细
                        </Button>
                        {grp.open_count > 0 ? (
                          <Button variant="ghost" size="sm" onClick={(e) => void handleGroupResolve(grp.fingerprint, e)}>
                            <Check size={13} />
                            全搞定
                          </Button>
                        ) : (
                          <AdminStatus tone="success">已搞定</AdminStatus>
                        )}
                      </div>
                    </div>
                  </article>
                ))}
              </div>
            )
          )}

          {/* 精简分页 */}
          {total > pageSize && (
            <div className="flex items-center justify-between pt-1 text-xs text-[var(--nv-text-tertiary)]">
              <span>第 {page} / {totalPages} 页 · 共 {total} 条</span>
              <div className="flex items-center gap-1.5">
                <Button variant="secondary" size="sm" disabled={page <= 1 || loading} onClick={() => setPage((p) => Math.max(1, p - 1))}>
                  上一页
                </Button>
                <Button variant="secondary" size="sm" disabled={page >= totalPages || loading} onClick={() => setPage((p) => Math.min(totalPages, p + 1))}>
                  下一页
                </Button>
              </div>
            </div>
          )}
        </>
      )}

      {/* 详情弹窗 */}
      <ErrorLogDetailModal
        logId={selectedLogId}
        onClose={() => setSelectedLogId(null)}
        onSelectLogId={(id) => setSelectedLogId(id)}
        onFilterByRequestId={(reqId) => {
          setRequestIdFilter(reqId)
          setGrouped(false)
          setHours(0)
          setPage(1)
        }}
        onFilterByFingerprint={(fp) => {
          setFingerprintFilter(fp)
          setGrouped(false)
          setHours(0)
          setPage(1)
        }}
        onMutated={() => void fetchAll(true)}
      />

      {/* 清理弹窗 */}
      <Modal open={cleanupOpen} onClose={() => !cleanupBusy && setCleanupOpen(false)} size="sm" ariaLabel="清理报错日志">
        <ModalHeader
          title="给日志来次大扫除"
          description="系统每天也会自动清理 30 天前的旧记录。"
          icon={<Trash2 size={18} className="text-[var(--nv-status-danger)]" />}
          onClose={cleanupBusy ? undefined : () => setCleanupOpen(false)}
        />
        <ModalBody className="space-y-2 text-xs">
          {[
            { id: '30d', title: '扫掉 30 天前的旧日志', desc: '留着最近一个月的现场' },
            { id: '7d', title: '扫掉 7 天前的旧日志', desc: '只留最近一周' },
            { id: 'resolved', title: '只清掉「已搞定」的', desc: '还没修的都会留着' },
            { id: 'all', title: '全部清空', desc: '清空所有记录，清完就找不回来了哦' },
          ].map((opt) => (
            <label
              key={opt.id}
              className={`flex cursor-pointer items-start gap-2.5 rounded-xl border p-3 transition-colors ${
                cleanupMode === opt.id
                  ? 'border-[var(--color-primary)] bg-[var(--nv-fill-active)]'
                  : 'border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] hover:bg-[var(--nv-fill-hover)]'
              }`}
            >
              <input
                type="radio"
                name="cleanup-mode"
                checked={cleanupMode === opt.id}
                onChange={() => setCleanupMode(opt.id as typeof cleanupMode)}
                className="mt-0.5"
              />
              <div>
                <div className="font-semibold text-[var(--nv-text-primary)]">{opt.title}</div>
                <div className="mt-0.5 text-[var(--nv-text-tertiary)]">{opt.desc}</div>
              </div>
            </label>
          ))}
        </ModalBody>
        <ModalFooter>
          <Button variant="secondary" size="sm" disabled={cleanupBusy} onClick={() => setCleanupOpen(false)}>
            算了
          </Button>
          <Button variant="danger" size="sm" loading={cleanupBusy} onClick={handleCleanup}>
            <Trash2 size={14} />
            确认清理
          </Button>
        </ModalFooter>
      </Modal>
    </div>
  )
}

function CalmEmptyState({
  filtered,
  onReset,
  onTest,
  testing,
}: {
  filtered: boolean
  onReset: () => void
  onTest: () => void
  testing: boolean
}) {
  return (
    <div className="rounded-2xl border border-dashed border-[var(--nv-border-default)] bg-[var(--nv-bg-surface-soft)] px-6 py-10 text-center">
      <div className="mx-auto mb-3 flex h-11 w-11 items-center justify-center rounded-2xl bg-[color-mix(in_srgb,var(--nv-status-success)_12%,transparent)] text-[var(--nv-status-success)]">
        <CheckCircle2 size={22} />
      </div>
      <h4 className="text-sm font-semibold text-[var(--nv-text-primary)]">
        {filtered ? '这个条件下啥异常也没搜到' : '干干净净，一只 Bug 也没抓到'}
      </h4>
      <p className="mx-auto mt-1 max-w-sm text-xs leading-5 text-[var(--nv-text-tertiary)]">
        {filtered
          ? '换个关键词或清空筛选条件看看。'
          : '以后不管是放不出片、刮削出错还是页面卡崩，都会乖乖躺在这里等你查收。'}
      </p>
      <div className="mt-4 flex justify-center gap-2">
        {filtered ? (
          <Button variant="secondary" size="sm" onClick={onReset}>清空筛选</Button>
        ) : (
          <Button variant="secondary" size="sm" onClick={onTest} loading={testing}>
            <FlaskConical size={13} />
            模拟一条试试手感
          </Button>
        )}
      </div>
    </div>
  )
}
