import type { Library, Media, MixedItem, MovieCollection, Series } from '@/types'
import { demoArt } from './settings'
import { oscarFilms } from './oscars'

const added = '2026-12-01T09:00:00Z'
export const demoDuration = 24

function makeLibrary(id: string, name: string, type: Library['type'], media_count: number): Library {
  return {
    id, name, type, media_count, path: '', last_scan: null, created_at: added,
    prefer_local_nfo: false, enable_file_filter: false, min_file_size: 0,
    metadata_lang: 'zh-CN', allow_adult_content: false, auto_download_sub: false,
    auto_scrape_metadata: false, auto_organize_mode: 'off', organize_output_dir: '',
    enable_file_watch: false,
  }
}

export const oscarLibrary = makeLibrary('demo-films', '奥斯卡获奖电影', 'movie', oscarFilms.length)
const legacyFilmLibrary = makeLibrary('demo-originals', '演示短片', 'movie', 3)
const legacySeriesLibrary = makeLibrary('demo-series', '短剧与纪录片', 'tvshow', 3)
export const libraries = [oscarLibrary]

function makeFilm(id: string, title: string, orig_title: string, year: number, genres: string, rating: number, runtime: number, overview: string): Media {
  return {
    id, library_id: legacyFilmLibrary.id, title, orig_title, year, genres, rating, overview,
    poster_path: demoArt(id, 'poster'), backdrop_path: demoArt(id, 'backdrop'),
    runtime, duration: runtime * 60, file_path: title + '.mp4', file_size: 0,
    media_type: 'movie', video_codec: 'h264', audio_codec: 'aac', resolution: '720p', subtitle_paths: '',
    tmdb_id: 0, douban_id: '', bangumi_id: 0, country: '', language: 'zh', tagline: '',
    studio: '', trailer_url: '', scrape_status: 'manual', num: '', sort_title: title,
    outline: '', original_plot: '', mpaa: '', country_code: '', maker: '', publisher: '',
    label: '', tags: '', website: '', release_date: '', premiered: '',
    series_id: '', season_num: 0, episode_num: 0, episode_title: '', created_at: added,
  }
}

export const legacyFilms = [
  makeFilm('lighthouse', '潮汐之后', 'After the Tide', 2026, '悬疑,剧情', 8.8, 98,
    '暴风雨过后的清晨，灯塔守夜人收到一条来自二十年前的求救信号。随着潮水退去，海湾里一条早已消失的航线重新露出痕迹。'),
  makeFilm('metro', '末班车之后', 'Beyond the Last Train', 2025, '剧情,都市', 8.4, 104,
    '一名夜班列车司机在终点站捡到一本没有署名的记事簿。每晚最后一班车驶离后，他沿着几行潦草的地址，走进凌晨才醒来的城市。'),
  makeFilm('desert', '沙海来信', 'Letters from the Dunes', 2024, '纪录片,冒险', 8.1, 74,
    '一位摄影师循着风沙中的旧邮路徒步穿越沙漠，记录沿途几代人的迁徙记忆，以及那些始终把绿洲称作家的人。'),
]

export const films = oscarFilms.map((film): Media => ({
  ...makeFilm(film.id, film.title, film.original, film.year, film.genres.join(','), 0, film.runtime, film.overview),
  library_id: oscarLibrary.id,
  country: film.countries.join(','),
  tagline: film.awardLabel,
}))

export const railway: Series = {
  id: 'rail', library_id: legacySeriesLibrary.id, title: '雾岭慢车', orig_title: 'The Mistline Railway',
  year: 2026, overview: '一条穿过群山的百年铁路，还有三个等着列车停靠的小站。每一集沿着铁轨探访一户与这条铁路相伴多年的人家。',
  poster_path: demoArt('rail', 'poster'), backdrop_path: demoArt('rail', 'backdrop'),
  rating: 8.6, genres: '纪录片,旅行', folder_path: '', season_count: 1, episode_count: 3,
  tmdb_id: 0, douban_id: '', bangumi_id: 0, country: '', language: 'zh', studio: '',
  scrape_status: 'manual', created_at: added,
}

export const episodes = ['清晨的第一班车', '桥下的蓝色河谷', '雾散时到站'].map((title, index): Media => ({
  ...makeFilm('rail-' + (index + 1), railway.title, railway.orig_title, railway.year, railway.genres, railway.rating, 26 + index, title),
  library_id: railway.library_id, media_type: 'episode', series_id: railway.id,
  season_num: 1, episode_num: index + 1, episode_title: title, series: railway,
}))

export const mixedCatalog: MixedItem[] = films.map((media) => ({ type: 'movie', media }))
export const mediaById = new Map([...films, ...legacyFilms, ...episodes].map((media) => [media.id, media]))

export const collection: MovieCollection = {
  id: 'demo-collection', name: '在路上', overview: '从海边的灯塔到沙漠深处，两段关于追寻的旅程。',
  poster_path: demoArt('demo-collection', 'poster'), tmdb_coll_id: 0, media_count: 2,
  auto_matched: false, year_range: '2024–2026', created_at: added, updated_at: added,
}
