import { useState } from 'react'
import { Link } from 'react-router-dom'
import { javCatalogApi, type JavWorkListItem } from '@/api/jav'
import {
  AlertTriangle,
  Calendar,
  Clock,
  Crop,
  Edit3,
  ExternalLink,
  Film,
  Heart,
  Image as ImageIcon,
  Play,
  RefreshCw,
  Subtitles,
  Tag as TagIcon,
  User,
} from 'lucide-react'

export interface JavCardProps {
  work: JavWorkListItem
  displayMode: 'landscape' | 'portrait'
  isAdmin: boolean
  preferChineseTitle?: boolean
  assetRev?: number
  onFilterActor: (name: string) => void
  onFilterMaker: (name: string) => void
  onFilterSeries: (name: string) => void
  onFilterPrefix: (prefix: string) => void
  onFilterScrapedTag: (tag: string) => void
  onFilterUserTag: (tag: string) => void
  onRateFavorite: (work: JavWorkListItem, rating: number) => void
  onOpenCrop: (work: JavWorkListItem) => void
  onOpenQuickEdit: (work: JavWorkListItem) => void
  onOpenUserTagModal: (work: JavWorkListItem) => void
}

function getPrefix(code: string): string {
  const m = (code || '').toUpperCase().match(/^([A-Z0-9]+)[-_]/)
  return m ? m[1] : ''
}

function getWorkDisplayMeta(work: JavWorkListItem, displayMode: 'landscape' | 'portrait', preferChineseTitle: boolean, assetRev: number, retrySeed: number) {
  const portrait = displayMode === 'portrait'
  const hasImg = work.has_cover || work.has_poster
  const kind = portrait ? (work.has_poster ? 'poster' : 'cover') : (work.has_cover ? 'cover' : 'poster')
  const imgUrl = javCatalogApi.workAssetUrl(work.id, kind, undefined, assetRev + retrySeed)
  const detailLink = work.primary_media_id ? `/media/${work.primary_media_id}` : '#'
  const playLink = work.primary_media_id ? `/play/${work.primary_media_id}` : '#'
  const favRating = Number(work.favorite_rating || 0)
  const cropPercent = Math.round(Math.max(0, Math.min(1, work.crop_offset_x ?? 1)) * 100)
  const prefix = getPrefix(work.canonical_code)

  const rawTitle =
    preferChineseTitle && work.translated_title?.trim()
      ? work.translated_title.trim()
      : work.title || work.orig_title || work.canonical_code
  const codeEscape = (work.canonical_code || '').replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const strippedTitle = codeEscape
    ? rawTitle.replace(new RegExp(`^${codeEscape}[\\s:：·_-]*`, 'i'), '').trim()
    : rawTitle
  const displayTitle = strippedTitle || rawTitle

  const scrapedTags = (work.genres || '')
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean)
    .slice(0, portrait ? 4 : 6)
  const userTags = (work.user_tags || []).slice(0, 4)

  const progressPct =
    work.watch_duration > 0 && work.watch_position > 0
      ? Math.min(100, Math.round((work.watch_position / work.watch_duration) * 100))
      : 0

  return {
    portrait,
    hasImg,
    kind,
    imgUrl,
    detailLink,
    playLink,
    favRating,
    cropPercent,
    prefix,
    rawTitle,
    displayTitle,
    scrapedTags,
    userTags,
    progressPct,
  }
}

