import { useLocation, useNavigate } from 'react-router-dom'
import SettingsWorkspace from '@/components/admin/SettingsWorkspace'
import { resolveSettingsSection, type SettingsSectionId } from '@/stores/settingsModal'

export default function AdminPage() {
  const { hash } = useLocation()
  const navigate = useNavigate()
  const section = resolveSettingsSection(hash)

  const handleSectionChange = (next: SettingsSectionId) => {
    navigate(`#${next}`, { replace: true })
  }

  return (
    <div className="nv-admin-page">
      <SettingsWorkspace
        section={section}
        onSectionChange={handleSectionChange}
        variant="page"
      />
    </div>
  )
}
