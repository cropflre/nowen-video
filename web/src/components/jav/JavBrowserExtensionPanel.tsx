import { useCallback, useEffect, useState } from 'react'
import { Check, Copy, KeyRound, Puzzle, RefreshCw, Trash2 } from 'lucide-react'
import { javAdminApi } from '@/api/jav'
import { Button, Surface, Tag } from '@/components/design-system'
import { useToast } from '@/components/Toast'

/** JavBoss 风格浏览器扩展 API 令牌管理卡片（零服务端翻墙回传） */
export default function JavBrowserExtensionPanel() {
  const toast = useToast()
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [configured, setConfigured] = useState(false)
  const [preview, setPreview] = useState('')
  const [createdAt, setCreatedAt] = useState('')
  const [freshToken, setFreshToken] = useState('')
  const [copiedField, setCopiedField] = useState<'url' | 'token' | ''>('')

  const serverUrl = typeof window !== 'undefined' ? window.location.origin : 'http://127.0.0.1:28888'

  const loadStatus = useCallback(async () => {
    setLoading(true)
    try {
      const res = await javAdminApi.getBrowserApiKey()
      const d = res.data?.data
      setConfigured(Boolean(d?.configured))
      setPreview(d?.preview || '')
      setCreatedAt(d?.created_at || '')
    } catch {
      // ignore initial read error
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void loadStatus()
  }, [loadStatus])

  const copyText = async (value: string, field: 'url' | 'token', label: string) => {
    try {
      await navigator.clipboard.writeText(value)
      setCopiedField(field)
      toast.success(`已复制${label}`)
      setTimeout(() => setCopiedField(''), 1800)
    } catch {
      toast.error('复制失败，请手动选中复制')
    }
  }

  const handleRotate = async () => {
    setBusy(true)
    try {
      const res = await javAdminApi.rotateBrowserApiKey()
      const d = res.data?.data
      if (d?.token) {
        setFreshToken(d.token)
        setConfigured(true)
        setPreview(d.preview || '')
        setCreatedAt(d.created_at || '')
        toast.success('已生成新的扩展 API 令牌，请复制后粘贴到浏览器扩展中')
      }
    } catch (e: unknown) {
      const msg = (e as { response?: { data?: { error?: string } } })?.response?.data?.error || '生成令牌失败'
      toast.error(msg)
    } finally {
      setBusy(false)
    }
  }

  const handleRevoke = async () => {
    setBusy(true)
    try {
      await javAdminApi.revokeBrowserApiKey()
      setConfigured(false)
      setPreview('')
      setCreatedAt('')
      setFreshToken('')
      toast.success('已吊销浏览器扩展 API 令牌')
    } catch {
      toast.error('吊销失败')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Surface variant="raised" className="space-y-4 p-4 sm:p-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <Puzzle size={16} className="text-[var(--nv-action-primary)]" aria-hidden="true" />
            <h3 className="text-sm font-semibold text-[var(--nv-text-primary)]">
              浏览器扩展助手 · API 令牌（零服务端翻墙）
            </h3>
            <Tag tone={configured ? 'success' : 'neutral'}>
              {loading ? '检查中' : configured ? '已启用' : '未生成'}
            </Tag>
          </div>
          <p className="text-xs leading-5 text-[var(--nv-text-tertiary)]">
            参考 JavBoss 助手模式：由你的浏览器直接访问 Minnano-AV / JavDB / JavBus / AV-Wiki（或任意镜像页），抓完后连同封面与高清头像直接推送回本地 Nowen Video，服务端无需配置 VPN。
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="primary" size="sm" loading={busy} onClick={() => void handleRotate()}>
            <KeyRound size={13} aria-hidden="true" />
            {configured ? '重置 API 令牌' : '生成 API 令牌'}
          </Button>
          {configured && (
            <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => void handleRevoke()}>
              <Trash2 size={13} aria-hidden="true" />
              吊销
            </Button>
          )}
          <Button type="button" variant="ghost" size="sm" iconOnly title="刷新状态" onClick={() => void loadStatus()}>
            <RefreshCw size={13} aria-hidden="true" />
          </Button>
        </div>
      </div>

      <div className="grid gap-3 md:grid-cols-2">
        <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] p-3 text-xs">
          <div className="mb-1.5 text-[11px] font-medium text-[var(--nv-text-tertiary)]">1. 服务地址（填入扩展「Nowen 服务地址」）</div>
          <div className="flex items-center gap-2">
            <code className="min-w-0 flex-1 truncate rounded bg-[var(--nv-bg-surface)] px-2 py-1 font-mono text-[11px] text-[var(--nv-text-primary)]">
              {serverUrl}
            </code>
            <Button type="button" variant="secondary" size="sm" onClick={() => void copyText(serverUrl, 'url', '服务地址')}>
              {copiedField === 'url' ? <Check size={12} /> : <Copy size={12} />}
              复制
            </Button>
          </div>
        </div>

        <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] p-3 text-xs">
          <div className="mb-1.5 text-[11px] font-medium text-[var(--nv-text-tertiary)]">
            2. 扩展 API 令牌{createdAt ? ` · 更新于 ${createdAt.slice(0, 10)}` : ''}
          </div>
          {freshToken ? (
            <div className="space-y-1.5">
              <div className="flex items-center gap-2">
                <code className="min-w-0 flex-1 truncate rounded border border-emerald-500/40 bg-emerald-500/10 px-2 py-1 font-mono text-[11px] text-emerald-700 dark:text-emerald-300">
                  {freshToken}
                </code>
                <Button type="button" variant="primary" size="sm" onClick={() => void copyText(freshToken, 'token', 'API 令牌')}>
                  {copiedField === 'token' ? <Check size={12} /> : <Copy size={12} />}
                  复制
                </Button>
              </div>
              <p className="text-[11px] text-amber-600 dark:text-amber-400">
                明文仅本次显示，请立即复制粘贴到扩展中；遗失可随时点击「重置 API 令牌」。
              </p>
            </div>
          ) : configured ? (
            <div className="flex items-center justify-between gap-2">
              <code className="truncate rounded bg-[var(--nv-bg-surface)] px-2 py-1 font-mono text-[11px] text-[var(--nv-text-secondary)]">
                {preview || 'nvext_******'}
              </code>
              <span className="shrink-0 text-[11px] text-[var(--nv-text-tertiary)]">已加密存储</span>
            </div>
          ) : (
            <p className="py-1 text-[11px] text-[var(--nv-text-tertiary)]">
              点击右上角「生成 API 令牌」后粘贴到扩展即可免登录使用。
            </p>
          )}
        </div>
      </div>

      <div className="rounded-[var(--nv-radius-control)] border border-dashed border-[var(--nv-border-subtle)] px-3 py-2 text-[11px] leading-5 text-[var(--nv-text-tertiary)]">
        <strong className="text-[var(--nv-text-secondary)]">3 步上手：</strong>
        ① Chrome / Edge 扩展管理开启「开发者模式」→「加载已解压的扩展程序」选择项目内 <code>browser-extension</code> 目录；
        ② 在扩展弹窗填入上方服务地址与 API 令牌并点击「测试连接」；
        ③ 浏览 JavDB / JavBus 列表页自动贴「✓ 已拥有」绿标，在影片页或 Minnano-AV / AV-Wiki / 维基百科女优页点右下角悬浮按钮一键回填（含封面/头像浏览器直传）。
      </div>
    </Surface>
  )
}
