import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { Film, Pencil, Plus, Trash2, Upload } from 'lucide-react'
import api from '@/api/client'
import { mediaApi } from '@/api/media'
import { useDialog } from '@/components/Dialog'
import { Button, EmptyState, Input, Modal, Section, Textarea, buttonClassName } from '@/components/design-system'
import { invalidatePageCachePrefix } from '@/hooks/usePageCache'
import type { Media } from '@/types'
import { invalidateMediaListCaches } from '@/utils/invalidateMediaCaches'

type FilmFields = { title: string; year: number; genres: string; overview: string }
type Part = { partNumber: number; etag: string }
type UploadSession = { id: string; part_size: number; parts: Part[]; file: File }
const emptyFields: FilmFields = { title: '', year: 0, genres: '', overview: '' }

function errorMessage(error: unknown) {
  const failure = error as { response?: { data?: { error?: string } } }
  return failure.response?.data?.error || '操作暂时失败，请重试。'
}

function videoDuration(file: File) {
  return new Promise<number>((resolve) => {
    const video = document.createElement('video')
    const url = URL.createObjectURL(file)
    const timeout = window.setTimeout(() => finish(0), 3000)
    function finish(value: number) {
      window.clearTimeout(timeout)
      video.onloadedmetadata = null
      video.onerror = null
      video.removeAttribute('src')
      URL.revokeObjectURL(url)
      resolve(Number.isFinite(value) ? value : 0)
    }
    video.preload = 'metadata'
    video.onloadedmetadata = () => finish(video.duration)
    video.onerror = () => finish(0)
    video.src = url
  })
}

