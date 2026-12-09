import { useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { Dices, Play, Sparkles, Tv } from 'lucide-react'
import type { MixedItem } from '@/types'
import { Button, Modal, ModalBody, ModalFooter, ModalHeader, buttonClassName } from '@/components/design-system'
import { useTranslation } from '@/i18n'
import { isMpaaAllowedForChild } from '@/utils/familyRating'

export default function SuggestOne({ items, childMode = false }: { items: MixedItem[]; childMode?: boolean }) {
  const { t } = useTranslation()
  const candidates = useMemo(() => {
    const seen = new Set<string>()
    return items.filter((item) => {
      const id = item.type === 'series' ? item.series?.id : item.media?.id
      const key = `${item.type}:${id}`
      if (!id || seen.has(key)) return false
      seen.add(key)
      if (childMode && item.type === 'movie' && !isMpaaAllowedForChild(item.media?.mpaa)) return false
      return true
    })
  }, [items, childMode])
  const [selected, setSelected] = useState<MixedItem | null>(null)
  const [spinTick, setSpinTick] = useState(0)

  if (!candidates.length) return null

  const choose = () => {
    setSpinTick((n) => n + 1)
    const choices = candidates.filter((item) => item !== selected)
    setSelected(choices[Math.floor(Math.random() * choices.length)] || candidates[0])
  }

  const media = selected?.type === 'series' ? selected.series : selected?.media

  return (
    <>
      <Button onClick={choose} variant="secondary" className="nowen-playful-pick-btn">
        <Dices
          size={15}
          aria-hidden="true"
          style={{
            color: 'var(--color-playful)',
            transform: `rotate(${spinTick * 180}deg)`,
            transition: 'transform 420ms var(--nowen-ease-playful)',
          }}
        />
        <span>帮我选一部</span>
      </Button>

      <Modal open={Boolean(media)} onClose={() => setSelected(null)} size="sm" ariaLabel="试试这一部">
        <ModalHeader
          icon={<Sparkles size={16} style={{ color: 'var(--color-primary-light)' }} aria-hidden="true" />}
          title="试试这一部"
          description={childMode ? t('family.suggestFiltered') : '命运放映机为你抽中了一张今日影票'}
          onClose={() => setSelected(null)}
        />
        <ModalBody>
          {media && (
            <div className="space-y-3">
              <h2
                className="text-xl font-semibold text-[var(--color-text-primary)]"
                style={{ fontFamily: 'var(--font-editorial)' }}
              >
                {media.title}
              </h2>
              <p className="line-clamp-4 text-sm leading-6 text-[var(--color-text-secondary)]">
                {media.overview || '暂时没有简介，可以先点进去看看详情哦。'}
              </p>
            </div>
          )}
        </ModalBody>
        <ModalFooter>
          <Button disabled={candidates.length < 2} onClick={choose} variant="secondary">
            <Dices size={14} aria-hidden="true" />
            <span>换一部</span>
          </Button>
          {media && (
            <Link
              to={selected?.type === 'series' ? `/series/${media.id}` : `/play/${media.id}`}
              className={buttonClassName({ variant: 'primary' })}
            >
              {selected?.type === 'series' ? <Tv size={14} aria-hidden="true" /> : <Play size={14} fill="currentColor" aria-hidden="true" />}
              <span>{selected?.type === 'series' ? '选集播放' : '立即放映'}</span>
            </Link>
          )}
        </ModalFooter>
      </Modal>
    </>
  )
}
