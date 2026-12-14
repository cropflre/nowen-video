import { useEffect, useMemo, useState } from 'react'
import { javCatalogApi, type JavPrefixSummary } from '@/api/jav'
import { Button, Modal, ModalBody, ModalHeader, SearchField, Tag } from '@/components/design-system'

interface JavPrefixModalProps {
  open: boolean
  libraryId: string
  activePrefix: string
  onSelect: (prefix: string) => void
  onClose: () => void
}

const INITIALS = ['全部', '0-9', ...'ABCDEFGHIJKLMNOPQRSTUVWXYZ'.split('')]

export default function JavPrefixModal({
  open,
  libraryId,
  activePrefix,
  onSelect,
  onClose,
}: JavPrefixModalProps) {
  const [items, setItems] = useState<JavPrefixSummary[]>([])
  const [loading, setLoading] = useState(false)
  const [search, setSearch] = useState('')
  const [censorMode, setCensorMode] = useState<'all' | 'censored' | 'uncensored'>('all')
  const [sortMode, setSortMode] = useState<'count' | 'alpha'>('count')
  const [initial, setInitial] = useState('全部')

  useEffect(() => {
    if (!open) return
    let cancelled = false
    setLoading(true)
    javCatalogApi
      .listPrefixes(libraryId)
      .then((res) => {
        if (!cancelled) setItems(res.data.data || [])
      })
      .catch(() => {
        if (!cancelled) setItems([])
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, libraryId])

  const availableInitials = useMemo(() => {
    const set = new Set<string>(['全部'])
    items.forEach((it) => {
      const ch = (it.prefix || '').charAt(0).toUpperCase()
      if (ch >= '0' && ch <= '9') set.add('0-9')
      else if (ch >= 'A' && ch <= 'Z') set.add(ch)
    })
    return set
  }, [items])

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    const list = items.filter((it) => {
      if (censorMode === 'censored' && it.censor_mode === 'uncensored') return false
      if (censorMode === 'uncensored' && it.censor_mode === 'censored') return false
      if (initial !== '全部') {
        const ch = (it.prefix || '').charAt(0).toUpperCase()
        if (initial === '0-9') {
          if (!(ch >= '0' && ch <= '9')) return false
        } else if (ch !== initial) {
          return false
        }
      }
      if (q) {
        return (
          it.prefix.toLowerCase().includes(q) ||
          (it.studio_name || '').toLowerCase().includes(q)
        )
      }
      return true
    })
    return [...list].sort((a, b) =>
      sortMode === 'alpha'
        ? a.prefix.localeCompare(b.prefix)
        : b.work_count - a.work_count || a.prefix.localeCompare(b.prefix),
    )
  }, [items, search, censorMode, initial, sortMode])

  return (
    <Modal open={open} onClose={onClose} size="xl" ariaLabel="番号前缀索引">
      <ModalHeader
        title={`番号前缀索引（共 ${items.length} 个前缀）`}
        description="按首字母、有码/无码或关联片商快速定位番号系列，点击任意前缀立即筛选作品墙。"
        onClose={onClose}
      />
      <ModalBody className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <SearchField
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="搜前缀（如 SNOS / SONE）或片商"
            wrapperClassName="!min-w-0 !w-60"
          />
          <div className="inline-flex rounded-lg border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] p-0.5 text-xs">
            {([
              { key: 'all', label: '全部' },
              { key: 'censored', label: '有码' },
              { key: 'uncensored', label: '无码' },
            ] as const).map((opt) => (
              <button
                key={opt.key}
                type="button"
                onClick={() => setCensorMode(opt.key)}
                className={`rounded-md px-2.5 py-1 font-medium transition-colors ${
                  censorMode === opt.key
                    ? 'bg-[var(--nv-action-primary)] text-white'
                    : 'text-[var(--nv-text-secondary)] hover:text-[var(--nv-text-primary)]'
                }`}
              >
                {opt.label}
              </button>
            ))}
          </div>
          <div className="inline-flex rounded-lg border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setSortMode('count')}
              className={`rounded-md px-2.5 py-1 font-medium ${
                sortMode === 'count' ? 'bg-[var(--nv-bg-surface)] text-[var(--nv-text-primary)]' : 'text-[var(--nv-text-tertiary)]'
              }`}
            >
              按作品数
            </button>
            <button
              type="button"
              onClick={() => setSortMode('alpha')}
              className={`rounded-md px-2.5 py-1 font-medium ${
                sortMode === 'alpha' ? 'bg-[var(--nv-bg-surface)] text-[var(--nv-text-primary)]' : 'text-[var(--nv-text-tertiary)]'
              }`}
            >
              按字母 A-Z
            </button>
          </div>
          {activePrefix && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="ml-auto"
              onClick={() => {
                onSelect('')
                onClose()
              }}
            >
              清除当前前缀 ({activePrefix})
            </Button>
          )}
        </div>

        {/* A-Z 首字母条 */}
        <div className="flex flex-wrap gap-1">
          {INITIALS.map((ch) => {
            const avail = availableInitials.has(ch)
            const active = initial === ch
            return (
              <button
                key={ch}
                type="button"
                disabled={!avail}
                onClick={() => setInitial(ch)}
                className={`min-w-[26px] rounded px-1.5 py-0.5 text-[11px] font-semibold transition-colors ${
                  active
                    ? 'bg-[var(--nv-action-primary)] text-white'
                    : avail
                      ? 'bg-[var(--nv-bg-control)] text-[var(--nv-text-secondary)] hover:text-[var(--nv-text-primary)]'
                      : 'cursor-not-allowed opacity-30'
                }`}
              >
                {ch}
              </button>
            )
          })}
        </div>

        {loading ? (
          <div className="py-10 text-center text-xs text-[var(--nv-text-tertiary)]">正在汇总库内番号前缀...</div>
        ) : filtered.length === 0 ? (
          <div className="py-10 text-center text-xs text-[var(--nv-text-tertiary)]">没有匹配的番号前缀</div>
        ) : (
          <div className="grid max-h-[52vh] grid-cols-2 gap-2 overflow-y-auto pr-1 sm:grid-cols-3 md:grid-cols-4">
            {filtered.map((item) => {
              const isSelected = activePrefix.toUpperCase() === item.prefix.toUpperCase()
              return (
                <button
                  key={item.prefix}
                  type="button"
                  onClick={() => {
                    onSelect(isSelected ? '' : item.prefix)
                    onClose()
                  }}
                  className={`flex flex-col gap-1 rounded-xl border p-2.5 text-left transition-all ${
                    isSelected
                      ? 'border-[var(--nv-action-primary)] bg-[var(--nv-action-primary)]/10'
                      : 'border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] hover:border-[var(--nv-action-primary)]/60'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-mono text-sm font-bold text-[var(--nv-text-primary)]">{item.prefix}</span>
                    <Tag tone={item.censor_mode === 'uncensored' ? 'warning' : 'brand'}>{item.work_count}</Tag>
                  </div>
                  <div className="truncate text-[11px] text-[var(--nv-text-tertiary)]" title={item.studio_name || '未知片商'}>
                    {item.studio_name || '未知片商'}
                  </div>
                </button>
              )
            })}
          </div>
        )}
      </ModalBody>
    </Modal>
  )
}
