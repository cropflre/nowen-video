import type { DanmakuComment } from '@/types'

export const DANMAKU_SCROLL_MAX_DURATION = 11.4
export const DANMAKU_FIXED_DURATION = 4.2

export type DanmakuSourceGroup = 'external' | 'review' | 'local'

export interface DanmakuLayoutPreferences {
  areaRatio: number // 0.35 | 0.55 | 0.78 | 0.95
  maxVisible: number // 15 | 30 | 45 | 65
  opacity: number // 0.35 .. 1.0
  fontScale: number // 0.85 | 1 | 1.2
  speedScale: number // 0.8 | 1 | 1.25
  disabledGroups: DanmakuSourceGroup[]
}

export const DANMAKU_LAYOUT_STORAGE_KEY = 'nowen-player-danmaku-layout-v2'

export const DEFAULT_DANMAKU_LAYOUT: DanmakuLayoutPreferences = {
  areaRatio: 0.45,
  maxVisible: 28,
  opacity: 0.88,
  fontScale: 1,
  speedScale: 1,
  disabledGroups: [],
}

export function loadDanmakuLayout(): DanmakuLayoutPreferences {
  try {
    const raw = localStorage.getItem(DANMAKU_LAYOUT_STORAGE_KEY)
    if (!raw) return DEFAULT_DANMAKU_LAYOUT
    const parsed = JSON.parse(raw) as Partial<DanmakuLayoutPreferences>
    const validGroups = Array.isArray(parsed.disabledGroups)
      ? parsed.disabledGroups.filter((g): g is DanmakuSourceGroup => g === 'external' || g === 'review' || g === 'local')
      : []
    return {
      areaRatio: typeof parsed.areaRatio === 'number' && parsed.areaRatio >= 0.25 && parsed.areaRatio <= 1
        ? parsed.areaRatio
        : DEFAULT_DANMAKU_LAYOUT.areaRatio,
      maxVisible: typeof parsed.maxVisible === 'number' && parsed.maxVisible >= 6 && parsed.maxVisible <= 80
        ? Math.round(parsed.maxVisible)
        : DEFAULT_DANMAKU_LAYOUT.maxVisible,
      opacity: typeof parsed.opacity === 'number' && parsed.opacity >= 0.25 && parsed.opacity <= 1
        ? parsed.opacity
        : DEFAULT_DANMAKU_LAYOUT.opacity,
      fontScale: typeof parsed.fontScale === 'number' && parsed.fontScale >= 0.7 && parsed.fontScale <= 1.5
        ? parsed.fontScale
        : DEFAULT_DANMAKU_LAYOUT.fontScale,
      speedScale: typeof parsed.speedScale === 'number' && parsed.speedScale >= 0.6 && parsed.speedScale <= 1.8
        ? parsed.speedScale
        : DEFAULT_DANMAKU_LAYOUT.speedScale,
      disabledGroups: validGroups,
    }
  } catch {
    return DEFAULT_DANMAKU_LAYOUT
  }
}

export function saveDanmakuLayout(pref: DanmakuLayoutPreferences): void {
  try {
    localStorage.setItem(DANMAKU_LAYOUT_STORAGE_KEY, JSON.stringify(pref))
  } catch {
    // ignore storage quota errors
  }
}

export function isExternalSyncedSource(source?: string): boolean {
  const s = (source || '').toLowerCase()
  return s === 'dandanplay' || s === 'xml' || s === 'webhook' || s === 'browser' || s === 'builtin'
}

export function danmakuSourceGroup(source?: string): DanmakuSourceGroup {
  const s = (source || '').toLowerCase()
  if (s === 'local') return 'local'
  if (s === 'comment' || s === 'douban' || s === 'javdb') return 'review'
  return 'external'
}

