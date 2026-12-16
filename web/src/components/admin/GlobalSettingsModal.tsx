import { lazy, Suspense, useEffect } from 'react'
import { Loader2 } from 'lucide-react'
import { Modal } from '@/components/design-system'
import { useTranslation } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useSettingsModalStore } from '@/stores/settingsModal'

const SettingsWorkspace = lazy(() => import('@/components/admin/SettingsWorkspace'))

export default function GlobalSettingsModal() {
  const user = useAuthStore((state) => state.user)
  const { t } = useTranslation()
  const open = useSettingsModalStore((state) => state.open)
  const section = useSettingsModalStore((state) => state.section)
  const closeSettings = useSettingsModalStore((state) => state.closeSettings)
  const setSection = useSettingsModalStore((state) => state.setSection)

  // 跳转配对页或退出账号时，不能把设置弹窗带到下一个会话。
  useEffect(() => () => closeSettings(), [user?.id, closeSettings])

  if (!user || !open) return null

  return (
    <Modal
      open={open}
      onClose={closeSettings}
      size="xl"
      ariaLabel={t('settings.title')}
      className="nv-settings-modal-backdrop"
      panelClassName="nv-settings-modal-sheet"
    >
      <Suspense
        fallback={(
          <div className="flex min-h-[420px] items-center justify-center gap-2.5 text-sm text-[var(--nv-text-tertiary)]">
            <Loader2 size={18} className="animate-spin text-[var(--nv-action-primary)]" />
            <span>{t('common.loading')}</span>
          </div>
        )}
      >
        <SettingsWorkspace
          key={user.id}
          section={section}
          onSectionChange={setSection}
          onClose={closeSettings}
          variant="modal"
        />
      </Suspense>
    </Modal>
  )
}
