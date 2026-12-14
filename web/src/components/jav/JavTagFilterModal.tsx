import { useEffect, useMemo, useState } from 'react'
import { javCatalogApi, type JavTagFacetItem } from '@/api/jav'
import { Button, Input, Modal, ModalBody, ModalFooter, ModalHeader, SearchField } from '@/components/design-system'
import { useToast } from '@/components/Toast'
import { Plus } from 'lucide-react'

interface JavTagFilterModalProps {
  open: boolean
  libraryId: string
  selectedScrapedTags: string[]
  selectedUserTags: string[]
  onApply: (scrapedTags: string[], userTags: string[]) => void
  onClose: () => void
}

export default function JavTagFilterModal({
  open,
  libraryId,
  selectedScrapedTags,
  selectedUserTags,
  onApply,
  onClose,
}: JavTagFilterModalProps) {
  const toast = useToast()
  const [items, setItems] = useState<JavTagFacetItem[]>([])
  const [loading, setLoading] = useState(false)
  const [search, setSearch] = useState('')
  const [draftScraped, setDraftScraped] = useState<string[]>(selectedScrapedTags)
  const [draftUser, setDraftUser] = useState<string[]>(selectedUserTags)
  const [newTagName, setNewTagName] = useState('')
  const [creating, setCreating] = useState(false)

  const loadTags = async () => {
    setLoading(true)
    try {
      const res = await javCatalogApi.listTags(libraryId)
      setItems(res.data.data || [])
    } catch {
      setItems([])
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    if (!open) return
    setDraftScraped(selectedScrapedTags)
    setDraftUser(selectedUserTags)
    loadTags()
  }, [open, libraryId, selectedScrapedTags, selectedUserTags])

  const grouped = useMemo(() => {
    const q = search.trim().toLowerCase()
    const map = new Map<string, JavTagFacetItem[]>()
    items.forEach((it) => {
      if (q && !it.name.toLowerCase().includes(q) && !it.category.toLowerCase().includes(q)) return
      const cat = it.kind === 'custom' ? '自定义标签' : it.category || '其他标签'
      const arr = map.get(cat) || []
      arr.push(it)
      map.set(cat, arr)
    })
    const order = ['自定义标签', '规格与发行', '身材与形象', '角色与服装', '题材与情境', '其他标签']
    return Array.from(map.entries()).sort((a, b) => {
      const ia = order.indexOf(a[0])
      const ib = order.indexOf(b[0])
      return (ia === -1 ? 99 : ia) - (ib === -1 ? 99 : ib)
    })
  }, [items, search])

  const toggleItem = (it: JavTagFacetItem) => {
    if (it.kind === 'custom') {
      setDraftUser((prev) => (prev.includes(it.name) ? prev.filter((x) => x !== it.name) : [...prev, it.name]))
    } else {
      setDraftScraped((prev) => (prev.includes(it.name) ? prev.filter((x) => x !== it.name) : [...prev, it.name]))
    }
  }

  const handleCreateCustomTag = async () => {
    if (!newTagName.trim()) return
    setCreating(true)
    try {
      await javCatalogApi.createUserTag({ name: newTagName.trim(), category: '自定义标签' })
      setNewTagName('')
      toast.success('已创建自定义标签')
      await loadTags()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '创建标签失败')
    } finally {
      setCreating(false)
    }
  }

  const totalSelected = draftScraped.length + draftUser.length

  return (
    <Modal open={open} onClose={onClose} size="xl" ariaLabel="标签多选筛选">
      <ModalHeader
        title="标签筛选与管理"
        description="绿色为个人自定义标签，橙色为元数据刮削标签；支持多标签组合 AND 筛选。"
        onClose={onClose}
      />
      <ModalBody className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--nv-border-subtle)] pb-3">
          <div className="flex flex-wrap items-center gap-3 text-xs text-[var(--nv-text-secondary)]">
            <span className="inline-flex items-center gap-1.5">
              <span className="h-2.5 w-2.5 rounded-full bg-emerald-500" />
              自定义标签
            </span>
            <span className="inline-flex items-center gap-1.5">
              <span className="h-2.5 w-2.5 rounded-full bg-amber-500" />
              刮削标签
            </span>
          </div>
          <SearchField
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="过滤标签名..."
            wrapperClassName="!min-w-0 !w-52"
          />
        </div>

        {/* 快速创建自定义标签 */}
        <div className="flex items-center gap-2">
          <Input
            value={newTagName}
            onChange={(e) => setNewTagName(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') handleCreateCustomTag()
            }}
            placeholder="新建自定义标签（如：必看神作、精选收藏）"
            className="flex-1"
          />
          <Button type="button" variant="secondary" size="sm" loading={creating} disabled={!newTagName.trim()} onClick={handleCreateCustomTag}>
            <Plus size={14} /> 新建
          </Button>
        </div>

        {loading ? (
          <div className="py-8 text-center text-xs text-[var(--nv-text-tertiary)]">加载标签中...</div>
        ) : grouped.length === 0 ? (
          <div className="py-8 text-center text-xs text-[var(--nv-text-tertiary)]">暂无匹配标签</div>
        ) : (
          <div className="max-h-[48vh] space-y-4 overflow-y-auto pr-1">
            {grouped.map(([category, list]) => (
              <div key={category} className="space-y-2">
                <div className="text-xs font-semibold text-[var(--nv-text-primary)]">{category}</div>
                <div className="flex flex-wrap gap-1.5">
                  {list.map((it) => {
                    const isCustom = it.kind === 'custom'
                    const selected = isCustom
                      ? draftUser.includes(it.name)
                      : draftScraped.includes(it.name)
                    return (
                      <button
                        key={it.id}
                        type="button"
                        onClick={() => toggleItem(it)}
                        className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium transition-all ${
                          selected
                            ? isCustom
                              ? 'border-emerald-500 bg-emerald-500 text-white'
                              : 'border-amber-500 bg-amber-500 text-white'
                            : isCustom
                              ? 'border-emerald-500/35 bg-emerald-500/10 text-emerald-700 hover:border-emerald-500 dark:text-emerald-300'
                              : 'border-amber-500/35 bg-amber-500/10 text-amber-700 hover:border-amber-500 dark:text-amber-300'
                        }`}
                      >
                        <span>{it.name}</span>
                        <span className="text-[10px] opacity-80">{it.count}</span>
                      </button>
                    )
                  })}
                </div>
              </div>
            ))}
          </div>
        )}
      </ModalBody>
      <ModalFooter className="flex items-center justify-between">
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={() => {
            setDraftScraped([])
            setDraftUser([])
          }}
        >
          清空已选 ({totalSelected})
        </Button>
        <div className="flex items-center gap-2">
          <Button type="button" variant="ghost" size="sm" onClick={onClose}>
            取消
          </Button>
          <Button
            type="button"
            variant="primary"
            size="sm"
            onClick={() => {
              onApply(draftScraped, draftUser)
              onClose()
            }}
          >
            应用筛选{totalSelected > 0 ? ` (${totalSelected})` : ''}
          </Button>
        </div>
      </ModalFooter>
    </Modal>
  )
}
