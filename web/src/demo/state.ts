import type { Comment, Favorite, Playlist, ViewingPreferences, WatchHistory } from '@/types'
import { demoDuration, films, mediaById } from './catalog'
import { demoUser } from './settings'

interface DemoState {
  favorites: Favorite[]
  history: WatchHistory[]
  playlists: Playlist[]
  comments: Comment[]
  preferences: Partial<ViewingPreferences>
}

const storageKey = 'nowen-video-demo-data-v1'
const sampleFilm = films.find((film) => film.id === 'oscar-070') ?? films[0]
const sample: WatchHistory = {
  id: sampleFilm.id, media_id: sampleFilm.id, media: sampleFilm, user_id: demoUser.id,
  position: 8, duration: demoDuration, completed: false, updated_at: '2026-12-01T10:00:00Z',
}
const initialState: DemoState = { favorites: [], history: [sample], playlists: [], comments: [], preferences: {} }
let state = initialState

export function readDemoState(): DemoState {
  try {
    const saved = localStorage.getItem(storageKey)
    if (saved) state = { ...initialState, ...JSON.parse(saved) }
  } catch {
    // Keep this tab usable when storage is unavailable.
  }
  return state
}

export function updateDemoState(patch: Partial<DemoState>) {
  state = { ...readDemoState(), ...patch }
  try {
    localStorage.setItem(storageKey, JSON.stringify(state))
  } catch {
    // The in-memory state still tracks this visit.
  }
}

export function saveDemoProgress(id: string, position: number, duration: number) {
  const media = mediaById.get(id)
  if (!media || !Number.isFinite(position) || !Number.isFinite(duration) || duration <= 0) return
  const next: WatchHistory = {
    id, media_id: id, media, user_id: demoUser.id, position: Math.min(Math.max(position, 0), duration),
    duration, completed: position >= duration * 0.95, updated_at: new Date().toISOString(),
  }
  updateDemoState({ history: [next, ...readDemoState().history.filter((item) => item.media_id !== id)] })
}
