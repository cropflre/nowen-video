import { ArrowUpRight, CircleHelp, Github, History, HeartHandshake, MonitorPlay, Rocket } from 'lucide-react'
import { Surface, Tag } from '@/components/design-system'
import { useTranslation } from '@/i18n'
import alipayQr from './about-assets/alipay.png'
import wechatQr from './about-assets/wechat.jpg'

const repo = 'https://github.com/cropflre/nowen-video'
const links = [
  { label: 'about.source', icon: Github, url: repo },
  { label: 'about.releases', icon: History, url: repo + '/releases' },
  { label: 'about.feedback', icon: CircleHelp, url: repo + '/issues' },
  { label: 'about.demo', icon: MonitorPlay, url: 'https://video.nowen.cn/' },
] as const

export default function NowenVideoAboutPanel({ version, onOpenEcosystem }: { version: string; onOpenEcosystem: () => void }) {
  const { t } = useTranslation()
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
    </div>
  )
}
