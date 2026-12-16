import { create } from 'zustand'
import { javCatalogApi, type JavTranslatePrefs } from '@/api/jav'

const DEFAULT_PREFS: JavTranslatePrefs = {
  title_enabled: true,
  title_auto: false,
  series_enabled: true,
  series_auto: false,
  engine: 'auto',
}

interface JavTranslatePrefsState {
  prefs: JavTranslatePrefs
  loaded: boolean
  loading: boolean
  revision: number
  load: (force?: boolean) => Promise<void>
  applyPrefs: (next: Partial<JavTranslatePrefs>) => void
  bumpRevision: () => void
}

export const useJavTranslatePrefsStore = create<JavTranslatePrefsState>((set, get) => ({
  prefs: DEFAULT_PREFS,
  loaded: false,
  loading: false,
  revision: 0,
  load: async (force = false) => {
    const state = get()
    if (state.loading || (state.loaded && !force)) return
    set({ loading: true })
    try {
      const res = await javCatalogApi.getTranslatePrefs()
      if (res.data?.data) {
        set({ prefs: { ...DEFAULT_PREFS, ...res.data.data }, loaded: true })
      } else {
        set({ loaded: true })
      }
    } catch {
      set({ loaded: true })
    } finally {
      set({ loading: false })
    }
  },
  applyPrefs: (next) =>
    set((state) => ({
      prefs: { ...state.prefs, ...next },
      loaded: true,
    })),
  bumpRevision: () => set((state) => ({ revision: state.revision + 1 })),
}))
