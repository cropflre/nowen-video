import { useEffect, useMemo, useState } from 'react'
import {
  Activity,
  AlertOctagon,
  AlertTriangle,
  Check,
  ChevronRight,
  Clock,
  Code2,
  Copy,
  Download,
  ExternalLink,
  Film,
  Footprints,
  Globe,
  Link2,
  Monitor,
  Sparkles,
  Trash2,
  UserRound,
} from 'lucide-react'
import { errorLogsApi } from '@/api'
import { AdminStatus, type AdminStatusTone } from '@/components/admin/AdminPrimitives'
import {
  Button,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Tag,
  Textarea,
  type TagTone,
} from '@/components/design-system'
import type { ErrorBreadcrumb, ErrorLogDetail, ErrorLogItem, ErrorLogStatus } from '@/types/errorLogs'

export const LEVEL_LABELS: Record<string, string> = {
  fatal: '致命',
  error: '错误',
  warn: '警告',
}

export const SOURCE_LABELS: Record<string, string> = {
  frontend: '前端',
  player: '播放器',
  http: '接口',
  backend: '服务端',
  database: '数据库',
  panic: '崩溃 Panic',
}

export const CATEGORY_LABELS: Record<string, string> = {
  playback: '播放',
  transcode: '转码',
  scanner: '扫描',
  scraper: '刮削',
  jav: 'JAV',
  danmaku: '弹幕',
  subtitle: '字幕',
  storage: '存储',
  auth: '登录/权限',
  network: '网络',
  database: '数据库',
  ai: 'AI',
  emby: 'Emby',
  ui: '界面',
  api: '接口',
  system: '系统',
}

export const STATUS_LABELS: Record<ErrorLogStatus, string> = {
  open: '待处理',
  acknowledged: '排查中',
  resolved: '已搞定',
  ignored: '忽略',
}

export function levelTone(level: string): TagTone {
  if (level === 'fatal' || level === 'error') return 'danger'
  if (level === 'warn') return 'warning'
  return 'neutral'
}

export function statusTone(status: string): AdminStatusTone {
  switch (status) {
    case 'resolved': return 'success'
    case 'acknowledged': return 'active'
    case 'ignored': return 'neutral'
    default: return 'danger'
  }
}

export function formatDateTime(iso?: string | null): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  })
}

function parseJSONSafe<T>(raw?: string): T | null {
  if (!raw || !raw.trim()) return null
  try {
    return JSON.parse(raw) as T
  } catch {
    return null
  }
}

