import { useState, type KeyboardEvent, type ReactNode } from 'react'
import { RotateCcw } from 'lucide-react'
import { streamApi } from '@/api/stream'
import { Select } from '@/components/design-system'
import { useToast } from '@/components/Toast'
import { useTranslation } from '@/i18n'
import { desktop } from '@/platform/desktop/bridge'
import { usePlayerPreferences } from '@/stores/playerPreferences'
import { browserPlayers, browserPlayerNames } from '@/utils/browserPlayer'
import { bindingKey, defaultBindings, downloadLanguages, keyLabel, playerActions, playerDefaults, seekSteps, validBinding, type PlayerAction, type PlayerPreferences } from '@/utils/playerPreferences'

const tabs = desktop.isDesktop ? ['basic', 'web', 'mpv', 'keys'] : ['basic', 'web', 'keys']

export default function PlayerSettings({ language, child, children }: {
  language: string
  child: boolean
  children: ReactNode
}) {
  const { t } = useTranslation()
  const label = (name: string) => t('playerPrefs.' + name)
  const toast = useToast()
  const [tab, setTab] = useState('basic')
  const [recording, setRecording] = useState<PlayerAction | null>(null)
  const [error, setError] = useState('')
  const { preferences: prefs, update, player, allowSystem } = usePlayerPreferences()
  const apps = browserPlayers(navigator.userAgent, navigator.maxTouchPoints)
  const app = prefs.browserPlayer !== 'auto' && apps.includes(prefs.browserPlayer) ? prefs.browserPlayer : 'auto'
  const [code, setCode] = useState('')
  const [pairState, setPairState] = useState<'checking' | 'offline' | ''>('')
  const save = (patch: Partial<PlayerPreferences>) => {
    if (!update(patch)) toast.error(t('settings.failed'))
  }
  const pair = async () => {
    setPairState('checking')
    const online = await streamApi.helperOnline(code).catch(() => false)
    if (online) { save({ helperCode: code }); setCode('') }
    setPairState(online ? '' : 'offline')
  }
  const mpv = tab === 'mpv'
  const volume = mpv ? 'mpvVolume' : 'webVolume'
  const languages = downloadLanguages(language, prefs.traditional)
  const allowDownload = !child && !['demo', 'cloudflare'].includes(import.meta.env.MODE)

  const toggle = (key: 'webResume' | 'mpvResume' | 'mpvFullscreen' | 'mpvOnTop' | 'showHints' | 'showMode' | 'autoDownload', name: string, hint?: string, disabled = false) => (
    <label className="nv-preference-row">
      <span><strong>{label(name)}</strong>{hint && <small>{hint}</small>}</span>
      <input type="checkbox" role="switch" aria-label={label(name)} checked={!disabled && prefs[key]} disabled={disabled}
        onChange={event => save({ [key]: event.target.checked })} />
    </label>
  )
  const record = (event: KeyboardEvent, action: PlayerAction) => {
    if (recording !== action || event.key === 'Tab') return
    event.preventDefault()
    event.stopPropagation()
    if (event.key === 'Escape') { setRecording(null); setError(''); return }
    const key = bindingKey(event.key)
    if (event.altKey || event.ctrlKey || event.metaKey || event.nativeEvent.isComposing || !validBinding(key)) {
      setError(label('invalid'))
      return
    }
    const conflict = playerActions.find(other => other !== action && prefs.bindings[other] === key)
    if (conflict) { setError(t('playerPrefs.conflict', { action: label(conflict) })); return }
    save({ bindings: { ...prefs.bindings, [action]: key } })
    setRecording(null)
    setError('')
  }

  return (
    <div className="nv-player-settings">
      <div className="nv-player-tabs" role="group" aria-label={t('settings.viewing')}>
        {tabs.map(id => <button type="button" key={id} aria-pressed={tab === id} onClick={() => setTab(id)}>{label(id)}</button>)}
      </div>
      {tab === 'basic' && <>
        <div className="nv-preference-panel">
          <div className="nv-preference-row">
            <span>
              <strong>{label('default')}</strong>
              <small>{label(player === 'system' ? (desktop.isDesktop ? 'systemDesktop' : 'systemBrowser') : 'desktopHint')}</small>
              {player === 'system' && <small>{label('systemLimits')}</small>}
            </span>
            <Select className="!w-auto" aria-label={label('default')} value={player} disabled={!desktop.isDesktop && !allowSystem}
              onChange={event => save({ defaultPlayer: event.target.value as PlayerPreferences['defaultPlayer'] })}>
              {desktop.isDesktop && <option value="mpv">{label('mpv')}</option>}
              <option value="web">{label('web')}</option>
              {allowSystem && <option value="system">{label('system')}</option>}
            </Select>
          </div>
          {player === 'system' && !desktop.isDesktop && <label className="nv-preference-row">
            <span><strong>{label('browserApp')}</strong><small>{label('appHint')}</small></span>
            <Select className="!w-auto" aria-label={label('browserApp')} value={app}
              onChange={event => save({ browserPlayer: event.target.value as PlayerPreferences['browserPlayer'] })}>
              <option value="auto">{label(prefs.helperCode ? 'useHelper' : 'chooseApp')}</option>
              {apps.map(id => <option key={id} value={id}>{id === 'android' ? label('system') : browserPlayerNames[id]}</option>)}
            </Select>
          </label>}
          {player === 'system' && !desktop.isDesktop && app === 'auto' && <div className="nv-preference-row">
            <span>
              <strong>{label('helper')}</strong>
              <small>{prefs.helperCode ? label('paired') : t('playerPrefs.pairHint', { origin: window.location.origin })}</small>
              {pairState === 'offline' && <small role="alert">{label('offline')}</small>}
            </span>
            {prefs.helperCode
              ? <button type="button" className="nv-player-engine" onClick={() => { save({ helperCode: '' }); setCode('') }}>{label('unpair')}</button>
              : <div className="flex max-w-full flex-wrap items-center gap-2">
                <input aria-label={label('code')} placeholder={label('code')} autoComplete="off" spellCheck={false}
                  className="nv-player-code" type="password" value={code} disabled={pairState === 'checking'}
                  onChange={e => { setCode(e.target.value.toUpperCase().replace(/[\s-]/g, '')); setPairState('') }} />
                <button type="button" className="nv-player-engine disabled:opacity-50" onClick={pair}
                  disabled={pairState === 'checking' || !/^[A-Z2-7]{16}$/.test(code)}>
                  {label(pairState === 'checking' ? 'checking' : 'pair')}
                </button>
              </div>}
          </div>}
        </div>
        {player === 'system' && <h3 className="mt-5 text-sm font-semibold">{label('builtIn')}</h3>}
        {children}
        {allowDownload && <div className="nv-preference-panel">
          {toggle('autoDownload', 'download', label(language === 'off' ? 'offHint' : 'downloadHint'), language === 'off')}
          {prefs.autoDownload && languages.length > 0 && <label className="nv-preference-row">
            <span><strong>{label('preferred')}</strong><small>{label(languages.length === 2 ? 'fallback' : 'follow')}</small></span>
            {languages.length === 2 ? (
              <Select className="!w-auto" aria-label={label('preferred')} value={languages[0]} onChange={event => save({ traditional: event.target.value === 'zh-TW' })}>
                <option value="zh-CN">简体中文</option>
                <option value="zh-TW">繁體中文</option>
              </Select>
            ) : <span className="text-right">{t('settings.subtitle.' + language)}</span>}
          </label>}
        </div>}
      </>}
      {(mpv || tab === 'web') && <>
        <div className="nv-preference-panel">
          {toggle(mpv ? 'mpvResume' : 'webResume', 'resume', label('resumeHint'))}
          <label className="nv-preference-row">
            <span><strong>{label('volume')}</strong></span>
            <input type="range" min="0" max="100" value={prefs[volume]} aria-label={label('volume')} aria-valuetext={prefs[volume] + '%'}
              onChange={event => save({ [volume]: event.target.valueAsNumber })} />
            <output className="w-11 text-right tabular-nums">{prefs[volume]}%</output>
          </label>
          {mpv && toggle('mpvFullscreen', 'startFullscreen')}
          {mpv && toggle('mpvOnTop', 'top', label('topHint'))}
          {!mpv && toggle('showMode', 'showMode')}
          {!mpv && toggle('showHints', 'hints', label('hintsHint'))}
        </div>
        <button type="button" className="nv-player-reset" onClick={() => save(mpv
          ? { mpvVolume: playerDefaults.mpvVolume, mpvFullscreen: true, mpvResume: true, mpvOnTop: false }
          : { webVolume: playerDefaults.webVolume, webResume: true, showHints: false, showMode: true })}>
          <RotateCcw size={14} />{label('reset')}
        </button>
      </>}
      {tab === 'keys' && <>
        <div className="nv-preference-panel">
          <label className="nv-preference-row">
            <span><strong>{label('step')}</strong><small>{label('keysHint')}</small></span>
            <Select className="!w-auto" aria-label={label('step')} value={prefs.seekStep} onChange={event => save({ seekStep: Number(event.target.value) })}>
              {seekSteps.map(value => <option key={value} value={value}>{t('playerPrefs.seconds', { value })}</option>)}
            </Select>
          </label>
          <div className="nv-player-keys">
            {playerActions.map(action => (
              <div key={action}>
                <span>{label(action)}</span>
                <button type="button" aria-label={label(action)} aria-pressed={recording === action}
                  onClick={() => { setError(''); setRecording(recording === action ? null : action) }}
                  onBlur={() => { setRecording(null); setError('') }}
                  onKeyDown={event => record(event, action)}>
                  {recording === action ? label('press') : keyLabel(prefs.bindings[action])}
                </button>
                {recording === action && error && <small role="alert">{error}</small>}
              </div>
            ))}
          </div>
        </div>
        <button type="button" className="nv-player-reset" onClick={() => save({ bindings: defaultBindings, seekStep: playerDefaults.seekStep })}>
          <RotateCcw size={14} />{label('reset')}
        </button>
      </>}
      <p className="nv-player-storage">{label(tab === 'basic' ? 'account' : 'local')}</p>
    </div>
  )
}