const ANON_HASH_RE = /^[0-9a-f]{7,10}$/i
const NOISE_ONLY_RE = /^[\s+\-_=*/\\|<>.,;:'"`~!@#$%^&()[\]{}·•…←→↑↓？?！!。，、]+$/
const PLUS_NUM_NOISE_RE = /^[+\-*/=]\s*\d{1,4}$/
const CJK_OR_WORD_RE = /[\u4e00-\u9fff\u3040-\u30ff\uac00-\ud7afA-Za-z0-9]/g

/**
 * 过滤 B站早期高级代码弹幕碎片和纯乱码符号（如 "+58"、"6u (..卜...../←"），保留所有正常词句和热梗（如 666 / 233）。
 */
export function isLowQualityDanmaku(raw: string): boolean {
  const s = (raw || '').trim()
  if (!s) return true
  if (NOISE_ONLY_RE.test(s) || PLUS_NUM_NOISE_RE.test(s)) return true
  const runes = Array.from(s)
  if (runes.length === 1 && !/[\u4e00-\u9fff]/.test(s)) return true
  // 含明显颜文字/代码弹幕碎片（非标点文字占比过低，或短串内混入孤立符号/括号/箭头）
  const meaningful = (s.match(CJK_OR_WORD_RE) || []).length
  if (runes.length >= 4 && meaningful / runes.length < 0.42) return true
  if (runes.length >= 4 && runes.length <= 8 && meaningful / runes.length <= 0.5 && /[()[\]{}\\/|←→↑↓]/.test(s)) {
    return true
  }
  return false
}

export function formatDanmakuAuthor(author?: string): string {
  const a = (author || '').trim()
  if (!a || ANON_HASH_RE.test(a) || a === 'nowen') return ''
  return a
}

export interface PreparedDanmakuItem {
  item: DanmakuComment
  effectivePos: number
  mode: 'scroll' | 'top' | 'bottom'
  duration: number
  lane: number
}

export interface ActiveDanmakuItem extends PreparedDanmakuItem {
  elapsed: number
}

/**
 * 自然错落速度：短弹幕舒缓从容，长弹幕略快不拖沓，避免像死板传送带。
 */
function computeScrollDuration(content: string, speedScale: number): number {
  const len = Array.from(content).length
  const base = Math.max(8.0, Math.min(11.2, 11.0 - len * 0.085))
  const safeSpeed = Math.max(0.6, Math.min(1.8, speedScale || 1))
  return base / safeSpeed
}

function estimateVisualWidthRatio(content: string): number {
  // 估算弹幕文本宽度占播放器宽度的比例（中文约 1 单位，ASCII 约 0.58 单位）
  let units = 0
  for (const ch of content) {
    units += ch.charCodeAt(0) > 127 ? 1 : 0.58
  }
  return Math.min(0.68, Math.max(0.08, units * 0.0175))
}

/**
 * 预先按时间轴为所有弹幕分配稳定、紧凑且物理防追尾的轨道（O(N)）。
 * 外部同步源应用 deltaOffset，站内实时弹幕与评论保持原始时间点。
 */
export function prepareDanmakuTimeline(
  items: DanmakuComment[],
  deltaOffset: number,
  scrollLanes: number,
  fixedLanes = 4,
  speedScale = 1,
): PreparedDanmakuItem[] {
  const safeScrollLanes = Math.max(3, scrollLanes)
  const safeFixedLanes = Math.max(2, fixedLanes)

  const normalized = items
    .map((item) => {
      const base = Math.max(0, item.position || 0)
      const effectivePos = isExternalSyncedSource(item.source)
        ? Math.max(0, base + deltaOffset)
        : base
      const rawMode = (item.mode || 'scroll').toLowerCase()
      const mode: 'scroll' | 'top' | 'bottom' =
        rawMode === 'top' ? 'top' : rawMode === 'bottom' ? 'bottom' : 'scroll'
      const duration = mode === 'scroll'
        ? computeScrollDuration(item.content, speedScale)
        : DANMAKU_FIXED_DURATION
      return {
        item,
        effectivePos,
        mode,
        duration,
      }
    })
    .sort((a, b) => a.effectivePos - b.effectivePos)

  // 物理防追尾状态：记录每条滚动轨道上一条弹幕的尾部入屏时间 & 完全离开时间
  const scrollTailIn = new Array<number>(safeScrollLanes).fill(-999)
  const scrollLeave = new Array<number>(safeScrollLanes).fill(-999)
  const topFreeAt = new Array<number>(safeFixedLanes).fill(-999)
  const bottomFreeAt = new Array<number>(safeFixedLanes).fill(-999)

  return normalized.map((entry) => {
    const start = entry.effectivePos
    if (entry.mode === 'scroll') {
      const widthRatio = estimateVisualWidthRatio(entry.item.content)
      // 本条弹幕尾巴完全进入右侧边界所需时间（含 0.55s 呼吸间隔）
      const enterTime = (widthRatio / (1 + widthRatio)) * entry.duration + 0.55
      // 本条弹幕头部到达左侧边界所需时间
      const headReachLeft = (1 / (1 + widthRatio)) * entry.duration

      let chosen = -1
      let earliestLane = 0
      let earliestTime = scrollTailIn[0]
      for (let i = 0; i < safeScrollLanes; i += 1) {
        const tailClear = scrollTailIn[i] <= start
        const noCatchUp = scrollLeave[i] <= start + headReachLeft
        if (tailClear && noCatchUp) {
          chosen = i
          break
        }
        if (scrollTailIn[i] < earliestTime) {
          earliestTime = scrollTailIn[i]
          earliestLane = i
        }
      }
      const lane = chosen >= 0 ? chosen : earliestLane
      scrollTailIn[lane] = start + enterTime
      scrollLeave[lane] = start + entry.duration
      return { ...entry, lane }
    }

    const freeArr = entry.mode === 'top' ? topFreeAt : bottomFreeAt
    let chosen = -1
    let earliestLane = 0
    let earliestTime = freeArr[0]
    for (let i = 0; i < safeFixedLanes; i += 1) {
      if (freeArr[i] <= start) {
        chosen = i
        break
      }
      if (freeArr[i] < earliestTime) {
        earliestTime = freeArr[i]
        earliestLane = i
      }
    }
    const lane = chosen >= 0 ? chosen : earliestLane
    freeArr[lane] = start + DANMAKU_FIXED_DURATION + 0.2
    return { ...entry, lane }
  })
}

/**
 * 二分查找当前时间点活跃的弹幕，时间复杂度 O(log N + K)，万条弹幕下无卡顿。
 */
export function queryActiveDanmaku(
  prepared: PreparedDanmakuItem[],
  currentTime: number,
  maxVisible: number,
): ActiveDanmakuItem[] {
  if (prepared.length === 0) return []
  const minPos = currentTime - DANMAKU_SCROLL_MAX_DURATION * 1.8

  let lo = 0
  let hi = prepared.length
  while (lo < hi) {
    const mid = (lo + hi) >>> 1
    if (prepared[mid].effectivePos < minPos) {
      lo = mid + 1
    } else {
      hi = mid
    }
  }

  const active: ActiveDanmakuItem[] = []
  for (let i = lo; i < prepared.length; i += 1) {
    const entry = prepared[i]
    if (entry.effectivePos > currentTime) break
    const elapsed = currentTime - entry.effectivePos
    if (elapsed >= 0 && elapsed < entry.duration) {
      active.push({ ...entry, elapsed })
      if (active.length >= maxVisible) break
    }
  }
  return active
}