function prettyJSON(raw?: string): string {
  if (!raw || !raw.trim()) return ''
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

export function buildErrorMarkdown(item: ErrorLogItem, related: ErrorLogItem[] = []): string {
  const lines: string[] = [
    `# [${item.level.toUpperCase()}][${item.source}/${item.category}] ${item.title}`,
    '',
    `- **日志 ID**: \`${item.id}\``,
    `- **问题指纹**: \`${item.fingerprint}\` (累计次数: ${item.occurrence_count}, 状态: ${item.status})`,
    `- **时间**: 首次 ${formatDateTime(item.first_seen_at)} / 最近 ${formatDateTime(item.last_seen_at)}`,
  ]
  if (item.request_id) lines.push(`- **Request ID**: \`${item.request_id}\``)
  if (item.session_id) lines.push(`- **Session ID**: \`${item.session_id}\``)
  if (item.error_code) lines.push(`- **错误码**: \`${item.error_code}\``)
  if (item.method || item.path || item.status_code) {
    lines.push(`- **请求**: \`${item.method || 'GET'} ${item.path}\` (HTTP ${item.status_code || '-'}, ${item.latency_ms}ms)`)
  }
  if (item.query) lines.push(`- **查询参数**: \`${item.query}\``)
  if (item.page_url) lines.push(`- **页面**: \`${item.page_url}\``)
  if (item.username || item.user_id || item.client_ip) {
    lines.push(`- **用户/终端**: user=\`${item.username || '匿名'}\` (id=\`${item.user_id || '-'}\`, role=\`${item.user_role || '-'}\`), ip=\`${item.client_ip || '-'}\`, platform=\`${item.client_platform || '-'}\`, version=\`${item.app_version || '-'}\``)
  }
  if (item.user_agent) lines.push(`- **User-Agent**: \`${item.user_agent}\``)
  if (item.media_id || item.media_title) {
    lines.push(`- **关联影片**: ${item.media_title || '-'} (media_id=\`${item.media_id || '-'}\`)`)
  }
  if (item.caller || item.function_name) {
    lines.push(`- **代码位置**: \`${item.caller || '-'}\` ${item.function_name || ''}`)
  }

  lines.push('', '## 错误详情', '```', item.message || '', '```')
  if (item.stack_trace) lines.push('', '## 调用堆栈', '```', item.stack_trace, '```')
  if (item.component_stack) lines.push('', '## React 组件堆栈', '```', item.component_stack, '```')
  if (item.request_headers) lines.push('', '## 请求头', '```json', prettyJSON(item.request_headers), '```')
  if (item.request_body) lines.push('', '## 请求体', '```json', prettyJSON(item.request_body), '```')
  if (item.response_body) lines.push('', '## 响应体', '```json', prettyJSON(item.response_body), '```')
  if (item.breadcrumbs_json) lines.push('', '## 用户操作轨迹', '```json', prettyJSON(item.breadcrumbs_json), '```')
  if (item.context_json) lines.push('', '## 诊断上下文', '```json', prettyJSON(item.context_json), '```')
  if (item.client_env_json) lines.push('', '## 客户端环境', '```json', prettyJSON(item.client_env_json), '```')
  if (item.server_env_json) lines.push('', '## 服务端环境', '```json', prettyJSON(item.server_env_json), '```')
  if (related.length > 0) {
    lines.push('', `## 同一请求链路关联报错 (${related.length} 条)`)
    for (const rel of related) {
      lines.push(`- [${rel.level.toUpperCase()}][${rel.source}] ${formatDateTime(rel.created_at)} — ${rel.title}`)
    }
  }
  return lines.join('\n')
}

interface Props {
  logId: string | null
  onClose: () => void
  onSelectLogId: (id: string) => void
  onFilterByRequestId: (requestId: string) => void
  onFilterByFingerprint: (fingerprint: string) => void
  onMutated: () => void
}

export default function ErrorLogDetailModal({
  logId,
  onClose,
  onSelectLogId,
  onFilterByRequestId,
  onFilterByFingerprint,
  onMutated,
}: Props) {
  const [detail, setDetail] = useState<ErrorLogDetail | null>(null)
  const [loading, setLoading] = useState(false)
  const [loadError, setLoadError] = useState('')
  const [statusDraft, setStatusDraft] = useState<ErrorLogStatus>('open')
  const [noteDraft, setNoteDraft] = useState('')
  const [applyToGroup, setApplyToGroup] = useState(false)
  const [saving, setSaving] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [copiedKey, setCopiedKey] = useState<string | null>(null)
  const [feedback, setFeedback] = useState<{ tone: 'success' | 'danger'; text: string } | null>(null)

  useEffect(() => {
    if (!logId) {
      setDetail(null)
      return
    }
    let active = true
    setLoading(true)
    setLoadError('')
    setFeedback(null)
    setApplyToGroup(false)
    void errorLogsApi
      .detail(logId)
      .then(({ data }) => {
        if (!active) return
        setDetail(data.data)
        setStatusDraft(data.data.log.status)
        setNoteDraft(data.data.log.note || '')
      })
      .catch((err: any) => {
        if (active) setLoadError(err?.response?.data?.error || '读取这条报错详情失败了')
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => { active = false }
  }, [logId])

  const log = detail?.log ?? null

  const breadcrumbs = useMemo(
    () => parseJSONSafe<ErrorBreadcrumb[]>(log?.breadcrumbs_json) ?? [],
    [log?.breadcrumbs_json],
  )
  const headersObj = useMemo(
    () => parseJSONSafe<Record<string, string>>(log?.request_headers),
    [log?.request_headers],
  )
  const clientEnv = useMemo(
    () => parseJSONSafe<Record<string, unknown>>(log?.client_env_json),
    [log?.client_env_json],
  )
  const serverEnv = useMemo(
    () => parseJSONSafe<Record<string, unknown>>(log?.server_env_json),
    [log?.server_env_json],
  )

  const copyText = async (key: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      setCopiedKey(key)
      window.setTimeout(() => setCopiedKey((cur) => (cur === key ? null : cur)), 2200)
    } catch {
      /* ignore */
    }
  }

  const handleStatusChange = async (nextStatus: ErrorLogStatus, customNote?: string) => {
    if (!log || saving) return
    setStatusDraft(nextStatus)
    setSaving(true)
    setFeedback(null)
    const finalNote = customNote ?? noteDraft
    try {
      if (applyToGroup && log.fingerprint) {
        const res = await errorLogsApi.updateFingerprintStatus(log.fingerprint, nextStatus, finalNote)
        setFeedback({ tone: 'success', text: res.data.message || '整组都更新好啦' })
      } else {
        const res = await errorLogsApi.updateStatus(log.id, nextStatus, finalNote)
        setDetail((prev) => (prev ? { ...prev, log: res.data.data } : prev))
        setFeedback({ tone: 'success', text: '已保存' })
      }
      onMutated()
    } catch (err: any) {
      setFeedback({ tone: 'danger', text: err?.response?.data?.error || '保存失败' })
    } finally {
      setSaving(false)
    }
  }

  const handleDelete = async () => {
    if (!log || deleting) return
    setDeleting(true)
    try {
      await errorLogsApi.deleteOne(log.id)
      onMutated()
      onClose()
    } catch (err: any) {
      setFeedback({ tone: 'danger', text: err?.response?.data?.error || '删除失败' })
      setDeleting(false)
    }
  }

  const handleDownloadJSON = async () => {
    if (!log) return
    try {
      const res = await errorLogsApi.exportLogs({ id: log.id, format: 'json' })
      const url = URL.createObjectURL(res.data)
      const a = document.createElement('a')
      a.href = url
      a.download = `nowen-error-${log.fingerprint || log.id.slice(0, 8)}.json`
      document.body.appendChild(a)
      a.click()
      a.remove()
      URL.revokeObjectURL(url)
    } catch {
      setFeedback({ tone: 'danger', text: '导出失败' })
    }
  }

  const hasHttpInfo = Boolean(
    log && (log.method || log.status_code > 0 || log.request_headers || log.request_body || log.response_body || log.query),
  )
  const hasEnvInfo = Boolean(log && (log.context_json || clientEnv || serverEnv || log.user_agent))
  const relatedCount = (detail?.related_by_request.length ?? 0) + (detail?.recent_by_fingerprint.length ?? 0)

  return (
    <Modal open={Boolean(logId)} onClose={onClose} size="lg" ariaLabel="报错现场详情">
      <ModalHeader
        title={log ? log.title : '看看发生了什么'}
        description={
          log ? (
            <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-xs">
              <Tag tone={levelTone(log.level)}>{LEVEL_LABELS[log.level] || log.level}</Tag>
              <Tag>{SOURCE_LABELS[log.source] || log.source}</Tag>
              <Tag tone="brand">{CATEGORY_LABELS[log.category] || log.category}</Tag>
              {log.status_code > 0 && <Tag tone={log.status_code >= 500 ? 'danger' : 'warning'}>HTTP {log.status_code}</Tag>}
              {log.occurrence_count > 1 && <Tag tone="warning">×{log.occurrence_count} 次</Tag>}
              <AdminStatus tone={statusTone(log.status)}>{STATUS_LABELS[log.status] || log.status}</AdminStatus>
            </div>
          ) : undefined
        }
        icon={
          log?.level === 'warn'
            ? <AlertTriangle size={18} className="text-[var(--nv-status-warning)]" />
            : <AlertOctagon size={18} className="text-[var(--nv-status-danger)]" />
        }
        onClose={onClose}
      />

      <ModalBody className="space-y-3.5">
        {loading && (
          <div role="status" className="py-10 text-center text-sm text-[var(--nv-text-tertiary)]">
            正在把出错现场还原出来…
          </div>
        )}
        {loadError && (
          <div role="alert" className="rounded-xl border border-[color-mix(in_srgb,var(--nv-status-danger)_28%,transparent)] p-3.5 text-xs text-[var(--nv-status-danger)]">
            {loadError}
          </div>
        )}

        {log && detail && !loading && (
          <>
            {/* 傻瓜式顶部动作条：一键发给开发者 / AI */}
            <div className="flex flex-wrap items-center justify-between gap-2.5 rounded-2xl border border-[color-mix(in_srgb,var(--color-primary)_22%,var(--nv-border-subtle))] bg-[color-mix(in_srgb,var(--color-primary)_6%,var(--nv-bg-surface-soft))] px-3.5 py-3">
              <div className="min-w-0 flex-1 text-xs">
                <div className="flex items-center gap-1.5 font-semibold text-[var(--nv-text-primary)]">
                  <Sparkles size={13} className="text-[var(--color-primary)]" />
                  看不懂技术栈也没关系
                </div>
                <p className="mt-0.5 text-[var(--nv-text-tertiary)]">
                  一键复制完整诊断包（含堆栈、轨迹、脱敏报文），直接发给开发者或 AI 就能秒查原因。
                </p>
              </div>
              <div className="flex shrink-0 items-center gap-1.5">
                <Button
                  variant="primary"
                  size="sm"
                  onClick={() => void copyText('all', buildErrorMarkdown(log, detail.related_by_request))}
                >
                  {copiedKey === 'all' ? <Check size={13} /> : <Copy size={13} />}
                  {copiedKey === 'all' ? '已复制完整报告！' : '复制完整诊断'}
                </Button>
                <Button variant="ghost" size="sm" onClick={() => void handleDownloadJSON()} title="下载原始 JSON">
                  <Download size={14} />
                </Button>
              </div>
            </div>

            {/* 核心 3 线索速览 */}
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
              <QuickFact
                icon={<UserRound size={13} />}
                label="谁遇到的"
                value={log.username || '匿名 / 服务端后台'}
                sub={[log.client_platform, log.client_ip].filter(Boolean).join(' · ')}
              />
              <QuickFact
                icon={<Clock size={13} />}
                label="什么时候"
                value={formatDateTime(log.last_seen_at)}
                sub={log.latency_ms > 0 ? `耗时 ${log.latency_ms} ms` : (log.error_code || '自动捕获')}
              />
              <QuickFact
                icon={log.media_id ? <Film size={13} /> : <Globe size={13} />}
                label={log.media_id ? '关联影片' : '出错位置'}
                value={log.media_title || log.path || log.page_url || '—'}
                sub={log.caller || log.page_url || undefined}
                href={log.media_id ? `/media/${log.media_id}` : undefined}
              />
            </div>

            {/* 1. 错误详情与堆栈（默认展开） */}
            <details className="nv-errlog-fold" open>
              <summary>
                <span className="flex items-center gap-2">
                  <Code2 size={14} className="text-[var(--nv-status-danger)]" />
                  <span>报错原文{log.stack_trace ? ' & 代码堆栈' : ''}</span>
                  {log.error_code && <code className="font-mono text-[11px] font-normal text-[var(--nv-text-tertiary)]">{log.error_code}</code>}
                </span>
                <ChevronRight size={14} className="nv-errlog-fold-chevron" />
              </summary>
              <div className="nv-errlog-fold-body space-y-2.5">
                <pre className="max-h-44 overflow-auto whitespace-pre-wrap break-all rounded-lg border border-[color-mix(in_srgb,var(--nv-status-danger)_20%,var(--nv-border-subtle))] bg-[var(--nv-bg-elevated)] p-2.5 font-mono text-xs leading-5 text-[var(--nv-text-primary)]">
                  {log.message}
                </pre>
                {log.caller && (
                  <div className="flex flex-wrap items-center gap-2 text-[11px] text-[var(--nv-text-tertiary)]">
                    <span>代码位置：</span>
                    <code className="rounded bg-[var(--nv-bg-control)] px-1.5 py-0.5 font-mono text-[var(--nv-text-secondary)]">
                      {log.caller}
                    </code>
                    {log.function_name && <span className="truncate font-mono">{log.function_name}</span>}
                  </div>
                )}
                {log.stack_trace && (
                  <pre className="max-h-56 overflow-auto whitespace-pre-wrap break-all rounded-lg border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-elevated)] p-2.5 font-mono text-[11px] leading-5 text-[var(--nv-text-secondary)]">
                    {log.stack_trace}
                  </pre>
                )}
                {log.component_stack && (
                  <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-all rounded-lg border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-elevated)] p-2.5 font-mono text-[11px] leading-5 text-[var(--nv-text-secondary)]">
                    {log.component_stack}
                  </pre>
                )}
              </div>
            </details>

            {/* 2. 用户操作轨迹（有轨迹时默认展开，一目了然复现步骤） */}
            {breadcrumbs.length > 0 && (
              <details className="nv-errlog-fold" open>
                <summary>
                  <span className="flex items-center gap-2">
                    <Footprints size={14} className="text-[var(--color-primary)]" />
                    <span>出错前用户的操作轨迹</span>
                    <Tag>{breadcrumbs.length} 步</Tag>
                  </span>
                  <ChevronRight size={14} className="nv-errlog-fold-chevron" />
                </summary>
                <div className="nv-errlog-fold-body">
                  <ol className="max-h-60 space-y-2 overflow-auto border-l-2 border-[var(--nv-border-default)] pl-3.5">
                    {breadcrumbs.map((crumb, idx) => (
                      <li key={`${crumb.timestamp}-${idx}`} className="relative text-xs">
                        <span
                          className="absolute -left-[19px] top-1.5 h-2 w-2 rounded-full"
                          style={{
                            background: crumb.level === 'error'
                              ? 'var(--nv-status-danger)'
                              : crumb.level === 'warn'
                                ? 'var(--nv-status-warning)'
                                : 'var(--color-primary)',
                          }}
                        />
                        <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-[var(--nv-text-tertiary)]">
                          <span className="font-mono">{formatDateTime(crumb.timestamp)}</span>
                          <Tag tone={crumb.level === 'error' ? 'danger' : crumb.level === 'warn' ? 'warning' : 'neutral'}>
                            {crumb.type}
                          </Tag>
                        </div>
                        <p className="mt-0.5 break-all text-[var(--nv-text-primary)]">{crumb.message}</p>
                      </li>
                    ))}
                  </ol>
                </div>
              </details>
            )}

            {/* 3. HTTP 请求与响应（默认收起，需要时展开） */}
            {hasHttpInfo && (
              <details className="nv-errlog-fold">
                <summary>
                  <span className="flex items-center gap-2">
                    <Globe size={14} className="text-[var(--nv-text-tertiary)]" />
                    <span>HTTP 请求与响应报文（已脱敏）</span>
                    <span className="font-mono text-[11px] font-normal text-[var(--nv-text-tertiary)]">
                      {[log.method, log.path, log.status_code ? `HTTP ${log.status_code}` : ''].filter(Boolean).join(' · ')}
                    </span>
                  </span>
                  <ChevronRight size={14} className="nv-errlog-fold-chevron" />
                </summary>
                <div className="nv-errlog-fold-body space-y-2.5 text-xs">
                  {log.query && (
                    <div>
                      <div className="mb-1 text-[11px] text-[var(--nv-text-tertiary)]">查询参数</div>
                      <code className="block break-all rounded-lg bg-[var(--nv-bg-elevated)] p-2 font-mono text-[11px]">{log.query}</code>
                    </div>
                  )}
                  {headersObj && Object.keys(headersObj).length > 0 && (
                    <div>
                      <div className="mb-1 text-[11px] text-[var(--nv-text-tertiary)]">请求头</div>
                      <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-[var(--nv-bg-elevated)] p-2 font-mono text-[11px]">
                        {JSON.stringify(headersObj, null, 2)}
                      </pre>
                    </div>
                  )}
                  {log.request_body && (
                    <div>
                      <div className="mb-1 text-[11px] text-[var(--nv-text-tertiary)]">请求体</div>
                      <pre className="max-h-44 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-[var(--nv-bg-elevated)] p-2 font-mono text-[11px]">
                        {prettyJSON(log.request_body)}
                      </pre>
                    </div>
                  )}
                  {log.response_body && (
                    <div>
                      <div className="mb-1 text-[11px] text-[var(--nv-text-tertiary)]">响应体</div>
                      <pre className="max-h-44 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-[var(--nv-bg-elevated)] p-2 font-mono text-[11px]">
                        {prettyJSON(log.response_body)}
                      </pre>
                    </div>
                  )}
                </div>
              </details>
            )}

            {/* 4. 关联链路与同类历史（默认收起） */}
            {(relatedCount > 0 || log.request_id) && (
              <details className="nv-errlog-fold">
                <summary>
                  <span className="flex items-center gap-2">
                    <Link2 size={14} className="text-[var(--nv-text-tertiary)]" />
                    <span>同请求链路 & 同类历史</span>
                    {relatedCount > 0 && <Tag tone="brand">{relatedCount} 条</Tag>}
                  </span>
                  <ChevronRight size={14} className="nv-errlog-fold-chevron" />
                </summary>
                <div className="nv-errlog-fold-body space-y-2.5 text-xs">
                  <div className="flex flex-wrap items-center gap-2 text-[11px] text-[var(--nv-text-tertiary)]">
                    <span>指纹：<code className="font-mono">{log.fingerprint}</code></span>
                    <button
                      type="button"
                      className="text-[var(--color-primary)] hover:underline"
                      onClick={() => { onFilterByFingerprint(log.fingerprint); onClose() }}
                    >
                      在列表筛选同类
                    </button>
                    {log.request_id && (
                      <>
                        <span>· Request ID：<code className="font-mono">{log.request_id}</code></span>
                        <button
                          type="button"
                          className="text-[var(--color-primary)] hover:underline"
                          onClick={() => { onFilterByRequestId(log.request_id); onClose() }}
                        >
                          追踪全链路
                        </button>
                      </>
                    )}
                  </div>
                  {detail.related_by_request.map((rel) => (
                    <RelatedItem key={rel.id} item={rel} tag="同链路" onOpen={onSelectLogId} />
                  ))}
                  {detail.recent_by_fingerprint.slice(0, 6).map((item) => (
                    <RelatedItem key={item.id} item={item} tag="同类" onOpen={onSelectLogId} />
                  ))}
                </div>
              </details>
            )}

            {/* 5. 设备环境与底层上下文（默认收起） */}
            {hasEnvInfo && (
              <details className="nv-errlog-fold">
                <summary>
                  <span className="flex items-center gap-2">
                    <Monitor size={14} className="text-[var(--nv-text-tertiary)]" />
                    <span>运行环境与底层诊断数据</span>
                    <span className="text-[11px] font-normal text-[var(--nv-text-tertiary)]">
                      v{log.app_version || '—'} · {log.client_platform || 'server'}
                    </span>
                  </span>
                  <ChevronRight size={14} className="nv-errlog-fold-chevron" />
                </summary>
                <div className="nv-errlog-fold-body space-y-2.5 text-xs">
                  {log.user_agent && (
                    <div className="break-all rounded-lg bg-[var(--nv-bg-elevated)] p-2 font-mono text-[11px] text-[var(--nv-text-tertiary)]">
                      UA: {log.user_agent}
                    </div>
                  )}
                  {log.context_json && (
                    <div>
                      <div className="mb-1 flex items-center gap-1 text-[11px] text-[var(--nv-text-tertiary)]">
                        <Activity size={11} /> 扩展上下文（播放器状态 / 编解码 / SQL / Zap 字段）
                      </div>
                      <pre className="max-h-52 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-[var(--nv-bg-elevated)] p-2 font-mono text-[11px]">
                        {prettyJSON(log.context_json)}
                      </pre>
                    </div>
                  )}
                  <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                    {clientEnv && (
                      <div>
                        <div className="mb-1 text-[11px] text-[var(--nv-text-tertiary)]">客户端环境</div>
                        <pre className="max-h-44 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-[var(--nv-bg-elevated)] p-2 font-mono text-[11px]">
                          {JSON.stringify(clientEnv, null, 2)}
                        </pre>
                      </div>
                    )}
                    {serverEnv && (
                      <div>
                        <div className="mb-1 text-[11px] text-[var(--nv-text-tertiary)]">服务端环境</div>
                        <pre className="max-h-44 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-[var(--nv-bg-elevated)] p-2 font-mono text-[11px]">
                          {JSON.stringify(serverEnv, null, 2)}
                        </pre>
                      </div>
                    )}
                  </div>
                </div>
              </details>
            )}

            {/* 极简状态切换 + 折叠备注 */}
            <div className="rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-3 space-y-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-1.5">
                  {(['open', 'acknowledged', 'resolved', 'ignored'] as ErrorLogStatus[]).map((st) => (
                    <button
                      key={st}
                      type="button"
                      disabled={saving}
                      data-active={statusDraft === st ? 'true' : 'false'}
                      className="nv-errlog-pill"
                      onClick={() => void handleStatusChange(st)}
                    >
                      {statusDraft === st && <Check size={12} />}
                      {STATUS_LABELS[st]}
                    </button>
                  ))}
                </div>
                {feedback && <AdminStatus tone={feedback.tone}>{feedback.text}</AdminStatus>}
              </div>

              <details className="text-xs">
                <summary className="cursor-pointer text-[var(--nv-text-tertiary)] hover:text-[var(--nv-text-primary)]">
                  {noteDraft ? '编辑排查备注' : '+ 添加排查备注 / 批量应用到同类'}
                </summary>
                <div className="mt-2 space-y-2">
                  <Textarea
                    rows={2}
                    value={noteDraft}
                    onChange={(e) => setNoteDraft(e.target.value)}
                    placeholder="记一句原因或处理结果，下次再遇到一眼想起…"
                  />
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <label className="inline-flex cursor-pointer items-center gap-1.5 text-[11px] text-[var(--nv-text-secondary)]">
                      <input
                        type="checkbox"
                        checked={applyToGroup}
                        onChange={(e) => setApplyToGroup(e.target.checked)}
                      />
                      同步应用到全部同指纹记录
                    </label>
                    <Button variant="secondary" size="sm" loading={saving} onClick={() => void handleStatusChange(statusDraft)}>
                      保存备注
                    </Button>
                  </div>
                </div>
              </details>
            </div>
          </>
        )}
      </ModalBody>

      <ModalFooter>
        {log && (
          <Button variant="ghost" size="sm" loading={deleting} onClick={handleDelete} className="mr-auto text-[var(--nv-status-danger)]">
            <Trash2 size={14} />
            删掉这条
          </Button>
        )}
        <Button variant="secondary" size="sm" onClick={onClose}>
          关掉
        </Button>
      </ModalFooter>
    </Modal>
  )
}

