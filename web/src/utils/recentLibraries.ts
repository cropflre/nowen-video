const STORAGE_PREFIX = 'nowen-recent-libraries:'
export const RECENT_LIBRARY_LIMIT = 3

export function readRecentLibraryIds(userId: string): string[] {
  if (!userId) return []
  try {
    const ids: unknown = JSON.parse(localStorage.getItem(STORAGE_PREFIX + userId) ?? '[]')
    if (!Array.isArray(ids)) return []
    return [...new Set(ids.filter((id): id is string => typeof id === 'string' && id.length > 0))].slice(0, RECENT_LIBRARY_LIMIT)
  } catch {
    return []
  }
}

export function rememberLibraryVisit(userId: string, libraryId: string) {
  if (!userId || !libraryId) return
  try {
    const ids = [libraryId, ...readRecentLibraryIds(userId).filter((id) => id !== libraryId)]
    localStorage.setItem(STORAGE_PREFIX + userId, JSON.stringify(ids.slice(0, RECENT_LIBRARY_LIMIT)))
  } catch {
    // Private browsing or quota errors must not prevent opening a library.
  }
}
