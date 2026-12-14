import { useEffect, useState } from 'react'
import { Wrench } from 'lucide-react'
import api from '@/api/client'
import { Button, Modal, ModalBody, ModalFooter, ModalHeader, Select } from '@/components/design-system'
import { useToast } from '@/components/Toast'
import { useServerProfileStore } from '@/stores/serverProfile'
import { getLibraryPaths, type Library } from '@/types'
import { invalidateMediaListCaches } from '@/utils/invalidateMediaCaches'

const tools = {
  duplicates: ['查找重复视频', '比对已入库视频的内容，保留一份，勾选要移走的副本。'],
  cleanup: ['垃圾文件清理', '查找常见广告和系统杂项文件，勾选后清理。'],
  export: ['生成 NFO 和封面', '在视频旁生成 NFO，导出已获取的封面，跳过已有文件。'],
  organize: ['整理目录', '按所选方式移动视频、同名字幕和附属文件。'],
  organize_export: ['整理目录并生成 NFO 和封面', '整理视频及附属文件，生成 NFO 并导出封面。'],
}
type Tool = keyof typeof tools
type Item = { path: string; keep?: string; target?: string; files?: string[]; generate?: string[] }
type Result = {
  id: string
  root: string
  tool: Tool
  group: string
  state: 'previewing' | 'ready' | 'working' | 'completed' | 'failed'
  items?: Item[]
  done: number
  total: number
  failed: number
  message?: string
}

const isTrash = (tool: Tool) => tool === 'duplicates' || tool === 'cleanup'
const allIndices = (items: Item[]) => new Set(items.map((_, index) => index))

export default function DirectoryToolsButton({ library, iconOnly, disabled, onComplete }: {
  library: Library
  iconOnly?: boolean
  disabled?: boolean
  onComplete?: () => void
}) {
  const available = useServerProfileStore((s) => s.capability('adult_scraper').available)
  const [open, setOpen] = useState(false)
  const [job, setJob] = useState('')
  const toast = useToast()
  const url = '/admin/libraries/' + encodeURIComponent(library.id) + '/directory-tools'

  // Refresh the visible list when an operation finishes, even with the dialog closed.
  useEffect(() => {
    if (!job) return
    let disposed = false
    let timer: ReturnType<typeof setTimeout>
    async function check() {
      try {
        const { data: { data } } = await api.get<{ data: Result | null }>(url)
        if (disposed) return
        if (data?.id === job && data.state === 'working') {
          timer = setTimeout(check, 2000)
          return
        }
        if (data?.id === job && (data.failed || data.state === 'failed')) {
          toast.warning('部分文件未处理，请在目录工具中查看原因。')
        }
        invalidateMediaListCaches()
        onComplete?.()
      } catch {
        // The operation lives on the server and can be revisited in the dialog.
      }
      if (!disposed) setJob('')
    }
    timer = setTimeout(check, 600)
    return () => { disposed = true; clearTimeout(timer) }
  }, [job, url, toast, onComplete])

  if (!available || library.content_mode !== 'jav') return null
  return (
    <>
      <Button type="button" variant="ghost" size="sm" iconOnly={iconOnly} className={iconOnly ? undefined : 'ml-auto'}
        aria-label="目录工具" title="目录工具" aria-haspopup="dialog" disabled={disabled} onClick={() => setOpen(true)}>
        <Wrench size={16} aria-hidden="true" />{!iconOnly && '目录工具'}
      </Button>
      {open && <DirectoryTools key={library.id} library={library} url={url} onStarted={setJob} close={() => setOpen(false)} />}
    </>
  )
}

