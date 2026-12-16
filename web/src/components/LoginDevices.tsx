import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { ChevronDown, ChevronUp } from 'lucide-react'
import { authApi, type LoginDevice } from '@/api/auth'
import { useAuthStore } from '@/stores/auth'
import { useDialog } from '@/components/Dialog'
import { useToast } from '@/components/Toast'
import { useTranslation } from '@/i18n'
import { Button, Tag } from '@/components/design-system'

const DEFAULT_VISIBLE_DEVICES = 3

export default function LoginDevices({ onPair }: { onPair?: () => void }) {
  const { t, locale } = useTranslation()
  const [devices, setDevices] = useState<LoginDevice[]>([])
  const [currentID, setCurrentID] = useState('')
  const [loading, setLoading] = useState(true)
  const [failed, setFailed] = useState(false)
  const [busy, setBusy] = useState(false)
  const [expanded, setExpanded] = useState(false)
  const token = useAuthStore(state => state.token)
  const request = useRef(0)
  const pending = useRef(false)
  const dialog = useDialog()
  const toast = useToast()

  const load = useCallback(async () => {
    const generation = ++request.current
    setLoading(true); setFailed(false)
    try { const { data } = await authApi.devices(); if (generation === request.current) { setDevices(data.data || []); setCurrentID(data.current_id || '') } }
    catch { if (generation === request.current) setFailed(true) }
    finally { if (generation === request.current) setLoading(false) }
  }, [])

  useEffect(() => { void load(); return () => { request.current++ } }, [load, token])

  const revoke = async (device?: LoginDevice) => {
    if (pending.current) return
    pending.current = true
    try {
      if (!await dialog.confirm({
        title: t(device ? 'settings.device.oneTitle' : 'settings.device.allTitle'),
        message: device ? t('settings.device.oneHint', { name: device.name }) : t('settings.device.allHint'),
        confirmText: t('settings.device.confirm'),
        variant: 'warning',
      })) return
      setBusy(true)
      if (device) await authApi.revokeDevice(device.id)
      else await authApi.revokeAllDevices()
      if (!device || device.id === currentID) useAuthStore.getState().logout()
      else { toast.success(t('settings.device.success')); await load() }
    } catch { toast.error(t('settings.device.failed')) }
    finally { pending.current = false; setBusy(false) }
  }

  // 当前设备置顶，其余按原有顺序排列，默认只展示前 3 台避免列表过长
  const sortedDevices = useMemo(() => {
    if (!currentID) return devices
    const current = devices.filter(d => d.id === currentID)
    const others = devices.filter(d => d.id !== currentID)
    return [...current, ...others]
  }, [devices, currentID])

  const hiddenCount = Math.max(0, sortedDevices.length - DEFAULT_VISIBLE_DEVICES)
  const visibleDevices = expanded ? sortedDevices : sortedDevices.slice(0, DEFAULT_VISIBLE_DEVICES)

  return (
    <>
      <h3>{t('settings.devices')}</h3>
      <p>{t('settings.devicesHint')}</p>
      <div className="nv-preference-panel">
        <div className="flex flex-wrap items-center gap-2">
          <Link to="/pair" onClick={onPair} className="nv-button nv-button--sm" data-variant="primary">{t('settings.device.pair')}</Link>
          {!loading && !failed && sortedDevices.length > 0 && (
            <Button size="sm" variant="secondary" disabled={busy} onClick={() => void revoke()}>
              {t('settings.device.all')}{sortedDevices.length > 1 ? ` (${sortedDevices.length})` : ''}
            </Button>
          )}
        </div>

        {loading ? (
          <p className="text-sm text-[var(--nv-text-tertiary)]">{t('common.loading')}</p>
        ) : failed ? (
          <div role="alert" className="flex items-center gap-2 text-sm">
            {t('settings.device.error')}
            <Button size="sm" onClick={() => void load()}>{t('settings.device.retry')}</Button>
          </div>
        ) : (
          <>
            {!currentID && (
              <p className="text-sm text-[var(--nv-text-tertiary)]">
                {t('settings.device.legacy')}
              </p>
            )}
            <ul className="divide-y divide-[var(--nv-border-subtle)]">
              {visibleDevices.map(device => {
                const isCurrent = device.id === currentID
                return (
                  <li key={device.id} className="flex flex-wrap items-center justify-between gap-3 py-2.5">
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <strong className="text-sm font-medium text-[var(--nv-text-primary)]">{device.name}</strong>
                        {isCurrent && <Tag tone="brand">{t('settings.device.current')}</Tag>}
                      </div>
                      <p className="text-xs text-[var(--nv-text-tertiary)]">
                        {t('settings.device.last', { time: new Date(device.last_seen_at).toLocaleString(locale) })}
                      </p>
                    </div>
                    <Button size="sm" variant="ghost" disabled={busy} onClick={() => void revoke(device)} aria-label={t('settings.device.logoutName', { name: device.name })}>
                      {t('settings.device.logout')}
                    </Button>
                  </li>
                )
              })}
            </ul>
            {hiddenCount > 0 && (
              <Button type="button" variant="ghost" size="sm" onClick={() => setExpanded(v => !v)}>
                {expanded ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
                {expanded ? t('settings.device.less') : t('settings.device.more', { count: hiddenCount })}
              </Button>
            )}
          </>
        )}
      </div>
    </>
  )
}
