import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import {
  javAdminApi,
  javCatalogApi,
  type JavFacetsResponse,
  type JavTagFacetItem,
  type JavWorkListItem,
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
} from '@/components/design-system'
import Pagination from '@/components/Pagination'
import JavCard, { JavListRow } from './JavCard'
import JavCoverCropModal from './JavCoverCropModal'
import JavPrefixModal from './JavPrefixModal'
import JavTagFilterModal from './JavTagFilterModal'
import { JavIdolView, JavSeriesView, JavStudioView } from './JavEntityViews'
import {
  Film,
  Hash,
  Heart,
  LayoutGrid,
  List,
  Pin,
  Plus,
  RectangleHorizontal,
  RectangleVertical,
  Shuffle,
  SlidersHorizontal,
  Tag as TagIcon,
  X,
} from 'lucide-react'

interface JavLibraryViewProps {
  libraryId: string
  activeTab: JavMainTab
}

type JavMainTab = 'works' | 'idols' | 'studios' | 'series'
type CoverDisplayMode = 'landscape' | 'portrait'
type WorkLayoutView = 'wall' | 'list'
type GridDensity = 'compact' | 'normal' | 'large'

export default function JavLibraryView({
  libraryId,
  activeTab,
}: JavLibraryViewProps) {
  const user = useAuthStore((s) => s.user)
  const isAdmin = user?.role === 'admin' && !user.child_mode
  const toast = useToast()
  const [searchParams, setSearchParams] = useSearchParams()

  const q = searchParams.get('q') || ''
  const prefix = searchParams.get('prefix') || ''
  const actor = searchParams.get('actor') || ''
  const maker = searchParams.get('maker') || ''
  const series = searchParams.get('series') || ''
  const tagsParam = searchParams.get('tags') || ''
  const userTagsParam = searchParams.get('user_tags') || ''
  const year = searchParams.get('year') || ''
  const censor = (searchParams.get('censor') as 'censored' | 'uncensored' | '') || ''
  const actorCount = (searchParams.get('actor_count') as '1' | '2' | '3plus' | '') || ''
  const quality = searchParams.get('quality') || ''
  const hasChnSub = searchParams.get('has_chn_sub') === '1'
  const unwatched = searchParams.get('unwatched') === '1'
  const missingCover = searchParams.get('missing_cover') === '1'
  const needsReview = searchParams.get('needs_review') === '1'
  const favoriteOnly = searchParams.get('favorite_only') === '1'
  const sort = searchParams.get('sort') || 'release_desc'
  const page = Math.max(1, Number(searchParams.get('page') || '1') || 1)
  const size = Math.min(60, Math.max(12, Number(searchParams.get('size') || '24') || 24))

  const selectedScrapedTags = useMemo(
    () => tagsParam.split(',').map((s) => s.trim()).filter(Boolean),
    [tagsParam],
  )
  const selectedUserTags = useMemo(
    () => userTagsParam.split(',').map((s) => s.trim()).filter(Boolean),
    [userTagsParam],
  )

  const [layoutView, setLayoutView] = useState<WorkLayoutView>(() => {
    try {
      return localStorage.getItem('nowen_jav_work_layout') === 'list' ? 'list' : 'wall'
    } catch {
      return 'wall'
    }
  })
  const [displayMode, setDisplayMode] = useState<CoverDisplayMode>(() => {
    try {
      const saved = localStorage.getItem('nowen_jav_display_mode')
      return saved === 'portrait' ? 'portrait' : 'landscape'
    } catch {
      return 'landscape'
    }
  })
  const [density, setDensity] = useState<GridDensity>(() => {
    try {
      const saved = localStorage.getItem('nowen_jav_grid_density') as GridDensity | null
      return saved === 'compact' || saved === 'large' ? saved : 'normal'
    } catch {
      return 'normal'
    }
  })
  const [pinnedKeys, setPinnedKeys] = useState<string[]>(() => {
    try {
      const raw = localStorage.getItem(`nowen_jav_pins_${libraryId}`)
      return raw ? JSON.parse(raw) : []
    } catch {
      return []
    }
  })

  const [searchDraft, setSearchDraft] = useState(q)
  const [works, setWorks] = useState<JavWorkListItem[]>([])
  const [total, setTotal] = useState(0)
  const [facets, setFacets] = useState<JavFacetsResponse | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [assetRev, setAssetRev] = useState(0)
  const [randomSeed, setRandomSeed] = useState(0)

  const [showMobileDrawer, setShowMobileDrawer] = useState(false)
  const [showPrefixModal, setShowPrefixModal] = useState(false)
  const [showTagModal, setShowTagModal] = useState(false)

  // 卡片操作弹窗状态
  const [cropWork, setCropWork] = useState<JavWorkListItem | null>(null)
  const [editWork, setEditWork] = useState<JavWorkListItem | null>(null)
  const [editForm, setEditForm] = useState({
    title: '',
    translated_title: '',
    maker: '',
    series_name: '',
    release_date: '',
    duration: '',
    genres: '',
    is_uncensored: false,
  })
  const [editSaving, setEditSaving] = useState(false)

  const [userTagWork, setUserTagWork] = useState<JavWorkListItem | null>(null)
  const [allCustomTags, setAllCustomTags] = useState<JavTagFacetItem[]>([])
  const [selectedWorkTagIds, setSelectedWorkTagIds] = useState<string[]>([])
  const [newTagInput, setNewTagInput] = useState('')
  const [tagSaving, setTagSaving] = useState(false)

  useEffect(() => {
    setSearchDraft(q)
  }, [q])

  useEffect(() => {
    try {
      localStorage.setItem('nowen_jav_display_mode', displayMode)
      localStorage.setItem('nowen_jav_grid_density', density)
      localStorage.setItem('nowen_jav_work_layout', layoutView)
    } catch {
      // ignore
    }
  }, [displayMode, density, layoutView])

  const updateFilter = useCallback(
    (patch: Record<string, string | null | undefined>, resetPage = true) => {
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev)
          Object.entries(patch).forEach(([k, v]) => {
            if (!v) next.delete(k)
            else next.set(k, v)
          })
          if (resetPage) next.delete('page')
          return next
        },
        { replace: true },
      )
    },
    [setSearchParams],
  )

  const jumpToWorksWith = (patch: Record<string, string | null>) => {
    updateFilter({ jav_tab: null, ...patch }, true)
  }

  const togglePin = (key: string) => {
    setPinnedKeys((prev) => {
      const next = prev.includes(key) ? prev.filter((k) => k !== key) : [...prev, key]
      try {
        localStorage.setItem(`nowen_jav_pins_${libraryId}`, JSON.stringify(next))
      } catch {
        // ignore
      }
      return next
    })
  }

  const clearFilters = () => {
    const patch: Record<string, string | null> = {
      q: null,
      prefix: null,
      actor: null,
      maker: null,
      series: null,
      tags: null,
      user_tags: null,
      year: null,
      censor: null,
      actor_count: null,
      quality: null,
      has_chn_sub: null,
      unwatched: null,
      missing_cover: null,
      needs_review: null,
      favorite_only: null,
    }
    // 保留被 Pin 固定的筛选条件
    pinnedKeys.forEach((pk) => {
      delete patch[pk]
    })
    updateFilter(patch, true)
  }

  const loadWorks = useCallback(async () => {
    if (activeTab !== 'works') return
    setLoading(true)
    setError('')
    try {
      const res = await javCatalogApi.listWorks({
        library_id: libraryId,
        q: q || undefined,
        prefix: prefix || undefined,
        actor: actor || undefined,
        maker: maker || undefined,
        series: series || undefined,
        tags: tagsParam || undefined,
        user_tags: userTagsParam || undefined,
        year: year || undefined,
        censor: censor || undefined,
        actor_count: actorCount || undefined,
        quality: quality || undefined,
        has_chn_sub: hasChnSub || undefined,
        unwatched: unwatched || undefined,
        missing_cover: missingCover || undefined,
        needs_review: needsReview || undefined,
        favorite_only: favoriteOnly || undefined,
        sort,
        page,
        size,
      })
      setWorks(res.data.data || [])
      setTotal(res.data.total || 0)
    } catch (err: any) {
      setError(err?.response?.data?.error || '加载番号作品库失败')
    } finally {
      setLoading(false)
    }
  }, [
    activeTab,
    libraryId,
    q,
    prefix,
    actor,
    maker,
    series,
    tagsParam,
    userTagsParam,
    year,
    censor,
    actorCount,
    quality,
    hasChnSub,
    unwatched,
    missingCover,
    needsReview,
    favoriteOnly,
    sort,
    page,
    size,
    randomSeed,
  ])

  const loadFacets = useCallback(async () => {
    try {
      const res = await javCatalogApi.getFacets(libraryId)
      setFacets(res.data.data)
    } catch {
      // ignore
    }
  }, [libraryId])

  const translatePrefs = useJavTranslatePrefsStore((state) => state.prefs)
  const translateRevision = useJavTranslatePrefsStore((state) => state.revision)
  const loadTranslatePrefs = useJavTranslatePrefsStore((state) => state.load)
  const autoTranslatedWorkIdsRef = useRef<Set<string>>(new Set())

  useEffect(() => {
    void loadTranslatePrefs()
  }, [loadTranslatePrefs])

  useEffect(() => {
    loadWorks()
  }, [loadWorks, translateRevision])

  useEffect(() => {
    loadFacets()
  }, [loadFacets])

  useEffect(() => {
    if (!isAdmin || loading || activeTab !== 'works') return
    if (!translatePrefs.title_enabled || !translatePrefs.title_auto) return
    const missingIds = works
      .filter((w) => !w.translated_title?.trim() && (w.orig_title || w.title)?.trim() && !autoTranslatedWorkIdsRef.current.has(w.id))
      .slice(0, 24)
      .map((w) => w.id)
    if (missingIds.length === 0) return
    missingIds.forEach((id) => autoTranslatedWorkIdsRef.current.add(id))
    let cancelled = false
    void javAdminApi
      .translateWorksNow(missingIds)
      .then((res) => {
        const translated = res.data?.data?.translated
        if (cancelled || !translated || Object.keys(translated).length === 0) return
        setWorks((prev) =>
          prev.map((item) =>
            translated[item.id] ? { ...item, translated_title: translated[item.id] } : item,
          ),
        )
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [isAdmin, loading, activeTab, works, translatePrefs.title_enabled, translatePrefs.title_auto])

  const handleRateFavorite = async (work: JavWorkListItem, rating: number) => {
    try {
      await javCatalogApi.setWorkPreference(work.id, { favorite_rating: rating })
      setWorks((prev) => prev.map((w) => (w.id === work.id ? { ...w, favorite_rating: rating } : w)))
      toast.success(rating > 0 ? `已设为喜爱度 ${rating.toFixed(1)} 分` : '已清空喜爱度评分')
    } catch {
      toast.error('保存喜爱度失败')
    }
  }

  const openQuickEdit = (work: JavWorkListItem) => {
    setEditWork(work)
    setEditForm({
      title: work.title || '',
      translated_title: work.translated_title || '',
      maker: work.maker || work.studio || '',
      series_name: work.series_name || '',
      release_date: work.release_date || '',
      duration: work.duration ? String(work.duration) : '',
      genres: work.genres || '',
      is_uncensored: Boolean(work.is_uncensored),
    })
  }

  const handleSaveQuickEdit = async () => {
    if (!editWork) return
    setEditSaving(true)
    try {
      await javAdminApi.updateWorkMeta(editWork.id, {
        title: editForm.title,
        translated_title: editForm.translated_title,
        maker: editForm.maker,
        series_name: editForm.series_name,
        release_date: editForm.release_date,
        duration: Number(editForm.duration) || 0,
        genres: editForm.genres,
        is_uncensored: editForm.is_uncensored,
      })
      toast.success(`已保存 ${editWork.canonical_code} 元数据`)
      setEditWork(null)
      await loadWorks()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '保存元数据失败')
    } finally {
      setEditSaving(false)
    }
  }

  const openUserTagModal = async (work: JavWorkListItem) => {
    setUserTagWork(work)
    setSelectedWorkTagIds((work.user_tags || []).map((t) => t.id))
    try {
      const res = await javCatalogApi.listTags(libraryId)
      setAllCustomTags((res.data.data || []).filter((t) => t.kind === 'custom'))
    } catch {
      setAllCustomTags([])
    }
  }

  const handleCreateAndSelectTag = async () => {
    if (!newTagInput.trim()) return
    try {
      const res = await javCatalogApi.createUserTag({ name: newTagInput.trim(), category: '自定义标签' })
      const created = res.data.data
      setAllCustomTags((prev) => [
        ...prev,
        { id: created.id, name: created.name, category: created.category, kind: 'custom', count: 0 },
      ])
      setSelectedWorkTagIds((prev) => (prev.includes(created.id) ? prev : [...prev, created.id]))
      setNewTagInput('')
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '创建标签失败')
    }
  }

  const handleSaveWorkUserTags = async () => {
    if (!userTagWork) return
    setTagSaving(true)
    try {
      const res = await javCatalogApi.setWorkUserTags(userTagWork.id, selectedWorkTagIds)
      const updatedTags = res.data.data || []
      setWorks((prev) => prev.map((w) => (w.id === userTagWork.id ? { ...w, user_tags: updatedTags } : w)))
      toast.success('已更新自定义标签')
      setUserTagWork(null)
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '保存自定义标签失败')
    } finally {
      setTagSaving(false)
    }
  }

  const activeChips = useMemo(() => {
    const chips: { key: string; label: string; onClear: () => void }[] = []
    if (q) chips.push({ key: 'q', label: `搜索: ${q}`, onClear: () => updateFilter({ q: null }) })
    if (prefix) chips.push({ key: 'prefix', label: `前缀: ${prefix}`, onClear: () => updateFilter({ prefix: null }) })
    if (actor) chips.push({ key: 'actor', label: `女优: ${actor}`, onClear: () => updateFilter({ actor: null }) })
    if (maker) chips.push({ key: 'maker', label: `片商: ${maker}`, onClear: () => updateFilter({ maker: null }) })
    if (series) chips.push({ key: 'series', label: `系列: ${series}`, onClear: () => updateFilter({ series: null }) })
    if (selectedScrapedTags.length > 0) {
      chips.push({
        key: 'tags',
        label: `刮削标签: ${selectedScrapedTags.join(' + ')}`,
        onClear: () => updateFilter({ tags: null }),
      })
    }
    if (selectedUserTags.length > 0) {
      chips.push({
        key: 'user_tags',
        label: `自定义标签: ${selectedUserTags.join(' + ')}`,
        onClear: () => updateFilter({ user_tags: null }),
      })
    }
    if (year) chips.push({ key: 'year', label: `年份: ${year}`, onClear: () => updateFilter({ year: null }) })
    if (censor) {
      chips.push({
        key: 'censor',
        label: censor === 'uncensored' ? '无码' : '有码',
        onClear: () => updateFilter({ censor: null }),
      })
    }
    if (actorCount) {
      chips.push({
        key: 'actor_count',
        label: actorCount === '1' ? '单体女优' : actorCount === '2' ? '2人共演' : '3人以上共演',
        onClear: () => updateFilter({ actor_count: null }),
      })
    }
    if (quality) chips.push({ key: 'quality', label: `清晰度: ${quality.toUpperCase()}`, onClear: () => updateFilter({ quality: null }) })
    if (hasChnSub) chips.push({ key: 'has_chn_sub', label: '中字', onClear: () => updateFilter({ has_chn_sub: null }) })
    if (favoriteOnly) chips.push({ key: 'favorite_only', label: '已评喜爱', onClear: () => updateFilter({ favorite_only: null }) })
    if (unwatched) chips.push({ key: 'unwatched', label: '未看', onClear: () => updateFilter({ unwatched: null }) })
    if (missingCover) chips.push({ key: 'missing_cover', label: '缺封面', onClear: () => updateFilter({ missing_cover: null }) })
    if (needsReview) chips.push({ key: 'needs_review', label: '待确认', onClear: () => updateFilter({ needs_review: null }) })
    return chips
  }, [
    q,
    prefix,
    actor,
    maker,
    series,
    selectedScrapedTags,
    selectedUserTags,
    year,
    censor,
    actorCount,
    quality,
    hasChnSub,
    favoriteOnly,
    unwatched,
    missingCover,
    needsReview,
    updateFilter,
  ])

  const gridClassName = useMemo(() => {
    if (displayMode === 'portrait') {
      if (density === 'compact') return 'grid grid-cols-2 gap-3 sm:grid-cols-4 md:grid-cols-5 xl:grid-cols-6'
      if (density === 'large') return 'grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-4'
      return 'grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 xl:grid-cols-5'
    }
    // 横版 800/538 网格（JavBoss 默认）
    if (density === 'compact') return 'grid grid-cols-1 gap-3 sm:grid-cols-2 md:grid-cols-3 xl:grid-cols-4'
    if (density === 'large') return 'grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3'
    return 'grid grid-cols-1 gap-3.5 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4'
  }, [displayMode, density])

  const totalPages = Math.max(1, Math.ceil(total / size))

  return (
    <div className="min-w-0 w-full space-y-4">
        {activeTab === 'works' && (
          <div className="space-y-2.5">
            <div className="flex flex-wrap items-center gap-2">
              <SearchField
                value={searchDraft}
                onChange={(e) => {
                  const val = e.target.value
                  setSearchDraft(val)
                  if (!val) updateFilter({ q: null })
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') updateFilter({ q: searchDraft.trim() || null })
                }}
                wrapperClassName="!min-w-0 flex-1 sm:flex-none sm:!w-64"
                placeholder="搜番号(有无-)、标题、女优、片商、系列"
              />

              <Button
                type="button"
                size="sm"
                variant={selectedScrapedTags.length + selectedUserTags.length > 0 ? 'primary' : 'secondary'}
                onClick={() => setShowTagModal(true)}
              >
                <TagIcon size={13} />
                标签
                {selectedScrapedTags.length + selectedUserTags.length > 0 && (
                  <span>({selectedScrapedTags.length + selectedUserTags.length})</span>
                )}
              </Button>

              <Button
                type="button"
                size="sm"
                variant={prefix ? 'primary' : 'secondary'}
                onClick={() => setShowPrefixModal(true)}
              >
                <Hash size={13} />
                {prefix ? `前缀: ${prefix}` : '番号前缀'}
              </Button>

              <Button
                type="button"
                size="sm"
                variant={sort === 'random' ? 'primary' : 'secondary'}
                onClick={() => {
                  updateFilter({ sort: 'random' })
                  setRandomSeed((n) => n + 1)
                }}
                title="随机打乱发现作品"
              >
                <Shuffle size={13} />
                随机
              </Button>

              <Select
                value={censor}
                onChange={(e) => updateFilter({ censor: e.target.value || null })}
                aria-label="有码无码筛选"
                className="hidden !w-24 shrink-0 sm:block"
              >
                <option value="">全部类型</option>
                <option value="censored">有码</option>
                <option value="uncensored">无码</option>
              </Select>

              <Select
                value={actorCount}
                onChange={(e) => updateFilter({ actor_count: e.target.value || null })}
                aria-label="出演人数筛选"
                className="hidden !w-28 shrink-0 md:block"
              >
                <option value="">出演人数</option>
                <option value="1">单体女优</option>
                <option value="2">2人共演</option>
                <option value="3plus">3人+共演</option>
              </Select>

              <Select
                value={sort}
                onChange={(e) => updateFilter({ sort: e.target.value })}
                aria-label="作品排序"
                className="!w-32 shrink-0"
              >
                <option value="release_desc">发行日最新</option>
                <option value="release_asc">发行日最早</option>
                <option value="created_desc">最近入库</option>
                <option value="fav_desc">喜爱度最高</option>
                <option value="rating_desc">评分最高</option>
                <option value="recent_play">最近播放</option>
                <option value="code_asc">番号 A-Z</option>
                <option value="code_desc">番号 Z-A</option>
                <option value="random">随机发现</option>
              </Select>

              {/* 海报墙/列表切换 + 横版/竖版切换 + 密度切换 */}
              <div className="ml-auto flex flex-wrap items-center gap-1.5">
                <div className="inline-flex rounded-lg border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] p-0.5" role="group" aria-label="作品视图切换">
                  <button
                    type="button"
                    title="海报墙视图"
                    aria-pressed={layoutView === 'wall'}
                    onClick={() => setLayoutView('wall')}
                    className={`inline-flex items-center gap-1 rounded px-2 py-1 text-xs font-medium transition-colors ${
                      layoutView === 'wall'
                        ? 'bg-[var(--nv-bg-elevated)] text-[var(--nv-text-primary)] shadow-sm'
                        : 'text-[var(--nv-text-tertiary)] hover:text-[var(--nv-text-primary)]'
                    }`}
                  >
                    <LayoutGrid size={13} /> 海报墙
                  </button>
                  <button
                    type="button"
                    title="列表视图"
                    aria-pressed={layoutView === 'list'}
                    onClick={() => setLayoutView('list')}
                    className={`inline-flex items-center gap-1 rounded px-2 py-1 text-xs font-medium transition-colors ${
                      layoutView === 'list'
                        ? 'bg-[var(--nv-bg-elevated)] text-[var(--nv-text-primary)] shadow-sm'
                        : 'text-[var(--nv-text-tertiary)] hover:text-[var(--nv-text-primary)]'
                    }`}
                  >
                    <List size={13} /> 列表
                  </button>
                </div>

                <div className="inline-flex rounded-lg border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] p-0.5">
                  <button
                    type="button"
                    title="横版大封面 (800:538)"
                    onClick={() => setDisplayMode('landscape')}
                    className={`rounded p-1.5 ${
                      displayMode === 'landscape'
                        ? 'bg-[var(--nv-action-primary)] text-white'
                        : 'text-[var(--nv-text-tertiary)] hover:text-[var(--nv-text-primary)]'
                    }`}
                  >
                    <RectangleHorizontal size={14} />
                  </button>
                  <button
                    type="button"
                    title="竖版裁切海报 (2:3)"
                    onClick={() => setDisplayMode('portrait')}
                    className={`rounded p-1.5 ${
                      displayMode === 'portrait'
                        ? 'bg-[var(--nv-action-primary)] text-white'
                        : 'text-[var(--nv-text-tertiary)] hover:text-[var(--nv-text-primary)]'
                    }`}
                  >
                    <RectangleVertical size={14} />
                  </button>
                </div>

                {layoutView === 'wall' && (
                  <Select
                    value={density}
                    onChange={(e) => setDensity(e.target.value as GridDensity)}
                    aria-label="网格密度"
                    className="hidden !w-24 shrink-0 xl:block"
                  >
                    <option value="large">大图</option>
                    <option value="normal">标准</option>
                    <option value="compact">紧凑</option>
                  </Select>
                )}

                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  className="sm:hidden"
                  onClick={() => setShowMobileDrawer(true)}
                >
                  <SlidersHorizontal size={13} />
                  筛选{activeChips.length > 0 ? `(${activeChips.length})` : ''}
                </Button>
              </div>
            </div>

            {/* 快捷筛选胶囊行 */}
            <div className="hidden flex-wrap items-center gap-1.5 text-xs sm:flex">
              <button
                type="button"
                onClick={() => updateFilter({ favorite_only: favoriteOnly ? null : '1' })}
                className={`inline-flex items-center gap-1 rounded-full border px-2.5 py-1 transition-colors ${
                  favoriteOnly
                    ? 'border-amber-500 bg-amber-500 text-white'
                    : 'border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] text-[var(--nv-text-secondary)] hover:text-[var(--nv-text-primary)]'
                }`}
              >
                <Heart size={11} fill={favoriteOnly ? 'currentColor' : 'none'} /> 已评喜爱
              </button>
              <button
                type="button"
                onClick={() => updateFilter({ has_chn_sub: hasChnSub ? null : '1' })}
                className={`rounded-full border px-2.5 py-1 transition-colors ${
                  hasChnSub
                    ? 'border-emerald-500 bg-emerald-500 text-white'
                    : 'border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] text-[var(--nv-text-secondary)] hover:text-[var(--nv-text-primary)]'
                }`}
              >
                中文字幕{facets?.with_chn_sub ? ` (${facets.with_chn_sub})` : ''}
              </button>
              <button
                type="button"
                onClick={() => updateFilter({ quality: quality === '4k' ? null : '4k' })}
                className={`rounded-full border px-2.5 py-1 transition-colors ${
                  quality === '4k'
                    ? 'border-[var(--nv-action-primary)] bg-[var(--nv-action-primary)] text-white'
                    : 'border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] text-[var(--nv-text-secondary)] hover:text-[var(--nv-text-primary)]'
                }`}
              >
                4K
              </button>
              <button
                type="button"
                onClick={() => updateFilter({ unwatched: unwatched ? null : '1' })}
                className={`rounded-full border px-2.5 py-1 transition-colors ${
                  unwatched
                    ? 'border-[var(--nv-action-primary)] bg-[var(--nv-action-primary)] text-white'
                    : 'border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] text-[var(--nv-text-secondary)] hover:text-[var(--nv-text-primary)]'
                }`}
              >
                未看
              </button>
              <button
                type="button"
                onClick={() => updateFilter({ missing_cover: missingCover ? null : '1' })}
                className={`rounded-full border px-2.5 py-1 transition-colors ${
                  missingCover
                    ? 'border-amber-500 bg-amber-500 text-white'
                    : 'border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] text-[var(--nv-text-secondary)] hover:text-[var(--nv-text-primary)]'
                }`}
              >
                缺封面{facets?.missing_cover ? ` (${facets.missing_cover})` : ''}
              </button>
              <button
                type="button"
                onClick={() => updateFilter({ needs_review: needsReview ? null : '1' })}
                className={`rounded-full border px-2.5 py-1 transition-colors ${
                  needsReview
                    ? 'border-amber-500 bg-amber-500 text-white'
                    : 'border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] text-[var(--nv-text-secondary)] hover:text-[var(--nv-text-primary)]'
                }`}
              >
                待确认{facets?.needs_review ? ` (${facets.needs_review})` : ''}
              </button>

              {(facets?.years || []).length > 0 && (
                <Select
                  value={year}
                  onChange={(e) => updateFilter({ year: e.target.value || null })}
                  aria-label="按年份筛选"
                  className="ml-auto !h-7 !w-28 text-xs"
                >
                  <option value="">全部年份</option>
                  {(facets?.years || []).map((y) => (
                    <option key={y.value} value={y.value}>
                      {y.value} ({y.count})
                    </option>
                  ))}
                </Select>
              )}
            </div>

            {/* 已激活筛选条件芯片（支持 Pin 固定） */}
            {activeChips.length > 0 && (
              <div className="flex flex-wrap items-center gap-1.5 border-t border-[var(--nv-border-subtle)] pt-2 text-xs">
                {activeChips.map((chip) => {
                  const pinned = pinnedKeys.includes(chip.key)
                  return (
                    <span
                      key={chip.key}
                      className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 ${
                        pinned
                          ? 'border-[var(--nv-action-primary)] bg-[var(--nv-action-primary)]/15 text-[var(--nv-action-primary)]'
                          : 'border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] text-[var(--nv-text-primary)]'
                      }`}
                    >
                      <button
                        type="button"
                        onClick={() => togglePin(chip.key)}
                        title={pinned ? '取消固定此筛选条件' : '固定此筛选条件（清空筛选时保留）'}
                        className="opacity-70 hover:opacity-100"
                      >
                        <Pin size={11} fill={pinned ? 'currentColor' : 'none'} />
                      </button>
                      <span>{chip.label}</span>
                      <button type="button" onClick={chip.onClear} aria-label={`移除 ${chip.label}`}>
                        <X size={11} />
                      </button>
                    </span>
                  )
                })}
                <button
                  type="button"
                  onClick={clearFilters}
                  className="ml-1 text-[11px] text-[var(--nv-action-primary)] hover:underline"
                >
                  清空非固定条件
                </button>
              </div>
            )}
          </div>
        )}
      {activeTab === 'idols' ? (
        <JavIdolView
          libraryId={libraryId}
          onSelectActor={(name) => jumpToWorksWith({ actor: name })}
        />
      ) : activeTab === 'studios' ? (
        <JavStudioView
          libraryId={libraryId}
          onSelectStudio={(name) => jumpToWorksWith({ maker: name })}
          onSelectPrefix={(p) => jumpToWorksWith({ prefix: p })}
          onSelectSeries={(s) => jumpToWorksWith({ series: s })}
        />
      ) : activeTab === 'series' ? (
        <JavSeriesView
          libraryId={libraryId}
          onSelectSeries={(s) => jumpToWorksWith({ series: s })}
          onSelectStudio={(m) => jumpToWorksWith({ maker: m })}
        />
      ) : (
        <div className="min-w-0 space-y-4">
          {error && (
            <Surface variant="raised" className="flex items-center justify-between p-4 text-xs text-red-600 dark:text-red-400">
              <span>{error}</span>
              <Button size="sm" variant="secondary" onClick={loadWorks}>重试</Button>
            </Surface>
          )}

          {loading ? (
            layoutView === 'list' ? (
              <div className="space-y-2.5">
                {Array.from({ length: 8 }).map((_, idx) => (
                  <div key={idx} className="skeleton h-28 rounded-xl" />
                ))}
              </div>
            ) : (
              <div className={gridClassName}>
                {Array.from({ length: 12 }).map((_, idx) => (
                  <div
                    key={idx}
                    className="skeleton rounded-xl"
                    style={{ aspectRatio: displayMode === 'portrait' ? '2 / 3' : '800 / 538' }}
                  />
                ))}
              </div>
            )
          ) : works.length === 0 ? (
            <EmptyState
              icon={<Film size={28} />}
              title="暂无匹配的番号作品"
              description={
                activeChips.length > 0
                  ? '当前筛选条件下没有结果，请尝试清空部分筛选条件。'
                  : '新添加的影片会在后台自动整理，也可在影片库中点击「更新影片」。'
              }
              action={
                activeChips.length > 0 ? (
                  <Button variant="secondary" size="sm" onClick={clearFilters}>
                    清空筛选条件
                  </Button>
                ) : undefined
              }
            />
          ) : (
            <>
              <div className="flex items-center justify-between text-xs text-[var(--nv-text-tertiary)]">
                <span>共 <strong className="text-[var(--nv-text-primary)]">{total}</strong> 部作品</span>
                <span>第 {page} / {totalPages} 页</span>
              </div>

              <div className={layoutView === 'list' ? 'min-w-0 space-y-2.5' : gridClassName}>
                {works.map((w) => {
                  const ItemComponent = layoutView === 'list' ? JavListRow : JavCard
                  return (
                    <ItemComponent
                      key={w.id}
                      work={w}
                      displayMode={displayMode}
                      preferChineseTitle={translatePrefs.title_enabled}
                      isAdmin={isAdmin}
                      assetRev={assetRev}
                      onFilterActor={(name) => updateFilter({ actor: name })}
                      onFilterMaker={(name) => updateFilter({ maker: name })}
                      onFilterSeries={(name) => updateFilter({ series: name })}
                      onFilterPrefix={(p) => updateFilter({ prefix: p })}
                      onFilterScrapedTag={(tg) => {
                        const next = selectedScrapedTags.includes(tg)
                          ? selectedScrapedTags
                          : [...selectedScrapedTags, tg]
                        updateFilter({ tags: next.join(',') })
                      }}
                      onFilterUserTag={(ut) => {
                        const next = selectedUserTags.includes(ut)
                          ? selectedUserTags
                          : [...selectedUserTags, ut]
                        updateFilter({ user_tags: next.join(',') })
                      }}
                      onRateFavorite={handleRateFavorite}
                      onOpenCrop={setCropWork}
                      onOpenQuickEdit={openQuickEdit}
                      onOpenUserTagModal={openUserTagModal}
                    />
                  )
                })}
              </div>

              {total > size && (
                <Pagination
                  page={page}
                  totalPages={totalPages}
                  total={total}
                  pageSize={size}
                  onPageChange={(nextPage) => updateFilter({ page: String(nextPage) }, false)}
                  onPageSizeChange={(nextSize) => updateFilter({ size: String(nextSize), page: null }, false)}
                />
              )}
            </>
          )}
        </div>
      )}

      {/* 弹窗 1：番号前缀字典 */}
      <JavPrefixModal
        open={showPrefixModal}
        libraryId={libraryId}
        activePrefix={prefix}
        onSelect={(p) => jumpToWorksWith({ prefix: p || null })}
        onClose={() => setShowPrefixModal(false)}
      />

      {/* 弹窗 2：双色分组标签多选 */}
      <JavTagFilterModal
        open={showTagModal}
        libraryId={libraryId}
        selectedScrapedTags={selectedScrapedTags}
        selectedUserTags={selectedUserTags}
        onApply={(scraped, custom) =>
          jumpToWorksWith({
            tags: scraped.length > 0 ? scraped.join(',') : null,
            user_tags: custom.length > 0 ? custom.join(',') : null,
          })
        }
        onClose={() => setShowTagModal(false)}
      />

      {/* 弹窗 3：可视化拖动裁切封面 */}
      {cropWork && (
        <JavCoverCropModal
          open={Boolean(cropWork)}
          title={`拖动调整竖版封面 · ${cropWork.canonical_code}`}
          imageUrl={javCatalogApi.workAssetUrl(cropWork.id, 'cover', undefined, assetRev)}
          initialPosition={cropWork.crop_offset_x ?? 1}
          onClose={() => setCropWork(null)}
          onSave={async (pos) => {
            await javAdminApi.updateCoverMode(cropWork.id, { cover_mode: 'poster', crop_offset_x: pos })
            setWorks((prev) => prev.map((w) => (w.id === cropWork.id ? { ...w, crop_offset_x: pos } : w)))
            setAssetRev((n) => n + 1)
            toast.success(`已保存 ${cropWork.canonical_code} 封面裁切`)
          }}
        />
      )}

      {/* 弹窗 4：作品快速编辑元数据 */}
      <Modal open={Boolean(editWork)} onClose={() => setEditWork(null)} size="md" ariaLabel="编辑作品元数据">
        <ModalHeader title={`编辑作品 · ${editWork?.canonical_code || ''}`} onClose={() => setEditWork(null)} />
        <ModalBody className="grid grid-cols-2 gap-3 text-xs">
          <label className="col-span-2 space-y-1">
            <span>作品标题</span>
            <Input value={editForm.title} onChange={(e) => setEditForm({ ...editForm, title: e.target.value })} />
          </label>
          <label className="col-span-2 space-y-1">
            <span>中文译名（填写后作品墙优先显示）</span>
            <Input value={editForm.translated_title} onChange={(e) => setEditForm({ ...editForm, translated_title: e.target.value })} />
          </label>
          <label className="space-y-1">
            <span>片商</span>
            <Input value={editForm.maker} onChange={(e) => setEditForm({ ...editForm, maker: e.target.value })} />
          </label>
          <label className="space-y-1">
            <span>系列</span>
            <Input value={editForm.series_name} onChange={(e) => setEditForm({ ...editForm, series_name: e.target.value })} />
          </label>
          <label className="space-y-1">
            <span>发行日期</span>
            <Input value={editForm.release_date} onChange={(e) => setEditForm({ ...editForm, release_date: e.target.value })} placeholder="YYYY-MM-DD" />
          </label>
          <label className="space-y-1">
            <span>时长 (分钟)</span>
            <Input value={editForm.duration} onChange={(e) => setEditForm({ ...editForm, duration: e.target.value })} />
          </label>
          <label className="col-span-2 space-y-1">
            <span>刮削标签（逗号分隔）</span>
            <Input value={editForm.genres} onChange={(e) => setEditForm({ ...editForm, genres: e.target.value })} />
          </label>
          <label className="col-span-2 flex cursor-pointer items-center gap-2">
            <input
              type="checkbox"
              checked={editForm.is_uncensored}
              onChange={(e) => setEditForm({ ...editForm, is_uncensored: e.target.checked })}
            />
            <span>标记为无码作品</span>
          </label>
        </ModalBody>
        <ModalFooter>
          <Button type="button" variant="ghost" size="sm" onClick={() => setEditWork(null)}>取消</Button>
          <Button type="button" variant="primary" size="sm" loading={editSaving} onClick={handleSaveQuickEdit}>
            保存修改
          </Button>
        </ModalFooter>
      </Modal>

      {/* 弹窗 5：作品自定义标签管理 */}
      <Modal open={Boolean(userTagWork)} onClose={() => setUserTagWork(null)} size="md" ariaLabel="管理作品自定义标签">
        <ModalHeader
          title={`自定义标签 · ${userTagWork?.canonical_code || ''}`}
          description="勾选要贴在此作品上的个人标签（绿色显示），可随时新建。"
          onClose={() => setUserTagWork(null)}
        />
        <ModalBody className="space-y-3">
          <div className="flex items-center gap-2">
            <Input
              value={newTagInput}
              onChange={(e) => setNewTagInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') handleCreateAndSelectTag()
              }}
              placeholder="新建标签名..."
              className="flex-1"
            />
            <Button type="button" size="sm" variant="secondary" onClick={handleCreateAndSelectTag} disabled={!newTagInput.trim()}>
              <Plus size={14} /> 添加
            </Button>
          </div>
          <div className="flex flex-wrap gap-1.5">
            {allCustomTags.length === 0 ? (
              <span className="text-xs text-[var(--nv-text-tertiary)]">还没有自定义标签，请在上方输入新建。</span>
            ) : (
              allCustomTags.map((t) => {
                const selected = selectedWorkTagIds.includes(t.id)
                return (
                  <button
                    key={t.id}
                    type="button"
                    onClick={() =>
                      setSelectedWorkTagIds((prev) =>
                        prev.includes(t.id) ? prev.filter((x) => x !== t.id) : [...prev, t.id],
                      )
                    }
                    className={`rounded-full border px-2.5 py-1 text-xs font-medium ${
                      selected
                        ? 'border-emerald-500 bg-emerald-500 text-white'
                        : 'border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                    }`}
                  >
                    {t.name}
                  </button>
                )
              })
            )}
          </div>
        </ModalBody>
        <ModalFooter>
          <Button type="button" variant="ghost" size="sm" onClick={() => setUserTagWork(null)}>取消</Button>
          <Button type="button" variant="primary" size="sm" loading={tagSaving} onClick={handleSaveWorkUserTags}>
            保存标签
          </Button>
        </ModalFooter>
      </Modal>

      {/* 移动端 390px 底部筛选抽屉 */}
      {showMobileDrawer && (
        <div className="fixed inset-0 z-50 flex items-end bg-black/60 sm:hidden" onClick={() => setShowMobileDrawer(false)}>
          <div
            className="max-h-[82vh] w-full space-y-3 overflow-y-auto rounded-t-2xl bg-[var(--nv-bg-surface)] p-4 shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between border-b border-[var(--nv-border-subtle)] pb-2">
              <span className="text-sm font-semibold text-[var(--nv-text-primary)]">高级筛选</span>
              <button type="button" onClick={() => setShowMobileDrawer(false)} aria-label="关闭筛选">
                <X size={18} />
              </button>
            </div>
            <div className="grid grid-cols-2 gap-2">
              <Select value={censor} onChange={(e) => updateFilter({ censor: e.target.value || null })}>
                <option value="">全部类型</option>
                <option value="censored">有码</option>
                <option value="uncensored">无码</option>
              </Select>
              <Select value={actorCount} onChange={(e) => updateFilter({ actor_count: e.target.value || null })}>
                <option value="">出演人数</option>
                <option value="1">单体女优</option>
                <option value="2">2人共演</option>
                <option value="3plus">3人+共演</option>
              </Select>
            </div>
            <div className="flex flex-wrap gap-1.5 text-xs">
              <button
                type="button"
                onClick={() => updateFilter({ favorite_only: favoriteOnly ? null : '1' })}
                className={`rounded-full border px-3 py-1 ${favoriteOnly ? 'border-amber-500 bg-amber-500 text-white' : 'border-[var(--nv-border-subtle)]'}`}
              >
                已评喜爱
              </button>
              <button
                type="button"
                onClick={() => updateFilter({ has_chn_sub: hasChnSub ? null : '1' })}
                className={`rounded-full border px-3 py-1 ${hasChnSub ? 'border-emerald-500 bg-emerald-500 text-white' : 'border-[var(--nv-border-subtle)]'}`}
              >
                中字
              </button>
              <button
                type="button"
                onClick={() => updateFilter({ quality: quality === '4k' ? null : '4k' })}
                className={`rounded-full border px-3 py-1 ${quality === '4k' ? 'border-[var(--nv-action-primary)] bg-[var(--nv-action-primary)] text-white' : 'border-[var(--nv-border-subtle)]'}`}
              >
                4K
              </button>
              <button
                type="button"
                onClick={() => updateFilter({ unwatched: unwatched ? null : '1' })}
                className={`rounded-full border px-3 py-1 ${unwatched ? 'border-[var(--nv-action-primary)] bg-[var(--nv-action-primary)] text-white' : 'border-[var(--nv-border-subtle)]'}`}
              >
                未看
              </button>
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <Button size="sm" variant="ghost" onClick={clearFilters}>清空</Button>
              <Button size="sm" variant="primary" onClick={() => setShowMobileDrawer(false)}>完成</Button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
