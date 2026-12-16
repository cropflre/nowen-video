import { useEffect, useState, type FormEvent } from 'react'
import { Navigate, useNavigate } from 'react-router-dom'
import { authApi } from '@/api'
import { Button, Input } from '@/components/design-system'
import { NowenAtmosphere, NowenSpotlightCard } from '@/components/nowen'
import { useAuthStore } from '@/stores/auth'

export default function CloudflareLogin() {
  const navigate = useNavigate()
  const authenticated = useAuthStore((state) => state.isAuthenticated)
  const setAuth = useAuthStore((state) => state.setAuth)
  const [configured, setConfigured] = useState<boolean | null>(null)
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    authApi.getStatus()
      .then((response) => setConfigured(response.data.data.initialized))
      .catch(() => setError('暂时无法读取部署状态，请刷新后重试。'))
  }, [])

  if (authenticated) return <Navigate to="/manage-library" replace />

  async function signIn(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      const { data } = await authApi.login({ username: 'admin', password })
      setAuth(data.token, data.user)
      navigate('/manage-library', { replace: true })
    } catch (reason) {
      const request = reason as { response?: { data?: { error?: string } } }
      setError(request.response?.data?.error || '暂时无法登录，请重试。')
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="relative grid h-full overflow-y-auto place-items-center p-5">
      <NowenAtmosphere />
      <NowenSpotlightCard as="section" className="relative w-full max-w-md space-y-5 rounded-2xl p-6 sm:p-8">
        <div className="flex items-center gap-3">
          <img src="/assets/nowen-video.svg" alt="Nowen Video" className="h-8 w-8 rounded-lg object-contain" />
          <div>
            <p className="text-xs font-semibold text-[var(--nv-text-tertiary)]">Nowen Video</p>
            <h1 className="text-xl font-semibold">私人片库</h1>
          </div>
        </div>
        {configured === false ? (
          <div className="space-y-3 text-sm text-[var(--nv-text-secondary)]">
            <p>首次部署需要设置管理员密码。</p>
            <p>在 Cloudflare 的 Worker「设置 → 变量和机密」中添加名为 <code>ADMIN_PASSWORD</code> 的机密，输入至少 12 位密码并部署。</p>
            <Button type="button" onClick={() => window.location.reload()}>我已设置，刷新页面</Button>
          </div>
        ) : (
          <form className="space-y-4" onSubmit={signIn}>
            <label className="block space-y-2">
              <span className="text-sm">管理员密码</span>
              <Input value={password} onChange={(event) => setPassword(event.target.value)} required
                type="password" name="password" autoComplete="current-password" />
            </label>
            <Button type="submit" variant="primary" className="w-full" loading={busy}>进入片库</Button>
          </form>
        )}
        {error && <p role="alert" className="text-sm text-[var(--nv-status-danger)]">{error}</p>}
      </NowenSpotlightCard>
    </main>
  )
}
