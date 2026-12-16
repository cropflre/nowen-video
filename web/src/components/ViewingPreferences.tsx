import { useEffect, useRef, useState } from 'react'
import { useAuthStore } from '@/stores/auth'
import { userApi } from '@/api'
import type { ViewingPreferences as Preferences } from '@/types'
import { Moon, Sun, Check } from 'lucide-react'
import { useTranslation } from '@/i18n'
import { useThemeStore } from '@/stores/theme'
import PlayerSettings from './player/PlayerSettings'
import LanguageSwitcher from '@/components/LanguageSwitcher'
import { Select } from '@/components/design-system'
import { useToast } from '@/components/Toast'

export function ViewingPreferenceBridge() {
  const userId = useAuthStore((state) => state.user?.id)
  const largeText = useAuthStore((state) => state.user?.viewing_preferences?.large_text ?? false)
  useEffect(() => {
    document.documentElement.dataset.largeText = largeText ? 'true' : 'false'
  }, [largeText])
  useEffect(() => {
    if (!userId) return
    let cancelled = false
    const initialUser = useAuthStore.getState().user
    void userApi.profile().then(({ data }) => {
      const store = useAuthStore.getState()
      if (!cancelled && data.data?.id === userId && store.user === initialUser) store.updateUser(data.data)
    }).catch(() => {})
    return () => { cancelled = true }
  }, [userId])
  return null
}

export default function ViewingPreferences({ appearance = false }: { appearance?: boolean }) {
  const { t } = useTranslation()
  const { theme, setTheme } = useThemeStore()
  const user = useAuthStore((state) => state.user)
  const toast = useToast()
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false)
  const savingRef = useRef(false)
  const preferences: Preferences = {
    large_text: user?.viewing_preferences?.large_text ?? false,
    subtitle_language: user?.viewing_preferences?.subtitle_language || 'auto',
    auto_play_next: user?.viewing_preferences?.auto_play_next ?? true,
  }
  const save = async (patch: Partial<Preferences>) => {
    if (!user || savingRef.current) return
    const previous = useAuthStore.getState().user
    if (previous?.id !== user.id) return
    const optimistic = { ...previous, viewing_preferences: { ...preferences, ...patch } }
    savingRef.current = true
    setSaved(false)
    setSaving(true)
    useAuthStore.getState().updateUser(optimistic)
    try {
      const response = await userApi.updateProfile({ viewing_preferences: { ...preferences, ...patch } })
      if (response.data.data?.id !== user.id) throw new Error('Missing updated profile')
      if (useAuthStore.getState().user?.id === user.id) {
        useAuthStore.getState().updateUser(response.data.data)
        setSaved(true)
      }
    } catch {
      if (useAuthStore.getState().user === optimistic) useAuthStore.getState().updateUser(previous)
      toast.error(t('settings.failed'))
    }
    finally { savingRef.current = false; setSaving(false) }
  }
  const status = (
    <p role="status" className="mt-3 text-xs text-[var(--nv-text-tertiary)]">
      {saving ? t('admin.saving') : saved ? t('settings.saved') : null}
    </p>
  )
  if (appearance) {
    return (
      <>
        <h3>{t('settings.appearance')}</h3>
        <div className="nv-preference-panel" aria-busy={saving}>
          <fieldset className="nv-settings-options">
            <legend>{t('settings.theme')}</legend>
            <div className="grid grid-cols-2 gap-3">
              {(['light', 'dark'] as const).map((mode) => {
                const Icon = mode === 'light' ? Sun : Moon
                return (
                  <label key={mode} className="nv-settings-choice nv-theme-choice">
                    <input type="radio" className="sr-only" name="theme" checked={theme === mode} onChange={() => setTheme(mode)} />
                    <span className="nv-theme-preview" data-mode={mode} aria-hidden="true">
                      <span /><span />
                    </span>
                    <Icon size={16} aria-hidden="true" />
                    {t('settings.' + mode)}
                    {theme === mode && <Check size={16} aria-hidden="true" />}
                  </label>
                )
              })}
            </div>
          </fieldset>
          <LanguageSwitcher />
          <label className="nv-preference-row">
            <span><strong>{t('settings.large')}</strong><small>{t('settings.largeHint')}</small></span>
            <input type="checkbox" role="switch" aria-label={t('settings.large')} checked={preferences.large_text} disabled={saving} onChange={(event) => void save({ large_text: event.target.checked })} />
          </label>
        </div>
        {status}
      </>
    )
  }

  return (
    <PlayerSettings language={preferences.subtitle_language} child={!!user?.child_mode}>
      <div className="nv-preference-panel nv-viewing-preferences" aria-busy={saving}>
        <label className="nv-preference-row">
          <span><strong>{t('settings.next')}</strong><small>{t(user?.child_mode ? 'settings.parent' : 'settings.nextHint')}</small></span>
          <input type="checkbox" role="switch" aria-label={t('settings.next')} checked={preferences.auto_play_next} disabled={saving || user?.child_mode} onChange={(event) => void save({ auto_play_next: event.target.checked })} />
        </label>
        <label className="nv-preference-row">
          <span><strong>{t('settings.subtitles')}</strong><small>{t('settings.subtitleHint')}</small></span>
          <Select aria-label={t('settings.subtitles')} className="!w-auto min-w-32" value={preferences.subtitle_language} disabled={saving} onChange={(event) => void save({ subtitle_language: event.target.value as Preferences['subtitle_language'] })}>
            {['auto', 'zh', 'en', 'ja', 'off'].map((value) => <option key={value} value={value}>{t('settings.subtitle.' + value)}</option>)}
          </Select>
        </label>
      </div>
      {(saving || saved) && status}
    </PlayerSettings>
  )
}
