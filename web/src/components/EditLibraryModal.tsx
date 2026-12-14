import { useEffect, useRef, useState } from 'react'
import type { Library } from '@/types'
import { getLibraryPaths } from '@/types'
import { libraryApi } from '@/api'
import { invalidateMediaListCaches } from '@/utils/invalidateMediaCaches'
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

interface EditLibraryModalProps {
  library: Library
  onClose: () => void
  onUpdate: (library: Library) => void
}

export default function EditLibraryModal({ library, onClose, onUpdate }: EditLibraryModalProps) {
  const [selectedType, setSelectedType] = useState<Library['type']>(library.type)
  const [confirmUnprivate, setConfirmUnprivate] = useState(false)
  const [name, setName] = useState(library.name)
  const [paths, setPaths] = useState<string[]>(() => {
    const existing = getLibraryPaths(library)
    return existing.length ? existing : ['']
  })
  const wasPrivate = Boolean(library.is_private || library.content_mode === 'jav')
  const settings = useLibrarySettings(selectedType, library)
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
    setSubmitting(true)
    try {
      const response = await libraryApi.update(library.id, {
        name: name.trim(),
        paths: dedupedPaths,
        type: selectedType,
        ...settings.payload,
        is_private: isJavPreset || (wasPrivate && !confirmUnprivate),
        confirm_unprivate: !isJavPreset && confirmUnprivate,
      })
      invalidateMediaListCaches()
      onUpdate(response.data.data)
      onClose()
    } catch (err: any) {
      setError(err?.response?.data?.error || '更新媒体库失败')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <>
      <Modal open onClose={onClose} size="lg" ariaLabel="编辑媒体库">
        <ModalHeader
          title="编辑媒体库"
          description="更新媒体目录、内容类型与扫描策略。修改路径后建议重新扫描媒体库。"
          icon={<FolderPlus size={18} />}
          onClose={onClose}
        />

        <ModalBody className="space-y-6">
          <FieldBlock label="内容类型" description="内容类型影响媒体识别策略，选中状态统一使用主品牌色。">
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

          <FieldBlock label="媒体文件夹" description="第一个路径为主路径；修改路径后建议重新扫描媒体库以更新索引。">
            <div className="space-y-2">
              {paths.map((path, index) => (
                <div key={index} className="flex items-center gap-2">
                  <Button
                    type="button"
                    variant="ghost"
                    iconOnly
                    onClick={() => setBrowsingIndex(index)}
                    title="浏览服务器目录"
                  >
                    <FolderPlus size={17} />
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
              onChange={(patch) => {
                if (patch.content_mode === 'jav') setConfirmUnprivate(false)
                settings.onChange(patch)
              }}
            />
          )}

          {wasPrivate && !isJavPreset && (
            <label className="flex items-start gap-2 text-xs leading-5 text-[var(--nv-text-secondary)]">
              <input type="checkbox" checked={confirmUnprivate} onChange={(event) => setConfirmUnprivate(event.target.checked)} />
              取消私密限制，让有全部媒体库权限的账号也能访问此库。默认保留私密限制。
            </label>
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
            {submitting ? '保存中...' : '保存修改'}
          </Button>
        </ModalFooter>
      </Modal>

      <FileBrowser
        open={browsingIndex !== null}
        onClose={() => setBrowsingIndex(null)}
        onSelect={(selectedPath) => {
          if (browsingIndex !== null) {
            setPaths((prev) => prev.map((path, index) => (index === browsingIndex ? selectedPath : path)))
            setError('')
          }
        }}
        initialPath={(browsingIndex !== null ? paths[browsingIndex] : '') || '/'}
      />
    </>
  )
}
