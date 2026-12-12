import { Link, useNavigate } from 'react-router-dom'
import { BarChart3, ChevronRight, Clock, Film, Heart, ListVideo, LogOut, Moon, Server, Settings, Sparkles, Sun, UserRound } from 'lucide-react'
import { Button, Section } from '@/components/design-system'
import { NowenSpotlightCard } from '@/components/nowen'
import ViewingPreferences from '@/components/ViewingPreferences'
import ChildViewingSummary from '@/components/ChildViewingSummary'
import LoginDevices from '@/components/LoginDevices'
import LanguageSwitcher from '@/components/LanguageSwitcher'
import { useAuthStore } from '@/stores/auth'
import { useThemeStore } from '@/stores/theme'
import { logoutDevice } from '@/utils/logoutDevice'

const entries = [
  { to: '/favorites', title: '想看', description: '留到下次看的电影和剧集', icon: Heart, bg: 'rgba(244, 114, 182, 0.16)', color: '#f472b6' },
  { to: '/history', title: '观看记录', description: '继续观看与历史进度', icon: Clock, bg: 'rgba(34, 211, 238, 0.16)', color: 'var(--color-accent)' },
  { to: '/playlists', title: '播放列表', description: '整理个人片单', icon: ListVideo, bg: 'rgba(124, 109, 246, 0.16)', color: 'var(--color-primary-light)' },
  { to: '/stats', title: '观影统计', description: '观看时间与内容偏好', icon: BarChart3, bg: 'rgba(251, 191, 36, 0.18)', color: 'var(--color-playful-warm)' },
  { to: '/profile', title: '个人设置', description: '账号资料、密码和偏好', icon: Settings, bg: 'rgba(148, 163, 184, 0.16)', color: 'var(--color-text-secondary)' },
]
const cloudflareMode = import.meta.env.MODE === 'cloudflare'

export default function MyPage() {
  const navigate = useNavigate()
  const user = useAuthStore((state) => state.user)
  const { theme, toggleTheme } = useThemeStore()
  const displayName = user?.nickname || user?.username || 'Nowen 用户'
  const initials = displayName.slice(0, 1).toUpperCase()

  return (
    <div className="nv-section-stack nv-my-page">
      <NowenSpotlightCard as="section" className="rounded-2xl p-4 sm:p-5">
        <div className="flex items-center gap-3.5">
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
          <div className="min-w-0 flex-1">
            <div className="inline-flex items-center gap-1.5 text-[11px] font-medium text-[var(--color-text-muted)]">
              <Sparkles size={11} style={{ color: 'var(--color-playful-warm)' }} aria-hidden="true" />
              <span>{user?.child_mode ? '儿童空间' : '我的影音空间'}</span>
            </div>
            <h1 className="mt-0.5 truncate text-lg font-semibold tracking-[-0.015em] text-[var(--nv-text-primary)]">
              {displayName}
            </h1>
          </div>
          <span
            className="shrink-0 rounded-full border border-[var(--color-glass-border)] bg-[var(--color-bg-tertiary)] px-2.5 py-1 text-[11px] font-medium text-[var(--color-text-secondary)]"
            style={{ fontFamily: 'var(--font-technical)' }}
          >
            {user?.child_mode ? 'KIDS' : user?.role === 'admin' ? 'ADMIN' : 'MEMBER'}
          </span>
        </div>
      </NowenSpotlightCard>

      {user?.role === 'admin' && !user.child_mode && (
        <Section title="家庭管理">
          <NowenSpotlightCard interactive className="rounded-2xl">
            <Link to="/admin#users" className="group flex min-h-16 items-center gap-3.5 px-4 py-3.5">
              <span
                className="grid h-10 w-10 shrink-0 place-items-center rounded-xl"
                style={{ background: 'color-mix(in srgb, var(--color-primary) 18%, transparent)', color: 'var(--color-primary-light)' }}
                aria-hidden="true"
              >
                <Server size={19} />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block text-sm font-semibold text-[var(--nv-text-primary)]">管理影片与家人</span>
                <span className="mt-0.5 block text-xs text-[var(--nv-text-tertiary)]">管理家人账号、儿童观看权限与邀请</span>
              </span>
              <ChevronRight size={18} className="nv-my-entry-chevron shrink-0 text-[var(--nv-text-tertiary)]" aria-hidden="true" />
            </Link>
          </NowenSpotlightCard>
        </Section>
      )}

      <Section title="我的内容">
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          {(cloudflareMode ? [
            { to: '/manage-library', title: '管理片库', description: '上传和编辑影片', icon: Film, bg: 'var(--color-bg-tertiary)', color: 'var(--color-accent)' },
            ...entries.filter((entry) => entry.to !== '/profile' && entry.to !== '/stats'),
          ] : entries)
            .filter((entry) => import.meta.env.MODE !== 'demo' || entry.to !== '/profile')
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

      <ViewingPreferences />
      {user?.child_mode && <ChildViewingSummary />}
      {import.meta.env.MODE !== 'demo' && !cloudflareMode && <LoginDevices />}

      <Section title="界面">
        <NowenSpotlightCard className="rounded-2xl p-3">
          <div className="grid gap-2 sm:grid-cols-2">
            <LanguageSwitcher />
            <Button type="button" variant="secondary" onClick={toggleTheme} className="!justify-start">
              {theme === 'dark' ? <Moon size={16} aria-hidden="true" /> : <Sun size={16} aria-hidden="true" />}
              {theme === 'dark' ? '切换浅色模式' : '切换深色模式'}
            </Button>
          </div>
        </NowenSpotlightCard>
      </Section>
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
