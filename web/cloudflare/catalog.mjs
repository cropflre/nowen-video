const schema = [
  `CREATE TABLE IF NOT EXISTS movies (
    id TEXT PRIMARY KEY, title TEXT NOT NULL, overview TEXT NOT NULL, year INTEGER NOT NULL,
    genres TEXT NOT NULL, filename TEXT NOT NULL, mime TEXT NOT NULL, bytes INTEGER NOT NULL,
    duration REAL NOT NULL, poster TEXT NOT NULL DEFAULT '', upload_id TEXT NOT NULL,
    status TEXT NOT NULL, created_at TEXT NOT NULL
  )`,
  'CREATE INDEX IF NOT EXISTS movies_status_recent ON movies(status, created_at DESC)',
  'CREATE TABLE IF NOT EXISTS sessions (token TEXT PRIMARY KEY, expires INTEGER NOT NULL, credential TEXT NOT NULL)',
  'CREATE INDEX IF NOT EXISTS sessions_expiry ON sessions(expires)',
  'CREATE TABLE IF NOT EXISTS login_attempts (client TEXT PRIMARY KEY, bucket INTEGER NOT NULL, attempts INTEGER NOT NULL)',
  'CREATE TABLE IF NOT EXISTS history (id TEXT PRIMARY KEY, position REAL NOT NULL, duration REAL NOT NULL, updated_at TEXT NOT NULL)',
  'CREATE TABLE IF NOT EXISTS favorites (id TEXT PRIMARY KEY, created_at TEXT NOT NULL)',
  'CREATE TABLE IF NOT EXISTS preferences (id INTEGER PRIMARY KEY, value TEXT NOT NULL)',
  'CREATE TABLE IF NOT EXISTS playlists (id TEXT PRIMARY KEY, name TEXT NOT NULL, created_at TEXT NOT NULL)',
  `CREATE TABLE IF NOT EXISTS playlist_items (
    playlist_id TEXT NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
    media_id TEXT NOT NULL, created_at TEXT NOT NULL,
    PRIMARY KEY (playlist_id, media_id)
  )`,
]

let initialized = false
export async function ensureCatalog(db) {
  if (initialized) return
  await db.batch(schema.map((sql) => db.prepare(sql)))
  initialized = true
}

export const library = { id: 'private', name: '私人片库', path: '', type: 'movie' }

export function dbQuery(db, sql, ...params) {
  const query = db.prepare(sql)
  return params.length ? query.bind(...params) : query
}

export async function all(db, sql, ...params) {
  return (await dbQuery(db, sql, ...params).all()).results
}

export function movieById(db, id) {
  return dbQuery(db, "SELECT * FROM movies WHERE id = ? AND status = 'ready'", id).first()
}

export function publicMovie(row) {
  return {
    id: row.id, library_id: library.id, title: row.title, orig_title: '', year: row.year,
    overview: row.overview, genres: row.genres, rating: 0, runtime: Math.round(row.duration / 60),
    poster_path: row.poster, backdrop_path: row.poster, media_type: 'movie',
    file_path: row.filename, file_size: row.bytes, video_codec: '', audio_codec: '', resolution: '', duration: row.duration,
    subtitle_paths: '', tmdb_id: 0, douban_id: '', bangumi_id: 0, country: '', language: '',
    tagline: '', studio: '', trailer_url: '', scrape_status: 'manual', num: '', sort_title: row.title,
    outline: '', original_plot: '', mpaa: '', country_code: '', maker: '', publisher: '',
    label: '', tags: '', website: '', release_date: '', premiered: '', series_id: '',
    season_num: 0, episode_num: 0, episode_title: '', created_at: row.created_at,
  }
}

export function text(value, size) {
  return typeof value === 'string' ? value.trim().slice(0, size) : ''
}

export function movieFields(input) {
  const year = Number(input.year)
  return {
    title: text(input.title, 180),
    overview: text(input.overview, 3000),
    year: Number.isInteger(year) && year >= 1870 && year <= 2100 ? year : 0,
    genres: text(input.genres, 180),
  }
}

export function catalogPage(searchParams) {
  return {
    page: Math.min(10000, Math.max(1, Number.parseInt(searchParams.get('page'), 10) || 1)),
    size: Math.min(2000, Math.max(1, Number.parseInt(searchParams.get('size'), 10) || 20)),
  }
}