export default function CloudflareLibrary() {
  const { confirm } = useDialog()
  const [films, setFilms] = useState<Media[]>([])
  const [loading, setLoading] = useState(true)
  const [listError, setListError] = useState('')
  const [open, setOpen] = useState(false)
  const [editing, setEditing] = useState<Media | null>(null)
  const [fields, setFields] = useState<FilmFields>(emptyFields)
  const [file, setFile] = useState<File | null>(null)
  const [poster, setPoster] = useState<File | null>(null)
  const [error, setError] = useState('')
  const [status, setStatus] = useState('')
  const [busy, setBusy] = useState(false)
  const uploadRef = useRef<UploadSession | null>(null)

  async function refresh() {
    setLoading(true)
    setListError('')
    try {
      const result = await mediaApi.listMixed({ page: 1, size: 2000, library_id: 'private' })
      setFilms(result.data.data.flatMap((entry) => entry.media ? [entry.media] : []))
    } catch (reason) {
      setListError(errorMessage(reason))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => { void refresh() }, [])

  function showEditor(media: Media | null) {
    setEditing(media)
    setFields(media ? { title: media.title, year: media.year, genres: media.genres, overview: media.overview } : emptyFields)
    setFile(null)
    setPoster(null)
    setError('')
    setStatus('')
    setOpen(true)
  }

  async function closeEditor() {
    if (busy) return
    const session = uploadRef.current
    if (session) {
      setBusy(true)
      try {
        await api.delete(`/cloudflare/uploads/${session.id}`)
        uploadRef.current = null
      } catch (reason) {
        setError(errorMessage(reason))
        return
      } finally {
        setBusy(false)
      }
    }
    setOpen(false)
  }

  function changed() {
    invalidateMediaListCaches()
    invalidatePageCachePrefix('library:')
    void refresh()
  }

  async function save(event: FormEvent) {
    event.preventDefault()
    if (busy) return
    if (!editing && !file) { setError('请选择视频文件。'); return }
    setBusy(true)
    setError('')
    try {
      let media = editing
      if (media) {
        const response = await api.patch<{ data: Media }>(`/cloudflare/movies/${media.id}`, fields)
        media = response.data.data
      } else if (file) {
        let session = uploadRef.current
        if (!session) {
          const duration = await videoDuration(file)
          const response = await api.post<{ data: { id: string; part_size: number } }>('/cloudflare/uploads', {
            ...fields, filename: file.name, size: file.size, duration,
          })
          session = { ...response.data.data, parts: [], file }
          uploadRef.current = session
        }
        const { id, part_size: partSize, parts } = session
        const total = Math.ceil(session.file.size / partSize)
        for (let index = parts.length; index < total; index += 1) {
          setStatus(`上传中 ${Math.floor(index * 100 / total)}%`)
          const chunk = session.file.slice(index * partSize, (index + 1) * partSize)
          const response = await api.put<{ data: Part }>(`/cloudflare/uploads/${id}/parts/${index + 1}`, chunk, {
            headers: { 'Content-Type': 'application/octet-stream' },
            timeout: 180_000,
          })
          parts.push(response.data.data)
        }
        setStatus('正在确认上传')
        const complete = await api.post<{ data: Media }>(`/cloudflare/uploads/${id}/complete`, { parts })
        media = complete.data.data
        uploadRef.current = null
        setEditing(media)
        changed()
      }
      if (poster && media) {
        await api.put(`/cloudflare/movies/${media.id}/poster`, poster, { headers: { 'Content-Type': 'application/octet-stream' } })
      }
      changed()
      setOpen(false)
    } catch (reason) {
      setError(errorMessage(reason))
    } finally {
      setBusy(false)
      setStatus('')
    }
  }

  async function remove(media: Media) {
    const ok = await confirm({
      title: '删除影片', message: `将删除《${media.title}》的视频和封面。确定继续吗？`,
      variant: 'danger', confirmText: '删除',
    })
    if (!ok) return
    try {
      await api.delete(`/cloudflare/movies/${media.id}`)
      changed()
    } catch (reason) {
      setListError(errorMessage(reason))
    }
  }

  const uploadStarted = uploadRef.current !== null
  return (
    <div className="nv-section-stack">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold">管理片库</h1>
          <p className="mt-1 text-sm text-[var(--nv-text-secondary)]">上传 MP4、M4V 或 WebM。使用 H.264 和 AAC 编码的 MP4 可在多数浏览器直接播放。</p>
        </div>
        <Button type="button" variant="primary" onClick={() => showEditor(null)}><Plus size={18} />上传影片</Button>
      </div>
      {loading && <p role="status">正在读取片库</p>}
      {listError && <p role="alert">{listError} <Button size="sm" onClick={() => void refresh()}>重试</Button></p>}
      {!loading && !listError && films.length === 0 && (
        <EmptyState icon={<Film size={28} />} title="片库还是空的" description="上传第一部影片后就可以在浏览器观看。" />
      )}
      {films.length > 0 && (
        <Section title={`已上传 · ${films.length} 部`}>
          <ul className="space-y-2">
            {films.map((media) => (
              <li key={media.id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--nv-border-subtle)] p-3">
                <Link to={`/media/${media.id}`} className="min-w-0 flex-1 truncate font-medium">{media.title}</Link>
                <div className="flex gap-2">
                  <Link to={`/play/${media.id}`} className={buttonClassName({ variant: 'ghost', size: 'sm' })}>播放</Link>
                  <Button type="button" size="sm" onClick={() => showEditor(media)}><Pencil size={14} />编辑</Button>
                  <Button type="button" size="sm" variant="danger" onClick={() => void remove(media)}><Trash2 size={14} />删除</Button>
                </div>
              </li>
            ))}
          </ul>
        </Section>
      )}
      <Modal open={open} onClose={() => void closeEditor()} ariaLabel={editing ? '编辑影片' : '上传影片'}>
        <form onSubmit={save} className="space-y-4 p-5">
          <h2 className="text-lg font-semibold">{editing ? '编辑影片' : '上传影片'}</h2>
          {!editing && (
            <label className="block space-y-1 text-sm">
              <span>视频文件</span>
              <Input type="file" aria-label="视频文件" accept=".mp4,.m4v,.webm" disabled={busy || uploadStarted}
                onChange={(event) => {
                  const next = event.target.files?.[0] ?? null
                  setFile(next)
                  if (next && !fields.title) setFields({ ...fields, title: next.name.replace(/\.[^.]+$/, '') })
                }} />
            </label>
          )}
          <label className="block space-y-1 text-sm">
            <span>片名</span>
            <Input required maxLength={180} value={fields.title} disabled={busy || uploadStarted}
              onChange={(event) => setFields({ ...fields, title: event.target.value })} />
          </label>
          <div className="grid grid-cols-2 gap-3">
            <label className="block space-y-1 text-sm">
              <span>上映年份</span>
              <Input type="number" min={1870} max={2100} value={fields.year || ''} disabled={busy || uploadStarted}
                onChange={(event) => setFields({ ...fields, year: Number(event.target.value) })} />
            </label>
            <label className="block space-y-1 text-sm">
              <span>类型</span>
              <Input placeholder="例如 科幻,冒险" value={fields.genres} disabled={busy || uploadStarted}
                onChange={(event) => setFields({ ...fields, genres: event.target.value })} />
            </label>
          </div>
          <label className="block space-y-1 text-sm">
            <span>简介</span>
            <Textarea rows={3} maxLength={3000} value={fields.overview} disabled={busy || uploadStarted}
              onChange={(event) => setFields({ ...fields, overview: event.target.value })} />
          </label>
          <label className="block space-y-1 text-sm">
            <span>封面图片（选填）</span>
            <Input type="file" aria-label="封面图片" accept="image/jpeg,image/png,image/webp" disabled={busy}
              onChange={(event) => setPoster(event.target.files?.[0] ?? null)} />
          </label>
          {status && <p role="status" className="text-sm">{status}</p>}
          {error && <p role="alert" className="text-sm text-[var(--nv-status-danger)]">{error}</p>}
          <div className="flex justify-end gap-2">
            <Button type="button" disabled={busy} onClick={() => void closeEditor()}>取消</Button>
            <Button type="submit" variant="primary" loading={busy}><Upload size={16} />{editing ? '保存' : uploadStarted ? '继续上传' : '上传'}</Button>
          </div>
        </form>
      </Modal>
    </div>
  )
}
