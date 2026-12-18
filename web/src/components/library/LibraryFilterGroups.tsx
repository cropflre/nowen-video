import type { ReactNode } from 'react'
import { Tag } from '@/components/design-system'

export function LibraryFilterChip({ selected, onClick, children }: { selected: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" onClick={onClick} aria-pressed={selected} className="nv-button nv-browser-filter-chip" data-variant={selected ? 'secondary' : 'ghost'} data-size="sm">
      {children}
    </button>
  )
}

export function LibraryFilterGroup({ icon, label, count, children }: { icon: ReactNode; label: string; count?: number; children: ReactNode }) {
  return (
    <div className="nv-browser-filter-group">
      <div className="nv-browser-filter-label">
        <span aria-hidden="true">{icon}</span><span>{label}</span>{!!count && <Tag tone="brand">{count}</Tag>}
      </div>
      <div className="nv-browser-filter-options">{children}</div>
    </div>
  )
}
