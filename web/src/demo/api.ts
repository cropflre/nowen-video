import { AxiosError, AxiosHeaders, type AxiosAdapter } from 'axios'
import type { PlaybackPlan } from '@/api/stream'
import type { Comment, MediaPlayInfo, Playlist, ViewingPreferences } from '@/types'
import { collection, demoDuration, episodes, films, legacyFilms, libraries, mediaById, mixedCatalog, oscarLibrary, railway } from './catalog'
import { filmCredits, peopleById } from './oscars'
import { demoUser } from './settings'
import { readDemoState, saveDemoProgress, updateDemoState } from './state'

const collectionMedia = [legacyFilms[0], legacyFilms[2]]
const collectionDetail = { collection, media: collectionMedia.map((media) => ({ ...media, is_current: false })) }
const emptyList = { data: [] }

export const demoAdapter: AxiosAdapter = async (config) => {
  const method = config.method?.toLowerCase() || 'get'
  const { pathname, searchParams } = new URL(config.url || '/', location.origin)
  const [, resource, id, action, extra, tail] = pathname.split('/')
  const params = config.params || Object.fromEntries(searchParams)
  const query = String(params.q || '').trim().toLowerCase()
  const input = typeof config.data === 'string' ? JSON.parse(config.data) : (config.data || {})
  const media = mediaById.get(id)
  const { history, favorites, playlists, preferences, comments } = readDemoState()
  const profile = { ...demoUser, viewing_preferences: preferences }
  const page = Math.max(1, Number(params.page) || 1)
  const size = Math.max(1, Number(params.size) || 20)
  const limit = Number(params.limit) || 20
  const slice = <T,>(items: T[]) => items.slice((page - 1) * size, page * size)
  const paginate = <T,>(items: T[]) => ({ data: slice(items), total: items.length, page, size })
  const reply = (data: unknown, status = 200) => ({ data, status, statusText: String(status), headers: new AxiosHeaders(), config })
  const fail = (status: number, error: string): never => {
    throw new AxiosError(error, AxiosError.ERR_BAD_REQUEST, config, undefined, reply({ error }, status))
  }

  if (method === 'get') {
    switch (pathname) {
      case '/capabilities': return reply({ data: { schema_version: 1, profile: 'lite', capabilities: {} } })
      case '/health': return reply({ status: 'ok', version: 'demo', server_name: 'Nowen Video Demo' })
      case '/libraries': return reply({ data: libraries })
      case '/media/recent/mixed': return reply({ data: mixedCatalog.slice(0, limit) })
      case '/media/continue': return reply({ data: history.filter((item) => !item.completed).slice(0, limit) })
      case '/media/mixed': {
        const all = mixedCatalog.filter((item) => {
          const record = item.media || item.series!
          return (!params.library_id || record.library_id === params.library_id)
            && (!params.genre || record.genres.split(',').includes(params.genre))
            && (!params.year || record.year === Number(params.year))
        })
        const filtered = all.filter((item) => !params.type || params.type === 'all' || item.type === params.type)
        return reply({ ...paginate(filtered), movie_count: all.filter((item) => item.type === 'movie').length, series_count: all.filter((item) => item.type === 'series').length })
      }
      case '/series':
        return reply(paginate(params.library_id === railway.library_id ? [railway] : []))
      case '/search/mixed': {
        const matches = (item: typeof films[number]) =>
          [item.title, item.orig_title, item.genres, item.overview, item.tagline].some((value) => value.toLowerCase().includes(query))
        const movies = films.filter(matches)
        return reply({ media: slice(movies), series: [], media_total: movies.length, series_total: 0, page, size })
      }
      case '/persons/search': {
        const people = Array.from(peopleById.values()).filter((person) =>
          [person.name, person.orig_name].some((name) => name.toLowerCase().includes(query)),
        )
        return reply({ data: query ? people.slice(0, limit) : [] })
      }
      case '/recommend':
        return reply({ data: films.slice(0, limit).map((film) => ({ media: film, score: 0, reason: film.tagline })) })
      case '/collections': return reply(paginate(!params.library_id || params.library_id === libraries[0].id ? [collection] : []))
      case '/collections/search': return reply({ data: collection.name.includes(String(params.keyword || '')) ? [collection] : [] })
      case '/collections/demo-collection': return reply({ data: collectionDetail })
      case '/users/me': return reply({ data: profile })
      case '/users/me/favorites': return reply(paginate(favorites))
      case '/users/me/history': return reply(paginate(history))
      case '/playlists': return reply({ data: playlists })
      case '/asr/status': return reply({ data: { enabled: false, translate_enabled: false } })
      case '/cast/devices': case '/cast/sessions': return reply(emptyList)
      case '/stats/me': {
        const total_minutes = history.reduce((minutes, item) => minutes + item.position / 60, 0)
        return reply({ data: {
          total_minutes, total_hours: total_minutes / 60, daily_stats: [], top_genres: [],
          most_watched: history.map((item) => ({ media_id: item.media_id, title: item.media.title, poster_path: item.media.poster_path, total_minutes: item.position / 60 })),
        } })
      }
    }

    if (resource === 'media' && media) {
      switch (action) {
        case undefined: return reply({ data: media })
        case 'enhanced': return reply({ data: {
          media, tech_specs: null, library: media.library_id === oscarLibrary.id ? oscarLibrary : null,
          playback_stats: null, file_info: null,
        } })
        case 'danmaku': return reply({ data: [], total: 0 })
        case 'collection': return reply({ data: collectionMedia.includes(media) ? collectionDetail : null })
        case 'persons': return reply({ data: filmCredits(id) })
        case 'highlights': return reply({ data: extra === 'status' ? null : { highlights: [], stale: false } })
        case 'comments': {
          const items = comments.filter((comment) => comment.media_id === id)
          const rated = items.filter((comment) => comment.rating > 0)
          const avg_rating = rated.length ? rated.reduce((sum, entry) => sum + entry.rating, 0) / rated.length : 0
          return reply({ ...paginate(items), avg_rating, rating_count: rated.length })
        }
      }
    }
    if (resource === 'persons' && peopleById.has(id)) {
      if (!action) return reply({ data: peopleById.get(id) })
      if (action === 'media') {
        const works = films.filter((film) => filmCredits(film.id).some((credit) => credit.person_id === id))
        return reply({ media: works, series: [] })
      }
    }
    if (resource === 'series' && id === railway.id) {
      if (!action) return reply({ data: railway })
      if (action === 'seasons') return reply({ data: extra ? (extra === '1' ? episodes : []) : [{ season_num: 1, episode_count: episodes.length, episodes }] })
      if (action === 'next') return reply({ data: episodes.find((item) => item.episode_num === Number(params.episode) + 1) || null })
      if (action === 'persons') return reply(emptyList)
    }
    if (resource === 'recommend' && id === 'similar') {
      const current = mediaById.get(action)
      if (current) {
        const genres = new Set(current.genres.split(','))
        const related = films.filter((film) => film.id !== action).map((film) => ({
          media: film,
          score: film.genres.split(',').filter((genre) => genres.has(genre)).length,
          reason: film.tagline,
        }))
        related.sort((first, second) => second.score - first.score)
        return reply({ data: related.slice(0, limit) })
      }
    }
    if (resource === 'stream' && media && (action === 'info' || action === 'plan')) {
      const url = '/demo-media/' + (id.startsWith('oscar-') ? 'oscars-sample' : media.series_id || id) + '.mp4'
      const plan: PlaybackPlan = {
        media_id: id, method: 'direct', url, reason_code: 'demo_clip', reason: '演示片段',
        requires_transcode: false, session_required: false,
        client_capabilities: { supports_direct_play: true, supports_remux: false, supports_hevc: false, force_transcode: false },
      }
      if (action === 'plan') return reply({ data: plan })
      const info: MediaPlayInfo = {
        media_id: id, direct_play_url: url, hls_url: '', can_direct_play: true,
        prefer_direct_play: true, file_ext: '.mp4', video_codec: 'h264', audio_codec: 'aac', duration: demoDuration,
      }
      return reply({ data: { ...info, playback_plan: plan } })
    }
    if (resource === 'subtitle' && media) {
      if (action === 'tracks') return reply({ data: { embedded: [], external: [] } })
      if (action === 'ai' && extra === 'status') return reply({ data: { status: 'none' } })
      if (action === 'translate' && extra === 'status') return reply(emptyList)
    }
    if (resource === 'subtitle-preprocess' && id === 'media' && extra === 'status') return reply({ data: null })
    if (resource === 'bookmarks' && id === 'media') return reply(emptyList)
    if (resource === 'playlists' && id) {
      const playlist = playlists.find((item) => item.id === id)
      if (playlist) return reply({ data: playlist })
    }
  }

  if (pathname === '/users/me' && method === 'put' && input.viewing_preferences) {
    const next: Partial<ViewingPreferences> = input.viewing_preferences
    updateDemoState({ preferences: next })
    return reply({ data: { ...demoUser, viewing_preferences: next } })
  }
  if (resource === 'users' && id === 'me') {
    const item = mediaById.get(extra)
    if (action === 'progress' && item) {
      if (method === 'get') return reply({ data: history.find((row) => row.media_id === extra) || null })
      if (method === 'put') {
        saveDemoProgress(extra, input.position, input.duration)
        return reply({})
      }
    }
    if (action === 'favorites' && item) {
      const exists = favorites.some((row) => row.media_id === extra)
      if (method === 'get' && tail === 'check') return reply({ data: exists })
      if (method === 'post') {
        if (!exists) updateDemoState({ favorites: [{ id: extra, media_id: extra, user_id: demoUser.id, created_at: new Date().toISOString(), media: item }, ...favorites] })
        return reply({})
      }
      if (method === 'delete') {
        updateDemoState({ favorites: favorites.filter((row) => row.media_id !== extra) })
        return reply({})
      }
    }
    if (action === 'history' && method === 'delete') {
      updateDemoState({ history: extra ? history.filter((row) => row.media_id !== extra) : [] })
      return reply({})
    }
  }
  if (resource === 'playlists') {
    const now = new Date().toISOString()
    if (!id && method === 'post' && typeof input.name === 'string' && input.name.trim()) {
      const playlist: Playlist = { id: crypto.randomUUID(), name: input.name.trim(), user_id: demoUser.id, created_at: now, updated_at: now, items: [] }
      updateDemoState({ playlists: [...playlists, playlist] })
      return reply({ data: playlist }, 201)
    }
    const playlist = playlists.find((item) => item.id === id)
    const item = mediaById.get(extra)
    if (playlist && !action && method === 'delete') {
      updateDemoState({ playlists: playlists.filter((row) => row.id !== id) })
      return reply({})
    }
    if (playlist && action === 'items' && item) {
      const items = playlist.items.filter((row) => row.media_id !== extra)
      if (method === 'post' && items.length === playlist.items.length) {
        items.push({ id: crypto.randomUUID(), playlist_id: id, media_id: extra, media: item, sort_order: items.length, created_at: now })
      } else if (method !== 'delete') return reply({})
      updateDemoState({ playlists: playlists.map((row) => row.id === id ? { ...row, items, updated_at: now } : row) })
      return reply({})
    }
  }
  if (pathname === '/stats/playback' && method === 'post') return reply({})
  if (resource === 'media' && media && action === 'comments' && method === 'post' && typeof input.content === 'string' && input.content.trim()) {
    const now = new Date().toISOString()
    const comment: Comment = {
      id: crypto.randomUUID(), media_id: id, user_id: demoUser.id, user: demoUser,
      content: input.content.trim(), rating: Math.max(0, Math.min(10, Number(input.rating) || 0)), created_at: now, updated_at: now,
    }
    updateDemoState({ comments: [comment, ...comments] })
    return reply({ data: comment }, 201)
  }
  if (resource === 'comments' && id && method === 'delete') {
    updateDemoState({ comments: comments.filter((comment) => comment.id !== id) })
    return reply({})
  }

  return fail(method === 'get' ? 404 : 403, method === 'get' ? '演示内容不存在' : '演示版暂不提供此操作')
}
