import { lazy, Suspense, useEffect, useId, useRef, useState, type CSSProperties, type KeyboardEvent } from 'react'
import {
  Bug,
  Database,
  Download,
  FilePenLine,
  Laptop,
  MonitorSmartphone,
  Palette,
  PlayCircle,
  UserRound,
  FolderOpen,
  Globe,
  HardDrive,
  Info,
  KeyRound,
  Languages,
  MessageSquareText,
  MonitorPlay,
  Rocket,
  SlidersHorizontal,
  Sparkles,
  Stethoscope,
  Users,
  Wifi,
  X,
} from 'lucide-react'
import { adminApi, libraryApi } from '@/api'
import LoginDevices from '@/components/LoginDevices'
import ViewingPreferences from '@/components/ViewingPreferences'
import ProfilePage from '@/pages/ProfilePage'
import { useAuthStore } from '@/stores/auth'
import { useTranslation } from '@/i18n'
import { useServerProfileStore } from '@/stores/serverProfile'
import { defaultPersonalSection, hasAccountSettings, type SettingsSectionId } from '@/stores/settingsModal'
import { desktop, DesktopSettingsPanel } from '@/desktop'

import NowenVideoAboutPanel from './NowenVideoAboutPanel'
import MediaRenamePromptPanel from './MediaRenamePromptPanel'
import NowenClientDownloads from './NowenClientDownloads'

const SystemSettingsContent = lazy(() => import('./SystemSettingsContent'))

const webAppVersion = import.meta.env.VITE_APP_VERSION || '0.1.0'

interface SettingsNavItem {
  id: SettingsSectionId
  labelKey: string
  icon: typeof FolderOpen
  accent: string
}

const PERSONAL_SECTIONS: SettingsNavItem[] = [
  { id: 'account', labelKey: 'settings.account', icon: UserRound, accent: 'var(--color-primary)' },
  { id: 'viewing', labelKey: 'settings.viewing', icon: PlayCircle, accent: '#0d9488' },
  { id: 'appearance', labelKey: 'settings.appearance', icon: Palette, accent: '#9463ed' },
  { id: 'devices', labelKey: 'settings.devices', icon: MonitorSmartphone, accent: '#0284c7' },
  ...(desktop.isDesktop ? [{ id: 'desktop' as const, labelKey: 'settings.desktop', icon: Laptop, accent: '#6366f1' }] : []),
]
const availablePersonal = PERSONAL_SECTIONS.filter(({ id }) => hasAccountSettings || (id !== 'account' && id !== 'devices'))

const SYSTEM_SECTIONS: SettingsNavItem[] = [
  { id: 'library', labelKey: 'admin.simple.libraries', icon: FolderOpen, accent: 'var(--color-primary)' },
  { id: 'users', labelKey: 'admin.simple.family', icon: Users, accent: 'var(--color-playful)' },
  { id: 'storage', labelKey: 'admin.simple.storage', icon: HardDrive, accent: 'var(--color-accent)' },
  { id: 'playback', labelKey: 'admin.simple.playback', icon: MonitorPlay, accent: 'var(--color-playful-warm)' },
  { id: 'network', labelKey: 'admin.simple.network', icon: Wifi, accent: '#06b6d4' },
  { id: 'emby-api', labelKey: 'admin.simple.embyApiKeys', icon: KeyRound, accent: '#14b8a6' },
  { id: 'metadata', labelKey: 'admin.simple.metadataScraper', icon: Globe, accent: '#8b5cf6' },
  { id: 'danmaku', labelKey: 'admin.simple.danmaku', icon: MessageSquareText, accent: '#ec4899' },
  { id: 'rename-prompt', labelKey: 'renamePrompt.title', icon: FilePenLine, accent: 'var(--color-primary)' },
  { id: 'jav', labelKey: 'admin.simple.javSources', icon: Database, accent: '#f43f5e' },
  { id: 'translate', labelKey: 'admin.simple.aiTranslate', icon: Languages, accent: '#f97316' },
  { id: 'ai', labelKey: 'admin.simple.aiSettings', icon: Sparkles, accent: '#10b981' },
  { id: 'diagnostics', labelKey: 'admin.simple.diagnostics', icon: Stethoscope, accent: '#0ea5e9' },
  { id: 'error-logs', labelKey: 'admin.simple.errorLogs', icon: Bug, accent: '#ef4444' },
  { id: 'downloads', labelKey: 'about.downloads', icon: Download, accent: 'var(--color-accent)' },
  { id: 'ecosystem', labelKey: 'admin.simple.ecosystem', icon: Rocket, accent: 'var(--color-primary)' },
  { id: 'about', labelKey: 'admin.simple.about', icon: Info, accent: 'var(--color-accent)' },
]

