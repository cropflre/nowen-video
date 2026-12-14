import { useEffect, useState } from 'react'
import { Clock, KeyRound, Trash2 } from 'lucide-react'
import { javAdminApi, type JavConfigData, type JavSourceTestResult } from '@/api/jav'
import { useServerProfileStore } from '@/stores/serverProfile'
import { useToast } from '@/components/Toast'
import { Button, Input, Tag } from '@/components/design-system'

export default function JavSourceSettings() {
  const toast = useToast()
  const reloadProfile = useServerProfileStore((s) => s.load)
  const [config, setConfig] = useState<JavConfigData>()
  const [actionBusy, setActionBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const loadBase = () => javAdminApi.getConfig().then((res) => setConfig(res.data.data)).catch(() => setFailed(true))
  useEffect(() => { void loadBase() }, [])
  const [advTab, setAdvTab] = useState<'sources' | 'network' | 'cache'>('sources')
  const [testCode, setTestCode] = useState('SSIS-001')
  const [sourceTests, setSourceTests] = useState<Record<string, JavSourceTestResult>>({})
  const [testingSource, setTestingSource] = useState('')
  const [cookieInputs, setCookieInputs] = useState<Record<string, string>>({})
  const [cacheStats, setCacheStats] = useState<{ size: number; max_size: number; total_hit: number; ttl: string } | null>(null)
  useEffect(() => {
    if (advTab === 'cache') {
      javAdminApi.getCacheStats().then((res) => setCacheStats(res.data.data)).catch(() => {})
    }
  }, [advTab])

  const saveConfigPatch = async (patch: Record<string, unknown>, successMsg = '配置已保存') => {
    setActionBusy(true)
    try {
      const res = await javAdminApi.updateConfig(patch)
      setConfig(res.data.data)
      await reloadProfile(true)
      toast.success(successMsg)
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '保存配置失败')
    } finally {
      setActionBusy(false)
    }
  }

  const handleTestSingleSource = async (sourceId: string) => {
    setTestingSource(sourceId)
    try {
      const res = await javAdminApi.testSource(sourceId, testCode || 'SSIS-001')
      setSourceTests((prev) => ({ ...prev, [sourceId]: res.data.data }))
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '测试数据源失败')
    } finally {
      setTestingSource('')
    }
  }

  if (!config) return <p role="status">{failed ? '读取设置失败，请折叠后重试' : '正在读取设置…'}</p>
  return (
    <fieldset className="min-w-0 space-y-3" disabled={actionBusy}>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={config.enabled} onChange={(e) => saveConfigPatch({ enabled: e.target.checked })} />
        允许联网补全
      </label>
      <p className="text-xs text-[var(--nv-text-secondary)]">这里的更改立即生效，适用于所有选择联网补全的番号库。</p>
      <div className="flex flex-wrap gap-1 border-b border-[var(--nv-border-subtle)] pb-2">
        {[
          { id: 'sources' as const, label: '数据源' },
          { id: 'network' as const, label: '网络与翻译' },
          { id: 'cache' as const, label: '缓存与定时' },
        ].map((t) => (
          <button
            key={t.id}
            type="button"
            onClick={() => setAdvTab(t.id)}
            className={`rounded-lg px-3 py-1.5 text-xs font-medium transition-colors ${
              advTab === t.id
                ? 'bg-[var(--nv-action-primary)] text-white'
                : 'text-[var(--nv-text-secondary)] hover:bg-[var(--nv-fill-hover)]'
            }`}
          >
            {t.label}
          </button>
        ))}
      </div>

      {advTab === 'sources' && (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <span className="text-[var(--nv-text-secondary)]">诊断测试番号：</span>
            <Input value={testCode} onChange={(e) => setTestCode(e.target.value)} className="!w-36" placeholder="SSIS-001" />
            <label className="ml-auto flex cursor-pointer items-center gap-2 text-xs text-[var(--nv-text-secondary)]">
              <input
                type="checkbox"
                checked={config.enable_aggregated_mode}
                onChange={(e) => saveConfigPatch({ enable_aggregated_mode: e.target.checked })}
              />
              启用多源聚合合并模式（按字段优先级稳定合并）
            </label>
          </div>
          <div className="grid grid-cols-1 gap-2 lg:grid-cols-2">
            {(config.sources || []).map((src) => {
              const tr = sourceTests[src.id]
              const enableKey = `enable_${src.id}`
              return (
                <div key={src.id} className="rounded-xl border border-[var(--nv-border-subtle)] p-3 text-xs space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-2">
                      <input
                        type="checkbox"
                        checked={src.enabled}
                        onChange={(e) => saveConfigPatch({ [enableKey]: e.target.checked })}
                      />
                      <span className="font-semibold text-[var(--nv-text-primary)]">{src.name}</span>
                      {src.requires_cookie && <Tag tone="warning">建议 Cookie</Tag>}
                      {src.circuit_open && <Tag tone="danger">熔断暂停</Tag>}
                    </div>
                    <Button type="button"
                      size="sm"
                      variant="secondary"
                      loading={testingSource === src.id}
                      onClick={() => handleTestSingleSource(src.id)}
                    >
                      单源测试
                    </Button>
                  </div>
                  <div className="break-all text-[11px] text-[var(--nv-text-tertiary)]">
                    支持类型：{src.supported_code_types.join(' / ')} · 当前地址：{src.active_url}
                  </div>
                  {tr && (
                    <div className="rounded-lg bg-[var(--nv-bg-control)] p-2 space-y-1">
                      <div className="flex flex-wrap gap-1.5">
                        <Tag tone={tr.connectivity_ok ? 'success' : 'danger'}>连通 {tr.connectivity_ok ? '✓' : '✗'}</Tag>
                        <Tag tone={tr.identity_match_ok ? 'success' : 'danger'}>身份匹配 {tr.identity_match_ok ? '✓' : '✗'}</Tag>
                        <Tag tone={tr.parse_ok ? 'success' : 'danger'}>解析 {tr.parse_ok ? '✓' : '✗'}</Tag>
                        <Tag tone={tr.image_access_ok ? 'success' : 'warning'}>图片 {tr.image_access_ok ? '✓' : '✗'}</Tag>
                        <span className="text-[var(--nv-text-tertiary)]">{tr.elapsed_ms}ms</span>
                      </div>
                      {tr.title && <div className="truncate text-[var(--nv-text-primary)]">{tr.actual_code} · {tr.title}</div>}
                      {tr.error_message && <div className="text-red-600 dark:text-red-400">{tr.error_message}</div>}
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        </div>
      )}

      {advTab === 'network' && (
        <div className="space-y-4 text-xs">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <div>
              <label className="mb-1 block text-[var(--nv-text-secondary)]">HTTP/SOCKS5 代理（仅发往启用源）</label>
              <Input
                defaultValue={config.proxy_url}
                placeholder="http://127.0.0.1:7890"
                onBlur={(e) => saveConfigPatch({ proxy_url: e.target.value })}
              />
            </div>
            <div>
              <label className="mb-1 block text-[var(--nv-text-secondary)]">全局并行任务数 (1-4)</label>
              <Input
                type="number"
                min={1}
                max={4}
                defaultValue={config.concurrency || 2}
                onBlur={(e) => saveConfigPatch({ concurrency: Number(e.target.value) || 2 })}
              />
            </div>
            <div>
              <label className="mb-1 block text-[var(--nv-text-secondary)]">单次请求超时（秒）</label>
              <Input
                type="number"
                min={3}
                max={60}
                defaultValue={config.request_timeout || 15}
                onBlur={(e) => saveConfigPatch({ request_timeout: Number(e.target.value) || 15 })}
              />
            </div>
            <div>
              <label className="mb-1 block text-[var(--nv-text-secondary)]">同源最小间隔（毫秒）</label>
              <Input
                type="number"
                min={0}
                defaultValue={config.min_request_interval || 1500}
                onBlur={(e) => saveConfigPatch({ min_request_interval: Number(e.target.value) || 1500 })}
              />
            </div>
          </div>

          <div className="flex flex-wrap gap-4">
            <label className="flex cursor-pointer items-center gap-2">
              <input
                type="checkbox"
                checked={config.enable_translate}
                onChange={(e) => saveConfigPatch({ enable_translate: e.target.checked })}
              />
              启用日文标题/简介翻译（保留原文，失败不阻塞）
            </label>
            <label className="flex cursor-pointer items-center gap-2">
              <input
                type="checkbox"
                checked={config.download_extra_fanart}
                onChange={(e) => saveConfigPatch({ download_extra_fanart: e.target.checked })}
              />
              后台下载高清剧照到数据目录
            </label>
          </div>

          {/* 脱敏 Cookie 配置 */}
          <div className="space-y-2 border-t border-[var(--nv-border-subtle)] pt-3">
            <div className="flex items-center gap-1.5 font-medium text-[var(--nv-text-primary)]">
              <KeyRound size={14} />
              站点 Cookie（服务端脱敏存储，留空保存保留原值，点击清除才删除）
            </div>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              {[
                { id: 'javdb', label: 'JavDB', set: config.cookie_javdb_set },
                { id: 'javbus', label: 'JavBus', set: config.cookie_javbus_set },
                { id: 'fanza', label: 'FANZA', set: config.cookie_fanza_set },
                { id: 'mgstage', label: 'MGStage', set: config.cookie_mgstage_set },
              ].map((item) => (
                <div key={item.id} className="flex flex-wrap items-center gap-2">
                  <span className="w-16 shrink-0 text-[var(--nv-text-secondary)]">{item.label}</span>
                  <Input
                    type="password"
                    value={cookieInputs[item.id] || ''}
                    onChange={(e) => setCookieInputs((prev) => ({ ...prev, [item.id]: e.target.value }))}
                    placeholder={item.set ? '已配置（输入新值可更新）' : '粘贴 Cookie 字符串'}
                    className="min-w-0 flex-1"
                  />
                  <Button type="button"
                    size="sm"
                    variant="secondary"
                    onClick={() => {
                      const v = (cookieInputs[item.id] || '').trim()
                      if (!v) return
                      saveConfigPatch({ [`cookie_${item.id}`]: v }, `${item.label} Cookie 已更新`)
                      setCookieInputs((prev) => ({ ...prev, [item.id]: '' }))
                    }}
                  >
                    保存
                  </Button>
                  {item.set && (
                    <Button type="button"
                      size="sm"
                      variant="ghost"
                      onClick={() => saveConfigPatch({ [`clear_cookie_${item.id}`]: true }, `已清除 ${item.label} Cookie`)}
                    >
                      清除
                    </Button>
                  )}
                </div>
              ))}
            </div>
          </div>
        </div>
      )}
      {advTab === 'cache' && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2 text-xs">
          <div className="space-y-2 rounded-xl border border-[var(--nv-border-subtle)] p-3">
            <div className="font-semibold text-[var(--nv-text-primary)]">查询缓存管理</div>
            <p className="text-[var(--nv-text-tertiary)]">
              清空缓存只清除临时联网查询记录。已保存的作品资料和封面不会改变，断网后仍可正常浏览。
            </p>
            {cacheStats && (
              <div className="text-[var(--nv-text-secondary)]">
                当前条目：{cacheStats.size} / {cacheStats.max_size} · 累计命中：{cacheStats.total_hit} · TTL：{cacheStats.ttl}
              </div>
            )}
            <Button type="button"
              size="sm"
              variant="secondary"
              onClick={async () => {
                await javAdminApi.clearCache()
                const res = await javAdminApi.getCacheStats()
                setCacheStats(res.data.data)
                toast.success('临时查询缓存已清空')
              }}
            >
              <Trash2 size={13} />
              清空临时缓存
            </Button>
          </div>

          <div className="space-y-2 rounded-xl border border-[var(--nv-border-subtle)] p-3">
            <div className="flex items-center gap-1.5 font-semibold text-[var(--nv-text-primary)]">
              <Clock size={14} />
              每日定时补刮（持久化配置）
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <label className="flex cursor-pointer items-center gap-1.5">
                <input
                  type="checkbox"
                  checked={config.scheduler_enabled}
                  onChange={async (e) => {
                    await javAdminApi.updateScheduler({ enabled: e.target.checked })
                    void loadBase()
                    toast.success('调度开关已更新')
                  }}
                />
                启用定时补刮
              </label>
              <Button type="button"
                size="sm"
                variant="secondary"
                onClick={async () => {
                  await javAdminApi.runSchedulerNow()
                  toast.success('已立即触发定时补刮任务')
                }}
              >
                立即运行一次
              </Button>
            </div>
          </div>
        </div>
      )}
    </fieldset>
  )
}
