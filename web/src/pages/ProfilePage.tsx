import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { AtSign, Key, Loader2, LogOut, Save, Shield, ChevronDown } from 'lucide-react'
import { useAuthStore } from '@/stores/auth'
import { authApi, userApi } from '@/api'
import { useToast } from '@/components/Toast'
import { useTranslation } from '@/i18n'
import { logoutDevice } from '@/utils/logoutDevice'
import { Button, Input, Tag } from '@/components/design-system'

export default function ProfilePage() {
  const { user, setAuth, updateUser } = useAuthStore()
  const navigate = useNavigate()
  const toast = useToast()
  const { t } = useTranslation()

  const [newUsername, setNewUsername] = useState(user?.username ?? '')
  const [savingUsername, setSavingUsername] = useState(false)
  const [oldPassword, setOldPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [changingPwd, setChangingPwd] = useState(false)

  const handleChangeUsername = async (event: React.FormEvent) => {
    event.preventDefault()
    const trimmed = newUsername.trim()
    if (trimmed.length < 3 || trimmed.length > 32) {
      toast.error(t('profile.usernameInvalid'))
      return
    }
    if (trimmed === user?.username) return

    setSavingUsername(true)
    try {
      const res = await userApi.updateProfile({ username: trimmed })
      const updatedUser = res.data.data
      if (res.data.token) setAuth(res.data.token, updatedUser)
      else updateUser(updatedUser)
      toast.success(t('profile.usernameChangeSuccess'))
    } catch (err: any) {
      if (err?.response?.status === 409) toast.error(t('profile.usernameTaken'))
      else toast.error(err?.response?.data?.error || t('profile.usernameChangeFailed'))
    } finally {
      setSavingUsername(false)
    }
  }

  const handleChangePassword = async (event: React.FormEvent) => {
    event.preventDefault()
    if (newPassword.length < 6) {
      toast.error(t('profile.passwordMinLength'))
      return
    }
    if (newPassword !== confirmPassword) {
      toast.error(t('profile.passwordMismatch'))
      return
    }

    setChangingPwd(true)
    try {
      const res = await authApi.changePassword(oldPassword, newPassword)
      const tokenData = res.data.data
      if (!tokenData?.token || !tokenData.user) {
        toast.error(res.data.message || t('profile.passwordChangeFailed'))
        return
      }
      setAuth(tokenData.token, { ...tokenData.user, must_change_pwd: false })
      toast.success(t('profile.passwordChangeSuccess'))
      setOldPassword('')
      setNewPassword('')
      setConfirmPassword('')
    } catch (err: any) {
      const errorMsg = err?.response?.data?.error
      if (err?.response?.status === 401) toast.error(t('profile.passwordVerifyFailed'))
      else toast.error(errorMsg || t('profile.passwordChangeFailed'))
    } finally {
      setChangingPwd(false)
    }
  }

  const handleLogout = async () => {
    const confirmed = await logoutDevice()
    if (!useAuthStore.getState().isAuthenticated) navigate('/login')
    if (!confirmed && !useAuthStore.getState().isAuthenticated) toast.info('已在本机退出。需要撤销其他登录时，请在“登录设备”中操作。')
  }

  return (
    <>
      <h3>{t('settings.account')}</h3>
      <div className="nv-profile-page nv-preference-panel">
        <section className="flex items-center gap-4">
          <div className="grid h-12 w-12 shrink-0 place-items-center rounded-2xl bg-gradient-to-br from-indigo-500 to-violet-500 text-lg font-bold text-white">
            {user?.username?.charAt(0).toUpperCase()}
          </div>
          <div className="min-w-0 flex-1">
            <h2 className="truncate text-base font-semibold text-[var(--nv-text-primary)]">{user?.username}</h2>
            <div className="mt-1.5 flex flex-wrap items-center gap-2">
              <Tag>
                <Shield size={11} aria-hidden="true" />
                {t(user?.child_mode ? 'profile.roleChild' : user?.role === 'admin' ? 'profile.roleAdmin' : 'profile.roleUser')}
              </Tag>
              {user?.created_at && (
                <span className="text-[11px] text-[var(--nv-text-tertiary)]">
                  {t('profile.registeredAt', { date: new Date(user.created_at).toLocaleDateString() })}
                </span>
              )}
            </div>
          </div>
        </section>

        <details className="nv-account-editor">
          <summary>
            <AtSign size={17} aria-hidden="true" />
            {t('profile.updateUsername')}
            <ChevronDown size={16} className="ml-auto" aria-hidden="true" />
          </summary>
          <p className="mt-2 text-sm text-[var(--nv-text-tertiary)]">{t('profile.usernameHint')}</p>
          <form onSubmit={handleChangeUsername} className="mt-4 max-w-lg space-y-3">
            <FormField label={t('profile.username')} htmlFor="profile-username">
              <Input
                id="profile-username"
                type="text"
                value={newUsername}
                onChange={(event) => setNewUsername(event.target.value)}
                placeholder={t('profile.usernamePlaceholder')}
                minLength={3}
                maxLength={32}
                required
                autoComplete="username"
              />
            </FormField>
            <Button
              type="submit"
              variant="primary"
              loading={savingUsername}
              disabled={!newUsername.trim() || newUsername.trim() === user?.username}
            >
              {savingUsername ? <Loader2 size={15} className="animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <Save size={15} aria-hidden="true" />}
              {t('profile.saveUsername')}
            </Button>
          </form>
        </details>

        <details className="nv-account-editor">
          <summary>
            <Key size={17} aria-hidden="true" />
            {t('profile.changePassword')}
            <ChevronDown size={16} className="ml-auto" aria-hidden="true" />
          </summary>
          <p className="mt-2 text-sm text-[var(--nv-text-tertiary)]">{t('profile.passwordHint')}</p>
          <form onSubmit={handleChangePassword} className="mt-4 max-w-lg space-y-3">
            <FormField label={t('profile.currentPassword')} htmlFor="profile-current-password">
              <Input
                id="profile-current-password"
                type="password"
                value={oldPassword}
                onChange={(event) => setOldPassword(event.target.value)}
                placeholder={t('profile.currentPasswordPlaceholder')}
                required
                autoComplete="current-password"
              />
            </FormField>
            <FormField label={t('profile.newPassword')} htmlFor="profile-new-password">
              <Input
                id="profile-new-password"
                type="password"
                value={newPassword}
                onChange={(event) => setNewPassword(event.target.value)}
                placeholder={t('profile.newPasswordPlaceholder')}
                required
                minLength={6}
                autoComplete="new-password"
              />
            </FormField>
            <FormField label={t('profile.confirmPassword')} htmlFor="profile-confirm-password">
              <Input
                id="profile-confirm-password"
                type="password"
                value={confirmPassword}
                onChange={(event) => setConfirmPassword(event.target.value)}
                placeholder={t('profile.confirmPasswordPlaceholder')}
                required
                minLength={6}
                autoComplete="new-password"
              />
            </FormField>
            <Button type="submit" variant="primary" loading={changingPwd} disabled={!oldPassword || !newPassword}>
              {changingPwd ? <Loader2 size={15} className="animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <Save size={15} aria-hidden="true" />}
              {t('profile.verifyAndChange')}
            </Button>
          </form>
        </details>

        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="text-sm text-[var(--nv-text-tertiary)]">{t('profile.logoutHint')}</p>
          <Button type="button" variant="danger" onClick={handleLogout}>
            <LogOut size={15} aria-hidden="true" />
            {t('profile.logout')}
          </Button>
        </div>
      </div>
    </>
  )
}

function FormField({ label, htmlFor, children }: { label: string; htmlFor: string; children: React.ReactNode }) {
  return (
    <div className="space-y-1.5">
      <label htmlFor={htmlFor} className="block text-[11px] font-medium uppercase tracking-[0.07em] text-[var(--nv-text-tertiary)]">{label}</label>
      {children}
    </div>
  )
}
