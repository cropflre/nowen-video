import { useState } from 'react'
import { ArrowUpRight, CircleHelp, Copy, Github, History, HeartHandshake, MessageCircle, MonitorPlay, Rocket, Users } from 'lucide-react'
import { Surface, Tag } from '@/components/design-system'
import { useTranslation } from '@/i18n'
import alipayQr from './about-assets/alipay.png'
import wechatQr from './about-assets/wechat.jpg'
import qqGroupQr from './about-assets/qq-group.jpg'
import officialWechatQr from './about-assets/nowen-lab-wechat.jpg'

const qqGroupNumber = '1093473044'

const repo = 'https://github.com/cropflre/nowen-video'
const javBossRepo = 'https://github.com/Solr159/JavBoss'
const links = [
  { label: 'about.source', icon: Github, url: repo },
  { label: 'about.releases', icon: History, url: repo + '/releases' },
  { label: 'about.feedback', icon: CircleHelp, url: repo + '/issues' },
  { label: 'about.demo', icon: MonitorPlay, url: 'https://video.nowen.cn/' },
] as const

export default function NowenVideoAboutPanel({ version, onOpenEcosystem }: { version: string; onOpenEcosystem: () => void }) {
  const { t } = useTranslation()
  const [inspirationBefore, inspirationAfter = ''] = t('about.inspiration').split('{name}')
  const [qqCopyStatus, setQqCopyStatus] = useState<'copied' | 'unavailable' | null>(null)
  const copyQqGroup = async () => {
    try {
      await navigator.clipboard.writeText(qqGroupNumber)
      setQqCopyStatus('copied')
    } catch {
      setQqCopyStatus('unavailable')
    }
  }
  return (
    <div className="nv-ecosystem">
      <Surface as="section" variant="raised" className="nv-ecosystem-banner">
        <img src="/assets/nowen-video.svg" width={48} height={48} alt="" className="h-12 w-12 shrink-0 rounded-xl" />
        <div className="min-w-0">
          <Tag tone="brand">{t('about.openSource')}</Tag>
          <h3 className="mt-2 text-lg font-semibold text-[var(--nv-text-primary)]">{t('about.product')}</h3>
          <p className="mt-1 text-sm leading-relaxed text-[var(--nv-text-secondary)]">{t('about.description')}</p>
          <dl className="mt-3 flex flex-wrap items-baseline gap-x-2 gap-y-1 text-sm text-[var(--nv-text-secondary)]">
            <dt>{t('admin.currentVersion')}</dt>
            <dd className="min-w-0 break-all"><code>{version}</code></dd>
          </dl>
        </div>
      </Surface>
      <Surface as="section" className="nv-ecosystem-card">
        <h4 className="font-semibold text-[var(--nv-text-primary)]">{t('about.resources')}</h4>
        <div className="nv-ecosystem-actions">
          {links.map(({ label, icon: Icon, url }) => (
            <a key={label} className="nv-button" data-variant="secondary" data-size="sm" href={url} target="_blank" rel="noopener noreferrer">
              <Icon size={14} aria-hidden="true" />{t(label)}<ArrowUpRight size={14} aria-hidden="true" />
            </a>
          ))}
        </div>
      </Surface>
      <Surface as="section" className="nv-ecosystem-card">
        <div className="nv-ecosystem-card-heading">
          <span className="nv-ecosystem-icon text-[var(--nv-action-primary)]"><Rocket size={18} aria-hidden="true" /></span>
          <div className="min-w-0">
            <h4 className="font-semibold text-[var(--nv-text-primary)]">{t('admin.simple.ecosystem')}</h4>
            <p className="mt-1 text-sm text-[var(--nv-text-secondary)]">{t('about.ecosystemHint')}</p>
          </div>
        </div>
        <div className="nv-ecosystem-actions">
          <button type="button" className="nv-button" data-variant="secondary" data-size="sm" onClick={onOpenEcosystem}>
            {t('about.openEcosystem')}
          </button>
        </div>
      </Surface>
      <Surface as="section" className="nv-ecosystem-card">
        <h4 className="font-semibold text-[var(--nv-text-primary)]">{t('about.community')}</h4>
        <div className="mt-3 grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,17rem),1fr))]">
          {([
            { kind: 'qq', src: qqGroupQr, icon: Users, tone: 'var(--color-accent)' },
            { kind: 'officialWechat', src: officialWechatQr, icon: MessageCircle, tone: 'var(--color-playful)' },
          ] as const).map(({ kind, src, icon: Icon, tone }) => {
            const name = t(`about.${kind}Title`)
            return (
              <article key={kind} className="flex min-w-0 items-center justify-between gap-2 rounded-2xl border border-[var(--nv-border-subtle)] p-3 sm:gap-3 sm:p-4"
                style={{ background: `linear-gradient(135deg, color-mix(in srgb, ${tone} 12%, var(--nv-bg-surface)), var(--nv-bg-surface))` }}>
                <div className="min-w-0">
                  <h5 className="flex items-center gap-1.5 text-sm font-semibold text-[var(--nv-text-primary)]"><Icon size={16} className="shrink-0" style={{ color: tone }} aria-hidden="true" />{name}</h5>
                  <p className="mt-1 text-xs leading-relaxed text-[var(--nv-text-secondary)]">{t(`about.${kind}Hint`)}</p>
                  {kind === 'qq' && (
                    <div className="mt-2 flex flex-wrap items-center gap-1.5">
                      <code className="select-all rounded-md bg-[var(--nv-fill-hover)] px-1.5 py-1 text-xs text-[var(--nv-text-primary)]">{qqGroupNumber}</code>
                      <button type="button" className="nv-button" data-variant="ghost" data-size="sm" onClick={copyQqGroup}>
                        <Copy size={13} aria-hidden="true" />{t('about.copyGroup')}
                      </button>
                      <span role="status" className="basis-full text-xs text-[var(--nv-text-secondary)]">
                        {qqCopyStatus ? t(qqCopyStatus === 'copied' ? 'about.groupCopied' : 'about.groupCopyUnavailable') : ''}
                      </span>
                    </div>
                  )}
                </div>
                <a href={src} target="_blank" rel="noopener noreferrer" aria-label={t('about.viewCode', { name })}
                  className="block size-[84px] shrink-0 cursor-zoom-in overflow-hidden rounded-xl border border-[var(--nv-border-subtle)] bg-white p-1.5 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--nv-action-muted)] sm:size-[104px]">
                  <img src={src} alt={name} className={`h-full w-full rounded-lg ${kind === 'qq' ? 'object-cover' : 'object-contain'}`} loading="lazy" />
                </a>
              </article>
            )
          })}
        </div>
      </Surface>
      <Surface as="section" className="nv-ecosystem-card">
        <details>
          <summary className="cursor-pointer rounded-lg py-1 font-semibold text-[var(--nv-text-primary)]">
            <HeartHandshake className="mx-1 inline-block" size={17} aria-hidden="true" /> {t('about.support')}
          </summary>
          <p className="mt-2 text-sm text-[var(--nv-text-secondary)]">{t('about.supportHint')}</p>
          <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
            {([{ key: 'wechat', src: wechatQr }, { key: 'alipay', src: alipayQr }] as const).map(({ key, src }) => (
              <figure key={key} className="flex min-w-0 flex-col items-center gap-2 rounded-xl border border-[var(--nv-border-subtle)] p-3">
                <figcaption className="text-sm font-medium text-[var(--nv-text-primary)]">{t(`about.${key}`)}</figcaption>
                <a href={src} target="_blank" rel="noopener noreferrer" aria-label={t('about.viewCode', { name: t(`about.${key}`) })}>
                  <img src={src} alt={t(`about.${key}`)} className="h-52 w-44 max-w-full rounded-lg bg-white object-contain" loading="lazy" />
                </a>
              </figure>
            ))}
          </div>
        </details>
      </Surface>
      <p className="px-1 text-xs leading-relaxed text-[var(--nv-text-tertiary)]">
        {inspirationBefore}
        <a
          href={javBossRepo}
          target="_blank"
          rel="noopener noreferrer"
          className="rounded underline decoration-current/30 underline-offset-2 transition-colors hover:text-[var(--nv-text-secondary)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--nv-action-muted)]"
        >
          JavBoss
        </a>
        {inspirationAfter}
      </p>
    </div>
  )
}
