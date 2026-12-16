export const defaultBindings = {
  play: ' ', rewind: 'ArrowLeft', forward: 'ArrowRight',
  louder: 'ArrowUp', quieter: 'ArrowDown', mute: 'm', fullscreen: 'f',
}
export type PlayerAction = keyof typeof defaultBindings
export const playerActions = Object.keys(defaultBindings) as PlayerAction[]
export const seekSteps = [5, 10, 15, 30, 60]
export const playerDefaults = {
  preferWeb: false,
  webResume: true,
  webVolume: 100,
  mpvResume: true,
  mpvVolume: 80,
  mpvFullscreen: true,
  mpvOnTop: false,
  autoDownload: false,
  traditional: false,
  showHints: false,
  showMode: true,
  seekStep: 10,
  bindings: defaultBindings,
}
export type PlayerPreferences = typeof playerDefaults

export function validBinding(key: string) {
  // N is reserved for next episode. Escape and browser combinations stay native.
  return /^(?:[a-mo-z0-9 ]|Arrow(?:Left|Right|Up|Down))$/.test(key)
}

export function parsePlayerPreferences(raw: string | null): PlayerPreferences {
  if (!raw) return playerDefaults
  try {
    const data = JSON.parse(raw)
    const result = { ...playerDefaults }
    for (const key of Object.keys(playerDefaults) as (keyof PlayerPreferences)[]) {
      if (typeof result[key] === 'boolean' && typeof data[key] === 'boolean') Object.assign(result, { [key]: data[key] })
    }
    for (const key of ['webVolume', 'mpvVolume'] as const) {
      if (Number.isInteger(data[key]) && data[key] >= 0 && data[key] <= 100) result[key] = data[key]
    }
    if (seekSteps.includes(data.seekStep)) result.seekStep = data.seekStep
    const keys = playerActions.map(action => data.bindings?.[action])
    if (keys.every(key => typeof key === 'string' && validBinding(key)) && new Set(keys).size === keys.length) {
      result.bindings = data.bindings
    }
    return result
  } catch { return playerDefaults }
}

export function bindingKey(key: string) {
  return key.length === 1 ? key.toLowerCase() : key
}

export function keyLabel(key: string) {
  const symbols: Record<string, string> = { ' ': 'Space', ArrowUp: '↑', ArrowDown: '↓', ArrowLeft: '←', ArrowRight: '→' }
  return symbols[key] || key.toUpperCase()
}

export function playerAction(event: KeyboardEvent, bindings: PlayerPreferences['bindings']) {
  if (event.ctrlKey || event.metaKey || event.altKey || event.isComposing) return
  const key = bindingKey(event.key)
  const action = playerActions.find(item => bindings[item] === key)
  if (action) return action
  if (key === 'k' && bindings.play === ' ') return 'play'
}

export function downloadLanguages(subtitle: string, traditional: boolean) {
  if (subtitle === 'off') return []
  if (subtitle === 'en' || subtitle === 'ja') return [subtitle]
  return traditional ? ['zh-TW', 'zh-CN'] : ['zh-CN', 'zh-TW']
}

type Candidate = { id: string; source: string; language: string; match_score?: number; match_type: string }

export function chooseSubtitle(results: Candidate[], languages: string[]) {
  for (const language of languages) {
    const matches = results.filter(item =>
      item.source === 'subtitlecat' && item.language.toLowerCase() === language.toLowerCase()
      && (item.match_score ?? 0) >= (item.match_type === 'episode' ? 75 : 45))
    if (matches.length) return matches.sort((a, b) => b.match_score! - a.match_score!)[0]
  }
}
