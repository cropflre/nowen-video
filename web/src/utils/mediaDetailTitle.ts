import type { Media, MovieCollection } from '@/types'

type DetailTitleMedia = Pick<Media, 'title' | 'orig_title'> & Partial<Pick<Media, 'media_type'>>

const hasHan = /\p{Script=Han}/u
const hasKanaOrHangul = /[\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}\uFF66-\uFF9F]/u

function isChineseTitleCandidate(title: string): boolean {
  return hasHan.test(title) && !hasKanaOrHangul.test(title)
}

/** Choose from stored title metadata only. A synopsis never becomes a title. */
export function getMediaDetailTitles(media: DetailTitleMedia, locale: string) {
  const title = media.title.trim()
  const aliases = media.orig_title?.trim() || ''
  const originalTitle = aliases !== title ? aliases : ''

  if (!locale.startsWith('zh') || media.media_type === 'episode' || isChineseTitleCandidate(title)) {
    return { title, originalTitle }
  }

  // Imported metadata may store Chinese / Japanese / English names in one field.
  const candidates = aliases.split(/[/／|｜]/u).map((candidate) => candidate.trim())
  const chineseTitle = candidates.find(isChineseTitleCandidate)
  if (!chineseTitle) return { title, originalTitle }

  return {
    title: chineseTitle,
    originalTitle: title || candidates.find((candidate) => candidate && !isChineseTitleCandidate(candidate)) || '',
  }
}

/** NFO providers sometimes put a title alias in <outline> instead of a synopsis. */
export function getDistinctMediaOutline(media: Pick<Media, 'title' | 'orig_title' | 'overview' | 'outline'>) {
  const outline = media.outline?.trim() || ''
  if (!outline) return ''
  const normalize = (value?: string) => (value ?? '').normalize('NFKC').replace(/\s+/gu, ' ').trim().toLowerCase()
  const aliases = (media.orig_title || '').split(/[/／|｜]/u)
  const normalized = normalize(outline)
  return [media.title, media.orig_title, ...aliases, media.overview].some(value => normalize(value) === normalized)
    ? ''
    : outline
}

/** Series names are separate from movie titles and never derived from a synopsis. */
export function getCollectionTitle(collection: Pick<MovieCollection, 'name' | 'name_zh'>, locale: string) {
  const name = collection.name.trim()
  if (!locale.startsWith('zh')) return name
  // An explicitly stored bilingual name can be displayed even on older servers.
  return collection.name_zh?.trim()
    || name.split(/[/／|｜]/u).map((part) => part.trim()).find(isChineseTitleCandidate)
    || name
}

/** 用户浏览合集时不显示旧版自动归组来源。 */
export function getCollectionOriginLabel(collection: Pick<MovieCollection, 'auto_matched' | 'source'>) {
  switch (collection.source) {
    case 'tmdb':
    case 'nfo_set':
    case 'bangumi':
      return '元数据系列'
    case 'manual':
      return '手动创建'
    default:
      return collection.auto_matched ? '' : '手动创建'
  }
}
