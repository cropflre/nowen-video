import { useEffect, useState } from 'react'
import { subtitleApi, subtitleSearchApi } from '@/api'
import { useAuthStore } from '@/stores/auth'
import { usePlayerPreferences } from '@/stores/playerPreferences'
import { chooseSubtitle, downloadLanguages } from '@/utils/playerPreferences'
import { subtitleMatchesLanguage } from '@/utils/viewing'
import type { ExternalSubtitle } from '@/types'

export function useAutoSubtitle(mediaId: string | undefined, ready: boolean, native = false) {
  const { preferences } = usePlayerPreferences()
  const user = useAuthStore(state => state.user)
  const language = user?.viewing_preferences?.subtitle_language || 'auto'
  const enabled = preferences.autoDownload && !!user && !user.child_mode && language !== 'off'
    && !['demo', 'cloudflare'].includes(import.meta.env.MODE)
  const [result, setResult] = useState<{ id: string; language: string; track: ExternalSubtitle } | null>(null)

  useEffect(() => {
    if (!mediaId || !ready || !enabled) return
    const controller = new AbortController()
    const { signal } = controller
    const run = async () => {
      // The web player has already checked local, translated and AI tracks.
      // MPV streams a URL, so it cannot discover server-side sidecars by itself.
      if (native) {
        const { data: { data } } = await subtitleApi.getTracks(mediaId)
        if (!data || signal.aborted) return
        const matches = (text: string) => language === 'auto' || subtitleMatchesLanguage(text, language)
        const existing = data.external?.find(track => matches(track.language + ' ' + track.filename))
        if (existing) { setResult({ id: mediaId, language, track: existing }); return }
        if (data.embedded?.some(track => matches(track.language + ' ' + track.title))) return
      }
      const languages = downloadLanguages(language, preferences.traditional)
      const search = await subtitleSearchApi.search(mediaId, { language: languages.join(',') }, signal)
      const match = chooseSubtitle(search.data.data || [], languages)
      if (!match || signal.aborted) return
      const { data: { data } } = await subtitleSearchApi.download(mediaId, match.id, { automatic: true, signal })
      if (signal.aborted || !data?.file_path) return
      setResult({ id: mediaId, language, track: { path: data.file_path, filename: data.file_name, language: data.language, format: data.format } })
    }
    // A provider outage or read-only library must not interrupt playback.
    void run().catch(() => {})
    return () => controller.abort()
  }, [mediaId, ready, enabled, language, preferences.traditional, native])

  return enabled && result?.id === mediaId && result?.language === language ? result.track : undefined
}