interface SettingsWorkspaceProps {
  section: SettingsSectionId
  onSectionChange: (section: SettingsSectionId) => void
  onClose?: () => void
  variant?: 'modal' | 'page'
}

export default function SettingsWorkspace({
  section,
  onSectionChange,
  onClose,
  variant = 'modal',
}: SettingsWorkspaceProps) {
  const { t } = useTranslation()
  const manifest = useServerProfileStore((state) => state.manifest)
  const adultScraperAvailable = manifest?.capabilities?.adult_scraper?.available === true
  const canManage = useAuthStore(({ user }) => user?.role === 'admin' && !user.child_mode)
  const [libraryCount, setLibraryCount] = useState<number | null>(null)
  const [serverVersion, setServerVersion] = useState<string>('')
  const contentRef = useRef<HTMLDivElement>(null)

  const system = canManage && SYSTEM_SECTIONS.some(({ id }) => id === section)
  const sections = system
    ? SYSTEM_SECTIONS.filter(({ id }) => (id !== 'jav' && id !== 'translate') || adultScraperAvailable)
    : availablePersonal
  const activeMeta = sections.find((item) => item.id === section) ?? sections[0]
  const activeSection = activeMeta.id
  const activeTab = useRef<HTMLButtonElement>(null)
  const panelId = useId()

  const moveTab = (event: KeyboardEvent<HTMLElement>) => {
    const tabs = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="tab"]'))
    const index = tabs.indexOf(event.target as HTMLButtonElement)
    if (index < 0) return
    let next = index
    switch (event.key) {
      case 'Home': next = 0; break
      case 'End': next = tabs.length - 1; break
      case 'ArrowUp':
      case 'ArrowLeft': next = (index + tabs.length - 1) % tabs.length; break
      case 'ArrowDown':
      case 'ArrowRight': next = (index + 1) % tabs.length; break
      default: return
    }
    event.preventDefault()
    tabs[next].focus()
    tabs[next].click()
  }

  useEffect(() => {
    if (!system) return
    let active = true
    void adminApi
      .systemInfo()
      .then(({ data }) => {
        if (active && data.data?.version) {
          setServerVersion(data.data.version)
        }
      })
      .catch(() => {})
    return () => {
      active = false
    }
  }, [system])

  useEffect(() => {
    if (!system || activeSection === 'library' || libraryCount !== null) return
    let active = true
    void libraryApi
      .list()
      .then(({ data }) => {
        if (active) setLibraryCount((data.data || []).length)
      })
      .catch(() => {})
    return () => {
      active = false
    }
  }, [system, activeSection, libraryCount])

  useEffect(() => {
    contentRef.current?.scrollTo({ top: 0 })
    activeTab.current?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [activeSection])

  const openLinkedTab = (section: SettingsSectionId) => {
    onSectionChange(section)
    requestAnimationFrame(() => activeTab.current?.focus())
  }

  const versionText = serverVersion
    ? (serverVersion.startsWith('v') ? serverVersion : `v${serverVersion}`)
    : `v${webAppVersion}`

  return (
    <div
      className={`nv-settings-shell nv-settings-shell--${variant}`}
      style={{ '--nv-settings-accent': activeMeta.accent } as CSSProperties}
    >
      <header className="nv-settings-header">
        <div className="nv-settings-header-lead">
          <span className="nv-settings-emblem" aria-hidden="true">
            <SlidersHorizontal size={18} />
          </span>
          <h2 className="nv-settings-title">{t(canManage ? 'settings.title' : 'profile.title')}</h2>
        </div>
        {canManage && (
          <div className="nv-settings-scopes" role="group" aria-label={t('settings.title')}>
            <button type="button" aria-pressed={!system} onClick={() => system && onSectionChange(defaultPersonalSection)}>
              {t('profile.title')}
            </button>
            <button type="button" aria-pressed={system} onClick={() => !system && onSectionChange('library')}>
              {t('nav.admin')}
            </button>
          </div>
        )}
        {onClose && (
          <button
            type="button"
            onClick={onClose}
            className="nv-settings-close"
            aria-label={t('common.close')}
            title={t('common.close')}
          >
            <X size={17} aria-hidden="true" />
          </button>
        )}
      </header>

      <div className="nv-settings-body">
        <aside className="nv-settings-sidebar" aria-label={t(system ? 'nav.admin' : 'profile.title')}>
          <nav className="nv-settings-nav" role="tablist" data-personal={!system} onKeyDown={moveTab}>
            {sections.map(({ id, labelKey, icon: Icon, accent }) => {
              const isActive = id === activeSection
              return (
                <button
                  key={id}
                  ref={isActive ? activeTab : undefined}
                  type="button"
                  role="tab"
                  tabIndex={isActive ? 0 : -1}
                  aria-controls={panelId}
                  aria-selected={isActive}
                  onClick={() => onSectionChange(id)}
                  className={`nv-settings-nav-item${isActive ? ' is-active' : ''}`}
                  style={{ '--nv-item-accent': accent } as CSSProperties}
                >
                  <span className="nv-settings-nav-icon" aria-hidden="true">
                    <Icon size={15} />
                  </span>
                  <span className="nv-settings-nav-label">{t(labelKey)}</span>
                  {id === 'library' && libraryCount !== null && (
                    <span className="nv-settings-nav-badge">{libraryCount}</span>
                  )}
                </button>
              )
            })}
          </nav>

          {system && <div className="nv-settings-version">
            <span className="nv-settings-version-pill">
              <span className="nv-settings-version-dot" aria-hidden="true" />
              <span>{t('admin.currentVersion')}</span>
              <code>{versionText}</code>
            </span>
          </div>}
        </aside>

        <section
          id={panelId}
          ref={contentRef}
          className="nv-settings-content"
          role="tabpanel"
          aria-label={t(activeMeta.labelKey)}
        >
          <div key={activeSection === 'appearance' ? 'viewing' : activeSection} className="nv-settings-content-enter space-y-5">
            {system ? activeSection === 'about' ? (
              <NowenVideoAboutPanel version={versionText} onOpenEcosystem={() => openLinkedTab('ecosystem')} />
            ) : activeSection === 'downloads' ? (
              <NowenClientDownloads />
            ) : activeSection === 'rename-prompt' ? (
              <MediaRenamePromptPanel />
            ) : (
              <Suspense fallback={<div role="status">{t('common.loading')}</div>}>
                <SystemSettingsContent activeSection={activeSection} onSectionChange={onSectionChange} setLibraryCount={setLibraryCount} />
              </Suspense>
            ) : (
              <div className="nv-personal-settings">
                {activeSection === 'account' && <ProfilePage />}
                {(activeSection === 'viewing' || activeSection === 'appearance') && (
                  <ViewingPreferences appearance={activeSection === 'appearance'} />
                )}
                {activeSection === 'devices' && <LoginDevices onPair={onClose} />}
                {activeSection === 'desktop' && desktop.isDesktop && <DesktopSettingsPanel />}
              </div>
            )}
          </div>
        </section>
      </div>
    </div>
  )
}