function DirectoryTools({ library, url, onStarted, close }: {
  library: Library
  url: string
  onStarted: (id: string) => void
  close: () => void
}) {
  const toast = useToast()
  const { path, extra_paths } = library
  const roots = getLibraryPaths({ path, extra_paths })
  const [root, setRoot] = useState(roots.length === 1 ? roots[0] : '')
  const [tool, setTool] = useState<Tool>('duplicates')
  const [group, setGroup] = useState('code')
  const [result, setResult] = useState<Result | null>(null)
  const [loading, setLoading] = useState(true)
  const [poll, setPoll] = useState(0)
  const [error, setError] = useState('')
  const [selected, setSelected] = useState(new Set<number>())
  const [limit, setLimit] = useState(100)
  const [previous, setPrevious] = useState<Result | null>(null)
  const trash = isTrash(tool)
  const organize = tool === 'organize' || tool === 'organize_export'
  const items = result?.items || []
  const preview = result?.state === 'ready'
  const busy = result?.state === 'working' || result?.state === 'previewing'

  useEffect(() => {
    let disposed = false
    let timer: ReturnType<typeof setTimeout>
    let initial = poll === 0
    async function refresh() {
      try {
        const { data: { data } } = await api.get<{ data: Result | null }>(url)
        if (disposed) return
        setLoading(false)
        if (!data || !getLibraryPaths({ path, extra_paths }).includes(data.root)) {
          setResult(null)
          setPrevious(null)
          if (!initial) setError('预览已失效，请重新检查。')
          return
        }
        if (initial && data.state === 'ready') {
          setPrevious(data)
          return
        }
        initial = false
        setResult(data)
        if (data.state === 'completed' || data.state === 'failed') return
        setTool(data.tool)
        setRoot(data.root)
        setGroup(data.group || 'code')
        if (data.state === 'ready') {
          setSelected(isTrash(data.tool) ? new Set() : allIndices(data.items || []))
          setLimit(100)
        } else if (data.state === 'previewing' || data.state === 'working') {
          timer = setTimeout(refresh, 1200)
        }
      } catch {
        if (!disposed) {
          setLoading(false)
          setError('无法读取目录状态，请关闭后重试。')
        }
      }
    }
    void refresh()
    return () => { disposed = true; clearTimeout(timer) }
  }, [url, poll, path, extra_paths])

  const submit = async () => {
    setLoading(true)
    setError('')
    try {
      if (preview) {
        await api.post(url + '/apply', { id: result.id, indices: Array.from(selected) })
        onStarted(result.id)
        toast.info('已在后台处理，可从目录工具查看结果。')
        close()
      } else {
        await api.post(url + '/preview', { root, tool, group })
        setPrevious(null)
        setPoll((n) => n + 1)
      }
    } catch (err: any) {
      setError(err?.response?.data?.error || '未能提交，请稍后重试。')
      setLoading(false)
    }
  }

  const reset = () => {
    setError('')
    setResult(null)
    if (!roots.includes(root)) setRoot(roots.length === 1 ? roots[0] : '')
  }

  return (
    <Modal open onClose={close} size="md" ariaLabel="目录工具">
      <ModalHeader title={preview || busy ? tools[tool][0] : '目录工具'} onClose={close}
        description={root && <span className="break-all">{root}</span>} />
      <ModalBody className="space-y-3 text-sm">
        {error && <p role="alert" className="break-all text-red-500">{error}</p>}
        {loading && !preview ? <p role="status">正在检查目录…</p> : busy ? (
          <p role="status">{result.state === 'previewing' ? '正在检查文件…' : '正在处理 ' + result.done + ' / ' + result.total} 可关闭窗口，稍后回来查看。</p>
        ) : preview ? (
          items.length ? (
            <>
              <div className="flex items-center justify-between">
                <span>已选 {selected.size} / {items.length} 项</span>
                <Button variant="ghost" size="sm" onClick={() => setSelected(selected.size === items.length ? new Set() : allIndices(items))}>
                  {selected.size === items.length ? '取消全选' : '全选'}
                </Button>
              </div>
              {trash && <p className="text-xs text-[var(--nv-text-secondary)]">仅将勾选的文件移到当前目录的 .nowen-trash 文件夹，可手动移回。</p>}
              {items.slice(0, limit).map((item, i) => (
                <label key={item.path} className="flex cursor-pointer items-start gap-3 rounded-xl border border-[var(--nv-border-default)] p-3">
                  <input type="checkbox" className="mt-1 shrink-0" checked={selected.has(i)} onChange={() => {
                    const next = new Set(selected)
                    if (next.has(i)) next.delete(i)
                    else next.add(i)
                    setSelected(next)
                  }} />
                  <span className="min-w-0 space-y-1 break-all text-xs text-[var(--nv-text-secondary)]">
                    <strong className="block text-sm text-[var(--nv-text-primary)]">{item.path}</strong>
                    {item.keep && <span className="block">保留 {item.keep}</span>}
                    {!trash && item.target && <span className="block">移至 {item.target}</span>}
                    {item.files?.map((name) => <span key={name} className="block">随附 {name}</span>)}
                    {item.generate?.map((name) => <span key={name} className="block">生成 {name}</span>)}
                  </span>
                </label>
              ))}
              {items.length > limit && <Button onClick={() => setLimit(limit + 100)}>显示更多</Button>}
            </>
          ) : <p role="status">没有需要处理的文件。</p>
        ) : (
          <>
            {previous && (
              <Button variant="ghost" size="sm" onClick={() => setPoll((n) => n + 1)}>
                继续上次预览 · {tools[previous.tool][0]}
              </Button>
            )}
            {result && (
              <div role="status" className="break-all text-xs text-[var(--nv-text-secondary)]">
                上次{tools[result.tool][0]}{result.state === 'failed' ? '失败' : '完成 ' + (result.done - result.failed) + ' 项'}
                {result.failed > 0 && '，失败 ' + result.failed + ' 项'}
                {result.message && <p className="mt-1 text-red-500">{result.message}</p>}
              </div>
            )}
            {roots.length > 1 && (
              <Select className="max-w-full" aria-label="选择目录" value={root} onChange={(e) => setRoot(e.target.value)}>
                <option value="">请选择目录</option>
                {roots.map((path) => <option key={path} value={path}>{path}</option>)}
              </Select>
            )}
            <div role="radiogroup" aria-label="选择工具" className="space-y-2">
              {(Object.keys(tools) as Tool[]).map((key) => (
                <label key={key} className={'flex cursor-pointer items-center gap-3 rounded-xl border p-3 transition-colors ' +
                  (key === tool ? 'border-[var(--nv-action-primary)] bg-[var(--nv-bg-active)]' : 'border-[var(--nv-border-default)] hover:bg-[var(--nv-fill-hover)]')}>
                  <input type="radio" name="directory-tool" value={key} checked={key === tool} onChange={() => setTool(key)} className="shrink-0 accent-[var(--nv-action-primary)]" />
                  <span>
                    <strong className="block font-semibold">{tools[key][0]}</strong>
                    <span className="mt-1 block text-xs leading-5 text-[var(--nv-text-secondary)]">{tools[key][1]}</span>
                  </span>
                </label>
              ))}
            </div>
            {organize && (
              <label className="flex items-center justify-between gap-2">
                <span className="shrink-0">整理方式</span>
                <Select aria-label="整理方式" value={group} onChange={(e) => setGroup(e.target.value)}>
                  <option value="code">番号</option>
                  <option value="maker">片商 / 番号</option>
                  <option value="year">年份 / 番号</option>
                </Select>
              </label>
            )}
          </>
        )}
      </ModalBody>
      <ModalFooter>
        {preview && <Button variant="ghost" onClick={reset} disabled={loading}>上一步</Button>}
        <Button onClick={close}>{busy ? '关闭' : '取消'}</Button>
        {!busy && <Button variant={trash && preview ? 'danger' : 'primary'} loading={loading}
          disabled={!roots.includes(root) || (preview && !selected.size)} onClick={submit}>
          {!preview ? '下一步' : trash ? '移入回收站' : organize ? '确认整理' : '确认生成'}
        </Button>}
      </ModalFooter>
    </Modal>
  )
}
