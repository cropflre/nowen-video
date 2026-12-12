import { dbQuery } from './catalog.mjs'

const encoder = new TextEncoder()
const cookieName = '__Host-nowen_video'
const duration = 7 * 24 * 60 * 60
export const admin = {
  id: 'cloudflare-owner', username: 'admin', nickname: '片库管理员',
  role: 'user', avatar: '', created_at: '', child_mode: false,
}

export function json(data, status = 200, headers = {}) {
  return Response.json(data, { status, headers: { 'Cache-Control': 'no-store', ...headers } })
}

export function problem(error, status = 400, headers) {
  return json({ error }, status, headers)
}

export function configured(env) {
  return typeof env.ADMIN_PASSWORD === 'string' && env.ADMIN_PASSWORD.trim().length >= 12
}

async function digest(value) {
  const bytes = new Uint8Array(await crypto.subtle.digest('SHA-256', encoder.encode(value)))
  return bytes.toHex()
}

function sessionCredential(token, password) {
  return digest(`nowen video credential:${token}:${password}`)
}

function cookie(value, age) {
  return `${cookieName}=${value}; Path=/; Max-Age=${age}; Secure; HttpOnly; SameSite=Strict`
}

function sessionToken(request) {
  const value = (request.headers.get('Cookie') || '').split(';').map((entry) => entry.trim())
    .find((entry) => entry.startsWith(cookieName + '='))?.slice(cookieName.length + 1)
  return /^[a-f0-9]{64}$/.test(value || '') ? value : ''
}

export function sameSiteMutation(request, url) {
  const origin = request.headers.get('Origin')
  return (!origin || origin === url.origin) && !['cross-site', 'same-site'].includes(request.headers.get('Sec-Fetch-Site'))
}

export async function signedIn(request, env) {
  const token = sessionToken(request)
  if (!token || !configured(env)) return null
  const now = Math.floor(Date.now() / 1000)
  const fingerprint = await digest(token)
  const credential = await sessionCredential(token, env.ADMIN_PASSWORD)
  const session = await dbQuery(env.CATALOG,
    'SELECT expires FROM sessions WHERE token = ? AND credential = ? AND expires > ?',
    fingerprint, credential, now,
  ).first()
  return session ? { ...session, fingerprint } : null
}

export async function login(request, env, ctx) {
  if (!configured(env)) return problem('请先在 Cloudflare Worker 中设置 ADMIN_PASSWORD 机密。', 503)
  const input = await request.json().catch(() => null)
  if (!input || typeof input.password !== 'string' || input.password.length > 1024) return problem('请输入有效密码。')
  const now = Math.floor(Date.now() / 1000)
  const bucket = Math.floor(now / 600)
  const client = await digest('nowen video login:' + (request.headers.get('CF-Connecting-IP') || 'local'))
  const rate = await dbQuery(env.CATALOG, `
    INSERT INTO login_attempts(client, bucket, attempts) VALUES (?, ?, 1)
    ON CONFLICT(client) DO UPDATE SET attempts = CASE
      WHEN login_attempts.bucket = excluded.bucket THEN MIN(login_attempts.attempts + 1, 7)
      ELSE 1 END, bucket = excluded.bucket
    RETURNING attempts`, client, bucket,
  ).first()
  if (rate.attempts > 6) return problem('登录尝试过多，请稍后再试。', 429, { 'Retry-After': String(600 - now % 600) })

  const key = await crypto.subtle.importKey('raw', encoder.encode(env.ADMIN_PASSWORD),
    { name: 'HMAC', hash: 'SHA-256' }, false, ['sign'])
  const provided = await crypto.subtle.importKey('raw', encoder.encode(input.password || ' '),
    { name: 'HMAC', hash: 'SHA-256' }, false, ['verify'])
  const challenge = encoder.encode('nowen-video-login')
  const signature = await crypto.subtle.sign('HMAC', key, challenge)
  if (!await crypto.subtle.verify('HMAC', provided, signature, challenge)) return problem('管理员密码不正确。', 401)

  const token = crypto.getRandomValues(new Uint8Array(32)).toHex()
  const expires = now + duration
  await dbQuery(env.CATALOG, 'INSERT INTO sessions(token, expires, credential) VALUES (?, ?, ?)',
    await digest(token), expires, await sessionCredential(token, env.ADMIN_PASSWORD),
  ).run()
  ctx.waitUntil(env.CATALOG.batch([
    dbQuery(env.CATALOG, 'DELETE FROM sessions WHERE expires <= ?', now),
    dbQuery(env.CATALOG, 'DELETE FROM login_attempts WHERE client = ? OR bucket < ?', client, bucket - 6),
  ]))
  return json({ token: 'cloudflare-cookie', user: admin, expires_at: expires }, 200, { 'Set-Cookie': cookie(token, duration) })
}

export async function logout(env, session) {
  if (session) await dbQuery(env.CATALOG, 'DELETE FROM sessions WHERE token = ?', session.fingerprint).run()
  return json({ server_revoked: true }, 200, { 'Set-Cookie': cookie('', 0) })
}
