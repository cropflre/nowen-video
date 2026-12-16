import { Check } from 'lucide-react'
import { SUPPORTED_LOCALES, useTranslation } from '@/i18n'

export default function LanguageSwitcher() {
  const { locale, setLocale, t } = useTranslation()
  return (
    <fieldset className="nv-settings-options">
      <legend>{t('settings.language')}</legend>
      <div className="grid gap-2 sm:grid-cols-3">
        {SUPPORTED_LOCALES.map(({ code, flag, name }) => (
          <label key={code} className="nv-settings-choice" lang={code}>
            <input type="radio" className="sr-only" name="language" checked={locale === code} onChange={() => setLocale(code)} />
            <span aria-hidden="true">{flag}</span>
            {name}
            {locale === code && <Check size={16} aria-hidden="true" />}
          </label>
        ))}
      </div>
    </fieldset>
  )
}
