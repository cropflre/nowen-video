import clsx from 'clsx'
import { RotateCcw } from 'lucide-react'
import { hexToRgba, type CaptionAppearance } from '@/utils/playerCaptionStyle'

interface CaptionStyleEditorProps {
  value: CaptionAppearance
  defaultValue: CaptionAppearance
  allowAutoText?: boolean
  previewText: string
  onChange: (next: CaptionAppearance) => void
}

const TEXT_COLOR_PRESETS = [
  { label: '纯白', value: '#ffffff' },
  { label: '暖金', value: '#ffd166' },
  { label: '冰蓝', value: '#7dd3fc' },
  { label: '樱粉', value: '#f9a8d4' },
  { label: '荧光绿', value: '#86efac' },
]

const BG_PRESETS = [
  { label: '无背景', bgColor: '#000000', bgOpacity: 0 },
  { label: '柔和透', bgColor: '#111625', bgOpacity: 0.45 },
  { label: '深灰底', bgColor: '#111625', bgOpacity: 0.72 },
  { label: '纯黑底', bgColor: '#000000', bgOpacity: 0.88 },
]

export default function CaptionStyleEditor({
  value,
  defaultValue,
  allowAutoText = false,
  previewText,
  onChange,
}: CaptionStyleEditorProps) {
  const resolvedPreviewTextColor = value.textColor === 'auto' ? '#ffd166' : value.textColor
  const resolvedPreviewBg = hexToRgba(value.bgColor, value.bgOpacity)
  const hasBg = value.bgOpacity > 0.01

  return (
    <div className="space-y-2.5 rounded-xl border border-[var(--nv-player-border-subtle)] bg-[var(--nv-player-surface-soft)] p-2.5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[11px] font-semibold text-[var(--nv-player-text-secondary)]">
          颜色与背景自定义
        </span>
        <button
          type="button"
          onClick={() => onChange(defaultValue)}
          className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px] text-[var(--nv-player-text-faint)] transition-colors hover:bg-[var(--nv-player-surface-hover)] hover:text-[var(--nv-player-text-primary)]"
          title="恢复默认样式"
        >
          <RotateCcw size={10} aria-hidden="true" />
          恢复默认
        </button>
      </div>

      {/* 实时效果预览 */}
      <div className="flex min-h-[38px] items-center justify-center rounded-lg border border-[var(--nv-player-border-subtle)] bg-gradient-to-r from-slate-800/80 via-slate-700/70 to-slate-800/80 px-2 py-1.5">
        <span
          className="inline-block max-w-full truncate rounded-full text-xs font-semibold transition-all"
          style={{
            color: resolvedPreviewTextColor,
            background: resolvedPreviewBg,
            padding: hasBg ? '2px 10px' : '2px 4px',
            textShadow: hasBg
              ? '0 1px 2px rgba(0, 0, 0, 0.85)'
              : '0 1px 3px rgba(0,0,0,0.96), 1px 0 1px rgba(0,0,0,0.9), -1px 0 1px rgba(0,0,0,0.9)',
          }}
        >
          {previewText}
        </span>
      </div>

      {/* 文字颜色 */}
      <div className="space-y-1">
        <div className="flex items-center justify-between text-[11px] text-[var(--nv-player-text-muted)]">
          <span>文字颜色</span>
          <span className="font-mono text-[10px] uppercase text-[var(--nv-player-text-faint)]">
            {value.textColor === 'auto' ? '跟随原色' : value.textColor}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {allowAutoText && (
            <button
              type="button"
              onClick={() => onChange({ ...value, textColor: 'auto' })}
              className={clsx(
                'rounded-full border px-2 py-0.5 text-[10px] font-medium transition-colors',
                value.textColor === 'auto'
                  ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                  : 'border-[var(--nv-player-border)] text-[var(--nv-player-text-muted)] hover:text-[var(--nv-player-text-primary)]',
              )}
            >
              自动
            </button>
          )}
          {TEXT_COLOR_PRESETS.map((preset) => {
            const active = value.textColor.toLowerCase() === preset.value
            return (
              <button
                key={preset.value}
                type="button"
                onClick={() => onChange({ ...value, textColor: preset.value })}
                className={clsx(
                  'h-5 w-5 rounded-full border transition-transform hover:scale-110',
                  active
                    ? 'scale-110 border-white ring-2 ring-[var(--nv-player-accent)]'
                    : 'border-white/30',
                )}
                style={{ backgroundColor: preset.value }}
                title={preset.label}
                aria-label={`文字颜色 ${preset.label}`}
              />
            )
          })}
          <label
            className="inline-flex cursor-pointer items-center gap-1 rounded-full border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] px-2 py-0.5 text-[10px] text-[var(--nv-player-text-secondary)] hover:border-[var(--nv-player-accent-border)]"
            title="自定义文字颜色"
          >
            <span>自选</span>
            <input
              type="color"
              value={value.textColor === 'auto' ? '#ffffff' : value.textColor}
              onChange={(e) => onChange({ ...value, textColor: e.target.value })}
              className="h-3.5 w-3.5 cursor-pointer border-0 bg-transparent p-0"
              aria-label="自定义文字颜色"
            />
          </label>
        </div>
      </div>

      {/* 背景颜色与透明度 */}
      <div className="space-y-1.5">
        <div className="flex items-center justify-between text-[11px] text-[var(--nv-player-text-muted)]">
          <span>背景与透明度</span>
          <span className="font-mono text-[10px] text-[var(--nv-player-text-faint)]">
            {Math.round(value.bgOpacity * 100)}%
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-1">
          {BG_PRESETS.map((preset) => {
            const active =
              Math.abs(value.bgOpacity - preset.bgOpacity) < 0.04 &&
              (preset.bgOpacity === 0 || value.bgColor.toLowerCase() === preset.bgColor.toLowerCase())
            return (
              <button
                key={preset.label}
                type="button"
                onClick={() =>
                  onChange({ ...value, bgColor: preset.bgColor, bgOpacity: preset.bgOpacity })
                }
                className={clsx(
                  'rounded-md border px-2 py-0.5 text-[10px] font-medium transition-colors',
                  active
                    ? 'border-[var(--nv-player-accent-border)] bg-[var(--nv-player-accent-soft)] text-[var(--nv-player-accent)]'
                    : 'border-[var(--nv-player-border)] text-[var(--nv-player-text-muted)] hover:text-[var(--nv-player-text-primary)]',
                )}
              >
                {preset.label}
              </button>
            )
          })}
          <label
            className="ml-auto inline-flex cursor-pointer items-center gap-1 rounded-md border border-[var(--nv-player-border)] bg-[var(--nv-player-control-bg)] px-1.5 py-0.5 text-[10px] text-[var(--nv-player-text-secondary)] hover:border-[var(--nv-player-accent-border)]"
            title="自定义背景颜色"
          >
            <span>底色</span>
            <input
              type="color"
              value={value.bgColor}
              onChange={(e) =>
                onChange({
                  ...value,
                  bgColor: e.target.value,
                  bgOpacity: value.bgOpacity <= 0.01 ? 0.65 : value.bgOpacity,
                })
              }
              className="h-3.5 w-3.5 cursor-pointer border-0 bg-transparent p-0"
              aria-label="自定义背景颜色"
            />
          </label>
        </div>

        <input
          type="range"
          min={0}
          max={95}
          step={5}
          value={Math.round(value.bgOpacity * 100)}
          onChange={(e) =>
            onChange({ ...value, bgOpacity: Number(e.target.value) / 100 })
          }
          className="h-1.5 w-full cursor-pointer accent-[var(--nv-player-accent)]"
          aria-label="背景不透明度"
        />
      </div>
    </div>
  )
}