export default function JavCard({
  work,
  displayMode,
  isAdmin,
  preferChineseTitle = true,
  assetRev = 0,
  onFilterActor,
  onFilterMaker,
  onFilterSeries,
  onFilterPrefix,
  onFilterScrapedTag,
  onFilterUserTag,
  onRateFavorite,
  onOpenCrop,
  onOpenQuickEdit,
  onOpenUserTagModal,
}: JavCardProps) {
  const [imgFailed, setImgFailed] = useState(false)
  const [retrySeed, setRetrySeed] = useState(0)
  const [hoverRating, setHoverRating] = useState<number | null>(null)

  const {
    portrait,
    hasImg,
    kind,
    imgUrl,
    detailLink,
    playLink,
    favRating,
    cropPercent,
    prefix,
    rawTitle,
    displayTitle,
    scrapedTags,
    userTags,
    progressPct,
  } = getWorkDisplayMeta(work, displayMode, preferChineseTitle, assetRev, retrySeed)
  const activeRating = hoverRating ?? favRating

  return (
    <article className="group flex flex-col overflow-hidden rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface)] shadow-sm transition-all hover:border-[var(--nv-action-primary)]/70 hover:shadow-md">
      {/* 封面区域：严格还原 JavBoss 横版 800/538 或竖版 2/3（实时按 crop_offset_x 定位） */}
      <div
        className="relative overflow-hidden bg-[var(--nv-bg-control)]"
        style={{ aspectRatio: portrait ? '2 / 3' : '800 / 538' }}
      >
        <Link to={detailLink} className="block h-full w-full">
          {!hasImg || imgFailed ? (
            <div className="flex h-full w-full flex-col items-center justify-center gap-1.5 p-3 text-center text-xs text-[var(--nv-text-tertiary)]">
              <Film size={24} className="opacity-50" />
              <span className="font-mono font-bold text-[var(--nv-text-secondary)]">{work.canonical_code}</span>
              {imgFailed && (
                <button
                  type="button"
                  onClick={(e) => {
                    e.preventDefault()
                    e.stopPropagation()
                    setImgFailed(false)
                    setRetrySeed((n) => n + 1)
                  }}
                  className="inline-flex items-center gap-1 rounded bg-[var(--nv-bg-surface)] px-2 py-0.5 text-[11px] text-[var(--nv-action-primary)]"
                >
                  <RefreshCw size={11} /> 重试封面
                </button>
              )}
            </div>
          ) : (
            <img
              src={imgUrl}
              alt={`${work.canonical_code} ${displayTitle}`}
              loading="lazy"
              decoding="async"
              onError={() => setImgFailed(true)}
              className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-[1.03]"
              style={
                portrait && kind === 'cover'
                  ? { objectPosition: `${cropPercent}% 50%` }
                  : undefined
              }
            />
          )}
        </Link>

        {/* 左上角仅保留极简状态角标（中字/无码/清晰度），番号移至下方标题区避免遮挡人物面部 */}
        {(work.has_chn_sub || work.is_uncensored || work.quality_tag) && (
          <div className="pointer-events-none absolute left-2 top-2 flex max-w-[65%] flex-wrap gap-1">
            {work.has_chn_sub && (
              <span className="inline-flex items-center gap-0.5 rounded bg-emerald-600/90 px-1.5 py-0.5 text-[10px] font-semibold text-white">
                <Subtitles size={10} /> 中字
              </span>
            )}
            {work.is_uncensored && (
              <span className="rounded bg-rose-600/90 px-1.5 py-0.5 text-[10px] font-semibold text-white">
                无码
              </span>
            )}
            {work.quality_tag && (
              <span className="rounded bg-indigo-600/90 px-1.5 py-0.5 text-[10px] font-semibold text-white">
                {work.quality_tag}
              </span>
            )}
          </div>
        )}

        {/* 右上角：剧照数 / 多文件 / 待确认 */}
        <div className="pointer-events-none absolute right-2 top-2 flex flex-col items-end gap-1">
          {work.needs_review && (
            <span className="inline-flex items-center gap-0.5 rounded bg-amber-500/90 px-1.5 py-0.5 text-[10px] font-semibold text-black">
              <AlertTriangle size={10} /> 待确认
            </span>
          )}
          {work.file_count > 1 && (
            <span className="rounded bg-black/75 px-1.5 py-0.5 text-[10px] font-medium text-white">
              {work.part_count > 1 ? `${work.part_count}段` : `${work.file_count}版`}
            </span>
          )}
          {(work.sample_count || 0) > 0 && (
            <span className="inline-flex items-center gap-0.5 rounded bg-black/70 px-1.5 py-0.5 text-[10px] text-white/90">
              <ImageIcon size={10} /> {work.sample_count}
            </span>
          )}
        </div>

        {/* 悬停底部快捷操作条（JavBoss 同款：播放 / 喜爱度快评 / 裁切 / 编辑 / 自定义标签 / 外链） */}
        <div className="absolute inset-x-0 bottom-0 flex items-center justify-between gap-1 bg-gradient-to-t from-black/85 via-black/55 to-transparent px-2 pb-2 pt-7 opacity-100 transition-opacity sm:opacity-0 sm:group-hover:opacity-100">
          {/* 5 颗心形喜爱度快速评分 */}
          <div
            className="flex items-center gap-0.5 rounded-full bg-black/65 px-1.5 py-1 backdrop-blur-sm"
            onMouseLeave={() => setHoverRating(null)}
            title={favRating > 0 ? `喜爱度 ${favRating.toFixed(1)} 分（再次点击同分可清空）` : '点击设置喜爱度评分'}
          >
            {[1, 2, 3, 4, 5].map((star) => {
              const filled = activeRating >= star
              return (
                <button
                  key={star}
                  type="button"
                  onClick={(e) => {
                    e.preventDefault()
                    e.stopPropagation()
                    onRateFavorite(work, favRating === star ? 0 : star)
                  }}
                  onMouseEnter={() => setHoverRating(star)}
                  className="p-0.5 transition-transform hover:scale-110"
                  aria-label={`喜爱度 ${star} 分`}
                >
                  <Heart
                    size={13}
                    className={filled ? 'text-amber-400' : 'text-white/60'}
                    fill={filled ? 'currentColor' : 'none'}
                  />
                </button>
              )
            })}
          </div>

          {/* 右侧操作按钮 */}
          <div className="flex items-center gap-1">
            {work.primary_media_id && (
              <Link
                to={playLink}
                title="立即播放"
                className="flex h-7 w-7 items-center justify-center rounded-full bg-[var(--nv-action-primary)] text-white shadow hover:brightness-110"
              >
                <Play size={13} fill="currentColor" />
              </Link>
            )}
            <button
              type="button"
              title="管理自定义标签"
              onClick={() => onOpenUserTagModal(work)}
              className="flex h-7 w-7 items-center justify-center rounded-full bg-black/65 text-white hover:bg-emerald-600"
            >
              <TagIcon size={12} />
            </button>
            {isAdmin && work.has_cover && (
              <button
                type="button"
                title="拖动裁切竖版封面"
                onClick={() => onOpenCrop(work)}
                className="flex h-7 w-7 items-center justify-center rounded-full bg-black/65 text-white hover:bg-[var(--nv-action-primary)]"
              >
                <Crop size={12} />
              </button>
            )}
            {isAdmin && (
              <button
                type="button"
                title="编辑作品元数据"
                onClick={() => onOpenQuickEdit(work)}
                className="flex h-7 w-7 items-center justify-center rounded-full bg-black/65 text-white hover:bg-[var(--nv-action-primary)]"
              >
                <Edit3 size={12} />
              </button>
            )}
            <a
              href={`https://javdb.com/search?q=${encodeURIComponent(work.canonical_code)}`}
              target="_blank"
              rel="noopener noreferrer"
              title="在 JavDB 搜索"
              className="flex h-7 w-7 items-center justify-center rounded-full bg-black/65 text-white/90 hover:bg-[var(--nv-action-primary)]"
            >
              <ExternalLink size={12} />
            </a>
          </div>
        </div>

        {/* 观看进度条 */}
        {progressPct > 0 && (
          <div className="absolute inset-x-0 bottom-0 h-1 bg-black/50">
            <div
              className="h-full bg-[var(--nv-action-primary)]"
              style={{ width: `${work.watch_completed ? 100 : progressPct}%` }}
            />
          </div>
        )}
      </div>

      {/* 卡片主体信息 */}
      <div className="flex flex-1 flex-col gap-1.5 p-2.5">
        <div className="line-clamp-2 text-xs font-semibold leading-snug text-[var(--nv-text-primary)]">
          <button
            type="button"
            onClick={() => prefix && onFilterPrefix(prefix)}
            title={prefix ? `点击按前缀 ${prefix} 筛选` : work.canonical_code}
            className="mr-1.5 inline-block rounded bg-[var(--nv-bg-control)] px-1.5 py-0.5 align-baseline font-mono text-[11px] font-bold text-[var(--nv-action-primary)] transition hover:bg-[var(--nv-action-primary)] hover:text-white"
          >
            {work.canonical_code}
          </button>
          <Link
            to={detailLink}
            className="hover:text-[var(--nv-action-primary)]"
            title={rawTitle}
          >
            {displayTitle}
          </Link>
        </div>

        {/* 发行日 + 时长 + 喜爱度数值 */}
        <div className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[11px] text-[var(--nv-text-tertiary)]">
          {work.release_date && (
            <span className="inline-flex items-center gap-1">
              <Calendar size={11} />
              {work.release_date}
            </span>
          )}
          {work.duration > 0 && (
            <span className="inline-flex items-center gap-1">
              <Clock size={11} />
              {work.duration} 分钟
            </span>
          )}
          {favRating > 0 && (
            <span className="ml-auto inline-flex items-center gap-0.5 font-semibold text-amber-500">
              <Heart size={10} fill="currentColor" /> {favRating.toFixed(1)}
            </span>
          )}
        </div>

        {/* 片商与系列一键下钻 */}
        {(work.maker || work.series_name) && (
          <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px]">
            {work.maker && (
              <button
                type="button"
                onClick={() => onFilterMaker(work.maker)}
                className="max-w-[55%] truncate text-indigo-600 hover:underline dark:text-indigo-400"
                title={`按片商筛选：${work.maker}`}
              >
                {work.maker}
              </button>
            )}
            {work.series_name && (
              <button
                type="button"
                onClick={() => onFilterSeries(work.series_name)}
                className="max-w-[45%] truncate text-violet-600 hover:underline dark:text-violet-400"
                title={`按系列筛选：${work.series_chinese || work.series_name}`}
              >
                · {work.series_chinese || work.series_name}
              </button>
            )}
          </div>
        )}

        {/* 女优胶囊 */}
        {(work.actresses || []).length > 0 && (
          <div className="flex flex-wrap gap-1">
            {work.actresses.slice(0, 4).map((name) => (
              <button
                key={name}
                type="button"
                onClick={() => onFilterActor(name)}
                className="inline-flex items-center gap-0.5 rounded-full bg-[var(--nv-bg-control)] px-2 py-0.5 text-[11px] font-medium text-[var(--nv-text-primary)] hover:bg-[var(--nv-action-primary)] hover:text-white"
              >
                <User size={10} />
                {name}
              </button>
            ))}
            {work.actresses.length > 4 && (
              <span className="rounded-full bg-[var(--nv-bg-control)] px-1.5 py-0.5 text-[10px] text-[var(--nv-text-tertiary)]">
                +{work.actresses.length - 4}
              </span>
            )}
          </div>
        )}

        {/* 双色标签：绿色自定义标签 + 橙色刮削标签 */}
        {(userTags.length > 0 || scrapedTags.length > 0) && (
          <div className="mt-auto flex flex-wrap gap-1 pt-1">
            {userTags.map((ut) => (
              <button
                key={ut.id}
                type="button"
                onClick={() => onFilterUserTag(ut.name)}
                className="rounded border border-emerald-500/35 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 hover:border-emerald-500 dark:text-emerald-300"
              >
                {ut.name}
              </button>
            ))}
            {scrapedTags.map((tg) => (
              <button
                key={tg}
                type="button"
                onClick={() => onFilterScrapedTag(tg)}
                className="rounded border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 text-[10px] text-amber-700 hover:border-amber-500 dark:text-amber-300"
              >
                {tg}
              </button>
            ))}
          </div>
        )}
      </div>
    </article>
  )
}

