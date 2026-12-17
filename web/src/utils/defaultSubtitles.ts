import type { ExternalSubtitle, SubtitleTrack, TranslatedSubtitle } from '@/types'
import { subtitleMatchesLanguage } from './viewing'

type Candidate = { type: 'embedded' | 'external' | 'ai' | 'translated'; id: string; label: string }

/** Same order as the subtitle menu. The off action is not a track. */
export function defaultSubtitleCandidates(
  embedded: SubtitleTrack[],
  external: ExternalSubtitle[],
  aiReady: boolean,
  translated: TranslatedSubtitle[],
  language: string,
): Candidate[] {
  if (language === 'off') return []
  const candidates: Candidate[] = [
    ...embedded.filter(track => !track.bitmap).map(track =>
      ({ type: 'embedded' as const, id: String(track.index), label: track.language + ' ' + track.title })),
    ...external.filter(track => track.path).map(track =>
      ({ type: 'external' as const, id: track.path, label: track.language + ' ' + track.filename })),
    ...(aiReady ? [{ type: 'ai' as const, id: '', label: '' }] : []),
    ...translated.map(track => ({ type: 'translated' as const, id: track.language, label: track.language })),
  ]
  if (language === 'auto') return candidates
  const matches = (item: Candidate) => subtitleMatchesLanguage(item.label, language)
  return [...candidates.filter(matches), ...candidates.filter(item => !matches(item))]
}
