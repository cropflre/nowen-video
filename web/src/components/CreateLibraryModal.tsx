import { useEffect, useRef, useState } from 'react'
import type { CreateLibraryRequest } from '@/types'
import { FieldBlock, LIBRARY_TYPES, LibrarySettingsFields, useLibrarySettings } from './LibrarySettingsFields'
import LibraryMetadataMode from './LibraryMetadataMode'
import {
  AlertCircle,
  FolderPlus,
  Plus,
  Trash2,
} from 'lucide-react'
import FileBrowser from './FileBrowser'
import {
  Button,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
} from './design-system'

interface CreateLibraryModalProps {
  onClose: () => void
  onCreate: (data: CreateLibraryRequest) => Promise<void>
}

export default function CreateLibraryModal({ onClose, onCreate }: CreateLibraryModalProps) {
  const [selectedType, setSelectedType] = useState<CreateLibraryRequest['type']>('movie')
  const [name, setName] = useState('电影')
  const nameEdited = useRef(false)
  const submittingRef = useRef(false)
  const [paths, setPaths] = useState<string[]>([''])
  const settings = useLibrarySettings(selectedType)
  const { advanced, updateAdvanced, isJavPreset, aiConfigured } = settings
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')
  const [browsingIndex, setBrowsingIndex] = useState<number | null>(null)
  const nameInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const timer = setTimeout(() => nameInputRef.current?.focus(), 100)
    return () => clearTimeout(timer)
  }, [])

  const handleSubmit = async () => {
    if (submittingRef.current) return
    if (!name.trim()) {
      setError('请输入媒体库名称')
      nameInputRef.current?.focus()
      return
    }

    const cleanedPaths = paths.map((path) => path.trim()).filter(Boolean)
    if (cleanedPaths.length === 0) {
      setError('请至少添加一个媒体文件夹路径')
      return
    }

    const dedupedPaths = Array.from(new Set(cleanedPaths))
    if (dedupedPaths.length !== cleanedPaths.length) {
      setError('存在重复的路径，请删除重复项')
      return
    }

    if (!isJavPreset && advanced.auto_organize_mode === 'ai_assisted' && !aiConfigured) {
      setError('AI 尚未配置或启用，请先配置 AI，或改用「仅规则」整理模式')
      return
    }

    setError('')
    submittingRef.current = true
    setSubmitting(true)
    try {
      await onCreate({
        name: name.trim(),
        paths: dedupedPaths,
        type: selectedType,
        ...settings.payload,
      })
      onClose()
    } catch (err: any) {
      setError(err?.response?.data?.error || '创建媒体库失败，请检查路径是否正确')
    } finally {
      submittingRef.current = false
      setSubmitting(false)
    }
  }

  return (
    <>
      <Modal open onClose={onClose} size="lg" ariaLabel="添加影片文件夹">
        <ModalHeader
          title="添加影片文件夹"
          description="选择存放影片的文件夹，系统会查找影片并补全海报和简介。"
          icon={<FolderPlus size={18} />}
          onClose={onClose}
        />

        <ModalBody className="space-y-6">
          <FieldBlock label="内容类型" description="选择文件夹中的主要内容，方便自动补全影片信息。">
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
              {LIBRARY_TYPES.map((type) => {
                const Icon = type.icon
                const selected = selectedType === type.value
                return (
                  <button
                    key={type.value}
                    type="button"
                    onClick={() => {
                      setSelectedType(type.value)
                      if (type.value !== 'movie') updateAdvanced('content_mode', 'standard')
                      if (!nameEdited.current) setName(type.label)
                    }}
                    className="rounded-[var(--nv-radius-card)] border p-3 text-left transition-[background-color,border-color,transform] duration-200 hover:-translate-y-0.5"
                    style={{
                      background: selected ? 'var(--nv-bg-active)' : 'var(--nv-bg-surface-soft)',
                      borderColor: selected ? 'var(--nv-action-primary)' : 'var(--nv-border-subtle)',
                    }}
                  >
                    <div
                      className="mb-3 flex h-9 w-9 items-center justify-center rounded-[var(--nv-radius-control)]"
                      style={{
                        background: selected ? 'var(--nv-ambient-cyan)' : 'var(--nv-bg-control)',
                        color: selected ? 'var(--nv-action-primary)' : 'var(--nv-text-tertiary)',
                      }}
                    >
                      <Icon size={18} />
                    </div>
                    <div className="text-sm font-semibold text-[var(--nv-text-primary)]">{type.label}</div>
                    <div className="mt-1 text-[11px] leading-4 text-[var(--nv-text-tertiary)]">{type.desc}</div>
                  </button>
                )
              })}
            </div>
          </FieldBlock>

          <FieldBlock label="媒体库名称">
            <div className="relative">
              <Input
                ref={nameInputRef}
                value={name}
                invalid={Boolean(error && !name.trim())}
                onChange={(event) => {
                  if (event.target.value.length <= 32) {
                    nameEdited.current = true
                    setName(event.target.value)
                    setError('')
                  }
                }}
                placeholder="请输入媒体库名称"
                className="pr-16"
                onKeyDown={(event) => event.key === 'Enter' && handleSubmit()}
              />
              <span className="absolute right-3 top-1/2 -translate-y-1/2 text-xs tabular-nums text-[var(--nv-text-tertiary)]">
                {name.length} / 32
              </span>
            </div>
          </FieldBlock>

          <FieldBlock
            label="媒体文件夹"
            description={
              <>
                支持多个目录，第一个路径作为主路径。例如{' '}
                <code className="rounded bg-[var(--nv-bg-control)] px-1.5 py-0.5 font-mono text-[11px] text-[var(--nv-action-primary)]">
                  /media/movies
                </code>
                。
              </>
            }
          >
            <div className="space-y-2">
              {paths.map((path, index) => (
                <div key={index} className="flex items-center gap-2">
                  <Button
                    type="button"
                    variant="ghost"
                    onClick={() => setBrowsingIndex(index)}
                    title="浏览服务器目录"
                  >
                    <FolderPlus size={17} />选择文件夹
                  </Button>
                  <Input
                    value={path}
                    invalid={Boolean(error && paths.every((item) => !item.trim()))}
                    onChange={(event) => {
                      const value = event.target.value
                      setPaths((prev) => prev.map((item, itemIndex) => (itemIndex === index ? value : item)))
                      setError('')
                    }}
                    className="flex-1"
                    placeholder={index === 0 ? '主路径，如 /media/movies 或 D:\\Videos' : '额外路径'}
                    onKeyDown={(event) => event.key === 'Enter' && handleSubmit()}
                  />
                  {paths.length > 1 && (
                    <Button
                      type="button"
                      variant="ghost"
                      iconOnly
                      onClick={() => {
                        setPaths((prev) => prev.filter((_, itemIndex) => itemIndex !== index))
                        setError('')
                      }}
                      title="移除该路径"
                      className="text-[var(--nv-status-danger)]"
                    >
                      <Trash2 size={16} />
                    </Button>
                  )}
                </div>
              ))}
            </div>
            <Button type="button" variant="ghost" size="sm" onClick={() => setPaths((prev) => [...prev, ''])}>
              <Plus size={14} />
              添加文件夹
            </Button>
          </FieldBlock>

          {selectedType === 'movie' && (
            <LibraryMetadataMode
              paths={paths}
              settings={advanced}
              onChange={settings.onChange}
            />
          )}

          <LibrarySettingsFields {...settings} />

          {error && (
            <div className="flex items-start gap-2 rounded-[var(--nv-radius-control)] border border-[var(--nv-status-danger)] bg-[var(--nv-bg-surface-soft)] px-4 py-3 text-sm text-[var(--nv-status-danger)]">
              <AlertCircle size={16} className="mt-0.5 shrink-0" />
              <span>{error}</span>
            </div>
          )}
        </ModalBody>

        <ModalFooter>
          <Button type="button" variant="secondary" onClick={onClose} disabled={submitting}>
            取消
          </Button>
          <Button type="button" variant="primary" onClick={handleSubmit} loading={submitting}>
            {submitting ? '添加中…' : '添加并查找影片'}
          </Button>
        </ModalFooter>
      </Modal>

      <FileBrowser
        open={browsingIndex !== null}
        onClose={() => setBrowsingIndex(null)}
        onSelect={(selectedPath) => {
          if (browsingIndex !== null) {
            setPaths((prev) => prev.map((path, index) => (index === browsingIndex ? selectedPath : path)))
            if (!nameEdited.current && browsingIndex === 0) {
              const folderName = selectedPath.replace(/[\\/]+$/, '').split(/[\\/]/).pop()
              if (folderName) setName(folderName.slice(0, 32))
            }
            setError('')
          }
        }}
        initialPath={(browsingIndex !== null ? paths[browsingIndex] : '') || '/'}
      />
    </>
  )
}
