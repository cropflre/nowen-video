import type { FormEventHandler, ReactNode, Ref } from 'react'
import { Grid3X3, LayoutGrid, LayoutList, SlidersHorizontal } from 'lucide-react'
import { Button, SearchField, Select, Tag } from '@/components/design-system'
import { useTranslation } from '@/i18n'

export type LibraryViewMode = 'grid' | 'list' | 'poster'
export const LIBRARY_PAGE_SIZES = [20, 30, 50, 100]
export const LIBRARY_DEFAULT_PAGE_SIZE = 30
export const LIBRARY_DEFAULT_SORT = 'created_desc'
const sortOptions = [
  { value: LIBRARY_DEFAULT_SORT, label: '最近添加' },
  { value: 'rating_desc', label: '评分最高' },
  { value: 'year_desc', label: '年份最新' },
  { value: 'year_asc', label: '年份最早' },
  { value: 'title_asc', label: '名称 A-Z' },
  { value: 'title_desc', label: '名称 Z-A' },
]
const views = [
  { value: 'grid', label: '网格视图', Icon: Grid3X3 },
  { value: 'list', label: '列表视图', Icon: LayoutList },
  { value: 'poster', label: '海报墙视图', Icon: LayoutGrid },
] as const

export function parseLibraryViewMode(value: string | null): LibraryViewMode {
  return value === 'list' || value === 'poster' ? value : 'grid'
}

export function parseLibrarySort(value: string | null) {
  return sortOptions.find(option => option.value === value)?.value ?? LIBRARY_DEFAULT_SORT
}

export function parseLibraryPageSize(value: string | null) {
  const size = Number(value)
  return LIBRARY_PAGE_SIZES.includes(size) ? size : LIBRARY_DEFAULT_PAGE_SIZE
}

interface Props {
  search: string
  searchLabel: string
  onSearch: (value: string) => void
  searchPlaceholder?: string
  searchInputRef?: Ref<HTMLInputElement>
  searchAction?: ReactNode
  submitAction?: ReactNode
  onSubmit?: FormEventHandler<HTMLFormElement>
  searchMaxLength?: number
  onSearchCommit?: (value: string) => void
  sort?: string
  onSort?: (sort: string) => void
  customSortOptions?: readonly { value: string; label: string }[]
  sortLabel?: string
  view?: LibraryViewMode
  onView?: (view: LibraryViewMode) => void
  availableViews?: readonly LibraryViewMode[]
  filtersOpen: boolean
  filterCount: number
  filterPanelId: string
  onToggleFilters: () => void
  scopePicker?: ReactNode
}

export default function LibraryBrowseToolbar({
  search, searchLabel, onSearch, searchPlaceholder = searchLabel, searchInputRef, searchAction, submitAction, onSubmit,
  searchMaxLength, onSearchCommit, sort, onSort, customSortOptions = sortOptions,
  sortLabel = '媒体库排序', view, onView, availableViews,
  filtersOpen, filterCount, filterPanelId, onToggleFilters, scopePicker,
}: Props) {
  const { t } = useTranslation()
  const className = `nv-library-toolbar nv-browser-toolbar${scopePicker ? ' nv-browser-toolbar--scoped' : ''}`
  const field = (
    <SearchField ref={searchInputRef} value={search} onChange={(event) => onSearch(event.target.value)} placeholder={searchPlaceholder}
      wrapperClassName={searchAction ? undefined : 'nv-browser-search'} aria-label={searchLabel} maxLength={searchMaxLength}
      enterKeyHint={onSubmit ? 'search' : undefined} autoComplete={onSubmit ? 'off' : undefined}
      onKeyDown={onSearchCommit ? (event) => {
        if (event.key === 'Enter' && !event.nativeEvent.isComposing) onSearchCommit(search)
      } : undefined} />
  )
  const content = (
    <>
      {searchAction ? <div className="nv-browser-search nv-browser-search-frame">{field}{searchAction}</div> : field}
      {submitAction}
      {scopePicker}
      {onSort && <Select value={sort} onChange={(event) => onSort(event.target.value)} aria-label={sortLabel} className="nv-browser-sort">
        {customSortOptions.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
      </Select>}
      <Button type="button" variant={filtersOpen || filterCount > 0 ? 'secondary' : 'ghost'} size="sm"
        className="nv-browser-filter-toggle" onClick={onToggleFilters}
        aria-expanded={filtersOpen} aria-controls={filtersOpen ? filterPanelId : undefined}>
        <SlidersHorizontal size={14} aria-hidden="true" />{t('browse.collectionFilterButton')}
        {filterCount > 0 && <Tag tone="brand">{filterCount}</Tag>}
      </Button>
      {onView && <div className="nv-browser-views" role="group" aria-label="媒体库视图">
        {views.filter(({ value }) => !availableViews || availableViews.includes(value)).map(({ value, label, Icon }) => (
          <Button key={value} type="button" variant="ghost" size="sm" iconOnly onClick={() => onView(value)}
            title={label} aria-label={label} aria-pressed={view === value}
            className={view === value ? '!bg-[var(--nv-fill-active)] !text-[var(--nv-text-primary)]' : undefined}>
            <Icon size={14} aria-hidden="true" />
          </Button>
        ))}
      </div>}
    </>
  )
  return onSubmit
    ? <form className={className} role="search" onSubmit={onSubmit}>{content}</form>
    : <div className={className}>{content}</div>
}
