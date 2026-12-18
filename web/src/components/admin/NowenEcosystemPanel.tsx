import { useState } from 'react'
import { ArrowUpRight, BookOpen, Bookmark, Github, NotebookPen, Rocket, Smartphone } from 'lucide-react'
import { Surface, Tag } from '@/components/design-system'
import { useTranslation } from '@/i18n'
import miniProgramQr from './nowen-miniprogram.png'

const products = [
  { id: 'note', icon: NotebookPen, brand: 'Nowen Note', repo: 'nowen-note', website: 'https://nowen.cn/#/note', tone: 'var(--color-primary)' },
  { id: 'reader', icon: BookOpen, brand: 'Nowen Reader', repo: 'nowen-reader', website: 'https://reader.nowen.cn/', tone: 'var(--color-playful)' },
  { id: 'bookmark', icon: Bookmark, brand: 'NOWEN', repo: 'NOWEN', website: null, tone: 'var(--color-accent)' },
] as const

const miniProgramName = 'NOWEN弄文'

export default function NowenEcosystemPanel() {
  const { t } = useTranslation()
  const [copyStatus, setCopyStatus] = useState<'copied' | 'unavailable' | null>(null)

  const copyMiniProgramName = async () => {
    try {
      await navigator.clipboard.writeText(miniProgramName)
      setCopyStatus('copied')
    } catch {
      setCopyStatus('unavailable')
    }
  }

  return (
    <div className="nv-ecosystem">
      <Surface as="section" variant="raised" className="nv-ecosystem-banner">
        <span className="nv-ecosystem-icon text-[var(--nv-action-primary)]"><Rocket size={20} aria-hidden="true" /></span>
        <div className="min-w-0">
          <Tag tone="brand">{t('ecosystem.family')}</Tag>
          <h3 className="mt-2 text-lg font-semibold text-[var(--nv-text-primary)]">{t('admin.simple.ecosystem')}</h3>
          <p className="mt-1 text-sm leading-relaxed text-[var(--nv-text-secondary)]">{t('ecosystem.intro')}</p>
        </div>
      </Surface>

      <div className="nv-ecosystem-grid">
        {products.map(({ id, icon: Icon, brand, repo, website, tone }) => {
          const name = t(`ecosystem.${id}.name`)
          return (
            <Surface as="article" className="nv-ecosystem-card" key={id}>
              <div className="nv-ecosystem-card-heading">
                <span className="nv-ecosystem-icon" style={{ color: tone }}><Icon size={18} aria-hidden="true" /></span>
                <div className="min-w-0">
                  <h4 className="font-semibold text-[var(--nv-text-primary)]">{name}</h4>
                  {brand !== name && <p className="text-xs text-[var(--nv-text-secondary)]">{brand}</p>}
                </div>
              </div>
              <p className="mt-3 text-sm leading-relaxed text-[var(--nv-text-secondary)]">{t(`ecosystem.${id}.description`)}</p>
              <div className="nv-ecosystem-actions">
                {website && (
                  <a className="nv-button" data-variant="secondary" data-size="sm" href={website} target="_blank" rel="noopener noreferrer"
                    aria-label={t(id === 'reader' ? 'ecosystem.demoFor' : 'ecosystem.siteFor', { name })}>
                    {t(id === 'reader' ? 'ecosystem.demo' : 'ecosystem.site')}<ArrowUpRight size={14} aria-hidden="true" />
                  </a>
                )}
                <a className="nv-button" data-variant="secondary" data-size="sm" href={`https://github.com/cropflre/${repo}`} target="_blank" rel="noopener noreferrer"
                  aria-label={t('ecosystem.githubFor', { name })}>
                  <Github size={14} aria-hidden="true" />GitHub
                </a>
              </div>
            </Surface>
          )
        })}
        <Surface as="article" className="nv-ecosystem-card">
          <div className="nv-ecosystem-card-heading">
            <span className="nv-ecosystem-icon text-[var(--nv-action-primary)]"><Smartphone size={18} aria-hidden="true" /></span>
            <div className="min-w-0">
              <h4 className="font-semibold text-[var(--nv-text-primary)]">{miniProgramName}</h4>
              <p className="text-xs text-[var(--nv-text-secondary)]">{t('ecosystem.wechat')}</p>
            </div>
          </div>
          <div className="nv-ecosystem-wechat">
            <img className="nv-ecosystem-qr" src={miniProgramQr} width={96} height={96} alt={t('ecosystem.qrAlt')} />
            <div className="min-w-0">
              <p className="text-sm leading-relaxed text-[var(--nv-text-secondary)]">{t('ecosystem.wechatHint')}</p>
              <button type="button" className="nv-button mt-2" data-variant="secondary" data-size="sm" onClick={copyMiniProgramName}>
                {t('ecosystem.copy')}
              </button>
              {copyStatus && <p className="mt-1 text-xs text-[var(--nv-text-secondary)]" role="status">{t(`ecosystem.${copyStatus}`)}</p>}
            </div>
          </div>
        </Surface>
      </div>
    </div>
  )
}
