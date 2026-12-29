import { create } from 'zustand'

const personalSections = ['account', 'viewing', 'appearance', 'devices', 'desktop'] as const
export type PersonalSectionId = typeof personalSections[number]
export const hasAccountSettings = !['demo', 'cloudflare'].includes(import.meta.env.MODE)
export const defaultPersonalSection = hasAccountSettings ? 'account' : 'viewing'

export type SettingsSectionId =
  | PersonalSectionId
  | 'library'
  | 'users'
  | 'storage'
  | 'playback'
  | 'network'
  | 'emby-api'
  | 'metadata'
  | 'danmaku'
  | 'rename-prompt'
  | 'jav'
  | 'translate'
  | 'ai'
  | 'diagnostics'
  | 'error-logs'
  | 'downloads'
  | 'ecosystem'
  | 'about'

const VALID_SECTIONS: ReadonlySet<SettingsSectionId> = new Set([
  ...personalSections,
  'library',
  'users',
  'storage',
  'playback',
  'network',
  'emby-api',
  'metadata',
  'danmaku',
  'rename-prompt',
  'jav',
  'translate',
  'ai',
  'diagnostics',
  'error-logs',
  'downloads',
  'ecosystem',
  'about',
])

export function resolveSettingsSection(raw?: string | null): SettingsSectionId {
  const normalized = (raw || '').replace(/^#/, '').trim().toLowerCase()
  if (VALID_SECTIONS.has(normalized as SettingsSectionId)) {
    return normalized as SettingsSectionId
  }
  if (normalized === 'advanced') return 'storage'
  if (normalized === 'proxy') return 'network'
  if (normalized === 'emby' || normalized === 'api-keys' || normalized === 'apikeys') return 'emby-api'
  if (normalized === 'dashboard') return 'diagnostics'
  if (normalized === 'errors' || normalized === 'error_logs' || normalized === 'logs') return 'error-logs'
  return 'library'
}

interface SettingsModalState {
  open: boolean
  section: SettingsSectionId
  openSettings: (section?: SettingsSectionId) => void
  closeSettings: () => void
  setSection: (section: SettingsSectionId) => void
}

export const useSettingsModalStore = create<SettingsModalState>((set) => ({
  open: false,
  section: 'library',
  openSettings: (section) =>
    set((state) => ({
      open: true,
      section: section ?? state.section ?? 'library',
    })),
  closeSettings: () => set({ open: false }),
  setSection: (section) => set({ section }),
}))
