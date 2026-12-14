import { useCallback, useMemo } from 'react'
import { useNavigate } from 'react-router-dom'
import { javCatalogApi, streamApi } from '@/api'
import type { MediaPerson } from '@/types'
import { PersonCard } from '@/ui'
import { Users } from 'lucide-react'
import { useTranslation } from '@/i18n'
import DetailSectionTitle from './DetailSectionTitle'

interface CastGridProps {
  persons: MediaPerson[]
  initialCount?: number
  javLibraryId?: string
}

function useRoleLabel() {
  const { t } = useTranslation()
  return (role: string) => {
    const map: Record<string, string> = {
      director: t('castGrid.roleDirector'),
      actor: t('castGrid.roleActor'),
      writer: t('castGrid.roleWriter'),
    }
    return map[role] || role
  }
}

const rolePriority: Record<string, number> = { director: 0, writer: 1, actor: 2 }

export default function CastGrid({ persons, javLibraryId }: CastGridProps) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const getRoleLabel = useRoleLabel()

  const sortedPersons = useMemo(() => {
    const seen = new Set<string>()
    return persons
      .filter((mediaPerson) => {
        const key = `${mediaPerson.person_id}:${mediaPerson.role}`
        if (seen.has(key)) return false
        seen.add(key)
        return true
      })
      .sort((a, b) => {
        const firstPriority = rolePriority[a.role] ?? 99
        const secondPriority = rolePriority[b.role] ?? 99
        if (firstPriority !== secondPriority) return firstPriority - secondPriority
        return a.sort_order - b.sort_order
      })
  }, [persons])

  const handleCardClick = useCallback((person: MediaPerson) => {
    const query = javLibraryId && person.role === 'actor' ? `?jav_library=${encodeURIComponent(javLibraryId)}` : ''
    if (person.person_id) navigate(`/person/${person.person_id}${query}`)
  }, [navigate, javLibraryId])

  if (sortedPersons.length === 0) {
    return null
  }

  return (
    <section className="nv-cast-grid-section" aria-labelledby="cast-grid-title">
      <div className="nv-cast-grid-header">
        <DetailSectionTitle id="cast-grid-title" icon={<Users size={17} />}>
          {t('castGrid.title')}
        </DetailSectionTitle>
        <span>{sortedPersons.length}</span>
      </div>

      <div className="nv-cast-rail" role="list" aria-label={t('castGrid.title')}>
        {sortedPersons.map((mediaPerson) => {
          const person = mediaPerson.person
          const roleLabel = getRoleLabel(mediaPerson.role)
          const subtitle = mediaPerson.character
            ? t('castGrid.asRole', { character: mediaPerson.character })
            : roleLabel

          return (
            <PersonCard
              key={mediaPerson.id}
              name={person?.name || t('castGrid.unknown')}
              subtitle={subtitle}
              fullPortrait={Boolean(javLibraryId && mediaPerson.role === 'actor')}
              imageSrc={import.meta.env.MODE === 'demo'
                ? person?.profile_url
                : javLibraryId && mediaPerson.role === 'actor'
                  ? javCatalogApi.idolAvatarUrl(mediaPerson.person_id, undefined, javLibraryId)
                  : person?.id ? streamApi.getPersonProfileUrl(person.id) : null}
              onClick={() => handleCardClick(mediaPerson)}
              ariaLabel={`${person?.name || t('castGrid.unknown')} · ${roleLabel}`}
            />
          )
        })}
      </div>
    </section>
  )
}
