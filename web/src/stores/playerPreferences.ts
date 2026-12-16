import { useMemo } from 'react'
import { create } from 'zustand'
import { useAuthStore } from './auth'
import { parsePlayerPreferences, playerDefaults, type PlayerPreferences } from '@/utils/playerPreferences'

const useDevicePreferences = create<Record<string, PlayerPreferences>>(() => ({}))

function read(key: string) {
  try { return parsePlayerPreferences(localStorage.getItem(key)) }
  catch { return playerDefaults }
}

export function usePlayerPreferences() {
  const userId = useAuthStore(state => state.user?.id)
  const key = 'nowen-player-prefs:' + userId
  const saved = useDevicePreferences(state => state[key])
  const initial = useMemo(() => read(key), [key])
  const preferences = saved ?? initial
  function update(patch: Partial<PlayerPreferences>) {
    const next = { ...preferences, ...patch }
    try { localStorage.setItem(key, JSON.stringify(next)) }
    catch { return false }
    useDevicePreferences.setState({ [key]: next })
    return true
  }
  return { preferences, update }
}
