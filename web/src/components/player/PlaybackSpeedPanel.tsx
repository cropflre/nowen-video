import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { ChevronDown, ChevronLeft, ChevronRight, FastForward, RotateCcw } from 'lucide-react'

const PLAYBACK_SPEEDS = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2, 2.5, 3, 4, 5, 6, 7, 8] as const
const QUICK_SPEEDS = PLAYBACK_SPEEDS.filter(speed => speed < 3)
const HIGH_SPEEDS = PLAYBACK_SPEEDS.filter(speed => speed >= 3)

export function playbackSpeedForKey(rate: number, { key, code }: { key: string; code: string }) {
  if (key === 'Backspace') return 1
  const direction = code === 'Comma' || [',', '<', '，', '＜', '‹'].includes(key) ? -1
    : code === 'Period' || ['.', '>', '。', '．', '＞', '›'].includes(key) ? 1 : 0
  const index = PLAYBACK_SPEEDS.findIndex(speed => speed === rate)
  return direction && index >= 0 ? PLAYBACK_SPEEDS[index + direction] : undefined
}

export default function PlaybackSpeedPanel({ id, rate, onSelect, onStep, onClose }: {
  id: string
  rate: number
  onSelect: (speed: number) => void
  onStep: (speed: number) => void
  onClose: () => void
}) {
  const [expanded, setExpanded] = useState(rate >= 3)
  const highSpeedsId = useId()
  const selectedRef = useRef<HTMLButtonElement>(null)

  useEffect(() => { selectedRef.current?.focus({ preventScroll: true }) }, [])

  function handleKey(event: KeyboardEvent<HTMLDivElement>) {
    if (event.nativeEvent.isComposing || event.altKey || event.ctrlKey || event.metaKey) return
    if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      onClose()
    }
    const speed = playbackSpeedForKey(rate, event)
    if (speed !== undefined && speed !== rate) {
      event.preventDefault()
      event.stopPropagation()
      onStep(speed)
    }
  }

  const rateLabel = rate < 1 ? '慢慢看' : rate === 1 ? '原速播放' : rate < 3 ? '加速中' : '高速档'
  const tick = rate <= 1 ? 16 + (rate - 0.5) * 50 : Math.min(97, 41 + Math.log2(rate) * 22)
  const needle = -90 + tick * 1.8
  const index = PLAYBACK_SPEEDS.findIndex(speed => speed === rate)
  const slower = index > 0 ? PLAYBACK_SPEEDS[index - 1] : undefined
  const faster = index >= 0 ? PLAYBACK_SPEEDS[index + 1] : undefined


  const renderSpeed = (speed: number) => (
    <button key={speed} ref={speed === rate ? selectedRef : undefined} type="button"
      className="nv-speed-option" aria-pressed={speed === rate} onClick={() => onSelect(speed)}
      aria-label={speed === 1 ? '1× 原速' : `${speed}×`}>
      {speed === 1 ? <><span>1×</span><small>原速</small></> : <span>{speed}×</span>}
    </button>
  )

  return (
    <div id={id} className="nv-player-popup nv-player-speed absolute bottom-full right-0 mb-2 border"
      role="group" aria-label="播放倍速" onKeyDown={handleKey}>
      <div className="nv-speed-head">
        <div className="nv-speed-meter" aria-hidden="true">
          <svg viewBox="0 0 44 34" fill="none">
            <path d="M7 26a15 15 0 0 1 30 0" pathLength="100" className="nv-speed-meter-track" />
            <path d="M7 26a15 15 0 0 1 30 0" pathLength="100" strokeDasharray={`${tick} 100`} className="nv-speed-meter-fill" />
            <g className="nv-speed-needle" style={{ transform: `rotate(${needle}deg)` }}>
              <path d="M22 26v-11" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
            </g>
            <circle cx="22" cy="26" r="2.5" fill="currentColor" />
          </svg>
        </div>
        <div className="min-w-0">
          <div className="nv-speed-title">播放倍速</div>
          <div className="nv-speed-current"><strong>{rate}×</strong><span>{rateLabel}</span></div>
        </div>
      </div>
      <div className="nv-speed-grid" role="group" aria-label="常用倍速">{QUICK_SPEEDS.map(renderSpeed)}</div>
      <button type="button" className="nv-speed-disclosure" aria-expanded={expanded}
        aria-controls={highSpeedsId} onClick={() => setExpanded(value => !value)}>
        <FastForward size={15} aria-hidden="true" />
        <span>更多倍速</span><small>3×–8×</small>
        <ChevronDown className="nv-speed-chevron" size={14} aria-hidden="true" />
      </button>
      <div id={highSpeedsId} className="nv-speed-grid nv-speed-grid--high" role="group" aria-label="高速倍速" hidden={!expanded}>
        {expanded && HIGH_SPEEDS.map(renderSpeed)}
      </div>
      <div className="nv-speed-stepper" role="group" aria-label="逐档调速">
        <button type="button" disabled={slower === undefined} onClick={() => { if (slower !== undefined) onStep(slower) }}>
          <ChevronLeft size={14} aria-hidden="true" /><span>减速</span><kbd aria-hidden="true">,</kbd>
        </button>
        <button type="button" disabled={rate === 1} onClick={() => onStep(1)} title="恢复 1×（Backspace）">
          <RotateCcw size={12} aria-hidden="true" /><span>恢复原速</span>
        </button>
        <button type="button" disabled={faster === undefined} onClick={() => { if (faster !== undefined) onStep(faster) }}>
          <span>加速</span><kbd aria-hidden="true">.</kbd><ChevronRight size={14} aria-hidden="true" />
        </button>
      </div>
    </div>
  )
}