export function JavListRow({
  work,
  displayMode,
  isAdmin,
  preferChineseTitle = true,
  assetRev = 0,
  onFilterActor,
  onFilterMaker,
  onFilterSeries,
  onFilterPrefix,
  onFilterScrapedTag,
  onFilterUserTag,
  onRateFavorite,
  onOpenCrop,
  onOpenQuickEdit,
  onOpenUserTagModal,
}: JavCardProps) {
  const [imgFailed, setImgFailed] = useState(false)
  const [retrySeed, setRetrySeed] = useState(0)
  const [hoverRating, setHoverRating] = useState<number | null>(null)

  const {
    portrait,
    hasImg,
    kind,
    imgUrl,
    detailLink,
    playLink,
    favRating,
    cropPercent,
    prefix,
    rawTitle,
    displayTitle,
    scrapedTags,
    userTags,
    progressPct,
  } = getWorkDisplayMeta(work, displayMode, preferChineseTitle, assetRev, retrySeed)
  const activeRating = hoverRating ?? favRating

  return (
    <article className="group flex w-full min-w-0 flex-col gap-3 overflow-hidden rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface)] p-3 transition-colors hover:border-[var(--nv-action-primary)]/70 sm:flex-row sm:items-center">
      {/* 左侧缩略图 */}
      <div
        className={`relative shrink-0 overflow-hidden rounded-lg bg-[var(--nv-bg-control)] ${
          portrait ? 'w-20 sm:w-20' : 'w-full sm:w-40'
        }`}
        style={{ aspectRatio: portrait ? '2 / 3' : '800 / 538' }}
      >
        <Link to={detailLink} className="block h-full w-full">
          {!hasImg || imgFailed ? (
            <div className="flex h-full w-full flex-col items-center justify-center gap-1 text-[var(--nv-text-tertiary)]">
              <Film size={18} />
              <span className="font-mono text-[10px]">{work.canonical_code}</span>
            </div>
          ) : (
            <img
              src={imgUrl}
              alt={`${work.canonical_code} ${displayTitle}`}
              loading="lazy"
              decoding="async"
              onError={() => setImgFailed(true)}
              className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-[1.03]"
              style={portrait && kind === 'cover' ? { objectPosition: `${cropPercent}% 50%` } : undefined}
            />
          )}
        </Link>
        {progressPct > 0 && (
          <div className="absolute inset-x-0 bottom-0 h-1 bg-black/50">
            <div
              className="h-full bg-[var(--nv-action-primary)]"
              style={{ width: `${work.watch_completed ? 100 : progressPct}%` }}
            />
          </div>
        )}
      </div>

      {/* 中间详情区 */}
      <div className="min-w-0 flex-1 space-y-1.5">
        <div className="flex min-w-0 items-center gap-1.5">
          <button
            type="button"
            onClick={() => prefix && onFilterPrefix(prefix)}
            title={prefix ? `点击按前缀 ${prefix} 筛选` : work.canonical_code}
            className="shrink-0 rounded bg-[var(--nv-bg-control)] px-1.5 py-0.5 font-mono text-[11px] font-bold text-[var(--nv-action-primary)] transition hover:bg-[var(--nv-action-primary)] hover:text-white"
          >
            {work.canonical_code}
          </button>
          <Link
            to={detailLink}
            title={rawTitle}
            className="block min-w-0 flex-1 truncate text-sm font-semibold text-[var(--nv-text-primary)] hover:text-[var(--nv-action-primary)]"
          >
            {displayTitle}
          </Link>
          {work.has_chn_sub && (
            <span className="inline-flex shrink-0 items-center gap-0.5 rounded bg-emerald-600/90 px-1.5 py-0.5 text-[10px] font-semibold text-white">
              <Subtitles size={10} /> 中字
            </span>
          )}
          {work.is_uncensored && (
            <span className="shrink-0 rounded bg-rose-600/90 px-1.5 py-0.5 text-[10px] font-semibold text-white">无码</span>
          )}
          {work.quality_tag && (
            <span className="shrink-0 rounded bg-indigo-600/90 px-1.5 py-0.5 text-[10px] font-semibold text-white">
              {work.quality_tag}
            </span>
          )}
          {(work.sample_count || 0) > 0 && (
            <span className="hidden shrink-0 items-center gap-0.5 rounded bg-[var(--nv-bg-control)] px-1.5 py-0.5 text-[10px] text-[var(--nv-text-tertiary)] sm:inline-flex">
              <ImageIcon size={10} /> {work.sample_count}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-[var(--nv-text-tertiary)]">
          {work.release_date && (
            <span className="inline-flex items-center gap-1">
              <Calendar size={11} /> {work.release_date}
            </span>
          )}
          {work.duration > 0 && (
            <span className="inline-flex items-center gap-1">
              <Clock size={11} /> {work.duration} 分钟
            </span>
          )}
          {work.maker && (
            <button
              type="button"
              onClick={() => onFilterMaker(work.maker)}
              className="text-indigo-600 hover:underline dark:text-indigo-400"
            >
              {work.maker}
            </button>
          )}
          {work.series_name && (
            <button
              type="button"
              onClick={() => onFilterSeries(work.series_name)}
              className="text-violet-600 hover:underline dark:text-violet-400"
            >
              · {work.series_chinese || work.series_name}
            </button>
          )}
          {(work.actresses || []).slice(0, 5).map((name) => (
            <button
              key={name}
              type="button"
              onClick={() => onFilterActor(name)}
              className="inline-flex items-center gap-0.5 rounded-full bg-[var(--nv-bg-control)] px-2 py-0.5 text-[11px] font-medium text-[var(--nv-text-primary)] hover:bg-[var(--nv-action-primary)] hover:text-white"
            >
              <User size={10} /> {name}
            </button>
          ))}
        </div>

        {(userTags.length > 0 || scrapedTags.length > 0) && (
          <div className="flex flex-wrap gap-1">
            {userTags.map((ut) => (
              <button
                key={ut.id}
                type="button"
                onClick={() => onFilterUserTag(ut.name)}
                className="rounded border border-emerald-500/35 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 hover:border-emerald-500 dark:text-emerald-300"
              >
                {ut.name}
              </button>
            ))}
            {scrapedTags.map((tg) => (
              <button
                key={tg}
                type="button"
                onClick={() => onFilterScrapedTag(tg)}
                className="rounded border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 text-[10px] text-amber-700 hover:border-amber-500 dark:text-amber-300"
              >
                {tg}
              </button>
            ))}
          </div>
        )}
      </div>

      {/* 右侧快捷操作 */}
      <div className="flex shrink-0 flex-wrap items-center gap-1.5 sm:flex-col sm:items-end sm:justify-between">
        <div className="flex items-center gap-1.5">
          <div
            className="flex items-center gap-0.5 rounded-full border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-control)] px-2 py-1"
            onMouseLeave={() => setHoverRating(null)}
            title="点击设置喜爱度"
          >
            {[1, 2, 3, 4, 5].map((star) => {
              const filled = activeRating >= star
              return (
                <button
                  key={star}
                  type="button"
                  onMouseEnter={() => setHoverRating(star)}
                  onClick={() => onRateFavorite(work, favRating === star ? 0 : star)}
                  className="p-0.5 transition hover:scale-110"
                >
                  <Heart
                    size={12}
                    fill={filled ? 'currentColor' : 'none'}
                    className={filled ? 'text-rose-500' : 'text-[var(--nv-text-tertiary)]'}
                  />
                </button>
              )
            })}
          </div>
          {work.primary_media_id && (
            <Link
              to={playLink}
              className="inline-flex h-8 items-center gap-1 rounded-lg bg-[var(--nv-action-primary)] px-3 text-xs font-medium text-white hover:bg-[var(--nv-action-primary-hover)]"
            >
              <Play size={12} fill="currentColor" /> 播放
            </Link>
          )}
        </div>

        <div className="flex items-center gap-1 text-[var(--nv-text-secondary)]">
          <button
            type="button"
            onClick={() => onOpenUserTagModal(work)}
            title="管理自定义标签"
            className="flex h-7 w-7 items-center justify-center rounded-lg hover:bg-[var(--nv-fill-hover)] hover:text-emerald-600"
          >
            <TagIcon size={12} />
          </button>
          {isAdmin && (
            <>
              <button
                type="button"
                onClick={() => onOpenCrop(work)}
                title="调整竖版封面裁剪区域"
                className="flex h-7 w-7 items-center justify-center rounded-lg hover:bg-[var(--nv-fill-hover)] hover:text-[var(--nv-action-primary)]"
              >
                <Crop size={12} />
              </button>
              <button
                type="button"
                onClick={() => onOpenQuickEdit(work)}
                title="快速编辑"
                className="flex h-7 w-7 items-center justify-center rounded-lg hover:bg-[var(--nv-fill-hover)] hover:text-[var(--nv-action-primary)]"
              >
                <Edit3 size={12} />
              </button>
            </>
          )}
          <a
            href={`https://javdb.com/search?q=${encodeURIComponent(work.canonical_code)}&f=all`}
            target="_blank"
            rel="noreferrer"
            title="在 JavDB 查看"
            className="flex h-7 w-7 items-center justify-center rounded-lg hover:bg-[var(--nv-fill-hover)] hover:text-[var(--nv-action-primary)]"
          >
            <ExternalLink size={12} />
          </a>
          {imgFailed && (
            <button
              type="button"
              onClick={() => {
                setImgFailed(false)
                setRetrySeed((n) => n + 1)
              }}
              title="重试加载封面"
              className="flex h-7 w-7 items-center justify-center rounded-lg hover:bg-[var(--nv-fill-hover)]"
            >
              <RefreshCw size={12} />
            </button>
          )}
        </div>
      </div>
    </article>
  )
}
