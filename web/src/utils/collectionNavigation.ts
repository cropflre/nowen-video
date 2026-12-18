/** URL state for both the library's collection list and a collection's films. */
export function positiveCollectionPage(raw: string | null) {
  if (!raw || !/^\d+$/.test(raw)) return 1
  const page = Number(raw)
  return Number.isSafeInteger(page) && page > 0 && page <= 100_000 ? page : 1
}

export function libraryCollectionsPath(libraryId: string, page = 1) {
  const params = new URLSearchParams({ tab: 'collections' })
  if (page > 1) params.set('page', String(page))
  return `/library/${encodeURIComponent(libraryId)}?${params}`
}

/** Only restore filters on the local Browse collections tab. */
export function safeBrowseCollectionsReturn(raw: string | null) {
  if (!raw?.startsWith('/browse?')) return null
  const params = new URLSearchParams(raw.slice('/browse?'.length))
  if (params.get('type') !== 'collection') return null
  const clean = new URLSearchParams({ type: 'collection' })
  for (const key of ['lib', 'cq', 'cpage', 'cyear', 'cmin', 'q', 'view', 'size', 'sort', 'genres', 'country', 'year_min', 'year_max', 'rating']) {
    const value = params.get(key)
    if (value !== null) clean.set(key, value)
  }
  return `/browse?${clean}`
}

/** A scoped collection detail can only return to its own library's tab. */
export function safeLibraryCollectionsReturn(raw: string | null, libraryId?: string) {
  if (!libraryId || !/^[a-z0-9_-]+$/i.test(libraryId) || !raw) return null
  const prefix = `/library/${encodeURIComponent(libraryId)}?`
  if (!raw.startsWith(prefix)) return null
  const params = new URLSearchParams(raw.slice(prefix.length))
  if (params.get('tab') !== 'collections') return null
  const clean = new URLSearchParams({ tab: 'collections' })
  for (const key of ['page', 'cq', 'cyear', 'cmin', 'sort', 'view', 'limit']) {
    const value = params.get(key)
    if (value !== null) clean.set(key, value)
  }
  return prefix + clean.toString()
}

const returnKeys = ['library_id', 'collection_page', 'page', 'size', 'view', 'sort']

/** Accept only a local collection detail route; never navigate to a supplied URL. */
export function safeCollectionReturn(raw: string | null) {
  if (!raw) return null
  const index = raw.indexOf('?')
  const path = index < 0 ? raw : raw.slice(0, index)
  if (!/^\/collections\/[a-z0-9_-]+$/i.test(path)) return null
  const params = new URLSearchParams(index < 0 ? '' : raw.slice(index + 1))
  const clean = new URLSearchParams()
  for (const key of returnKeys) {
    const value = params.get(key)
    if (value !== null) clean.set(key, value)
  }
  const browseReturn = safeBrowseCollectionsReturn(params.get('browse_return'))
  if (browseReturn) clean.set('browse_return', browseReturn)
  const libraryReturn = safeLibraryCollectionsReturn(params.get('library_return'), params.get('library_id') ?? undefined)
  if (libraryReturn) clean.set('library_return', libraryReturn)
  return clean.size ? `${path}?${clean}` : path
}

export function withCollectionReturn(destination: string, from: string | null) {
  if (!from) return destination
  const params = new URLSearchParams({ from_collection: from })
  return `${destination}${destination.includes('?') ? '&' : '?'}${params}`
}
