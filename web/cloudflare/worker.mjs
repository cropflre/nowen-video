import { all, catalogPage, dbQuery, ensureCatalog, library, movieById, publicMovie, text } from './catalog.mjs'
import { admin, configured, json, login, logout, problem, sameSiteMutation, signedIn } from './session.mjs'
import { deleteMovie, editMovie, finishUpload, savePoster, startUpload, streamPoster, streamVideo, uploadPart } from './media.mjs'

const empty = { data: [] }

async function viewer(db) {
  const pref = await dbQuery(db, 'SELECT value FROM preferences WHERE id = 1').first()
  return { ...admin, viewing_preferences: pref ? JSON.parse(pref.value) : {} }
}

function pageResponse(data, total, page, size) {
  return { data, total, page, size }
}

async function getMovies(db, params) {
  const { page, size } = catalogPage(params)
  const q = text(params.get('q'), 200).toLowerCase()
  const genre = text(params.get('genre'), 180)
  const conditions = ["status = 'ready'"]
  const bindings = []
  if (q) {
    conditions.push("instr(lower(title || ' ' || overview || ' ' || genres), ?) > 0")
    bindings.push(q)
  }
  if (genre) {
    conditions.push("instr(',' || replace(genres, ', ', ',') || ',', ',' || ? || ',') > 0")
    bindings.push(genre)
  }
  for (const [parameter, operator] of [['year_from', '>='], ['year_to', '<=']]) {
    const value = Number(params.get(parameter))
    if (Number.isInteger(value) && value > 0) {
      conditions.push('year ' + operator + ' ?')
      bindings.push(value)
    }
  }
  if ((params.get('library_id') && params.get('library_id') !== library.id) || params.get('type') === 'series') {
    return { films: [], total: 0, page, size }
  }
  const where = conditions.join(' AND ')
  const sortField = params.get('sort')
  const sort = sortField === 'title' || sortField === 'year' ? sortField : 'created_at'
  const order = params.get('order') === 'asc' ? 'ASC' : 'DESC'
  const [count, rows] = await Promise.all([
    dbQuery(db, `SELECT count(*) AS total FROM movies WHERE ${where}`, ...bindings).first(),
    all(db, `SELECT * FROM movies WHERE ${where} ORDER BY ${sort} ${order}, id ASC LIMIT ? OFFSET ?`,
      ...bindings, size, (page - 1) * size),
  ])
  return { films: rows.map(publicMovie), total: count.total, page, size }
}

function watchHistory(row) {
  return {
    id: row.id, user_id: admin.id, media_id: row.id, position: row.position,
    duration: row.watch_duration, completed: row.position >= row.watch_duration * 0.95,
    updated_at: row.updated_at, media: publicMovie(row),
  }
}

const historyQuery = `SELECT m.*, h.position, h.duration AS watch_duration, h.updated_at
  FROM history h JOIN movies m ON m.id = h.id WHERE m.status = 'ready'`

async function listPlaylist(db, id) {
  const playlist = await dbQuery(db, 'SELECT * FROM playlists WHERE id = ?', id).first()
  if (!playlist) return null
  const rows = await all(db, `SELECT m.*, p.created_at AS queued_at FROM playlist_items p JOIN movies m
    ON p.media_id = m.id WHERE p.playlist_id = ? AND m.status = 'ready' ORDER BY p.created_at ASC`, id)
  return {
    ...playlist, user_id: admin.id, updated_at: playlist.created_at,
    items: rows.map((row, index) => ({
      id: row.id, playlist_id: id, media_id: row.id, sort_order: index,
      created_at: row.queued_at, media: publicMovie(row),
    })),
  }
}

