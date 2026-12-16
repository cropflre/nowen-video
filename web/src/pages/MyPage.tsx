import { useEffect } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { BarChart3, ChevronRight, Clock, Film, Heart, ListVideo, LogOut, Settings, Sparkles, UserRound, Users } from 'lucide-react'
import { Button, Section } from '@/components/design-system'
import { NowenSpotlightCard } from '@/components/nowen'
import ChildViewingSummary from '@/components/ChildViewingSummary'
import { useAuthStore } from '@/stores/auth'
import { defaultPersonalSection, useSettingsModalStore } from '@/stores/settingsModal'
import { useTranslation } from '@/i18n'
import { logoutDevice } from '@/utils/logoutDevice'

const entries = [
  { to: '/favorites', title: '想看', description: '留到下次看的电影和剧集', icon: Heart, bg: 'rgba(244, 114, 182, 0.16)', color: '#f472b6' },
  { to: '/history', title: '观看记录', description: '继续观看与历史进度', icon: Clock, bg: 'rgba(34, 211, 238, 0.16)', color: 'var(--color-accent)' },
  { to: '/playlists', title: '播放列表', description: '整理个人片单', icon: ListVideo, bg: 'rgba(124, 109, 246, 0.16)', color: 'var(--color-primary-light)' },
  { to: '/stats', title: '观影统计', description: '观看时间与内容偏好', icon: BarChart3, bg: 'rgba(251, 191, 36, 0.18)', color: 'var(--color-playful-warm)' },
]
const cloudflareMode = import.meta.env.MODE === 'cloudflare'

export default function MyPage({ openProfile = false }: { openProfile?: boolean }) {
  const navigate = useNavigate()
  const user = useAuthStore((state) => state.user)
  const openSettings = useSettingsModalStore((state) => state.openSettings)
  const { t } = useTranslation()
  useEffect(() => {
    if (openProfile) {
      navigate('/my', { replace: true })
      openSettings('account')
    }
  }, [openProfile, navigate, openSettings])

  const displayName = user?.nickname || user?.username || 'Nowen 用户'
  const initials = displayName.slice(0, 1).toUpperCase()

  return (
    <div className="nv-section-stack nv-my-page">
      <NowenSpotlightCard as="section" className="rounded-2xl p-4 sm:p-5">
        <div className="flex flex-wrap items-center gap-3.5">
          <div
            className="grid h-12 w-12 shrink-0 place-items-center rounded-2xl text-base font-bold text-white shadow-md"
            style={{
              background: 'linear-gradient(135deg, var(--color-primary) 0%, var(--color-playful) 100%)',
              boxShadow: '0 8px 20px -6px var(--color-glow)',
            }}
            aria-hidden="true"
          >
            {initials || <UserRound size={20} />}
          </div>
          <div className="min-w-0 flex-[1_1_120px]">
            <div className="inline-flex items-center gap-1.5 text-[11px] font-medium text-[var(--color-text-muted)]">
              <Sparkles size={11} style={{ color: 'var(--color-playful-warm)' }} aria-hidden="true" />
              <span>{user?.child_mode ? '儿童空间' : '我的影音空间'}</span>
            </div>
            <h1 className="mt-0.5 truncate text-lg font-semibold tracking-[-0.015em] text-[var(--nv-text-primary)]">
              {displayName}
            </h1>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {user?.role === 'admin' && !user.child_mode && (
              <Button type="button" variant="ghost" onClick={() => openSettings('users')}>
                <Users size={16} aria-hidden="true" />
                {t('admin.simple.family')}
              </Button>
            )}
            <Button type="button" variant="secondary" onClick={() => openSettings(defaultPersonalSection)} aria-haspopup="dialog">
              <Settings size={16} aria-hidden="true" />
              {t('settings.title')}
            </Button>
          </div>
        </div>
      </NowenSpotlightCard>

      <Section title="我的内容">
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          {(cloudflareMode ? [
            { to: '/manage-library', title: '管理片库', description: '上传和编辑影片', icon: Film, bg: 'var(--color-bg-tertiary)', color: 'var(--color-accent)' },
            ...entries.filter((entry) => entry.to !== '/stats'),
          ] : entries)
            .filter((entry) => !user?.child_mode || !['/playlists', '/stats'].includes(entry.to))
            .map(({ to, title, description, icon: Icon, bg, color }) => (
              <NowenSpotlightCard key={to} interactive className="rounded-2xl">
                <Link to={to} className="nv-my-entry flex min-h-16 items-center gap-3.5 px-4 py-3">
                  <span
                    className="grid h-10 w-10 shrink-0 place-items-center rounded-xl"
                    style={{ background: bg, color }}
                    aria-hidden="true"
                  >
                    <Icon size={18} />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block text-sm font-semibold text-[var(--nv-text-primary)]">{title}</span>
                    <span className="mt-0.5 block text-xs text-[var(--nv-text-tertiary)]">{description}</span>
                  </span>
                  <ChevronRight size={16} className="nv-my-entry-chevron shrink-0 text-[var(--nv-text-tertiary)]" aria-hidden="true" />
                </Link>
              </NowenSpotlightCard>
            ))}
        </div>
      </Section>

      {user?.child_mode && <ChildViewingSummary />}
      {cloudflareMode && (
        <Button type="button" className="w-full md:hidden" onClick={async () => {
          await logoutDevice()
          navigate('/login', { replace: true })
        }}>
          <LogOut size={16} aria-hidden="true" />
          退出登录
        </Button>
      )}
    </div>
  )
}
