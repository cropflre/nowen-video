export interface CaptionAppearance {
  /** 'auto' means inherit per-item color (e.g. rating color for danmaku); otherwise hex like '#ffffff'. */
  textColor: string
  /** Hex background color like '#111625' or '#000000'. */
  bgColor: string
  /** Background opacity between 0 and 0.95. */
  bgOpacity: number
}

export const DANMAKU_STYLE_STORAGE_KEY = 'nowen-player-danmaku-style'
export const SUBTITLE_STYLE_STORAGE_KEY = 'nowen-player-subtitle-style'

export const DEFAULT_DANMAKU_APPEARANCE: CaptionAppearance = {
  textColor: 'auto',
  bgColor: '#111625',
  bgOpacity: 0.68,
}

export const DEFAULT_SUBTITLE_APPEARANCE: CaptionAppearance = {
  textColor: '#ffffff',
  bgColor: '#000000',
  bgOpacity: 0,
}

const HEX_COLOR_RE = /^#[0-9a-fA-F]{6}$/

export function clampOpacity(value: number): number {
  if (!Number.isFinite(value)) return 0
  return Math.max(0, Math.min(0.95, Math.round(value * 100) / 100))
}

export function hexToRgba(hex: string, alpha: number): string {
  const op = clampOpacity(alpha)
  if (op <= 0.01) return 'transparent'
  const clean = HEX_COLOR_RE.test(hex) ? hex : '#000000'
  const r = parseInt(clean.slice(1, 3), 16)
  const g = parseInt(clean.slice(3, 5), 16)
  const b = parseInt(clean.slice(5, 7), 16)
  return `rgba(${r}, ${g}, ${b}, ${op})`
}

export function loadCaptionAppearance(
  storageKey: string,
  fallback: CaptionAppearance,
): CaptionAppearance {
  try {
    const raw = window.localStorage.getItem(storageKey)
    if (!raw) return fallback
    const parsed = JSON.parse(raw) as Partial<CaptionAppearance>
    const textColor =
      parsed.textColor === 'auto' || (typeof parsed.textColor === 'string' && HEX_COLOR_RE.test(parsed.textColor))
        ? parsed.textColor
        : fallback.textColor
    const bgColor =
      typeof parsed.bgColor === 'string' && HEX_COLOR_RE.test(parsed.bgColor)
        ? parsed.bgColor
        : fallback.bgColor
    const bgOpacity =
      typeof parsed.bgOpacity === 'number' ? clampOpacity(parsed.bgOpacity) : fallback.bgOpacity
    return { textColor, bgColor, bgOpacity }
  } catch {
    return fallback
  }
}

export function saveCaptionAppearance(storageKey: string, value: CaptionAppearance): void {
  try {
    window.localStorage.setItem(storageKey, JSON.stringify(value))
  } catch {
    // ignore quota or privacy mode errors
  }
}
