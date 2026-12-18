import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Activity, ChevronDown, ExternalLink, RefreshCw } from 'lucide-react'
import { adminApi, type LibraryHealthIssue, type LibraryHealthReport } from '@/api/admin'
import { Button } from '@/components/design-system'
import type { Library } from '@/types'

const issueLabels: Record<LibraryHealthIssue, string> = {
  missing_year: '缺年份',
  missing_chinese_title: '未识别到中文名',
  missing_poster: '缺封面',
  incomplete_metadata: '元数据待补全',
  broken_collection: '合集引用失效',
}
const filters = Object.entries(issueLabels) as [LibraryHealthIssue, string][]
const secondary = 'text-[var(--nv-text-secondary)]'
const boundary = 'border-[var(--nv-border-default)]'

export default function LibraryHealthPanel({ libraries }: { libraries: Library[] }) {
  const [open, setOpen] = useState(false)
  const [library, setLibrary] = useState('')
  const [issue, setIssue] = useState<LibraryHealthIssue | ''>('')
  const [page, setPage] = useState(1)
  const [refresh, setRefresh] = useState(0)
  const [loaded, setLoaded] = useState<{ key: string; report?: LibraryHealthReport }>()
  const key = JSON.stringify([library, issue, page, refresh])
  const report = loaded?.key === key ? loaded.report : undefined
  const error = loaded?.key === key && !loaded.report
  const busy = open && !report && !error
  const maxPage = report ? Math.max(1, Math.ceil(report.total / report.size)) : page
  const libraryNames = new Map(libraries.map(item => [item.id, item.name]))

  useEffect(() => {
    if (!open) return
    const controller = new AbortController()
    void adminApi.libraryHealth({ library_id: library || undefined, issue: issue || undefined, page }, controller.signal)
      .then(({ data }) => {
        if (controller.signal.aborted) return
        const lastPage = Math.max(1, Math.ceil(data.total / data.size))
        if (page > lastPage) setPage(lastPage)
        else setLoaded({ key, report: data })
      })
      .catch(() => { if (!controller.signal.aborted) setLoaded({ key }) })
    return () => controller.abort()
  }, [issue, key, library, open, page])

  function updatePage(value: number) {
    setPage(value)
  }
  return (
    <section className={`min-w-0 rounded-xl border ${boundary} p-3 sm:p-4`} aria-label="片库体检">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="flex items-center gap-2 text-sm font-semibold">
          <Activity size={17} className="text-[var(--color-primary)]" aria-hidden="true" />片库体检
        </h3>
        <Button type="button" variant="secondary" size="sm" aria-expanded={open} aria-controls="library-health-report"
          onClick={() => { setOpen(!open); if (!open) setRefresh(v => v + 1) }}>
          {open ? '收起报告' : '查看体检报告'}<ChevronDown size={14} aria-hidden="true" className={open ? 'rotate-180' : ''} />
        </Button>
      </div>
      <p className={`mt-1 text-xs ${secondary}`}>查缺项、定位影片，不会改动文件或元数据。</p>
      <div id="library-health-report" hidden={!open} className="mt-4 space-y-3">
        <div className="flex flex-wrap items-end gap-2">
          <label className="min-w-0 max-w-full space-y-1 text-xs">
            <span className={secondary}>体检片库</span>
            <select value={library} onChange={e => { setLibrary(e.target.value); setPage(1) }}
              className={`block max-w-full rounded-lg border ${boundary} bg-[var(--color-bg-secondary)] px-2 py-2 text-sm`}>
              <option value="">全部片库</option>
              {libraries.map(entry => <option key={entry.id} value={entry.id}>{entry.name}</option>)}
            </select>
          </label>
          <Button type="button" variant="secondary" size="sm" disabled={busy} onClick={() => setRefresh(v => v + 1)}>
            <RefreshCw size={14} aria-hidden="true" />刷新体检
          </Button>
        </div>
        <div className="flex flex-wrap gap-1.5" role="group" aria-label="体检项目">
          {([['', '全部问题'], ...filters] as [LibraryHealthIssue | '', string][]).map(([value, label]) => (
            <Button key={value} type="button" size="sm" variant={issue === value ? 'primary' : 'secondary'} aria-pressed={issue === value}
              onClick={() => { setIssue(value); setPage(1) }}>
              {label}{report && <span className="tabular-nums">{value ? report.counts[value] : report.affected}</span>}
            </Button>
          ))}
        </div>
        <p className={`text-xs ${secondary}`}>
          仅检查已入库的电影和剧集，不检查 NAS 文件是否在线。中文名按现有标题和别名判断，结果供复核，单部作品可能有多个问题。
        </p>
        {busy && <p role="status" className={`text-sm ${secondary}`}>正在检查片库…</p>}
        {error && <p role="alert" className="text-sm">无法读取体检结果，请点「刷新体检」重试。</p>}
        {report && (
          <>
            <p role="status" className={`text-xs ${secondary}`}>已检查 {report.checked} 部 · {report.affected} 部有问题 · 当前筛选 {report.total} 部</p>
            {report.data.length === 0 ? (
              <p className={`py-2 text-sm ${secondary}`}>{report.checked === 0 ? '这个范围还没有入库作品。' : '当前筛选没有待处理作品。'}</p>
            ) : (
              <ul className={`divide-y ${boundary} rounded-lg border ${boundary} px-3`}>
                {report.data.map(item => (
                  <li key={item.kind + ':' + item.id} className="flex flex-wrap items-center justify-between gap-2 py-3">
                    <div className="min-w-0 flex-1 basis-48">
                      <div className="break-words text-sm font-medium">{item.title || '未命名作品'}</div>
                      <p className={`mt-0.5 text-xs ${secondary}`}>
                        {libraryNames.get(item.library_id) || '片库'} · {item.kind === 'series' ? '剧集' : '电影'}
                        {item.year > 0 ? ` · ${item.year}` : ''}
                      </p>
                      <ul className={`mt-1 flex flex-wrap gap-x-2 text-xs ${secondary}`} aria-label="这部作品的问题">
                        {item.issues.map(value => <li key={value}>{issueLabels[value]}</li>)}
                      </ul>
                    </div>
                    <Link to={`/${item.kind === 'series' ? 'series' : 'media'}/${encodeURIComponent(item.id)}`}
                      target="_blank" rel="noopener noreferrer" title="在新标签页打开，可在详情中编辑或匹配元数据"
                      className="inline-flex min-h-8 items-center gap-1 rounded-md px-1 text-xs text-[var(--color-primary)] underline-offset-4 hover:underline">
                      去详情处理<ExternalLink size={12} aria-hidden="true" />
                    </Link>
                  </li>
                ))}
              </ul>
            )}
            {maxPage > 1 && <nav aria-label="体检分页" className="flex items-center justify-between gap-2">
              <Button variant="secondary" size="sm" disabled={page <= 1} onClick={() => updatePage(page - 1)}>上一页</Button>
              <span className={`text-xs tabular-nums ${secondary}`}>{page} / {maxPage}</span>
              <Button variant="secondary" size="sm" disabled={page >= maxPage} onClick={() => updatePage(page + 1)}>下一页</Button>
            </nav>}
          </>
        )}
      </div>
    </section>
  )
}
