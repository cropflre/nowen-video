import { useEffect, useState } from 'react'
import { Button, Modal, ModalBody, ModalFooter, ModalHeader } from '@/components/design-system'
import { RotateCcw } from 'lucide-react'

interface JavCoverCropModalProps {
  open: boolean
  title: string
  imageUrl: string
  initialPosition: number // 0..1
  aspectRatio?: number // default 2/3 (0.6667)
  onClose: () => void
  onSave: (position: number) => Promise<void>
}

export default function JavCoverCropModal({
  open,
  title,
  imageUrl,
  initialPosition,
  aspectRatio = 2 / 3,
  onClose,
  onSave,
}: JavCoverCropModalProps) {
  const [position, setPosition] = useState<number>(() =>
    Math.max(0, Math.min(1, Number.isFinite(initialPosition) ? initialPosition : 1)),
  )
  const [imgSize, setImgSize] = useState<{ width: number; height: number } | null>(null)
  const [imgFailed, setImgFailed] = useState(false)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (open) {
      setPosition(Math.max(0, Math.min(1, Number.isFinite(initialPosition) ? initialPosition : 1)))
      setImgFailed(false)
    }
  }, [open, initialPosition, imageUrl])

  // 计算 2:3 裁切框在原图上的归一化宽高和左边距
  const cropWidth = imgSize && imgSize.width > 0 && imgSize.height > 0
    ? Math.min(1, (imgSize.height * aspectRatio) / imgSize.width)
    : 0.45
  const canMove = cropWidth < 0.99 && !saving
  const cropLeft = Math.max(0, Math.min(1 - cropWidth, position * (1 - cropWidth)))

  const moveByPointer = (event: React.PointerEvent<HTMLDivElement>) => {
    if (!canMove) return
    const rect = event.currentTarget.getBoundingClientRect()
    if (rect.width <= 0) return
    const x = (event.clientX - rect.left) / rect.width
    const next = (x - cropWidth / 2) / Math.max(0.0001, 1 - cropWidth)
    setPosition(Math.max(0, Math.min(1, Number(next.toFixed(3)))))
  }

  const handleSave = async () => {
    setSaving(true)
    try {
      await onSave(position)
      onClose()
    } finally {
      setSaving(false)
    }
  }

  return (
    <Modal open={open} onClose={onClose} size="lg" ariaLabel={title}>
      <ModalHeader
        title={title}
        description="直接在横版原图上拖动白色选框或下方滑块，调整竖版封面保留区域（不修改源目录文件）。"
        onClose={onClose}
      />
      <ModalBody className="space-y-4">
        <div
          className="relative select-none touch-none overflow-hidden rounded-xl border border-[var(--nv-border-default)] bg-black/40"
          onPointerDown={(e) => {
            if (!canMove || e.button !== 0) return
            e.preventDefault()
            e.currentTarget.setPointerCapture(e.pointerId)
            moveByPointer(e)
          }}
          onPointerMove={(e) => {
            if (e.currentTarget.hasPointerCapture(e.pointerId)) {
              moveByPointer(e)
            }
          }}
        >
          {imgFailed ? (
            <div className="flex aspect-[800/538] items-center justify-center text-sm text-[var(--nv-text-tertiary)]">
              原图加载失败，请先补全封面
            </div>
          ) : (
            <img
              src={imageUrl}
              alt={title}
              draggable={false}
              className="block w-full"
              onLoad={(e) =>
                setImgSize({
                  width: e.currentTarget.naturalWidth,
                  height: e.currentTarget.naturalHeight,
                })
              }
              onError={() => {
                setImgFailed(true)
                setImgSize(null)
              }}
            />
          )}
          {!imgFailed && (
            <div
              className="pointer-events-none absolute top-0 h-full border-2 border-white bg-white/10 shadow-[0_0_0_9999px_rgba(9,13,24,0.72)] transition-[left] duration-75"
              style={{
                left: `${cropLeft * 100}%`,
                width: `${cropWidth * 100}%`,
              }}
            />
          )}
        </div>

        <label className="flex items-center gap-3 text-xs text-[var(--nv-text-secondary)]">
          <span className="shrink-0 font-medium">裁切位置</span>
          <input
            type="range"
            min={0}
            max={1}
            step={0.005}
            value={position}
            disabled={!canMove}
            onChange={(e) => setPosition(Number(e.target.value))}
            className="min-w-0 flex-1 accent-[var(--nv-action-primary)]"
          />
          <span className="w-12 text-right font-mono tabular-nums text-[var(--nv-text-primary)]">
            {Math.round(position * 100)}%
          </span>
        </label>
      </ModalBody>
      <ModalFooter className="flex items-center justify-between">
        <Button type="button" variant="ghost" size="sm" disabled={saving} onClick={() => setPosition(1)}>
          <RotateCcw size={13} /> 重置为右半侧 (100%)
        </Button>
        <div className="flex items-center gap-2">
          <Button type="button" variant="ghost" size="sm" disabled={saving} onClick={onClose}>
            取消
          </Button>
          <Button type="button" variant="primary" size="sm" loading={saving} disabled={imgFailed} onClick={handleSave}>
            保存裁切
          </Button>
        </div>
      </ModalFooter>
    </Modal>
  )
}
