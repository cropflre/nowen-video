import JavSourceSettings from './JavSourceSettings'
import { useState } from 'react'
import { javAdminApi, type DryParseEntry } from '@/api/jav'
import { Button, Surface, Tag } from '@/components/design-system'
import { AlertTriangle, CheckCircle2, Eye, HelpCircle, ShieldAlert, Wifi, WifiOff } from 'lucide-react'

interface JavLibraryPresetPanelProps {
  paths: string[]
  adultOnlineScrape: boolean
  autoScrapeMetadata: boolean
  preferLocalNFO: boolean
  globalScraperEnabled?: boolean
  onChange: (patch: {
    adult_online_scrape?: boolean
    auto_scrape_metadata?: boolean
    prefer_local_nfo?: boolean
  }) => void
}

export default function JavLibraryPresetPanel({
  paths,
  adultOnlineScrape,
  autoScrapeMetadata,
  preferLocalNFO,
  globalScraperEnabled,
  onChange,
}: JavLibraryPresetPanelProps) {
  const [advanced, setAdvanced] = useState(false)
  const [testing, setTesting] = useState(false)
  const [testError, setTestError] = useState('')
  const [entries, setEntries] = useState<DryParseEntry[] | null>(null)
  const [summary, setSummary] = useState<Record<string, number> | null>(null)

  const validPaths = paths.map((p) => p.trim()).filter(Boolean)

  const handleDryParse = async () => {
    if (validPaths.length === 0) {
      setTestError('请先填写至少一个视频目录路径再试识别')
      return
    }
    setTesting(true)
    setTestError('')
    try {
      const res = await javAdminApi.dryParseDirectory(validPaths, 20)
      setEntries(res.data.data || [])
      setSummary(res.data.summary || null)
    } catch (err: any) {
      setTestError(err?.response?.data?.error || '试识别失败，请检查目录是否可读')
    } finally {
      setTesting(false)
    }
  }

  return (
    <Surface variant="raised" className="space-y-4 border border-[var(--nv-border-default)] p-4">
      <p className="flex items-start gap-2 text-xs leading-5 text-[var(--nv-text-secondary)]">
        <ShieldAlert size={16} className="mt-0.5 shrink-0" />
        仅管理员和单独授权的成年账号可见。联网时按番号查询，封面和资料保存到应用目录。
      </p>

      {globalScraperEnabled === false && adultOnlineScrape && (
        <div className="flex items-start gap-2 rounded-lg border border-amber-600/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:border-amber-500/30 dark:text-amber-200">
          <AlertTriangle size={14} className="mt-0.5 shrink-0" />
          <span>全局联网已关闭。可在下方「联网设置」开启，开启前仅使用本地资料。</span>
        </div>
      )}

      {/* 刮削策略二选一 */}
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <button
          type="button"
          onClick={() => onChange({ adult_online_scrape: false, prefer_local_nfo: true })}
          className={`rounded-xl border p-3 text-left transition-colors ${
            !adultOnlineScrape
              ? 'border-[var(--nv-action-primary)] bg-[var(--nv-action-primary)]/10'
              : 'border-[var(--nv-border-subtle)] hover:border-[var(--nv-border-default)]'
          }`}
        >
          <div className="flex items-center gap-2 text-sm font-medium text-[var(--nv-text-primary)]">
            <WifiOff size={15} />
            仅本地 NFO
          </div>
          <p className="mt-1 text-xs text-[var(--nv-text-tertiary)]">
            零联网请求，仅解析番号与同名 NFO 建立作品库，适合离线 NAS。
          </p>
        </button>

        <button
          type="button"
          onClick={() => onChange({ adult_online_scrape: true })}
          className={`rounded-xl border p-3 text-left transition-colors ${
            adultOnlineScrape
              ? 'border-[var(--nv-action-primary)] bg-[var(--nv-action-primary)]/10'
              : 'border-[var(--nv-border-subtle)] hover:border-[var(--nv-border-default)]'
          }`}
        >
          <div className="flex items-center gap-2 text-sm font-medium text-[var(--nv-text-primary)]">
            <Wifi size={15} />
            联网按番号补全
          </div>
          <p className="mt-1 text-xs text-[var(--nv-text-tertiary)]">
            先快速入库可播，后台按番号补齐标题、封面、演员、片商与系列。
          </p>
        </button>
      </div>

      {adultOnlineScrape && (
        <div className="flex flex-wrap gap-4 text-xs">
          <label className="flex items-center gap-2">
            <input type="checkbox" checked={autoScrapeMetadata} onChange={(event) => onChange({ auto_scrape_metadata: event.target.checked })} />
            扫描后自动补全
          </label>
          <label className="flex items-center gap-2">
            <input type="checkbox" checked={preferLocalNFO} onChange={(event) => onChange({ prefer_local_nfo: event.target.checked })} />
            优先读取同名 NFO
          </label>
        </div>
      )}

      <details onToggle={(event) => setAdvanced(event.currentTarget.open)}>
        <summary className="cursor-pointer text-sm font-medium">联网设置</summary>
        {advanced && <div className="mt-3"><JavSourceSettings /></div>}
      </details>
      <div className="space-y-2 border-t border-[var(--nv-border-subtle)] pt-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="text-xs text-[var(--nv-text-secondary)]">
            预览文件名识别结果
          </div>
          <Button type="button" size="sm" variant="secondary" loading={testing} onClick={handleDryParse}>
            <Eye size={14} />
            先试识别 20 个
          </Button>
        </div>

        {testError && <div className="text-xs text-red-600 dark:text-red-400">{testError}</div>}

        {entries !== null && (
          <div className="space-y-2">
            {summary && (
              <div className="flex flex-wrap gap-2 text-xs">
                <Tag tone="success">已识别 {summary.recognized || 0}</Tag>
                <Tag tone="warning">待确认 {summary.needs_review || 0}</Tag>
                <Tag tone="neutral">未识别 {summary.unrecognized || 0}</Tag>
              </div>
            )}
            {entries.length === 0 ? (
              <div className="rounded-lg border border-[var(--nv-border-subtle)] p-3 text-xs text-[var(--nv-text-tertiary)]">
                所选目录中暂未发现视频文件。
              </div>
            ) : (
              <div className="max-h-48 overflow-y-auto rounded-lg border border-[var(--nv-border-subtle)] divide-y divide-[var(--nv-border-subtle)]">
                {entries.map((entry) => (
                  <div key={entry.file_path} className="flex items-center justify-between gap-2 px-2.5 py-1.5 text-xs">
                    <div className="min-w-0 flex-1 truncate text-[var(--nv-text-secondary)]" title={entry.file_path}>
                      {entry.file_name}
                    </div>
                    <div className="flex shrink-0 items-center gap-1.5">
                      {entry.parse.canonical_code && (
                        <span className="font-mono font-semibold text-[var(--nv-text-primary)]">
                          {entry.parse.canonical_code}
                        </span>
                      )}
                      {entry.parse.part_label && <Tag tone="neutral">{entry.parse.part_label}</Tag>}
                      {entry.parse.version_tag && <Tag tone="neutral">{entry.parse.version_tag}</Tag>}
                      {entry.parse.has_chn_sub && <Tag tone="brand">中字</Tag>}
                      {entry.parse.status === 'recognized' ? (
                        <CheckCircle2 size={14} className="text-emerald-400" />
                      ) : entry.parse.status === 'needs_review' ? (
                        <HelpCircle size={14} className="text-amber-400" />
                      ) : (
                        <AlertTriangle size={14} className="text-zinc-400" />
                      )}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </div>
    </Surface>
  )
}