async function libraryRoutes(request, url, env) {
  const db = env.CATALOG
  const method = request.method
  const [, , resource, id, action, extra, tail] = url.pathname.split('/')
  const fromCatalog = () => getMovies(db, url.searchParams)
  if (method === 'GET') {
    switch (url.pathname) {
      case '/api/libraries': {
        const count = await dbQuery(db, "SELECT count(*) AS total FROM movies WHERE status = 'ready'").first()
        return json({ data: [{ ...library, media_count: count.total }] })
      }
      case '/api/media/mixed': {
        const { films, total, page, size } = await fromCatalog()
        return json({ ...pageResponse(films.map((media) => ({ type: 'movie', media })), total, page, size), movie_count: total, series_count: 0 })
      }
      case '/api/search/mixed': {
        const { films, total, page, size } = await fromCatalog()
        return json({ media: films, media_total: total, series: [], series_total: 0, page, size })
      }
      case '/api/media/recent/mixed':
      case '/api/recommend': {
        const limit = Math.min(40, Math.max(1, Number(url.searchParams.get('limit')) || 20))
        const rows = await all(db, "SELECT * FROM movies WHERE status = 'ready' ORDER BY created_at DESC LIMIT ?", limit)
        return json({ data: rows.map((row) => ({
          ...(url.pathname.endsWith('/mixed') ? { type: 'movie' } : { score: 0, reason: '片库最近添加' }),
          media: publicMovie(row),
        })) })
      }
      case '/api/media/continue': {
        const limit = Math.min(40, Math.max(1, Number(url.searchParams.get('limit')) || 20))
        const rows = await all(db, historyQuery + ' AND h.position < h.duration * 0.95 ORDER BY h.updated_at DESC LIMIT ?', limit)
        return json({ data: rows.map(watchHistory) })
      }
      case '/api/series': case '/api/collections': case '/api/persons/search':
      case '/api/cast/devices': case '/api/cast/sessions':
        return json({ ...empty, total: 0 })
      case '/api/asr/status':
        return json({ data: { enabled: false, translate_enabled: false } })
      case '/api/users/me':
        return json({ data: await viewer(db) })
      case '/api/users/me/device-status':
        return json({ data: { active: true } })
      case '/api/users/me/history': {
        const { page, size } = catalogPage(url.searchParams)
        const [rows, count] = await Promise.all([
          all(db, historyQuery + ' ORDER BY h.updated_at DESC LIMIT ? OFFSET ?', size, (page - 1) * size),
          dbQuery(db, "SELECT count(*) AS total FROM history h JOIN movies m ON m.id = h.id WHERE m.status = 'ready'").first(),
        ])
        return json(pageResponse(rows.map(watchHistory), count.total, page, size))
      }
      case '/api/users/me/favorites': {
        const { page, size } = catalogPage(url.searchParams)
        const [rows, count] = await Promise.all([
          all(db, `SELECT m.*, f.created_at AS favorited_at FROM favorites f JOIN movies m ON m.id = f.id
            WHERE m.status = 'ready' ORDER BY f.created_at DESC LIMIT ? OFFSET ?`, size, (page - 1) * size),
          dbQuery(db, "SELECT count(*) AS total FROM favorites f JOIN movies m ON m.id = f.id WHERE m.status = 'ready'").first(),
        ])
        return json(pageResponse(rows.map((row) => ({
          id: row.id, media_id: row.id, user_id: admin.id, created_at: row.favorited_at, media: publicMovie(row),
        })), count.total, page, size))
      }
      case '/api/playlists': {
        const rows = await all(db, 'SELECT id FROM playlists ORDER BY created_at DESC LIMIT 100')
        return json({ data: (await Promise.all(rows.map((row) => listPlaylist(db, row.id)))).filter(Boolean) })
      }
    }
  }

  if (resource === 'cloudflare' && id === 'uploads') {
    if (!action && method === 'POST') return startUpload(request, env)
    if (action && extra === 'parts' && tail && method === 'PUT') return uploadPart(request, env, action, tail)
    if (action && extra === 'complete' && method === 'POST') return finishUpload(request, env, action)
    if (action && !extra && method === 'DELETE') return deleteMovie(env, action, true)
  }
  if (resource === 'cloudflare' && id === 'movies' && action) {
    if (method === 'DELETE' && !extra) return deleteMovie(env, action, false)
    const row = await movieById(db, action)
    if (!row) return problem('影片不存在。', 404)
    if (method === 'PATCH' && !extra) return editMovie(request, env, row)
    if (method === 'PUT' && extra === 'poster') return savePoster(request, env, row)
  }

  if (resource === 'media' && id && ['GET', 'HEAD'].includes(method)) {
    const row = await movieById(db, id)
    if (!row) return problem('影片不存在。', 404)
    if (action === 'poster' || action === 'backdrop') return streamPoster(request, env, row)
    const media = publicMovie(row)
    if (!action) return json({ data: media })
    if (action === 'enhanced') return json({ data: { media, library, tech_specs: null, playback_stats: null, file_info: null } })
    if (action === 'collection') return json({ data: null })
    if (action === 'persons' || action === 'danmaku') return json(empty)
    if (action === 'highlights') return json({ data: { highlights: [], stale: false } })
  }
  if (resource === 'stream' && id && ['GET', 'HEAD'].includes(method)) {
    const row = await movieById(db, id)
    if (!row) return problem('影片不存在。', 404)
    if (action === 'direct') return streamVideo(request, env, row)
    const url = `/api/stream/${id}/direct`
    const plan = {
      media_id: id, method: 'direct', url, reason: '浏览器直接播放', reason_code: 'cloudflare_direct',
      requires_transcode: false, session_required: false,
      client_capabilities: { supports_direct_play: true, supports_remux: false, supports_hevc: false, force_transcode: false },
    }
    if (action === 'plan') return json({ data: plan })
    if (action === 'info') {
      const media = publicMovie(row)
      return json({ data: {
        media_id: id, direct_play_url: url, hls_url: '', can_direct_play: true, prefer_direct_play: true,
        file_ext: row.mime === 'video/webm' ? '.webm' : '.mp4', video_codec: media.video_codec,
        audio_codec: media.audio_codec, duration: row.duration, playback_plan: plan,
      } })
    }
  }
  if (resource === 'users' && id === 'me') {
    if (!action && method === 'PUT') {
      const input = (await request.json().catch(() => null))?.viewing_preferences
      if (!input) return problem('请选择观看偏好。')
      const preferences = {
        large_text: input.large_text === true, auto_play_next: input.auto_play_next !== false,
        subtitle_language: ['auto', 'off', 'zh', 'en', 'ja'].includes(input.subtitle_language) ? input.subtitle_language : 'auto',
      }
      await dbQuery(db, 'INSERT INTO preferences (id, value) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET value = excluded.value',
        JSON.stringify(preferences),
      ).run()
      return json({ data: { ...admin, viewing_preferences: preferences } })
    }
    if (action === 'progress' && extra) {
      if (method === 'GET') {
        const row = await dbQuery(db, historyQuery + ' AND h.id = ?', extra).first()
        return json({ data: row ? watchHistory(row) : null })
      }
      if (method === 'PUT') {
        const value = await request.json().catch(() => null)
        const { position, duration } = value ?? {}
        if (!Number.isFinite(position) || position < 0 || !Number.isFinite(duration) || duration <= 0 || position > duration) {
          return problem('播放进度无效。')
        }
        const now = new Date().toISOString()
        await dbQuery(db, `INSERT INTO history(id, position, duration, updated_at)
          SELECT id, ?, ?, ? FROM movies WHERE id = ? AND status = 'ready'
          ON CONFLICT(id) DO UPDATE SET position = excluded.position, duration = excluded.duration, updated_at = excluded.updated_at`,
        position, duration, now, extra).run()
        return json({})
      }
    }
    if (action === 'favorites' && extra) {
      if (method === 'GET' && tail === 'check') {
        return json({ data: Boolean(await dbQuery(db, 'SELECT id FROM favorites WHERE id = ?', extra).first()) })
      }
      if (method === 'POST') {
        await dbQuery(db, `INSERT OR IGNORE INTO favorites(id, created_at)
          SELECT id, ? FROM movies WHERE id = ? AND status = 'ready'`, new Date().toISOString(), extra).run()
        return json({})
      }
      if (method === 'DELETE') {
        await dbQuery(db, 'DELETE FROM favorites WHERE id = ?', extra).run()
        return json({})
      }
    }
    if (action === 'history' && method === 'DELETE') {
      if (extra) await dbQuery(db, 'DELETE FROM history WHERE id = ?', extra).run()
      else await db.prepare('DELETE FROM history').run()
      return json({})
    }
  }

  if (resource === 'playlists') {
    if (!id && method === 'POST') {
      const name = text((await request.json().catch(() => null))?.name, 100)
      if (!name) return problem('请输入片单名称。')
      const playlistId = crypto.randomUUID()
      const now = new Date().toISOString()
      await dbQuery(db, 'INSERT INTO playlists(id, name, created_at) VALUES (?,?,?)', playlistId, name, now).run()
      return json({ data: { id: playlistId, name, created_at: now, updated_at: now, user_id: admin.id, items: [] } }, 201)
    }
    if (id && !action && method === 'GET') {
      const playlist = await listPlaylist(db, id)
      return playlist ? json({ data: playlist }) : problem('片单不存在。', 404)
    }
    if (id && !action && method === 'DELETE') {
      await dbQuery(db, 'DELETE FROM playlists WHERE id = ?', id).run()
      return json({})
    }
    if (id && action === 'items' && extra) {
      if (method === 'POST') {
        await dbQuery(db, `INSERT OR IGNORE INTO playlist_items(playlist_id, media_id, created_at)
          SELECT p.id, m.id, ? FROM playlists p CROSS JOIN movies m WHERE p.id = ? AND m.id = ? AND m.status = 'ready'`,
        new Date().toISOString(), id, extra).run()
        return json({})
      }
      if (method === 'DELETE') {
        await dbQuery(db, 'DELETE FROM playlist_items WHERE playlist_id = ? AND media_id = ?', id, extra).run()
        return json({})
      }
    }
  }

  if (resource === 'recommend' && id === 'similar' && method === 'GET') {
    const rows = await all(db, "SELECT * FROM movies WHERE status = 'ready' AND id != ? ORDER BY created_at DESC LIMIT 12", action)
    return json({ data: rows.map((row) => ({ media: publicMovie(row), reason: '同一片库', score: 0 })) })
  }
  if (resource === 'subtitle' && method === 'GET') {
    if (action === 'tracks') return json({ data: { embedded: [], external: [] } })
    if (action === 'ai') return json({ data: { status: 'none' } })
    if (action === 'translate') return json(empty)
  }
  if (method === 'GET' && resource === 'subtitle-preprocess') return json({ data: null })
  if (method === 'GET' && resource === 'bookmarks') return json(empty)
  if (method === 'POST' && url.pathname === '/api/stats/playback') return json({})
  return problem('Cloudflare 私人片库暂不提供此操作。', 404)
}

