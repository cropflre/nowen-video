import { useState } from 'react'
import { useTranslation } from '@/i18n'
import { Bug, Database, ChevronRight, MonitorPlay } from 'lucide-react'
import type { User } from '@/types'
import type { SettingsSectionId } from '@/stores/settingsModal'
import AdminLibraries from '@/components/admin/AdminLibraries'
import AdvancedSystemSettings from '@/components/admin/AdvancedSystemSettings'
import AITab from '@/components/admin/AITab'
import AITranslateTab from '@/components/admin/AITranslateTab'
import { AdminPanel } from '@/components/admin/AdminPrimitives'
import EmbyApiKeysPanel from '@/components/admin/EmbyApiKeysPanel'
import ErrorLogsPanel from '@/components/admin/ErrorLogsPanel'
import MetadataSettings from '@/components/admin/MetadataSettings'
import DanmakuSettings from '@/components/admin/DanmakuSettings'
import NowenEcosystemPanel from '@/components/admin/NowenEcosystemPanel'
import NetworkProxyTab from '@/components/admin/NetworkProxyTab'
import StorageTab from '@/components/admin/StorageTab'
import UsersTab from '@/components/admin/UsersTab'
import JavBrowserExtensionPanel from '@/components/jav/JavBrowserExtensionPanel'
import JavSourceSettings from '@/components/jav/JavSourceSettings'
import FamilyInvite from '@/components/FamilyInvite'

interface Props {
  activeSection: SettingsSectionId
  onSectionChange: (section: SettingsSectionId) => void
  setLibraryCount: (count: number) => void
}

export default function SystemSettingsContent({ activeSection, onSectionChange, setLibraryCount }: Props) {
  const { t } = useTranslation()
  const [users, setUsers] = useState<User[]>([])
  return (
    <>
      {activeSection === 'library' && (
        <AdminLibraries onCountChange={setLibraryCount} />
      )}
      {activeSection === 'users' && (
        <>
          <FamilyInvite />
          <UsersTab users={users} setUsers={setUsers} />
        </>
      )}
      {activeSection === 'storage' && (
        <>
          <StorageTab />
          <AdvancedSystemSettings section="storage" />
        </>
      )}
      {activeSection === 'playback' && (
        <>
          <button type="button" className="nv-player-engine" onClick={() => onSectionChange('viewing')}>
            <MonitorPlay size={16} />{t('settings.viewing')}<ChevronRight size={14} />
          </button>
          <AdvancedSystemSettings section="playback" />
        </>
      )}
      {activeSection === 'network' && <NetworkProxyTab />}
      {activeSection === 'emby-api' && <EmbyApiKeysPanel />}
      {activeSection === 'metadata' && (
        <MetadataSettings onOpenNetwork={() => onSectionChange('network')} />
      )}
      {activeSection === 'danmaku' && (
        <DanmakuSettings onOpenNetwork={() => onSectionChange('network')} />
      )}
      {activeSection === 'jav' && (
        <>
          <JavBrowserExtensionPanel />
          <AdminPanel
            title="JAV 数据源与联网设置"
            description="配置番号刮削数据源、单源连通测试、网络代理、站点 Cookie 与定时补刮。"
            icon={<Database size={17} aria-hidden="true" />}
          >
            <JavSourceSettings />
          </AdminPanel>
        </>
      )}
      {activeSection === 'translate' && (
        <AITranslateTab
          onOpenAISettings={() => onSectionChange('ai')}
          onOpenNetworkSettings={() => onSectionChange('network')}
        />
      )}
      {activeSection === 'ai' && <AITab />}
      {activeSection === 'ecosystem' && <NowenEcosystemPanel />}
      {activeSection === 'diagnostics' && (
        <>
          <button type="button" className="nv-player-engine" onClick={() => onSectionChange('error-logs')}>
            <Bug size={16} />{t('admin.simple.errorLogs')}<ChevronRight size={14} />
          </button>
          <AdvancedSystemSettings section="diagnostics" />
        </>
      )}
      {activeSection === 'error-logs' && <ErrorLogsPanel />}
    </>
  )
}
