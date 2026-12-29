import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react'
import {
  AlertTriangle,
  Ban,
  Check,
  Clock,
  Copy,
  KeyRound,
  Plus,
  RefreshCw,
  Server,
  ShieldCheck,
  Trash2,
  UserRound,
} from 'lucide-react'
import { adminApi, type CreatedEmbyAPIKey, type EmbyAPIKeyItem, type EmbyAPIKeyMeta } from '@/api/admin'
import type { User } from '@/types'
import { useAuthStore } from '@/stores/auth'
import { useToast } from '@/components/Toast'
import { useDialog } from '@/components/Dialog'
import { AdminPanel, AdminStatus } from '@/components/admin/AdminPrimitives'
import { Button, EmptyState, Input, Select, Surface, Tag } from '@/components/design-system'

const NAME_PRESETS = ['MoviePilot', 'Sonarr', 'Radarr', 'Jellyseerr'] as const

const EXPIRY_OPTIONS = [
  { value: '0', label: '永不过期（推荐长期对接）' },
  { value: '30', label: '30 天' },
  { value: '90', label: '90 天' },
  { value: '365', label: '365 天' },
] as const

function formatDateTime(value?: string | null): string {
  if (!value) return '—'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return value
  return d.toLocaleString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}

function statusMeta(status: EmbyAPIKeyItem['status']): {
  label: string
  tone: 'success' | 'danger' | 'warning' | 'neutral'
} {
  switch (status) {
    case 'active':
      return { label: '生效中', tone: 'success' }
    case 'revoked':
      return { label: '已吊销', tone: 'danger' }
    case 'expired':
      return { label: '已过期', tone: 'warning' }
    case 'user_unavailable':
      return { label: '绑定账号不可用', tone: 'warning' }
    default:
      return { label: status, tone: 'neutral' }
  }
}

