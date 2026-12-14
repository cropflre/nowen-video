import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import {
  javAdminApi,
  javCatalogApi,
  type JavPreviewResponse,
  type JavWorkDetail,
} from '@/api/jav'
import { useAuthStore } from '@/stores/auth'
import { useServerProfileStore } from '@/stores/serverProfile'
import { useToast } from '@/components/Toast'
import { Button, Input, Modal, ModalBody, ModalFooter, ModalHeader, Select, Surface, Tag } from '@/components/design-system'
import DetailSectionTitle from '@/components/media/DetailSectionTitle'
import JavCoverCropModal from '@/components/jav/JavCoverCropModal'
import {
  ChevronLeft,
  ChevronRight,
  Eye,
  Image as ImageIcon,
  Layers,
  Play,
  Scissors,
  Star,
  X,
} from 'lucide-react'

export interface JavHeroActions {
  canonicalCode: string
  coverMode: 'poster' | 'cover'
  hasRevertibleLog: boolean
  busy: boolean
  onRescrape: () => void
  onCropCover: () => void
  onRebindCode: () => void
  onToggleCoverMode: () => void
  onShowSources: () => void
  onUndo: () => void
}

interface JavMediaPanelProps {
  mediaId: string
  libraryId?: string
  isJavLibrary?: boolean
  onRefreshMedia: () => void
  onActionsChange?: (actions: JavHeroActions | null) => void
}

