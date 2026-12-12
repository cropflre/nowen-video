import type { MediaPerson, Person } from '@/types'
import data from './oscar-data.json'

export const oscarFilms = data.films
export const peopleById = new Map<string, Person>(
  data.people.map(({ id, name, original, hasPortrait }) => [id, {
    id, name, orig_name: original, tmdb_id: 0,
    profile_url: hasPortrait ? `/demo-media/people/${id}.webp` : '',
  }]),
)

const castByFilm = new Map(
  oscarFilms.map((film) => [film.id, film.credits.flatMap(({ personId, role, character }, index): MediaPerson[] => {
    const person = peopleById.get(personId)
    if (!person) return []
    return [{
      id: `${film.id}-${role}-${personId}`, media_id: film.id, series_id: '',
      person_id: personId, person, role: role === 'director' ? 'director' : 'actor',
      character, sort_order: index,
    }]
  })]),
)

export function filmCredits(id: string) {
  return castByFilm.get(id) ?? []
}