export default function EmbyApiKeysPanel() {
  const toast = useToast()
  const dialog = useDialog()
  const currentUser = useAuthStore((state) => state.user)

  const [keys, setKeys] = useState<EmbyAPIKeyItem[]>([])
  const [meta, setMeta] = useState<EmbyAPIKeyMeta | null>(null)
  const [users, setUsers] = useState<User[]>([])
  const [loading, setLoading] = useState(true)
  const [creating, setCreating] = useState(false)
  const [busyId, setBusyId] = useState<string | null>(null)

  const [name, setName] = useState('MoviePilot')
  const [selectedUserId, setSelectedUserId] = useState('')
  const [expiresInDays, setExpiresInDays] = useState('0')
  const [freshKey, setFreshKey] = useState<CreatedEmbyAPIKey | null>(null)
  const [copiedField, setCopiedField] = useState<'url' | 'key' | ''>('')

  const serverUrl = typeof window !== 'undefined' ? window.location.origin : 'http://127.0.0.1:28888'

  const eligibleUsers = useMemo(
    () => users.filter((u) => !u.disabled && !u.child_mode),
    [users],
  )

  const loadData = useCallback(async () => {
    setLoading(true)
    try {
      const [keysRes, usersRes] = await Promise.all([
        adminApi.listEmbyAPIKeys(),
        adminApi.listUsers(),
      ])
      setKeys(keysRes.data.data || [])
      setMeta(keysRes.data.meta || null)
      const list = usersRes.data.data || []
      setUsers(list)
      setSelectedUserId((prev) => {
        if (prev && list.some((u) => u.id === prev && !u.disabled && !u.child_mode)) {
          return prev
        }
        if (currentUser?.id && list.some((u) => u.id === currentUser.id && !u.disabled && !u.child_mode)) {
          return currentUser.id
        }
        const firstAdmin = list.find((u) => u.role === 'admin' && !u.disabled && !u.child_mode)
        return firstAdmin?.id || list.find((u) => !u.disabled && !u.child_mode)?.id || ''
      })
    } catch (err: unknown) {
      const msg = (err as { response?: { data?: { error?: string } } })?.response?.data?.error || '加载 Emby API 密钥失败'
      toast.error(msg)
    } finally {
      setLoading(false)
    }
  }, [currentUser?.id, toast])

  useEffect(() => {
    void loadData()
  }, [loadData])

  const copyText = async (value: string, field: 'url' | 'key', label: string) => {
    try {
      await navigator.clipboard.writeText(value)
      setCopiedField(field)
      toast.success(`已复制${label}`)
      setTimeout(() => setCopiedField(''), 1800)
    } catch {
      toast.error('复制失败，请手动选中复制')
    }
  }

  const handleCreate = async (e: FormEvent) => {
    e.preventDefault()
    const trimmedName = name.trim()
    if (!trimmedName) {
      toast.error('请填写密钥名称，例如 MoviePilot')
      return
    }
    setCreating(true)
    try {
      const res = await adminApi.createEmbyAPIKey({
        name: trimmedName,
        user_id: selectedUserId || undefined,
        expires_in_days: Number(expiresInDays) || 0,
      })
      const created = res.data.data
      setFreshKey(created)
      toast.success('已生成兼容 Emby 的 API 密钥，请立即复制保存')
      await loadData()
    } catch (err: unknown) {
      const msg = (err as { response?: { data?: { error?: string } } })?.response?.data?.error || '生成 API 密钥失败'
      toast.error(msg)
    } finally {
      setCreating(false)
    }
  }

  const handleRevoke = async (item: EmbyAPIKeyItem) => {
    const ok = await dialog.confirm({
      title: '吊销 API 密钥',
      message: `确定吊销「${item.name}」（${item.key_prefix}）吗？吊销后使用该密钥的 MoviePilot 等服务将立即失效。`,
      confirmText: '确认吊销',
      variant: 'danger',
    })
    if (!ok) return
    setBusyId(item.id)
    try {
      await adminApi.revokeEmbyAPIKey(item.id)
      if (freshKey?.id === item.id) {
        setFreshKey(null)
      }
      toast.success('已吊销该 API 密钥')
      await loadData()
    } catch (err: unknown) {
      const msg = (err as { response?: { data?: { error?: string } } })?.response?.data?.error || '吊销失败'
      toast.error(msg)
    } finally {
      setBusyId(null)
    }
  }

  const handleDelete = async (item: EmbyAPIKeyItem) => {
    const ok = await dialog.confirm({
      title: '删除 API 密钥',
      message: `确定永久删除「${item.name}」（${item.key_prefix}）的记录吗？若密钥仍在生效中，删除后也会立即失效。`,
      confirmText: '确认删除',
      variant: 'danger',
    })
    if (!ok) return
    setBusyId(item.id)
    try {
      await adminApi.deleteEmbyAPIKey(item.id)
      if (freshKey?.id === item.id) {
        setFreshKey(null)
      }
      toast.success('已删除该 API 密钥')
      await loadData()
    } catch (err: unknown) {
      const msg = (err as { response?: { data?: { error?: string } } })?.response?.data?.error || '删除失败'
      toast.error(msg)
    } finally {
      setBusyId(null)
    }
  }

  const activeCount = keys.filter((k) => k.status === 'active').length

  return (
    <div className="space-y-4">
      <AdminPanel
        title="Emby 兼容服务与 MoviePilot 接入"
        description="生成标准 32 位 Emby 兼容静态 API 密钥，供 MoviePilot、Sonarr、Radarr、Jellyseerr 等第三方服务长期免登录接入与触发媒体库刷新。"
        icon={<Server size={17} aria-hidden="true" />}
        actions={
          <Button type="button" variant="ghost" size="sm" onClick={() => void loadData()} disabled={loading}>
            <RefreshCw size={13} className={loading ? 'animate-spin' : undefined} aria-hidden="true" />
            刷新
          </Button>
        }
        bodyClassName="space-y-4"
      >
        {meta && !meta.emby_compat_enabled && (
          <div className="flex items-start gap-2.5 rounded-[var(--nv-radius-control)] border border-amber-500/40 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-300">
            <AlertTriangle size={15} className="mt-0.5 shrink-0" aria-hidden="true" />
            <span>
              当前服务端已关闭 Emby 兼容层（<code>emby.enable_compat: false</code>）。生成的密钥需在配置开启兼容层并重启服务后方可被 MoviePilot 访问。
            </span>
          </div>
        )}

        <div className="grid gap-3 md:grid-cols-2">
          <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] p-3 text-xs">
            <div className="mb-1.5 flex items-center justify-between gap-2">
              <span className="font-medium text-[var(--nv-text-tertiary)]">媒体服务器地址（Emby 主机）</span>
              <AdminStatus tone={meta?.emby_compat_enabled === false ? 'warning' : 'connected'}>
                {meta?.emby_compat_enabled === false ? '兼容层已关闭' : 'Emby 兼容已开启'}
              </AdminStatus>
            </div>
            <div className="flex items-center gap-2">
              <code className="min-w-0 flex-1 truncate rounded bg-[var(--nv-bg-surface)] px-2 py-1 font-mono text-[11px] text-[var(--nv-text-primary)]">
                {serverUrl}
              </code>
              <Button type="button" variant="secondary" size="sm" onClick={() => void copyText(serverUrl, 'url', '服务器地址')}>
                {copiedField === 'url' ? <Check size={12} /> : <Copy size={12} />}
                复制
              </Button>
            </div>
          </div>

          <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] p-3 text-xs leading-5 text-[var(--nv-text-tertiary)]">
            <div className="mb-1 font-medium text-[var(--nv-text-secondary)]">MoviePilot 配置参考</div>
            <div>
              ① 媒体服务器类型选择 <strong className="text-[var(--nv-text-primary)]">Emby</strong>；
              ② 主机地址填写上方地址（Docker 部署请填容器互通地址）；
              ③ API 密钥填入下方生成的 32 位密钥（支持 <code>?api_key=</code>、<code>X-Emby-Token</code>、<code>X-Emby-ApiKey</code>）。
            </div>
          </div>
        </div>
      </AdminPanel>

      <AdminPanel
        title="生成兼容 Emby 的 API 密钥"
        description="API 密钥仅作用于 Emby 兼容接口（/emby/* 与根路径 Emby 端点），不可用于访问 Nowen 后台管理 API；数据库仅保存 SHA-256 哈希。"
        icon={<KeyRound size={17} aria-hidden="true" />}
        bodyClassName="space-y-4"
      >
        <form onSubmit={handleCreate} className="space-y-3">
          <div className="flex flex-wrap items-center gap-1.5 text-xs">
            <span className="text-[var(--nv-text-tertiary)]">常用预设：</span>
            {NAME_PRESETS.map((preset) => (
              <button
                key={preset}
                type="button"
                onClick={() => setName(preset)}
                className="rounded-full border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] px-2.5 py-0.5 text-[11px] text-[var(--nv-text-secondary)] transition-colors hover:border-[var(--nv-action-primary)] hover:text-[var(--nv-text-primary)]"
              >
                {preset}
              </button>
            ))}
          </div>

          <div className="grid gap-3 md:grid-cols-3">
            <label className="block space-y-1.5 text-xs">
              <span className="font-medium text-[var(--nv-text-secondary)]">密钥名称 / 应用备注</span>
              <Input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="例如：MoviePilot"
                maxLength={64}
                required
              />
            </label>

            <label className="block space-y-1.5 text-xs">
              <span className="font-medium text-[var(--nv-text-secondary)]">绑定账号（决定权限与可见片库）</span>
              <Select
                value={selectedUserId}
                onChange={(e) => setSelectedUserId(e.target.value)}
                aria-label="绑定账号"
              >
                {eligibleUsers.map((u) => (
                  <option key={u.id} value={u.id}>
                    {u.username}（{u.role === 'admin' ? '管理员' : '普通用户'}）
                  </option>
                ))}
              </Select>
            </label>

            <label className="block space-y-1.5 text-xs">
              <span className="font-medium text-[var(--nv-text-secondary)]">有效期</span>
              <Select
                value={expiresInDays}
                onChange={(e) => setExpiresInDays(e.target.value)}
                aria-label="有效期"
              >
                {EXPIRY_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </Select>
            </label>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
            <p className="text-xs text-[var(--nv-text-tertiary)]">
              提示：MoviePilot 需要读取全部片库、用户列表及触发 <code>/emby/Library/Refresh</code> 刷新，请绑定<strong>管理员</strong>账号；仅做只读查询时可绑定受限普通账号。
            </p>
            <Button type="submit" variant="primary" size="sm" loading={creating}>
              <Plus size={14} aria-hidden="true" />
              生成 API 密钥
            </Button>
          </div>
        </form>

        {freshKey && (
          <Surface variant="raised" className="space-y-2 border border-emerald-500/40 bg-emerald-500/5 p-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2 text-xs font-semibold text-emerald-700 dark:text-emerald-300">
                <ShieldCheck size={15} aria-hidden="true" />
                <span>新密钥已生成：{freshKey.name}</span>
              </div>
              <Button type="button" variant="ghost" size="sm" onClick={() => setFreshKey(null)}>
                我已保存，隐藏明文
              </Button>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <code className="min-w-0 flex-1 break-all rounded border border-emerald-500/30 bg-[var(--nv-bg-surface)] px-2.5 py-1.5 font-mono text-xs text-[var(--nv-text-primary)] select-all">
                {freshKey.api_key}
              </code>
              <Button type="button" variant="primary" size="sm" onClick={() => void copyText(freshKey.api_key, 'key', 'API 密钥')}>
                {copiedField === 'key' ? <Check size={13} /> : <Copy size={13} />}
                复制密钥
              </Button>
            </div>
            <p className="text-[11px] text-amber-600 dark:text-amber-400">
              安全提示：明文密钥仅本次显示，刷新页面后无法再次查看完整内容；若遗失可随时吊销旧密钥并重新生成。
            </p>
          </Surface>
        )}
      </AdminPanel>

      <AdminPanel
        title="已生成的 API 密钥"
        description={`共 ${keys.length} 条记录，其中 ${activeCount} 条正在生效。`}
        bodyClassName="space-y-2.5"
      >
        {loading && keys.length === 0 ? (
          <div className="py-8 text-center text-sm text-[var(--nv-text-tertiary)]">正在加载 API 密钥…</div>
        ) : keys.length === 0 ? (
          <EmptyState
            icon={<KeyRound size={24} />}
            title="还没有生成 Emby API 密钥"
            description="在上方填入应用名称（例如 MoviePilot）并点击「生成 API 密钥」，即可免登录接入 Emby 兼容接口。"
          />
        ) : (
          keys.map((item) => {
            const st = statusMeta(item.status)
            const isBusy = busyId === item.id
            return (
              <Surface
                key={item.id}
                variant="raised"
                className="flex flex-wrap items-center justify-between gap-3 p-3.5"
              >
                <div className="min-w-0 flex-1 space-y-1.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-semibold text-[var(--nv-text-primary)]">{item.name}</span>
                    <Tag tone={st.tone}>{st.label}</Tag>
                    <code className="rounded bg-[var(--nv-bg-control)] px-2 py-0.5 font-mono text-[11px] text-[var(--nv-text-secondary)]">
                      {item.key_prefix}
                    </code>
                  </div>
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-[var(--nv-text-tertiary)]">
                    <span className="inline-flex items-center gap-1">
                      <UserRound size={12} aria-hidden="true" />
                      绑定：{item.username || item.user_id}
                      {item.user_role ? `（${item.user_role === 'admin' ? '管理员' : '普通用户'}）` : ''}
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <Clock size={12} aria-hidden="true" />
                      创建：{formatDateTime(item.created_at)}
                    </span>
                    <span>
                      有效期：{item.expires_at ? formatDateTime(item.expires_at) : '永不过期'}
                    </span>
                    <span>
                      最近使用：{item.last_used_at ? `${formatDateTime(item.last_used_at)}${item.last_used_ip ? ` (${item.last_used_ip})` : ''}` : '尚未使用'}
                    </span>
                  </div>
                </div>

                <div className="flex shrink-0 items-center gap-2">
                  {item.status === 'active' && (
                    <Button
                      type="button"
                      variant="secondary"
                      size="sm"
                      disabled={isBusy}
                      onClick={() => void handleRevoke(item)}
                    >
                      <Ban size={13} aria-hidden="true" />
                      吊销
                    </Button>
                  )}
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    disabled={isBusy}
                    onClick={() => void handleDelete(item)}
                  >
                    <Trash2 size={13} aria-hidden="true" />
                    删除
                  </Button>
                </div>
              </Surface>
            )
          })
        )}
      </AdminPanel>
    </div>
  )
}
