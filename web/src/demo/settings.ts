import type { User } from '@/types'

export const demoUser: User = {
  id: 'demo-guest',
  username: 'guest',
  nickname: '演示访客',
  role: 'user',
  avatar: '',
  created_at: '2026-12-01T09:00:00Z',
}

export function demoArt(id: string, kind: 'poster' | 'backdrop') {
  if (id.startsWith('oscar-')) {
    return '/demo-media/oscars/' + encodeURIComponent(id) + '-' + kind + '.webp'
  }
  const key = id === 'demo-collection' ? 'lighthouse' : id.startsWith('rail-') ? 'rail' : id
  return '/demo-media/' + encodeURIComponent(key) + '-' + kind + '.webp'
}
