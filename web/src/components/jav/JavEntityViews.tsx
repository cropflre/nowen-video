import JavIdolPortrait from './JavIdolPortrait'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import {
  javAdminApi,
  javCatalogApi,
  type JavIdolSummary,
  type JavSeriesSummary,
  type JavStudioSummary,
} from '@/api/jav'
import { useAuthStore } from '@/stores/auth'
import { useJavTranslatePrefsStore } from '@/stores/javTranslatePrefs'
import { useToast } from '@/components/Toast'
import {
  Button,
  EmptyState,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  SearchField,
  Select,
  Surface,
  Tag,
} from '@/components/design-system'
import JavCoverCropModal from './JavCoverCropModal'
import {
  Building2,
  Crop,
  Edit3,
  ExternalLink,
  Film,
  GitMerge,
  Layers,
  LayoutGrid,
  List,
  Sparkles,
  Star,
  User,
  Users,
} from 'lucide-react'

// ==================== 1. 女优墙 (JavIdolView) ====================

interface JavIdolViewProps {
  libraryId: string
  onSelectActor: (actorName: string) => void
}

export function JavIdolView({ libraryId, onSelectActor }: JavIdolViewProps) {
  const user = useAuthStore((s) => s.user)
  const isAdmin = user?.role === 'admin' && !user.child_mode
  const toast = useToast()

  const [items, setItems] = useState<JavIdolSummary[]>([])
  const [cupCounts, setCupCounts] = useState<Record<string, number>>({})
  const [loading, setLoading] = useState(true)
  const [q, setQ] = useState('')
  const [sort, setSort] = useState('works_desc')
  const [favOnly, setFavOnly] = useState(false)
  const [cupFilter, setCupFilter] = useState('')
  const [viewMode, setViewMode] = useState<'poster' | 'list'>(() => {
    try {
      return window.localStorage.getItem('nowen_jav_idol_view') === 'list' ? 'list' : 'poster'
    } catch {
      return 'poster'
    }
  })
  const [avatarRev, setAvatarRev] = useState(0)

  const handleSetViewMode = (next: 'poster' | 'list') => {
    setViewMode(next)
    try {
      window.localStorage.setItem('nowen_jav_idol_view', next)
    } catch {
      // 忽略隐私模式存储限制
    }
  }

  const [editIdol, setEditIdol] = useState<JavIdolSummary | null>(null)
  const [cropIdol, setCropIdol] = useState<JavIdolSummary | null>(null)
  const [mergeSource, setMergeSource] = useState<JavIdolSummary | null>(null)
  const [mergeTargetId, setMergeTargetId] = useState('')
  const [busy, setBusy] = useState(false)

  const [form, setForm] = useState({
    chinese_name: '',
    roman_name: '',
    aliases: '',
    birth_date: '',
    height_cm: '',
    cup: '',
    bust: '',
    waist: '',
    hips: '',
  })

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await javCatalogApi.listIdols({
        library_id: libraryId,
        q: q.trim() || undefined,
        favorite_only: favOnly || undefined,
        cup: cupFilter || undefined,
        sort,
        size: 200,
      })
      setItems(res.data.data || [])
      setCupCounts(res.data.cup_counts || {})
    } catch {
      setItems([])
      setCupCounts({})
    } finally {
      setLoading(false)
    }
  }, [libraryId, q, favOnly, cupFilter, sort])

  useEffect(() => {
    load()
  }, [load])

  const openEdit = (idol: JavIdolSummary) => {
    setEditIdol(idol)
    setForm({
      chinese_name: idol.chinese_name || '',
      roman_name: idol.roman_name || '',
      aliases: (idol.aliases || []).join(', '),
      birth_date: idol.birth_date || '',
      height_cm: idol.height_cm ? String(idol.height_cm) : '',
      cup: idol.cup || '',
      bust: idol.bust ? String(idol.bust) : '',
      waist: idol.waist ? String(idol.waist) : '',
      hips: idol.hips ? String(idol.hips) : '',
    })
  }

  const handleSaveIdol = async () => {
    if (!editIdol) return
    setBusy(true)
    try {
      await javAdminApi.updateIdol(editIdol.person_id, {
        chinese_name: form.chinese_name,
        roman_name: form.roman_name,
        aliases: form.aliases.split(/[,，]/).map((s) => s.trim()).filter(Boolean),
        birth_date: form.birth_date,
        height_cm: Number(form.height_cm) || 0,
        cup: form.cup,
        bust: Number(form.bust) || 0,
        waist: Number(form.waist) || 0,
        hips: Number(form.hips) || 0,
      })
      toast.success('女优资料已更新')
      setEditIdol(null)
      await load()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '保存失败')
    } finally {
      setBusy(false)
    }
  }

  const handleToggleFav = async (idol: JavIdolSummary) => {
    try {
      await javCatalogApi.setEntityPreference({
        entity_type: 'idol',
        entity_key: idol.person_id,
        is_favorite: !idol.is_favorite,
      })
      setItems((prev) =>
        prev.map((x) => (x.person_id === idol.person_id ? { ...x, is_favorite: !x.is_favorite } : x)),
      )
    } catch {
      toast.error('收藏操作失败')
    }
  }

  const handleEnrichAvatar = async (idol: JavIdolSummary) => {
    setBusy(true)
    try {
      const res = await javAdminApi.enrichIdolAvatar(idol.person_id)
      const data = res.data.data
      if (data?.profile_updated && data?.avatar_path) {
        toast.success(`已补全 ${idol.name} 的身材/罩杯档案与头像`)
      } else if (data?.profile_updated) {
        toast.success(`已补全 ${idol.name} 的身高/三围/罩杯档案`)
      } else {
        toast.success(`已从 Gfriends 补全 ${idol.name} 头像`)
      }
      setAvatarRev((n) => n + 1)
      await load()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '联网补全女优档案失败（可点击编辑手动填写）')
    } finally {
      setBusy(false)
    }
  }

  const handleEnrichAll = async () => {
    setBusy(true)
    try {
      const res = await javAdminApi.enrichAllIdols(libraryId)
      const d = res.data.data
      toast.success(`已处理 ${d.total} 位女优：成功补全 ${d.enriched} 位${d.skipped ? `，已有档案跳过 ${d.skipped} 位` : ''}`)
      setAvatarRev((n) => n + 1)
      await load()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '批量补全女优档案失败')
    } finally {
      setBusy(false)
    }
  }

  const handleMerge = async () => {
    if (!mergeSource || !mergeTargetId) return
    setBusy(true)
    try {
      await javAdminApi.mergeIdols(mergeSource.person_id, mergeTargetId)
      toast.success('已合并重复女优并保留原名作为别名')
      setMergeSource(null)
      setMergeTargetId('')
      await load()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '合并失败')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-4">
      <Surface variant="raised" className="flex flex-wrap items-center justify-between gap-2 p-3">
        <div className="flex flex-wrap items-center gap-2">
          <SearchField
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="搜女优名 / 中文名 / 别名"
            wrapperClassName="!min-w-0 !w-56"
          />
          <Select value={sort} onChange={(e) => setSort(e.target.value)} className="!w-36 shrink-0">
            <option value="works_desc">作品最多</option>
            <option value="works_asc">作品最少</option>
            <option value="name_asc">姓名 A-Z</option>
            <option value="favorite_order">收藏优先</option>
          </Select>
          <Select value={cupFilter} onChange={(e) => setCupFilter(e.target.value)} className="!w-36 shrink-0">
            <option value="">全部罩杯</option>
            {['A', 'B', 'C', 'D', 'E', 'F', 'G', 'H', 'I', 'J', 'K', 'L', 'M', 'N'].map((c) => {
              const cnt = cupCounts[c] || 0
              return (
                <option key={c} value={c}>
                  {c} Cup{cnt > 0 ? ` (${cnt})` : ''}
                </option>
              )
            })}
          </Select>
          <Button
            type="button"
            size="sm"
            variant={favOnly ? 'primary' : 'ghost'}
            onClick={() => setFavOnly((v) => !v)}
          >
            <Star size={13} fill={favOnly ? 'currentColor' : 'none'} /> 仅看收藏
          </Button>
          {isAdmin && (
            <Button
              type="button"
              size="sm"
              variant="secondary"
              loading={busy}
              onClick={handleEnrichAll}
              title="从 AV-Wiki / Minnano-AV / Gfriends 批量补全女优身高、三围、罩杯与头像"
            >
              <Sparkles size={13} /> 补全档案
            </Button>
          )}
        </div>
        <div className="flex items-center gap-2.5">
          <span className="text-xs text-[var(--nv-text-tertiary)]">共 {items.length} 位女优</span>
          <div className="inline-flex items-center rounded-lg border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] p-0.5" role="group" aria-label="视图切换">
            <button
              type="button"
              onClick={() => handleSetViewMode('poster')}
              aria-pressed={viewMode === 'poster'}
              title="海报墙视图"
              className={`inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium transition-colors ${
                viewMode === 'poster'
                  ? 'bg-[var(--nv-bg-elevated)] text-[var(--nv-text-primary)] shadow-sm'
                  : 'text-[var(--nv-text-tertiary)] hover:text-[var(--nv-text-primary)]'
              }`}
            >
              <LayoutGrid size={13} /> 海报墙
            </button>
            <button
              type="button"
              onClick={() => handleSetViewMode('list')}
              aria-pressed={viewMode === 'list'}
              title="列表视图"
              className={`inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium transition-colors ${
                viewMode === 'list'
                  ? 'bg-[var(--nv-bg-elevated)] text-[var(--nv-text-primary)] shadow-sm'
                  : 'text-[var(--nv-text-tertiary)] hover:text-[var(--nv-text-primary)]'
              }`}
            >
              <List size={13} /> 列表
            </button>
          </div>
        </div>
      </Surface>

      {loading ? (
        viewMode === 'list' ? (
          <div className="space-y-2">
            {Array.from({ length: 8 }).map((_, i) => (
              <div key={i} className="skeleton h-20 rounded-xl" />
            ))}
          </div>
        ) : (
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6">
            {Array.from({ length: 12 }).map((_, i) => (
              <div key={i} className="skeleton aspect-[2/3] rounded-xl" />
            ))}
          </div>
        )
      ) : items.length === 0 ? (
        <EmptyState
          icon={<Users size={26} />}
          title={cupFilter ? `暂无 ${cupFilter} Cup 的女优记录` : '暂无女优数据'}
          description={
            cupFilter
              ? Object.keys(cupCounts).length === 0
                ? '当前库内女优尚未录入罩杯档案（本地 NFO 不含身材字段）。可点击下方按钮自动联网补全，或手工编辑女优资料。'
                : `当前库内有罩杯记录的分类：${Object.entries(cupCounts).map(([k, v]) => `${k} Cup (${v})`).join(' · ')}`
              : '完成番号扫描或导入 NFO 后将自动汇总女优墙。'
          }
          action={
            <div className="flex flex-wrap items-center justify-center gap-2">
              {cupFilter && (
                <Button type="button" size="sm" variant="secondary" onClick={() => setCupFilter('')}>
                  清除罩杯筛选
                </Button>
              )}
              {isAdmin && cupFilter && (
                <Button type="button" size="sm" variant="primary" loading={busy} onClick={handleEnrichAll}>
                  <Sparkles size={13} /> 一键联网补全女优档案
                </Button>
              )}
            </div>
          }
        />
      ) : viewMode === 'list' ? (
        <div className="space-y-2">
          {items.map((idol) => {
            const displayName = idol.chinese_name || idol.name
            const bwh = idol.bust && idol.waist && idol.hips ? `B${idol.bust} / W${idol.waist} / H${idol.hips}` : ''
            return (
              <article
                key={idol.person_id}
                className="group flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface)] px-3.5 py-2.5 transition-colors hover:border-[var(--nv-action-primary)]/65"
              >
                <div className="flex min-w-0 flex-1 items-center gap-3">
                  <button
                    type="button"
                    aria-label={displayName}
                    onClick={() => onSelectActor(idol.name)}
                    className="relative h-14 w-14 shrink-0 overflow-hidden rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)]"
                  >
                    <span aria-hidden="true" className="flex h-full w-full items-center justify-center text-[var(--nv-text-tertiary)]">
                      <User size={20} />
                    </span>
                    {idol.has_avatar && (
                      <JavIdolPortrait
                        personId={idol.person_id}
                        libraryId={libraryId}
                        revision={avatarRev}
                        alt={displayName}
                      />
                    )}
                  </button>

                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <button
                        type="button"
                        onClick={() => onSelectActor(idol.name)}
                        className="truncate text-sm font-semibold text-[var(--nv-text-primary)] hover:text-[var(--nv-action-primary)]"
                      >
                        {displayName}
                      </button>
                      {idol.chinese_name && idol.chinese_name !== idol.name && (
                        <span className="truncate text-xs text-[var(--nv-text-tertiary)]">{idol.name}</span>
                      )}
                      {idol.roman_name && (
                        <span className="hidden truncate text-xs text-[var(--nv-text-tertiary)] sm:inline">{idol.roman_name}</span>
                      )}
                      {idol.cup && <Tag tone="brand">{idol.cup}杯</Tag>}
                    </div>

                    <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-[var(--nv-text-tertiary)]">
                      <span className="font-medium text-[var(--nv-text-secondary)]">{idol.work_count} 部作品</span>
                      {idol.height_cm > 0 && <span>身高 {idol.height_cm}cm</span>}
                      {bwh && <span>三围 {bwh}</span>}
                      {idol.birth_date && <span>生日 {idol.birth_date}</span>}
                      {(idol.aliases || []).length > 0 && (
                        <span className="truncate">别名：{idol.aliases.join(' / ')}</span>
                      )}
                    </div>
                  </div>
                </div>

                <div className="flex shrink-0 flex-wrap items-center gap-1.5">
                  <Button type="button" size="sm" variant="secondary" onClick={() => onSelectActor(idol.name)}>
                    <Film size={12} /> 作品 ({idol.work_count})
                  </Button>
                  <Link
                    to={`/person/${idol.person_id}?jav_library=${encodeURIComponent(libraryId)}`}
                    className="inline-flex h-8 items-center gap-1 rounded-lg border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] px-2.5 text-xs text-[var(--nv-text-secondary)] transition-colors hover:border-[var(--nv-border-hover)] hover:text-[var(--nv-text-primary)]"
                  >
                    <User size={12} /> 主页
                  </Link>
                  <button
                    type="button"
                    onClick={() => handleToggleFav(idol)}
                    title={idol.is_favorite ? '取消收藏' : '收藏女优'}
                    className={`flex h-8 w-8 items-center justify-center rounded-lg border transition-colors ${
                      idol.is_favorite
                        ? 'border-amber-500 bg-amber-500 text-white'
                        : 'border-[var(--nv-border-subtle)] text-[var(--nv-text-tertiary)] hover:border-amber-500/60 hover:text-amber-500'
                    }`}
                  >
                    <Star size={13} fill={idol.is_favorite ? 'currentColor' : 'none'} />
                  </button>
                  {isAdmin && (
                    <div className="flex items-center gap-0.5 border-l border-[var(--nv-border-subtle)] pl-1.5 text-[var(--nv-text-secondary)]">
                      {idol.cover_work_id && (
                        <button
                          type="button"
                          title="拖动裁切女优人像"
                          onClick={() => setCropIdol(idol)}
                          className="flex h-8 w-8 items-center justify-center rounded-lg hover:bg-[var(--nv-action-primary)] hover:text-white"
                        >
                          <Crop size={13} />
                        </button>
                      )}
                      <button
                        type="button"
                        title="从 Gfriends 补全头像"
                        disabled={busy}
                        onClick={() => handleEnrichAvatar(idol)}
                        className="flex h-8 w-8 items-center justify-center rounded-lg hover:bg-emerald-600 hover:text-white"
                      >
                        <Sparkles size={13} />
                      </button>
                      <button
                        type="button"
                        title="编辑资料 / 三围 / 别名"
                        onClick={() => openEdit(idol)}
                        className="flex h-8 w-8 items-center justify-center rounded-lg hover:bg-[var(--nv-action-primary)] hover:text-white"
                      >
                        <Edit3 size={13} />
                      </button>
                      <button
                        type="button"
                        title="合并重复女优"
                        onClick={() => {
                          setMergeSource(idol)
                          setMergeTargetId('')
                        }}
                        className="flex h-8 w-8 items-center justify-center rounded-lg hover:bg-amber-600 hover:text-white"
                      >
                        <GitMerge size={13} />
                      </button>
                    </div>
                  )}
                </div>
              </article>
            )
          })}
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6">
          {items.map((idol) => {
            const displayName = idol.chinese_name || idol.name
            const bwh = idol.bust && idol.waist && idol.hips ? `B${idol.bust}/W${idol.waist}/H${idol.hips}` : ''
            return (
              <article
                key={idol.person_id}
                className="group flex flex-col overflow-hidden rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface)] transition-all hover:border-[var(--nv-action-primary)]/70"
              >
                <div className="relative aspect-[2/3] overflow-hidden bg-[var(--nv-bg-control)]">
                  <button
                    type="button"
                    aria-label={displayName}
                    onClick={() => onSelectActor(idol.name)}
                    className="block h-full w-full text-left"
                  >
                    <span aria-hidden="true" className="flex h-full w-full flex-col items-center justify-center gap-1 text-[var(--nv-text-tertiary)]">
                      <User size={28} />
                      <span className="text-xs">{displayName}</span>
                    </span>
                    {idol.has_avatar && (
                      <JavIdolPortrait
                        personId={idol.person_id}
                        libraryId={libraryId}
                        revision={avatarRev}
                        alt={displayName}
                      />
                    )}
                  </button>
                </div>

                <div className="space-y-1 px-2.5 py-1.5">
                  <div className="flex items-center gap-1">
                    <button
                      type="button"
                      aria-label={displayName}
                      onClick={() => onSelectActor(idol.name)}
                      className="block min-w-0 flex-1 truncate text-left text-xs font-semibold text-[var(--nv-text-primary)] hover:text-[var(--nv-action-primary)]"
                    >
                      {displayName}
                    </button>
                    <button
                      type="button"
                      onClick={() => handleToggleFav(idol)}
                      title={idol.is_favorite ? '取消收藏' : '收藏女优'}
                      className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-full backdrop-blur-sm ${
                        idol.is_favorite ? 'bg-amber-500 text-white' : 'text-[var(--nv-text-tertiary)] hover:bg-[var(--nv-fill-hover)] hover:text-amber-500'
                      }`}
                    >
                      <Star size={13} fill={idol.is_favorite ? 'currentColor' : 'none'} />
                    </button>

                  </div>
                  {idol.chinese_name && idol.chinese_name !== idol.name && (
                    <div className="truncate text-[10px] text-[var(--nv-text-tertiary)]">{idol.name}</div>
                  )}
                  <div className="flex flex-wrap items-center gap-1 text-[10px] text-[var(--nv-text-tertiary)]">
                    <span>{idol.work_count} 部</span>
                    {idol.height_cm > 0 && <span>{idol.height_cm}cm</span>}
                    {idol.cup && <Tag tone="brand">{idol.cup}杯</Tag>}
                    {bwh && <span>{bwh}</span>}
                    {idol.birth_date && <span>{idol.birth_date}</span>}
                  </div>
                  {isAdmin && (
                    <div className="flex flex-wrap items-center justify-between border-t border-[var(--nv-border-subtle)] pt-1 text-[var(--nv-text-secondary)]">
                      {idol.cover_work_id && (
                        <button
                          type="button"
                          title="拖动裁切女优人像"
                          onClick={() => setCropIdol(idol)}
                          className="flex h-8 w-8 items-center justify-center rounded-lg hover:text-white hover:bg-[var(--nv-action-primary)]"
                        >
                          <Crop size={12} />
                        </button>
                      )}
                      <button
                        type="button"
                        title="从 Gfriends 补全头像"
                        disabled={busy}
                        onClick={() => handleEnrichAvatar(idol)}
                        className="flex h-8 w-8 items-center justify-center rounded-lg hover:text-white hover:bg-emerald-600"
                      >
                        <Sparkles size={12} />
                      </button>
                      <button
                        type="button"
                        title="编辑资料 / 三围 / 别名"
                        onClick={() => openEdit(idol)}
                        className="flex h-8 w-8 items-center justify-center rounded-lg hover:text-white hover:bg-[var(--nv-action-primary)]"
                      >
                        <Edit3 size={12} />
                      </button>
                      <button
                        type="button"
                        title="合并重复女优"
                        onClick={() => {
                          setMergeSource(idol)
                          setMergeTargetId('')
                        }}
                        className="flex h-8 w-8 items-center justify-center rounded-lg hover:text-white hover:bg-amber-600"
                      >
                        <GitMerge size={12} />
                      </button>
                    </div>
                  )}
                </div>
              </article>
            )
          })}
        </div>
      )}

      {/* 女优档案编辑弹窗 */}
      <Modal open={Boolean(editIdol)} onClose={() => setEditIdol(null)} size="md" ariaLabel="编辑女优档案">
        <ModalHeader title={`编辑女优资料 · ${editIdol?.name || ''}`} onClose={() => setEditIdol(null)} />
        <ModalBody className="grid grid-cols-2 gap-3 text-xs">
          {editIdol?.name && (
            <div className="col-span-2 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] px-2.5 py-2 text-[11px]">
              <span className="text-[var(--nv-text-tertiary)]">浏览器助手快捷回填（打开后点右下角一键回填）：</span>
              <div className="flex flex-wrap items-center gap-1.5">
                <a
                  href={`https://www.minnano-av.com/search_result.php?search_scope=actress&search_word=${encodeURIComponent(editIdol.name)}&search=Go`}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-0.5 rounded bg-[var(--nv-bg-surface)] px-2 py-0.5 font-medium text-[var(--nv-action-primary)] hover:underline"
                >
                  Minnano-AV <ExternalLink size={10} />
                </a>
                <a
                  href={`https://av-wiki.net/?s=${encodeURIComponent(editIdol.name)}`}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-0.5 rounded bg-[var(--nv-bg-surface)] px-2 py-0.5 font-medium text-[var(--nv-action-primary)] hover:underline"
                >
                  AV-Wiki <ExternalLink size={10} />
                </a>
                <a
                  href={`https://javdb.com/search?q=${encodeURIComponent(editIdol.name)}&f=actor`}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-0.5 rounded bg-[var(--nv-bg-surface)] px-2 py-0.5 font-medium text-[var(--nv-action-primary)] hover:underline"
                >
                  JavDB <ExternalLink size={10} />
                </a>
                <a
                  href={`https://zh.wikipedia.org/wiki/${encodeURIComponent(editIdol.chinese_name || editIdol.name)}`}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-0.5 rounded bg-[var(--nv-bg-surface)] px-2 py-0.5 font-medium text-[var(--nv-action-primary)] hover:underline"
                >
                  中文维基 <ExternalLink size={10} />
                </a>
              </div>
            </div>
          )}
          <label className="space-y-1">
            <span>中文名</span>
            <Input value={form.chinese_name} onChange={(e) => setForm({ ...form, chinese_name: e.target.value })} />
          </label>
          <label className="space-y-1">
            <span>罗马音 / 英文名</span>
            <Input value={form.roman_name} onChange={(e) => setForm({ ...form, roman_name: e.target.value })} />
          </label>
          <label className="col-span-2 space-y-1">
            <span>别名（逗号分隔，检索自动命中）</span>
            <Input value={form.aliases} onChange={(e) => setForm({ ...form, aliases: e.target.value })} />
          </label>
          <label className="space-y-1">
            <span>出生日期 (YYYY-MM-DD)</span>
            <Input value={form.birth_date} onChange={(e) => setForm({ ...form, birth_date: e.target.value })} placeholder="1999-05-10" />
          </label>
          <label className="space-y-1">
            <span>身高 (cm)</span>
            <Input value={form.height_cm} onChange={(e) => setForm({ ...form, height_cm: e.target.value })} placeholder="168" />
          </label>
          <label className="space-y-1">
            <span>罩杯</span>
            <Input value={form.cup} onChange={(e) => setForm({ ...form, cup: e.target.value })} placeholder="E" />
          </label>
          <div className="grid grid-cols-3 gap-1.5">
            <label className="space-y-1">
              <span>胸围</span>
              <Input value={form.bust} onChange={(e) => setForm({ ...form, bust: e.target.value })} placeholder="88" />
            </label>
            <label className="space-y-1">
              <span>腰围</span>
              <Input value={form.waist} onChange={(e) => setForm({ ...form, waist: e.target.value })} placeholder="58" />
            </label>
            <label className="space-y-1">
              <span>臀围</span>
              <Input value={form.hips} onChange={(e) => setForm({ ...form, hips: e.target.value })} placeholder="88" />
            </label>
          </div>
        </ModalBody>
        <ModalFooter>
          <Button type="button" variant="ghost" size="sm" onClick={() => setEditIdol(null)}>取消</Button>
          <Button type="button" variant="primary" size="sm" loading={busy} onClick={handleSaveIdol}>保存</Button>
        </ModalFooter>
      </Modal>

      {/* 女优封面裁切弹窗 */}
      {cropIdol && cropIdol.cover_work_id && (
        <JavCoverCropModal
          open={Boolean(cropIdol)}
          title={`调整女优头像裁切 · ${cropIdol.chinese_name || cropIdol.name}`}
          imageUrl={javCatalogApi.workAssetUrl(cropIdol.cover_work_id, 'cover')}
          initialPosition={cropIdol.cover_crop_left}
          onClose={() => setCropIdol(null)}
          onSave={async (pos) => {
            await javAdminApi.updateIdol(cropIdol.person_id, {
              cover_work_id: cropIdol.cover_work_id,
              cover_crop_left: pos,
            })
            toast.success('已更新女优封面裁切位置')
            setAvatarRev((n) => n + 1)
            await load()
          }}
        />
      )}

      {/* 合并重复女优弹窗 */}
      <Modal open={Boolean(mergeSource)} onClose={() => setMergeSource(null)} size="md" ariaLabel="合并重复女优">
        <ModalHeader
          title={`合并重复女优 · ${mergeSource?.name || ''}`}
          description="将当前女优的全部作品迁移至目标女优名下，原名自动保留为别名。"
          onClose={() => setMergeSource(null)}
        />
        <ModalBody className="space-y-2 text-xs">
          <span>选择保留的目标女优：</span>
          <Select value={mergeTargetId} onChange={(e) => setMergeTargetId(e.target.value)}>
            <option value="">请选择目标女优</option>
            {items
              .filter((x) => x.person_id !== mergeSource?.person_id)
              .map((x) => (
                <option key={x.person_id} value={x.person_id}>
                  {x.chinese_name || x.name} ({x.work_count} 部)
                </option>
              ))}
          </Select>
        </ModalBody>
        <ModalFooter>
          <Button type="button" variant="ghost" size="sm" onClick={() => setMergeSource(null)}>取消</Button>
          <Button type="button" variant="primary" size="sm" loading={busy} disabled={!mergeTargetId} onClick={handleMerge}>
            确认合并
          </Button>
        </ModalFooter>
      </Modal>
    </div>
  )
}

// ==================== 2. 片商墙 (JavStudioView) ====================

interface JavStudioViewProps {
  libraryId: string
  onSelectStudio: (maker: string) => void
  onSelectPrefix: (prefix: string) => void
  onSelectSeries: (series: string) => void
}

export function JavStudioView({
  libraryId,
  onSelectStudio,
  onSelectPrefix,
  onSelectSeries,
}: JavStudioViewProps) {
  const user = useAuthStore((s) => s.user)
  const isAdmin = user?.role === 'admin' && !user.child_mode
  const toast = useToast()

  const [items, setItems] = useState<JavStudioSummary[]>([])
  const [loading, setLoading] = useState(true)
  const [q, setQ] = useState('')
  const [favOnly, setFavOnly] = useState(false)
  const [mergeSource, setMergeSource] = useState<string>('')
  const [mergeTarget, setMergeTarget] = useState<string>('')
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await javCatalogApi.listStudios({
        library_id: libraryId,
        q: q.trim() || undefined,
        favorite_only: favOnly || undefined,
      })
      setItems(res.data.data || [])
    } catch {
      setItems([])
    } finally {
      setLoading(false)
    }
  }, [libraryId, q, favOnly])

  useEffect(() => {
    load()
  }, [load])

  const handleToggleFav = async (st: JavStudioSummary) => {
    try {
      await javCatalogApi.setEntityPreference({
        entity_type: 'studio',
        entity_key: st.name,
        is_favorite: !st.is_favorite,
      })
      setItems((prev) => prev.map((x) => (x.name === st.name ? { ...x, is_favorite: !x.is_favorite } : x)))
    } catch {
      toast.error('操作失败')
    }
  }

  const handleMerge = async () => {
    if (!mergeSource || !mergeTarget) return
    setBusy(true)
    try {
      const res = await javAdminApi.mergeStudios(mergeSource, mergeTarget)
      toast.success(`已合并片商（更新 ${res.data.data.affected} 部作品）`)
      setMergeSource('')
      setMergeTarget('')
      await load()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '合并失败')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-4">
      <Surface variant="raised" className="flex flex-wrap items-center justify-between gap-2 p-3">
        <div className="flex flex-wrap items-center gap-2">
          <SearchField
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="搜片商名称..."
            wrapperClassName="!min-w-0 !w-56"
          />
          <Button type="button" size="sm" variant={favOnly ? 'primary' : 'ghost'} onClick={() => setFavOnly((v) => !v)}>
            <Star size={13} fill={favOnly ? 'currentColor' : 'none'} /> 仅看收藏
          </Button>
        </div>
        <span className="text-xs text-[var(--nv-text-tertiary)]">共 {items.length} 家片商</span>
      </Surface>

      {loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {Array.from({ length: 6 }).map((_, i) => (
            <div key={i} className="skeleton h-48 rounded-xl" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <EmptyState icon={<Building2 size={26} />} title="暂无片商数据" description="完成番号刮削或本地 NFO 导入后自动聚合片商卡片。" />
      ) : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {items.map((st) => (
            <article
              key={st.name}
              className="group flex flex-col overflow-hidden rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface)] transition-all hover:border-[var(--nv-action-primary)]/70"
            >
              <div className="relative aspect-[16/9] overflow-hidden bg-[var(--nv-bg-control)]">
                <button type="button" onClick={() => onSelectStudio(st.name)} className="block h-full w-full">
                  {st.sample_work_id ? (
                    <img
                      src={javCatalogApi.workAssetUrl(st.sample_work_id, 'cover')}
                      alt={st.display_name}
                      loading="lazy"
                      className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-105"
                    />
                  ) : (
                    <div className="flex h-full w-full items-center justify-center text-[var(--nv-text-tertiary)]">
                      <Film size={28} />
                    </div>
                  )}
                </button>
                <div className="pointer-events-none absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/85 via-black/45 to-transparent p-3">
                  <div className="flex items-end justify-between gap-2">
                    <span className="truncate text-sm font-bold text-white">{st.display_name}</span>
                    <span className="shrink-0 rounded bg-white/20 px-2 py-0.5 font-mono text-xs font-semibold text-white">
                      {st.work_count} 部
                    </span>
                  </div>
                </div>
                <div className="absolute right-2 top-2 flex gap-1">
                  <button
                    type="button"
                    onClick={() => handleToggleFav(st)}
                    className={`flex h-7 w-7 items-center justify-center rounded-full ${
                      st.is_favorite ? 'bg-amber-500 text-white' : 'bg-black/60 text-white/80 hover:bg-amber-500'
                    }`}
                  >
                    <Star size={13} fill={st.is_favorite ? 'currentColor' : 'none'} />
                  </button>
                  {isAdmin && items.length > 1 && (
                    <button
                      type="button"
                      title="合并重复片商（例如统一大小写/英文写法）"
                      onClick={() => {
                        setMergeSource(st.name)
                        setMergeTarget('')
                      }}
                      className="flex h-7 w-7 items-center justify-center rounded-full bg-black/60 text-white/90 hover:bg-[var(--nv-action-primary)]"
                    >
                      <GitMerge size={12} />
                    </button>
                  )}
                </div>
              </div>

              <div className="space-y-2 p-3">
                {st.prefixes.length > 0 && (
                  <div className="flex flex-wrap gap-1">
                    {st.prefixes.map((p) => (
                      <button
                        key={p.prefix}
                        type="button"
                        onClick={() => onSelectPrefix(p.prefix)}
                        className="rounded border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] px-1.5 py-0.5 font-mono text-[11px] font-semibold text-[var(--nv-text-primary)] hover:border-[var(--nv-action-primary)]"
                      >
                        {p.prefix} <span className="text-[var(--nv-text-tertiary)]">({p.work_count})</span>
                      </button>
                    ))}
                  </div>
                )}
                {st.series.length > 0 && (
                  <div className="flex flex-wrap gap-1">
                    {st.series.slice(0, 4).map((sn) => (
                      <button
                        key={sn}
                        type="button"
                        onClick={() => onSelectSeries(sn)}
                        className="truncate rounded bg-violet-500/10 px-1.5 py-0.5 text-[10px] text-violet-700 hover:bg-violet-500/20 dark:text-violet-300"
                      >
                        {sn}
                      </button>
                    ))}
                  </div>
                )}
              </div>
            </article>
          ))}
        </div>
      )}

      <Modal open={Boolean(mergeSource)} onClose={() => setMergeSource('')} size="md" ariaLabel="合并片商">
        <ModalHeader
          title={`合并片商 · ${mergeSource}`}
          description="将此片商下的全部作品归并至目标片商（如 S1 Number One Style → S1 NO.1 STYLE）。"
          onClose={() => setMergeSource('')}
        />
        <ModalBody className="space-y-2 text-xs">
          <span>目标片商：</span>
          <Select value={mergeTarget} onChange={(e) => setMergeTarget(e.target.value)}>
            <option value="">请选择保留的目标片商</option>
            {items
              .filter((x) => x.name !== mergeSource)
              .map((x) => (
                <option key={x.name} value={x.name}>
                  {x.display_name} ({x.work_count} 部)
                </option>
              ))}
          </Select>
        </ModalBody>
        <ModalFooter>
          <Button type="button" variant="ghost" size="sm" onClick={() => setMergeSource('')}>取消</Button>
          <Button type="button" variant="primary" size="sm" loading={busy} disabled={!mergeTarget} onClick={handleMerge}>
            确认合并
          </Button>
        </ModalFooter>
      </Modal>
    </div>
  )
}

// ==================== 3. 系列墙 (JavSeriesView) ====================

interface JavSeriesViewProps {
  libraryId: string
  onSelectSeries: (series: string) => void
  onSelectStudio: (maker: string) => void
}

export function JavSeriesView({ libraryId, onSelectSeries, onSelectStudio }: JavSeriesViewProps) {
  const user = useAuthStore((s) => s.user)
  const isAdmin = user?.role === 'admin' && !user.child_mode
  const toast = useToast()

  const [items, setItems] = useState<JavSeriesSummary[]>([])
  const [loading, setLoading] = useState(true)
  const [q, setQ] = useState('')
  const [favOnly, setFavOnly] = useState(false)
  const [editSeries, setEditSeries] = useState<JavSeriesSummary | null>(null)
  const [zhName, setZhName] = useState('')
  const [busy, setBusy] = useState(false)
  const translatePrefs = useJavTranslatePrefsStore((state) => state.prefs)
  const loadTranslatePrefs = useJavTranslatePrefsStore((state) => state.load)
  const autoTranslatedSeriesRef = useRef<Set<string>>(new Set())

  useEffect(() => {
    void loadTranslatePrefs()
  }, [loadTranslatePrefs])

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await javCatalogApi.listSeries({
        library_id: libraryId,
        q: q.trim() || undefined,
        favorite_only: favOnly || undefined,
      })
      setItems(res.data.data || [])
    } catch {
      setItems([])
    } finally {
      setLoading(false)
    }
  }, [libraryId, q, favOnly])

  useEffect(() => {
    load()
  }, [load])

  useEffect(() => {
    if (!isAdmin || loading) return
    if (!translatePrefs.series_enabled || !translatePrefs.series_auto) return
    const missingNames = items
      .filter((sr) => !sr.chinese_name?.trim() && sr.name?.trim() && !autoTranslatedSeriesRef.current.has(sr.name))
      .slice(0, 24)
      .map((sr) => sr.name)
    if (missingNames.length === 0) return
    missingNames.forEach((name) => autoTranslatedSeriesRef.current.add(name))
    let cancelled = false
    void javAdminApi
      .translateSeriesNow(missingNames)
      .then((res) => {
        const translated = res.data?.data?.translated
        if (cancelled || !translated || Object.keys(translated).length === 0) return
        setItems((prev) =>
          prev.map((sr) => (translated[sr.name] ? { ...sr, chinese_name: translated[sr.name] } : sr)),
        )
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [isAdmin, loading, items, translatePrefs.series_enabled, translatePrefs.series_auto])

  const handleToggleFav = async (sr: JavSeriesSummary) => {
    try {
      await javCatalogApi.setEntityPreference({
        entity_type: 'series',
        entity_key: sr.name,
        is_favorite: !sr.is_favorite,
      })
      setItems((prev) => prev.map((x) => (x.name === sr.name ? { ...x, is_favorite: !x.is_favorite } : x)))
    } catch {
      toast.error('操作失败')
    }
  }

  const handleSaveTranslation = async () => {
    if (!editSeries) return
    setBusy(true)
    try {
      await javAdminApi.updateSeriesTranslation(editSeries.name, zhName)
      toast.success('系列中文译名已保存')
      setEditSeries(null)
      await load()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '保存失败')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-4">
      <Surface variant="raised" className="flex flex-wrap items-center justify-between gap-2 p-3">
        <div className="flex flex-wrap items-center gap-2">
          <SearchField
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="搜系列原名 / 中文译名..."
            wrapperClassName="!min-w-0 !w-56"
          />
          <Button type="button" size="sm" variant={favOnly ? 'primary' : 'ghost'} onClick={() => setFavOnly((v) => !v)}>
            <Star size={13} fill={favOnly ? 'currentColor' : 'none'} /> 仅看收藏
          </Button>
        </div>
        <span className="text-xs text-[var(--nv-text-tertiary)]">共 {items.length} 个系列</span>
      </Surface>

      {loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {Array.from({ length: 6 }).map((_, i) => (
            <div key={i} className="skeleton h-44 rounded-xl" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <EmptyState icon={<Layers size={26} />} title="暂无系列数据" description="当作品包含系列元数据时将自动聚合在此处。" />
      ) : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {items.map((sr) => (
            <article
              key={sr.name}
              className="group flex flex-col overflow-hidden rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface)] transition-all hover:border-[var(--nv-action-primary)]/70"
            >
              <div className="relative aspect-[16/9] overflow-hidden bg-[var(--nv-bg-control)]">
                <button type="button" onClick={() => onSelectSeries(sr.name)} className="block h-full w-full">
                  {sr.sample_work_id ? (
                    <img
                      src={javCatalogApi.workAssetUrl(sr.sample_work_id, 'cover')}
                      alt={sr.chinese_name || sr.name}
                      loading="lazy"
                      className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-105"
                    />
                  ) : (
                    <div className="flex h-full w-full items-center justify-center text-[var(--nv-text-tertiary)]">
                      <Layers size={28} />
                    </div>
                  )}
                </button>
                <div className="absolute right-2 top-2 flex gap-1">
                  <button
                    type="button"
                    onClick={() => handleToggleFav(sr)}
                    className={`flex h-7 w-7 items-center justify-center rounded-full ${
                      sr.is_favorite ? 'bg-amber-500 text-white' : 'bg-black/60 text-white/80 hover:bg-amber-500'
                    }`}
                  >
                    <Star size={13} fill={sr.is_favorite ? 'currentColor' : 'none'} />
                  </button>
                  {isAdmin && (
                    <button
                      type="button"
                      title="编辑中文译名"
                      onClick={() => {
                        setEditSeries(sr)
                        setZhName(sr.chinese_name || '')
                      }}
                      className="flex h-7 w-7 items-center justify-center rounded-full bg-black/60 text-white hover:bg-[var(--nv-action-primary)]"
                    >
                      <Edit3 size={12} />
                    </button>
                  )}
                </div>
                <span className="pointer-events-none absolute bottom-2 right-2 rounded bg-black/75 px-2 py-0.5 font-mono text-xs font-semibold text-white">
                  {sr.work_count} 部
                </span>
              </div>
              <div className="space-y-1 p-3">
                <button
                  type="button"
                  onClick={() => onSelectSeries(sr.name)}
                  className="block w-full truncate text-left text-xs font-semibold text-[var(--nv-text-primary)] hover:text-[var(--nv-action-primary)]"
                >
                  {(translatePrefs.series_enabled && sr.chinese_name) || sr.name}
                </button>
                {translatePrefs.series_enabled && sr.chinese_name && sr.chinese_name !== sr.name && (
                  <div className="truncate text-[10px] text-[var(--nv-text-tertiary)]">{sr.name}</div>
                )}
                {sr.studio_name && (
                  <button
                    type="button"
                    onClick={() => onSelectStudio(sr.studio_name)}
                    className="text-[11px] text-indigo-600 hover:underline dark:text-indigo-400"
                  >
                    {sr.studio_name}
                  </button>
                )}
              </div>
            </article>
          ))}
        </div>
      )}

      <Modal open={Boolean(editSeries)} onClose={() => setEditSeries(null)} size="sm" ariaLabel="编辑系列译名">
        <ModalHeader title="编辑系列中文译名" description={editSeries?.name} onClose={() => setEditSeries(null)} />
        <ModalBody>
          <Input value={zhName} onChange={(e) => setZhName(e.target.value)} placeholder="输入中文系列名称（留空则显示原名）" />
        </ModalBody>
        <ModalFooter>
          <Button type="button" variant="ghost" size="sm" onClick={() => setEditSeries(null)}>取消</Button>
          <Button type="button" variant="primary" size="sm" loading={busy} onClick={handleSaveTranslation}>保存</Button>
        </ModalFooter>
      </Modal>
    </div>
  )
}