export default {
  async fetch(request, env, ctx) {
    const url = new URL(request.url)
    if (url.pathname !== '/api' && !url.pathname.startsWith('/api/')) return env.ASSETS.fetch(request)
    const method = request.method
    if (!['GET', 'HEAD'].includes(method) && !sameSiteMutation(request, url)) return problem('请从本站操作。', 403)
    if (!url.pathname.includes('/parts/')
      && !url.pathname.endsWith('/poster')
      && Number(request.headers.get('Content-Length')) > 1024 * 1024) return problem('请求内容太大。', 413)
    try {
      if (method === 'GET' && url.pathname === '/api/health') {
        return json({ status: 'ok', profile: 'lite', server_name: 'Nowen Video Cloudflare', configured: configured(env) })
      }
      if (method === 'GET' && url.pathname === '/api/capabilities') {
        return json({ data: { schema_version: 1, profile: 'lite', capabilities: {} } })
      }
      if (method === 'GET' && url.pathname === '/api/auth/status') {
        return json({ data: { initialized: configured(env), registration_open: false } })
      }
      if (!env.CATALOG || !env.MEDIA) return problem('Worker 缺少 D1 或 R2 绑定。', 503)
      if (!configured(env)) return problem('请先在 Cloudflare Worker 中设置 ADMIN_PASSWORD 机密。', 503)
      await ensureCatalog(env.CATALOG)
      if (method === 'POST' && url.pathname === '/api/auth/login') return await login(request, env, ctx)
      const session = await signedIn(request, env)
      if (method === 'POST' && url.pathname === '/api/auth/logout') return await logout(env, session)
      if (!session) return problem('请重新登录。', 401)
      if (method === 'POST' && url.pathname === '/api/auth/refresh') {
        return json({ token: 'cloudflare-cookie', user: await viewer(env.CATALOG), expires_at: session.expires })
      }
      return await libraryRoutes(request, url, env)
    } catch (error) {
      console.error('Nowen Video Cloudflare request failed', error instanceof Error ? error.name : 'Error')
      return problem('片库暂时无法完成请求，请稍后重试。', 500)
    }
  },
}
