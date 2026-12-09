import { useEffect, useMemo, useState, type MouseEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { m, useReducedMotion } from 'framer-motion'
import { Clapperboard, Eye, EyeOff, Film, Loader2, Lock, Moon, Popcorn, QrCode, Server, Sparkles, Sun, Ticket, UserPlus } from 'lucide-react'
import { useAuthStore } from '@/stores/auth'
import { useThemeStore } from '@/stores/theme'
import { authApi } from '@/api'
import { useTranslation } from '@/i18n'
import DevicePairingRequest from '@/components/auth/DevicePairingRequest'
import { desktop } from '@/desktop'
import { Button, Input } from '@/components/design-system'
import { NowenAtmosphere, NowenSpotlightCard } from '@/components/nowen'
import { nowenMotion } from '@/lib/motion'

/** 根据当前时间返回俏皮的影院问候语 */
function getPlayfulGreeting(): { badge: string; headline: string; sub: string } {
  const hour = new Date().getHours()
  if (hour >= 5 && hour < 11) {
    return { badge: '早安场 · Matinee', headline: '早安，片单已备好', sub: '来杯咖啡，挑部好片开启今天吧' }
  }
  if (hour >= 11 && hour < 14) {
    return { badge: '午休时刻 · Break', headline: '午间小憩，看点轻松的', sub: '爆米花和电影都在等你入座' }
  }
  if (hour >= 14 && hour < 18) {
    return { badge: '下午茶 · Cinema', headline: '欢迎回到私人影院', sub: '拉上窗帘，随时开场放映' }
  }
  if (hour >= 18 && hour < 23) {
    return { badge: '黄金夜场 · Prime', headline: '今晚，想看点什么？', sub: '灯光调暗，好戏马上开场' }
  }
  return { badge: '午夜场 · Late Night', headline: '夜深了，独家放映中', sub: '只属于你的安静影院时刻' }
}

function formatClockNow() {
  const now = new Date()
  return `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`
}

/** 灵动俏皮的影院小精灵徽章：使用 Framer Motion 弹簧随焦点与错误轻快互动 */
function PlayfulCinemaMascot({
  focusField,
  showPassword,
  hasError,
  loading,
}: {
  focusField: 'none' | 'username' | 'password' | 'invite'
  showPassword: boolean
  hasError: boolean
  loading: boolean
}) {
  const prefersReducedMotion = useReducedMotion()
  const isHiding = focusField === 'password' && !showPassword
  const isPeeking = focusField === 'password' && showPassword
  const isLooking = focusField === 'username' || focusField === 'invite'

  const mascotGradient = hasError
    ? 'linear-gradient(135deg, #f43f5e 0%, #fb923c 100%)'
    : isHiding
      ? 'linear-gradient(135deg, #475569 0%, #334155 100%)'
      : isLooking
        ? 'linear-gradient(135deg, var(--color-primary) 0%, var(--color-accent) 100%)'
        : 'linear-gradient(135deg, var(--color-primary) 0%, var(--color-playful) 100%)'

  const animateState = prefersReducedMotion
    ? {}
    : hasError
      ? { x: [0, -7, 7, -5, 5, 0], rotate: [0, -6, 6, -3, 3, 0] }
      : loading
        ? { y: -4, scale: 1.07, rotate: 0 }
        : isHiding
          ? { scale: 0.93, y: 2, rotate: -4 }
          : isPeeking
            ? { scale: 1.06, y: -3, rotate: 6 }
            : isLooking
              ? { scale: 1.06, y: -2, rotate: -7 }
              : { scale: 1, y: 0, rotate: 0 }

  return (
    <m.div
      animate={animateState}
      whileHover={prefersReducedMotion ? undefined : { rotate: 8, scale: 1.08 }}
      transition={hasError ? { duration: 0.42 } : nowenMotion.playfulPop}
      className="relative mx-auto flex h-16 w-16 select-none items-center justify-center rounded-2xl text-white"
      style={{
        background: mascotGradient,
        boxShadow: '0 14px 32px -8px var(--color-glow), inset 0 1px 0 rgba(255,255,255,0.28)',
      }}
      aria-hidden="true"
    >
      {/* 俏皮右上角情绪气泡 */}
      <m.span
        animate={prefersReducedMotion ? undefined : { scale: hasError ? [1, 1.25, 1] : 1 }}
        transition={nowenMotion.playfulPop}
        className="absolute -right-2 -top-2 flex h-6 w-6 items-center justify-center rounded-full border-2 border-[var(--color-bg-secondary)] text-[10px] font-bold text-slate-900 shadow-md"
        style={{ background: hasError ? '#fb7185' : 'var(--color-playful-warm)' }}
      >
        {hasError ? '!' : isHiding ? <Lock size={11} /> : <Sparkles size={11} />}
      </m.span>

      {/* 主体图标随输入状态切换 */}
      {isHiding ? (
        <Lock size={26} />
      ) : isPeeking ? (
        <Eye size={26} />
      ) : isLooking ? (
        <Popcorn size={28} />
      ) : (
        <Clapperboard size={28} />
      )}
    </m.div>
  )
}

export default function LoginPage() {
  const navigate = useNavigate()
  const setAuth = useAuthStore((state) => state.setAuth)
  const { theme, toggleTheme } = useThemeStore()
  const { t } = useTranslation()
  const prefersReducedMotion = useReducedMotion()

  const [invitation] = useState(() => new URLSearchParams(window.location.hash.slice(1)).get('invite') || '')
  const [pairCode] = useState(() => new URLSearchParams(window.location.hash.slice(1)).get('pair') || '')
  const [pairMode, setPairMode] = useState(false)
  const [isRegister, setIsRegister] = useState(Boolean(invitation))
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [inviteCode, setInviteCode] = useState(invitation)
  const [focusField, setFocusField] = useState<'none' | 'username' | 'password' | 'invite'>('none')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [initialized, setInitialized] = useState(true)
  const [inviteRequired, setInviteRequired] = useState(false)
  const [registrationOpen, setRegistrationOpen] = useState(true)
  const [clock, setClock] = useState(formatClockNow)

  const greeting = useMemo(() => getPlayfulGreeting(), [])
  const isDark = theme === 'dark'

  useEffect(() => {
    const timer = window.setInterval(() => setClock(formatClockNow()), 15_000)
    return () => window.clearInterval(timer)
  }, [])

  useEffect(() => {
    authApi.getStatus().then((res) => {
      const status = res.data.data
      setInitialized(status.initialized)
      setInviteRequired(!!(status as { invite_required?: boolean }).invite_required)
      setRegistrationOpen(!!status.registration_open)
      if (!status.initialized) setIsRegister(true)
    }).catch(() => {
      // 接口不可用时保持登录模式，沿用原有容错行为。
    })
  }, [])

  const handleSubmit = async (event: React.FormEvent) => {
    event.preventDefault()
    if (loading) return
    setError('')
    setLoading(true)

    try {
      const res = isRegister
        ? await authApi.register({ username, password, invite_code: inviteCode || undefined })
        : await authApi.login({ username, password })

      const { token, user } = res.data
      if (!token || !user) {
        setError('登录响应缺少认证信息，请刷新页面后重试')
        return
      }

      setAuth(token, user)
      const mustChange = Boolean(
        (res.data as { must_change_password?: boolean }).must_change_password || user.must_change_pwd,
      )
      navigate(
        mustChange ? '/force-change-password' : pairCode ? '/pair#' + new URLSearchParams({ code: pairCode }).toString() : '/',
        { replace: true, state: mustChange && pairCode ? { pairCode } : undefined },
      )
    } catch (err: unknown) {
      const axiosErr = err as { response?: { data?: { error?: string } } }
      setError(axiosErr.response?.data?.error || t('auth.operationFailed'))
    } finally {
      setLoading(false)
    }
  }

  const handleThemeSwitch = (event: MouseEvent<HTMLButtonElement>) => {
    toggleTheme({ x: event.clientX, y: event.clientY })
  }

  const canSwitchMode = !initialized || registrationOpen || Boolean(invitation)
  const footerText = !initialized && isRegister
    ? t('auth.firstUserHint')
    : !isRegister && initialized
      ? t('auth.defaultAccount')
      : null

  return (
    <div className="relative h-full w-full overflow-y-auto overscroll-contain">
      <NowenAtmosphere />

      <div
        className="relative z-10 flex min-h-full w-full flex-col"
        style={{
          paddingTop: 'max(14px, env(safe-area-inset-top, 0px))',
          paddingBottom: 'max(20px, env(safe-area-inset-bottom, 0px))',
          paddingLeft: 'max(16px, env(safe-area-inset-left, 0px))',
          paddingRight: 'max(16px, env(safe-area-inset-right, 0px))',
        }}
      >
        {/* 顶部栏：移动端与桌面端自适应，避免遮挡登录卡片 */}
        <div className="mx-auto flex w-full max-w-5xl items-center justify-between gap-3 pb-3">
          <div className="inline-flex items-center gap-2 rounded-full border border-[var(--color-glass-border)] bg-[var(--color-glass)] px-3 py-1.5 text-xs font-semibold text-[var(--color-text-primary)]">
            <span
              className="grid h-5 w-5 place-items-center rounded-md text-white"
              style={{ background: 'linear-gradient(135deg, var(--color-primary), var(--color-playful))' }}
              aria-hidden="true"
            >
              <Clapperboard size={11} />
            </span>
            <span>NOWEN</span>
            <span className="text-[10px] font-normal text-[var(--color-text-muted)]" style={{ fontFamily: 'var(--font-technical)' }}>
              CINEMA
            </span>
          </div>

          <button
            type="button"
            onClick={handleThemeSwitch}
            className="nowen-glass inline-flex min-h-[38px] items-center gap-2 rounded-full px-3.5 py-2 text-xs font-medium text-[var(--color-text-secondary)] transition-transform duration-300 hover:-translate-y-0.5 hover:text-[var(--color-text-primary)] active:scale-95"
            aria-label={isDark ? '切换到晴空白昼模式' : '切换到深空星云模式'}
            title={isDark ? '切换到晴空白昼' : '切换到深空星云'}
          >
            {isDark ? <Sun size={14} className="text-amber-400" aria-hidden="true" /> : <Moon size={14} style={{ color: 'var(--color-primary)' }} aria-hidden="true" />}
            <span>{isDark ? '晴空白昼' : '深空星云'}</span>
          </button>
        </div>

        <div className="flex flex-1 items-center justify-center py-4 sm:py-6">
          {/* NOWEN 聚光玻璃主卡片 */}
          <m.div
            initial={prefersReducedMotion ? false : { opacity: 0, y: 18, scale: 0.97 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            transition={nowenMotion.modal}
            className="w-full max-w-[420px]"
          >
            <NowenSpotlightCard as="main" className="rounded-3xl p-6 sm:p-8">
          {/* 头部：实时时刻 + 灵动小精灵 + 俏皮影院问候 */}
          <header className="mb-6 text-center">
            <div className="mb-4 flex items-center justify-center gap-2">
              <span
                className="inline-flex items-center gap-1.5 rounded-full border border-[var(--color-glass-border)] bg-[var(--color-bg-tertiary)] px-3 py-1 text-[11px] font-medium text-[var(--color-text-secondary)]"
              >
                <span className="nowen-energy-dot" aria-hidden="true" />
                <span style={{ fontFamily: 'var(--font-technical)' }}>{clock}</span>
                <span aria-hidden="true">·</span>
                <Film size={12} style={{ color: 'var(--color-primary-light)' }} aria-hidden="true" />
                <span>{pairMode ? '扫码 / 配对码快传' : isRegister ? '新成员入座' : greeting.badge}</span>
              </span>
            </div>

            <PlayfulCinemaMascot
              focusField={focusField}
              showPassword={showPassword}
              hasError={Boolean(error)}
              loading={loading}
            />

            <h1
              className="mt-4 text-2xl font-semibold tracking-tight text-[var(--color-text-primary)]"
              style={{ fontFamily: 'var(--font-editorial)' }}
            >
              {pairMode ? '用已登录设备授权' : isRegister ? '创建你的专属影院账号' : greeting.headline}
            </h1>
            <p className="mt-1.5 text-xs leading-5 text-[var(--color-text-muted)]">
              {pairMode ? '拿出已经登录的手机确认一下，秒速同步片单。' : greeting.sub}
            </p>
          </header>

          {pairMode ? (
            <DevicePairingRequest onBack={() => setPairMode(false)} />
          ) : (
            <form onSubmit={handleSubmit} className="space-y-4">
              {invitation && isRegister && (
                <div className="flex items-center gap-2 rounded-xl border border-[var(--color-glass-border)] bg-[var(--color-bg-tertiary)] px-3.5 py-2.5 text-xs text-[var(--color-text-secondary)]">
                  <Popcorn size={15} className="shrink-0" style={{ color: 'var(--color-primary-light)' }} aria-hidden="true" />
                  <span>家人邀请你加入！设置账号密码后即可一起看片。</span>
                </div>
              )}

              {error && (
                <m.div
                  initial={prefersReducedMotion ? false : { opacity: 0, x: -8 }}
                  animate={prefersReducedMotion ? { opacity: 1 } : { opacity: 1, x: [0, -6, 6, -3, 0] }}
                  transition={{ duration: 0.36 }}
                  className="rounded-xl border px-3.5 py-2.5 text-xs font-medium text-[var(--nv-status-danger)]"
                  style={{
                    borderColor: 'color-mix(in srgb, var(--nv-status-danger) 42%, transparent)',
                    background: 'color-mix(in srgb, var(--nv-status-danger) 12%, transparent)',
                  }}
                  role="alert"
                >
                  {error}
                </m.div>
              )}

              <div className="space-y-1.5">
                <label htmlFor="auth-username" className="block text-xs font-medium text-[var(--color-text-secondary)]">
                  {t('auth.username')}
                </label>
                <Input
                  id="auth-username"
                  type="text"
                  value={username}
                  onChange={(event) => {
                    setUsername(event.target.value)
                    if (error) setError('')
                  }}
                  onFocus={() => setFocusField('username')}
                  onBlur={() => setFocusField('none')}
                  placeholder={t('auth.usernamePlaceholder')}
                  required
                  minLength={3}
                  autoComplete="username"
                  autoFocus
                  className="h-11 rounded-xl"
                />
              </div>

              <div className="space-y-1.5">
                <label htmlFor="auth-password" className="block text-xs font-medium text-[var(--color-text-secondary)]">
                  {t('auth.password')}
                </label>
                <div className="relative">
                  <Input
                    id="auth-password"
                    type={showPassword ? 'text' : 'password'}
                    value={password}
                    onChange={(event) => {
                      setPassword(event.target.value)
                      if (error) setError('')
                    }}
                    onFocus={() => setFocusField('password')}
                    onBlur={() => setFocusField('none')}
                    placeholder={t('auth.passwordPlaceholder')}
                    required
                    minLength={6}
                    autoComplete={isRegister ? 'new-password' : 'current-password'}
                    className="h-11 rounded-xl pr-10"
                  />
                  <button
                    type="button"
                    onClick={() => setShowPassword((v) => !v)}
                    onMouseDown={(e) => e.preventDefault()}
                    className="absolute right-2.5 top-1/2 -translate-y-1/2 rounded-lg p-1.5 text-[var(--color-text-muted)] transition-colors hover:bg-[var(--color-glass-hover)] hover:text-[var(--color-text-primary)]"
                    aria-label={showPassword ? '隐藏密码' : '显示密码'}
                    title={showPassword ? '隐藏密码' : '显示密码'}
                  >
                    {showPassword ? <EyeOff size={16} /> : <Eye size={16} />}
                  </button>
                </div>
              </div>

              {isRegister && initialized && (inviteRequired || Boolean(invitation)) && (
                <div className="space-y-1.5">
                  <label htmlFor="auth-invite-code" className="block text-xs font-medium text-[var(--color-text-secondary)]">
                    邀请码
                  </label>
                  <Input
                    id="auth-invite-code"
                    type="text"
                    value={inviteCode}
                    onChange={(event) => setInviteCode(event.target.value)}
                    onFocus={() => setFocusField('invite')}
                    onBlur={() => setFocusField('none')}
                    placeholder="请输入管理员下发的邀请码"
                    required
                    autoComplete="off"
                    className="h-11 rounded-xl"
                  />
                </div>
              )}

              <div className="space-y-2.5 pt-1">
                <Button
                  type="submit"
                  variant="primary"
                  size="lg"
                  className="h-11 w-full rounded-xl font-semibold"
                  disabled={loading}
                >
                  {loading ? (
                    <Loader2 size={17} className="animate-spin" aria-hidden="true" />
                  ) : isRegister ? (
                    <UserPlus size={17} aria-hidden="true" />
                  ) : (
                    <Ticket size={17} aria-hidden="true" />
                  )}
                  {loading ? t('auth.processing') : isRegister ? '领票入场 · 注册' : '开场放映'}
                </Button>

                {!isRegister && initialized && (
                  <Button
                    type="button"
                    variant="secondary"
                    className="h-10 w-full rounded-xl"
                    disabled={loading}
                    onClick={() => setPairMode(true)}
                  >
                    <QrCode size={15} aria-hidden="true" />
                    用已登录设备授权
                  </Button>
                )}
                {desktop.isDesktop && (
                  <Button
                    type="button"
                    variant="ghost"
                    className="h-9 w-full rounded-xl text-xs text-[var(--color-text-secondary)]"
                    disabled={loading}
                    onClick={() => window.dispatchEvent(new CustomEvent('nowen:open-server-picker'))}
                  >
                    <Server size={14} aria-hidden="true" />
                    切换服务器
                  </Button>
                )}
              </div>

              {canSwitchMode && (
                <div className="pt-1 text-center">
                  <button
                    type="button"
                    onClick={() => {
                      setIsRegister((current) => !current)
                      setError('')
                    }}
                    className="text-xs font-medium text-[var(--color-text-muted)] transition-colors hover:text-[var(--color-primary-light)]"
                  >
                    {isRegister ? '已有账号？直接去登录' : '没有账号？注册一个新身份'}
                  </button>
                </div>
              )}
            </form>
          )}

          {!pairMode && footerText && (
            <footer
              className="mt-5 border-t border-[var(--color-border-light)] pt-3.5 text-center text-[11px] text-[var(--color-text-muted)]"
              style={{ fontFamily: 'var(--font-technical)' }}
            >
              {footerText}
            </footer>
          )}
            </NowenSpotlightCard>
          </m.div>
        </div>
      </div>
    </div>
  )
}
