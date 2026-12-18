import { useRef, useState } from 'react'
import { Check, Clipboard, FilePenLine } from 'lucide-react'
import { Surface, Tag } from '@/components/design-system'
import { useTranslation } from '@/i18n'

const presets = ['scrape', 'tmdb', 'series', 'list'] as const
type Preset = typeof presets[number]

export default function MediaRenamePromptPanel() {
  const { t } = useTranslation()
  const [preset, setPreset] = useState<Preset>('scrape')
  const [copyState, setCopyState] = useState<'copied' | 'manual' | null>(null)
  const preview = useRef<HTMLTextAreaElement>(null)
  const listOnly = preset === 'list'
  const prompt = [
    t('renamePrompt.task'),
    t('renamePrompt.scenarioRule.' + preset),
    t(listOnly ? 'renamePrompt.accessList' : 'renamePrompt.access'),
    ...(preset !== 'series' ? [t('renamePrompt.movieRule')] : []),
    ...(preset === 'series' || listOnly ? [t('renamePrompt.seriesRule')] : []),
    t('renamePrompt.evidence'),
    t('renamePrompt.sidecars'),
    t('renamePrompt.outputGroups'),
    ...(listOnly ? [] : [t('renamePrompt.dryRun'), t('renamePrompt.apply')]),
  ].join('\n\n')

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(prompt)
      setCopyState('copied')
    } catch {
      preview.current?.focus()
      preview.current?.select()
      setCopyState('manual')
    }
  }

  return (
    <div className="nv-ecosystem">
      <Surface as="section" variant="raised" className="nv-ecosystem-banner">
        <span className="nv-ecosystem-icon text-[var(--nv-action-primary)]"><FilePenLine size={20} aria-hidden="true" /></span>
        <div className="min-w-0">
          <Tag tone="brand">{t('renamePrompt.copyOnly')}</Tag>
          <h3 className="mt-2 text-lg font-semibold text-[var(--nv-text-primary)]">{t('renamePrompt.title')}</h3>
          <p className="mt-1 text-sm leading-relaxed text-[var(--nv-text-secondary)]">{t('renamePrompt.intro')}</p>
        </div>
      </Surface>
      <Surface as="section" className="nv-ecosystem-card">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <h4 className="font-semibold text-[var(--nv-text-primary)]">{t('renamePrompt.scenario.' + preset)}</h4>
            <p className="mt-1 text-sm text-[var(--nv-text-secondary)]">{t('renamePrompt.scenarioHint.' + preset)}</p>
          </div>
          <button type="button" className="nv-button" data-variant="primary" onClick={() => void copy()}>
            {copyState === 'copied' ? <Check size={16} aria-hidden="true" /> : <Clipboard size={16} aria-hidden="true" />}
            {t('renamePrompt.copy')}
          </button>
        </div>
        {copyState && <p className="mt-2 text-sm text-[var(--nv-text-secondary)]" role="status">
          {t('renamePrompt.' + copyState)}
        </p>}
        <ol className="mt-4 flex list-decimal flex-col gap-2 pl-5 text-sm text-[var(--nv-text-secondary)]">
          <li>{t(listOnly ? 'renamePrompt.listStepCopy' : 'renamePrompt.stepCopy')}</li>
          <li>{t(listOnly ? 'renamePrompt.listStepScope' : 'renamePrompt.stepScope')}</li>
          <li>{t(listOnly ? 'renamePrompt.listStepReview' : 'renamePrompt.stepConfirm')}</li>
        </ol>
        <fieldset className="mt-5 min-w-0">
          <legend className="text-sm font-medium text-[var(--nv-text-primary)]">{t('renamePrompt.type')}</legend>
          <div className="nv-ecosystem-grid mt-2">
            {presets.map(id => <label className="flex cursor-pointer items-start gap-2 rounded-xl border border-[var(--nv-border-subtle)] p-3 has-[:checked]:border-[var(--nv-action-primary)]" key={id}>
              <input type="radio" className="mt-0.5 shrink-0 accent-[var(--nv-action-primary)]" name="rename-prompt-type" checked={preset === id} aria-label={t('renamePrompt.scenario.' + id)} onChange={() => { setPreset(id); setCopyState(null) }} />
              <span className="min-w-0">
                <span className="text-sm font-medium text-[var(--nv-text-primary)]">{t('renamePrompt.scenario.' + id)}</span>
                {id === 'scrape' && <span className="ml-2"><Tag tone="brand">{t('renamePrompt.recommended')}</Tag></span>}
                <span className="mt-1 block text-xs leading-relaxed text-[var(--nv-text-secondary)]">{t('renamePrompt.scenarioHint.' + id)}</span>
              </span>
            </label>)}
          </div>
        </fieldset>
        <label className="mt-5 block min-w-0">
          <span className="text-sm font-medium text-[var(--nv-text-primary)]">{t('renamePrompt.preview')}</span>
          <textarea ref={preview} className="nv-input mt-2 block min-h-48 w-full resize-y px-3 py-2 text-sm leading-relaxed" rows={9} readOnly spellCheck={false} value={prompt} />
        </label>
      </Surface>
    </div>
  )
}