export default function JavMediaPanel({
  mediaId,
  isJavLibrary,
  onRefreshMedia,
  onActionsChange,
}: JavMediaPanelProps) {
  const user = useAuthStore((s) => s.user)
  const adultCap = useServerProfileStore((s) => s.capability('adult_scraper'))
  const isAdmin = user?.role === 'admin' && !user.child_mode
  const toast = useToast()

  const [detail, setDetail] = useState<JavWorkDetail | null>(null)
  const [busy, setBusy] = useState(false)
  const [showSourcesModal, setShowSourcesModal] = useState(false)
  const [showRebind, setShowRebind] = useState(false)
  const [newCode, setNewCode] = useState('')
  const [rebindScope, setRebindScope] = useState<'file' | 'group'>('file')
  const [previewData, setPreviewData] = useState<JavPreviewResponse | null>(null)
  const [previewMode, setPreviewMode] = useState<'fill-missing' | 'replace'>('fill-missing')
  const [showCropModal, setShowCropModal] = useState(false)
  const [assetRev, setAssetRev] = useState(0)

  // 样本剧照全屏灯箱索引
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null)

  const onActionsChangeRef = useRef(onActionsChange)
  onActionsChangeRef.current = onActionsChange

  const loadWork = useCallback(async () => {
    if (!adultCap.available || !mediaId) return
    try {
      const res = await javCatalogApi.getWorkByMedia(mediaId)
      const data = res.data.data
      setDetail(data)
      setNewCode(data.work.canonical_code || '')
    } catch {
      setDetail(null)
    }
  }, [adultCap.available, mediaId])

  useEffect(() => {
    void loadWork()
  }, [loadWork])

  const extraFanartCount = detail?.extra_fanart?.length || 0

  // 灯箱键盘快捷键（← / → / Esc）——必须放在所有条件 return 之前
  useEffect(() => {
    if (lightboxIndex === null || extraFanartCount <= 0) return
    const handleKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setLightboxIndex(null)
      } else if (e.key === 'ArrowLeft') {
        setLightboxIndex((prev) => (prev === null ? null : (prev - 1 + extraFanartCount) % extraFanartCount))
      } else if (e.key === 'ArrowRight') {
        setLightboxIndex((prev) => (prev === null ? null : (prev + 1) % extraFanartCount))
      }
    }
    window.addEventListener('keydown', handleKey)
    return () => window.removeEventListener('keydown', handleKey)
  }, [lightboxIndex, extraFanartCount])

  const handleOpenPreview = useCallback(
    async (mode: 'fill-missing' | 'replace' = 'fill-missing') => {
      if (!detail?.work) return
      setBusy(true)
      setPreviewMode(mode)
      try {
        const res = await javAdminApi.preview({
          media_id: mediaId,
          code: detail.work.canonical_code,
          mode,
          bypass_cache: true,
        })
        setPreviewData(res.data.data)
      } catch (err: any) {
        toast.error(err?.response?.data?.error || '预览刮削失败')
      } finally {
        setBusy(false)
      }
    },
    [detail?.work, mediaId, toast],
  )

  const handleToggleCoverMode = useCallback(async () => {
    if (!detail?.work) return
    setBusy(true)
    const nextMode = detail.work.cover_mode === 'cover' ? 'poster' : 'cover'
    try {
      await javAdminApi.updateCoverMode(detail.work.id, {
        cover_mode: nextMode,
        crop_offset_x: typeof detail.work.crop_offset_x === 'number' ? detail.work.crop_offset_x : 1,
      })
      toast.success(nextMode === 'cover' ? '已切换为原图横版封面' : '已切换为竖版裁剪海报')
      setAssetRev((v) => v + 1)
      await loadWork()
      onRefreshMedia()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '切换封面模式失败')
    } finally {
      setBusy(false)
    }
  }, [detail?.work, loadWork, onRefreshMedia, toast])

  const latestRevertibleLog = (detail?.recent_logs || []).find((l) => !l.reverted)

  const handleUndo = useCallback(async () => {
    if (!latestRevertibleLog) return
    setBusy(true)
    try {
      await javAdminApi.undo(latestRevertibleLog.id)
      toast.success('已撤销上次修改')
      await loadWork()
      onRefreshMedia()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '撤销失败')
    } finally {
      setBusy(false)
    }
  }, [latestRevertibleLog, loadWork, onRefreshMedia, toast])

  // 将番号管理与外链操作同步给顶部 Hero 的「...」更多菜单
  useEffect(() => {
    const notify = onActionsChangeRef.current
    if (!notify) return
    if (!adultCap.available || !detail?.work) {
      notify(null)
      return
    }
    notify({
      canonicalCode: detail.work.canonical_code,
      coverMode: detail.work.cover_mode || 'poster',
      hasRevertibleLog: Boolean(latestRevertibleLog),
      busy,
      onRescrape: () => void handleOpenPreview('fill-missing'),
      onCropCover: () => setShowCropModal(true),
      onRebindCode: () => setShowRebind(true),
      onToggleCoverMode: () => void handleToggleCoverMode(),
      onShowSources: () => setShowSourcesModal(true),
      onUndo: () => void handleUndo(),
    })
  }, [
    adultCap.available,
    detail?.work,
    latestRevertibleLog,
    busy,
    handleOpenPreview,
    handleToggleCoverMode,
    handleUndo,
  ])

  useEffect(() => {
    return () => {
      onActionsChangeRef.current?.(null)
    }
  }, [])

  const handleQuickBindUnmatched = async () => {
    if (!newCode.trim()) return
    setBusy(true)
    try {
      await javAdminApi.rebind({ media_id: mediaId, code: newCode.trim(), scope: 'file' })
      toast.success('已绑定番号')
      await loadWork()
      onRefreshMedia()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '绑定番号失败')
    } finally {
      setBusy(false)
    }
  }

  if (!adultCap.available) {
    return null
  }
  if (!detail) {
    if (!isAdmin || !isJavLibrary) return null
    return (
      <Surface variant="raised" className="flex flex-wrap items-center justify-between gap-2 p-3 text-xs">
        <div className="text-[var(--nv-text-secondary)]">
          该文件尚未关联番号作品。可输入正确番号立即绑定并刮削：
        </div>
        <div className="flex items-center gap-2">
          <Input
            value={newCode}
            onChange={(e) => setNewCode(e.target.value)}
            placeholder="例如 SSIS-001"
            className="!w-40 font-mono"
          />
          <Button type="button" variant="primary" size="sm" onClick={handleQuickBindUnmatched} disabled={busy || !newCode.trim()}>
            绑定并刮削
          </Button>
        </div>
      </Surface>
    )
  }

  const { work } = detail
  const files = detail.files || []
  const parts = detail.parts || []
  const versions = detail.versions || []
  const field_sources = detail.field_sources || {}
  const extraFanart = detail.extra_fanart || []

  const handleApplyPreview = async () => {
    if (!previewData) return
    setBusy(true)
    try {
      await javAdminApi.apply({
        media_id: previewData.media_id,
        preview_id: previewData.preview_id,
        expected_revision: previewData.base_revision,
        mode: previewMode,
        idempotency_key: `detail-${previewData.media_id}-${previewData.base_revision}-${previewData.preview_id}`,
      })
      setPreviewData(null)
      toast.success('已更新作品元数据（支持撤销）')
      setAssetRev((v) => v + 1)
      await loadWork()
      onRefreshMedia()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '提交失败')
    } finally {
      setBusy(false)
    }
  }

  const handleRebind = async () => {
    if (!newCode.trim()) return
    setBusy(true)
    try {
      await javAdminApi.rebind({
        media_id: mediaId,
        code: newCode.trim(),
        scope: rebindScope,
      })
      setShowRebind(false)
      toast.success('已更新番号绑定')
      await loadWork()
      onRefreshMedia()
    } catch (err: any) {
      toast.error(err?.response?.data?.error || '修改番号失败')
    } finally {
      setBusy(false)
    }
  }

  const handleSaveCrop = async (position: number) => {
    await javAdminApi.updateCoverMode(work.id, { cover_mode: 'poster', crop_offset_x: position })
    toast.success('竖版封面裁剪区域已保存')
    setAssetRev((v) => v + 1)
    await loadWork()
    onRefreshMedia()
  }

  const hasVisibleSections = extraFanart.length > 0 || parts.length > 1 || versions.length > 1

  return (
    <>
      {hasVisibleSections && (
        <div className="space-y-6">
          {/* 独立模块：样本剧照画廊（extrafanart）+ 全屏灯箱 */}
          {extraFanart.length > 0 && (
            <section aria-labelledby="jav-samples-heading" className="space-y-3">
              <div className="flex items-center justify-between gap-3">
                <div className="flex items-center gap-2">
                  <DetailSectionTitle as="h3" id="jav-samples-heading" icon={<ImageIcon size={17} />}>
                    样本剧照
                  </DetailSectionTitle>
                  <span className="text-xs text-[var(--nv-text-tertiary)]">{extraFanart.length}</span>
                </div>
                <span className="text-xs text-[var(--nv-text-tertiary)]">点击查看大图</span>
              </div>
              <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 md:grid-cols-6">
                {extraFanart.map((_, idx) => (
                  <button
                    key={`fanart-${idx}`}
                    type="button"
                    onClick={() => setLightboxIndex(idx)}
                    className="group relative aspect-video overflow-hidden rounded-xl border border-[var(--nv-border-subtle)] bg-black/20 transition hover:border-[var(--nv-action-primary)] hover:shadow-[var(--nv-shadow-card)]"
                  >
                    <img
                      src={javCatalogApi.workAssetUrl(work.id, 'fanart', idx, assetRev)}
                      alt={`${work.canonical_code} 样本剧照 ${idx + 1}`}
                      loading="lazy"
                      className="h-full w-full object-cover transition duration-300 group-hover:scale-105"
                    />
                    <span className="absolute bottom-1.5 right-1.5 rounded bg-black/65 px-1.5 py-0.5 font-mono text-[10px] text-white/90">
                      #{idx + 1}
                    </span>
                  </button>
                ))}
              </div>
            </section>
          )}

          {/* 独立模块：分段顺序播放条 (CD1 / CD2) */}
          {parts.length > 1 && (
            <section aria-labelledby="jav-parts-heading" className="space-y-3">
              <div className="flex items-center gap-2">
                <DetailSectionTitle as="h3" id="jav-parts-heading" icon={<Layers size={17} />}>
                  分段播放
                </DetailSectionTitle>
                <span className="text-xs text-[var(--nv-text-tertiary)]">共 {parts.length} 段</span>
              </div>
              <div className="flex flex-wrap gap-2">
                {parts.map((p) => (
                  <div key={p.media_id} className="inline-flex items-center gap-1">
                    <Link
                      to={`/play/${p.media_id}`}
                      className={`inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-medium ${
                        p.media_id === mediaId
                          ? 'border-[var(--nv-action-primary)] bg-[var(--nv-action-primary)] text-white'
                          : 'border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] text-[var(--nv-text-primary)] hover:border-[var(--nv-action-primary)]'
                      }`}
                    >
                      <Play size={12} /> {p.part_label || `第 ${p.part_index} 段`}
                    </Link>
                    {isAdmin && (
                      <Button
                        size="sm"
                        variant="ghost"
                        title="拆分为独立版本"
                        onClick={async () => {
                          await javAdminApi.rebind({ media_id: p.media_id, split_part: true })
                          toast.success('已拆分该分段')
                          void loadWork()
                        }}
                      >
                        <Scissors size={12} />
                      </Button>
                    )}
                  </div>
                ))}
              </div>
            </section>
          )}

          {/* 独立模块：多版本切换 (2160p / 1080p) */}
          {versions.length > 1 && (
            <section aria-labelledby="jav-versions-heading" className="space-y-3">
              <div className="flex items-center gap-2">
                <DetailSectionTitle as="h3" id="jav-versions-heading" icon={<Layers size={17} />}>
                  多版本选择
                </DetailSectionTitle>
                <span className="text-xs text-[var(--nv-text-tertiary)]">共 {versions.length} 个文件</span>
              </div>
              <div className="flex flex-wrap gap-2">
                {versions.map((v) => (
                  <div key={v.media_id} className="inline-flex items-center gap-1 rounded-lg border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] px-2.5 py-1.5 text-xs">
                    <Link
                      to={`/media/${v.media_id}`}
                      className={v.media_id === mediaId ? 'font-semibold text-[var(--nv-action-primary)]' : 'text-[var(--nv-text-primary)]'}
                    >
                      {v.version_tag || (v.height ? `${v.height}p` : '默认版本')}
                      {v.has_chn_sub ? ' · 中字' : ''}
                      {v.is_primary ? ' ★主版本' : ''}
                    </Link>
                    <Link to={`/play/${v.media_id}`} className="ml-1 text-[var(--nv-action-primary)]" title="直接播放此版本">
                      <Play size={12} />
                    </Link>
                    {isAdmin && !v.is_primary && (
                      <button
                        type="button"
                        className="ml-1 text-[11px] text-[var(--nv-text-tertiary)] hover:text-[var(--nv-text-primary)]"
                        title="设为主版本"
                        onClick={async () => {
                          await javAdminApi.setPrimaryVersion(work.id, v.media_id)
                          toast.success('已设为主版本')
                          void loadWork()
                        }}
                      >
                        <Star size={11} />
                      </button>
                    )}
                  </div>
                ))}
              </div>
            </section>
          )}
        </div>
      )}

      {/* 样本剧照全屏灯箱 */}
      {lightboxIndex !== null && extraFanart.length > 0 && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/90 p-4 backdrop-blur-sm"
          role="dialog"
          aria-modal="true"
          aria-label="样本剧照预览"
          onClick={() => setLightboxIndex(null)}
        >
          <button
            type="button"
            aria-label="关闭灯箱"
            onClick={() => setLightboxIndex(null)}
            className="absolute right-4 top-4 rounded-full bg-white/10 p-2 text-white hover:bg-white/20"
          >
            <X size={20} />
          </button>
          {extraFanart.length > 1 && (
            <>
              <button
                type="button"
                aria-label="上一张剧照"
                onClick={(e) => {
                  e.stopPropagation()
                  setLightboxIndex((lightboxIndex - 1 + extraFanart.length) % extraFanart.length)
                }}
                className="absolute left-4 top-1/2 -translate-y-1/2 rounded-full bg-white/10 p-2.5 text-white hover:bg-white/25"
              >
                <ChevronLeft size={24} />
              </button>
              <button
                type="button"
                aria-label="下一张剧照"
                onClick={(e) => {
                  e.stopPropagation()
                  setLightboxIndex((lightboxIndex + 1) % extraFanart.length)
                }}
                className="absolute right-4 top-1/2 -translate-y-1/2 rounded-full bg-white/10 p-2.5 text-white hover:bg-white/25"
              >
                <ChevronRight size={24} />
              </button>
            </>
          )}
          <div className="flex max-h-[90vh] max-w-[92vw] flex-col items-center gap-3" onClick={(e) => e.stopPropagation()}>
            <img
              src={javCatalogApi.workAssetUrl(work.id, 'fanart', lightboxIndex, assetRev)}
              alt={`${work.canonical_code} 剧照 ${lightboxIndex + 1}`}
              className="max-h-[82vh] max-w-[90vw] rounded-lg object-contain shadow-2xl"
            />
            <div className="rounded-full bg-black/70 px-3 py-1 font-mono text-xs text-white/90">
              {work.canonical_code} · 剧照 {lightboxIndex + 1} / {extraFanart.length}（支持 ← / → / Esc）
            </div>
          </div>
        </div>
      )}

      {/* 字段出处弹窗（从顶部 Hero「...」菜单打开） */}
      <Modal open={showSourcesModal} onClose={() => setShowSourcesModal(false)} size="md" ariaLabel="字段来源追溯">
        <ModalHeader
          title={`字段来源追溯 · ${work.canonical_code}`}
          description={`主来源：${work.primary_source || '未知'} · 关联文件：${files.length} · 修订号 v${work.revision}`}
          onClose={() => setShowSourcesModal(false)}
        />
        <ModalBody className="space-y-3 text-xs">
          {Object.keys(field_sources || {}).length === 0 ? (
            <div className="py-4 text-center text-[var(--nv-text-tertiary)]">暂无字段来源记录</div>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {Object.entries(field_sources || {}).map(([field, src]) => (
                <Tag key={field} tone="neutral">{field}: {src}</Tag>
              ))}
            </div>
          )}
        </ModalBody>
        <ModalFooter>
          <Button variant="primary" onClick={() => setShowSourcesModal(false)}>关闭</Button>
        </ModalFooter>
      </Modal>

      {/* 重新刮削预览弹窗 */}
      <Modal open={Boolean(previewData)} onClose={() => setPreviewData(null)} size="lg" ariaLabel="重新刮削预览">
        <ModalHeader title={`重新刮削预览 · ${work.canonical_code}`} onClose={() => setPreviewData(null)} />
        <ModalBody className="space-y-3 text-xs">
          <div className="flex items-center gap-2">
            <Select value={previewMode} onChange={(e) => void handleOpenPreview(e.target.value as 'fill-missing' | 'replace')} className="!w-44">
              <option value="fill-missing">仅补缺失</option>
              <option value="replace">替换未锁字段</option>
            </Select>
          </div>
          {previewData?.error_message && <div className="text-amber-700 dark:text-amber-400">{previewData.error_message}</div>}
          {(previewData?.diffs || []).map((d) => (
            <div key={d.field} className="rounded border border-[var(--nv-border-subtle)] p-2">
              <div className="flex items-center gap-2">
                <span className="font-mono font-semibold">{d.field}</span>
                {d.source && <Tag tone="neutral">{d.source}</Tag>}
                {d.locked && <Tag tone="warning">已锁定</Tag>}
              </div>
              <div className="text-[var(--nv-text-tertiary)]">当前：{d.before || '（空）'}</div>
              <div className="text-emerald-700 dark:text-emerald-400">候选：{d.after}</div>
            </div>
          ))}
        </ModalBody>
        <ModalFooter>
          <Button variant="ghost" onClick={() => setPreviewData(null)}>取消</Button>
          <Button variant="primary" loading={busy} disabled={!previewData?.candidate} onClick={handleApplyPreview}>
            <Eye size={13} /> 确认提交
          </Button>
        </ModalFooter>
      </Modal>

      {/* 修改番号弹窗 */}
      <Modal open={showRebind} onClose={() => setShowRebind(false)} size="md" ariaLabel="修改番号">
        <ModalHeader title="修改番号（人工绑定优先于扫描）" onClose={() => setShowRebind(false)} />
        <ModalBody className="space-y-3 text-xs">
          <Input value={newCode} onChange={(e) => setNewCode(e.target.value)} className="font-mono" placeholder="SSIS-001" />
          <Select value={rebindScope} onChange={(e) => setRebindScope(e.target.value as 'file' | 'group')}>
            <option value="file">仅影响当前文件</option>
            <option value="group">影响同作品组全部 {files.length} 个文件</option>
          </Select>
        </ModalBody>
        <ModalFooter>
          <Button variant="ghost" onClick={() => setShowRebind(false)}>取消</Button>
          <Button variant="primary" loading={busy} onClick={handleRebind}>确认修改</Button>
        </ModalFooter>
      </Modal>

      {/* 可拖拽 2:3 竖版封面裁剪弹窗 */}
      <JavCoverCropModal
        open={showCropModal}
        title={`裁剪竖版封面 · ${work.canonical_code}`}
        imageUrl={javCatalogApi.workAssetUrl(work.id, 'cover', undefined, assetRev)}
        initialPosition={typeof work.crop_offset_x === 'number' ? work.crop_offset_x : 1}
        onClose={() => setShowCropModal(false)}
        onSave={handleSaveCrop}
      />
    </>
  )
}