function QuickFact({
  icon,
  label,
  value,
  sub,
  href,
}: {
  icon: React.ReactNode
  label: string
  value: string
  sub?: string
  href?: string
}) {
  return (
    <div className="rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] px-3 py-2">
      <div className="flex items-center gap-1 text-[11px] text-[var(--nv-text-tertiary)]">
        {icon}
        <span>{label}</span>
      </div>
      <div className="mt-0.5 truncate text-xs font-semibold text-[var(--nv-text-primary)]" title={value}>
        {href ? (
          <a href={href} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 text-[var(--color-primary)] hover:underline">
            <span className="truncate">{value}</span>
            <ExternalLink size={11} className="shrink-0" />
          </a>
        ) : (
          value
        )}
      </div>
      {sub && <div className="mt-0.5 truncate text-[11px] text-[var(--nv-text-tertiary)]" title={sub}>{sub}</div>}
    </div>
  )
}

function RelatedItem({ item, tag, onOpen }: { item: ErrorLogItem; tag: string; onOpen: (id: string) => void }) {
  return (
    <button
      type="button"
      onClick={() => onOpen(item.id)}
      className="flex w-full items-center justify-between gap-2 rounded-lg border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-elevated)] px-2.5 py-2 text-left text-xs transition-colors hover:bg-[var(--nv-fill-hover)]"
    >
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1.5">
          <Tag tone={levelTone(item.level)}>{tag}</Tag>
          <span className="truncate font-medium text-[var(--nv-text-primary)]">{item.title}</span>
        </div>
        <div className="mt-0.5 truncate text-[11px] text-[var(--nv-text-tertiary)]">
          {formatDateTime(item.last_seen_at)} · {SOURCE_LABELS[item.source] || item.source}
        </div>
      </div>
      <ChevronRight size={13} className="shrink-0 text-[var(--nv-text-tertiary)]" />
    </button>
  )
}
