import { useMemo } from 'react'
import { create } from 'zustand'
import { useAuthStore } from './auth'
import { desktop } from '@/platform/desktop/bridge'
import { resolvePlayer, parsePlayerPreferences, playerDefaults, type PlayerPreferences } from '@/utils/playerPreferences'

const useDevicePreferences = create<Record<string, PlayerPreferences>>(() => ({}))

function read(key: string) {
  try { return parsePlayerPreferences(localStorage.getItem(key)) }
  catch { return playerDefaults }
}

export function usePlayerPreferences() {
  const userId = useAuthStore(state => state.user?.id)
  const child = useAuthStore(state => state.user?.child_mode ?? false)
  const key = 'nowen-player-prefs:' + userId
  const saved = useDevicePreferences(state => state[key])
  const initial = useMemo(() => read(key), [key])
  const preferences = saved ?? initial
  function update(patch: Partial<PlayerPreferences>) {
    const next = { ...(useDevicePreferences.getState()[key] ?? preferences), ...patch }
    try { localStorage.setItem(key, JSON.stringify(next)) }
    catch { return false }
    useDevicePreferences.setState({ [key]: next })
    return true
  }
  const allowSystem = !!userId && !child && !['demo', 'cloudflare'].includes(import.meta.env.MODE)
  const player = resolvePlayer(preferences.defaultPlayer, desktop.isDesktop, allowSystem)
  return { preferences, update, player, allowSystem }
}
