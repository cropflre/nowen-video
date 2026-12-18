import type { ReactNode } from 'react'

export function LibraryContentTabs({ label, className, children }: { label: string; className: string; children: ReactNode }) {
  return (
    <div className={`nv-content-tabs ${className} flex flex-wrap items-center gap-1 border-b border-[var(--nv-border-subtle)] pb-3`} role="group" aria-label={label}>
      {children}
    </div>
  )
}

export function LibraryContentTab({ active, icon, label, count, onClick }: { active: boolean; icon: ReactNode; label: string; count?: number; onClick: () => void }) {
  return (
    <button type="button" onClick={onClick} aria-pressed={active} className="nv-button" data-variant={active ? 'secondary' : 'ghost'} data-size="sm">
      <span className="flex shrink-0" aria-hidden="true">{icon}</span>
      <span>{label}</span>
      {count !== undefined && <span className="text-[10px] text-[var(--nv-text-tertiary)]">{count}</span>}
    </button>
  )
}
