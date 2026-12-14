import { create } from 'zustand'
import { serverApi } from '@/api/server'
import type { ServerCapability, ServerProfileManifest } from '@/api/server'

const unavailable = (): ServerCapability => ({
  available: false,
  enabled: false,
  configured: false,
  configurable: false,
  requires_restart: false,
  pending_restart: false,
})

function normalizeCapability(capability: Partial<ServerCapability> | undefined): ServerCapability {
  const available = capability?.available === true
  const enabled = available && capability?.enabled === true
  return {
    available,
    enabled,
    configured: capability?.configured ?? enabled,
    configurable: capability?.configurable === true,
    requires_restart: capability?.requires_restart === true,
    pending_restart: capability?.pending_restart === true,
    mode: capability?.mode,
  }
}

const isDemoOrCloudflare = () =>
  import.meta.env.MODE === 'demo' || import.meta.env.MODE === 'cloudflare'

function normalizeManifest(manifest: ServerProfileManifest): ServerProfileManifest {
  const caps = Object.fromEntries(
    Object.entries(manifest.capabilities || {}).map(([name, capability]) => [name, normalizeCapability(capability)]),
  )
  // 公开 Demo 和 Cloudflare 轻量模式必须隐藏番号刮削与作品库入口并停止相关请求
  if (isDemoOrCloudflare()) {
    caps.adult_scraper = unavailable()
  }
  return {
    ...manifest,
    capabilities: caps,
  }
}

function coreCapability(): ServerCapability {
  return {
    available: true,
    enabled: true,
    configured: true,
    configurable: false,
    requires_restart: false,
    pending_restart: false,
    mode: 'core',
  }
}

function legacyManifest(features: Record<string, unknown> = {}, profileHint?: string): ServerProfileManifest {
  const rawProfile = profileHint || (typeof features.profile === 'string' ? features.profile : '')
  const profile: ServerProfileManifest['profile'] =
    rawProfile === 'nowen-video' ? 'nowen-video' : rawProfile === 'lite' ? 'lite' : 'full'
  const enabled = (name: string) => Boolean(features[name])
  const capability = (name: string, available = true): ServerCapability => {
    const running = available && enabled(name)
    return {
      available,
      enabled: running,
      configured: running,
      configurable: false,
      requires_restart: false,
      pending_restart: false,
      mode: available ? 'legacy' : 'unknown',
    }
  }

  return normalizeManifest({
    schema_version: 0,
    profile,
    capabilities: {
      library: coreCapability(),
      metadata: coreCapability(),
      playback: coreCapability(),
      transcode: coreCapability(),
      subtitles: coreCapability(),
      ai: capability('ai_enabled'),
      webdav: capability('webdav'),
      alist: capability('alist'),
      s3: capability('s3'),
      adult_scraper: capability('adult_scraper', !isDemoOrCloudflare() && (profile === 'full' || enabled('adult_scraper'))),
      preprocess: capability('preprocess', profile === 'full'),
      emby_compat: capability('emby_compat', profile === 'full'),
      cast: capability('cast', profile === 'full'),
      music: capability('music', profile === 'full'),
      photos: capability('photos', profile === 'full'),
      federation: capability('federation', profile === 'full'),
      plugins: capability('plugins', profile === 'full'),
    },
  })
}

interface ServerProfileState {
  manifest: ServerProfileManifest | null
  loading: boolean
  loaded: boolean
  error: string | null
  load: (force?: boolean) => Promise<void>
  capability: (name: string) => ServerCapability
}

let inflight: Promise<void> | null = null

export const useServerProfileStore = create<ServerProfileState>((set, get) => ({
  manifest: null,
  loading: false,
  loaded: false,
  error: null,

  load: async (force = false) => {
    if (!force && get().loaded) return
    if (!force && inflight) return inflight

    inflight = (async () => {
      set({ loading: true, error: null })
      try {
        const res = await serverApi.capabilities()
        set({ manifest: normalizeManifest(res.data.data), loaded: true, loading: false })
      } catch {
        try {
          // Full servers and older deployments may only expose /health.
          const res = await serverApi.health()
          const health = res.data.data || res.data
          const resolvedProfile: ServerProfileManifest['profile'] =
            health.profile === 'nowen-video' ? 'nowen-video' : health.profile === 'lite' ? 'lite' : 'full'
          const manifest = health.capabilities
            ? normalizeManifest({
                schema_version: health.schema_version || 1,
                profile: resolvedProfile,
                capabilities: health.capabilities,
              })
            : legacyManifest(health.features || {}, health.profile)
          set({ manifest, loaded: true, loading: false })
        } catch (error) {
          set({
            manifest: null,
            loaded: true,
            loading: false,
            error: error instanceof Error ? error.message : '无法读取服务端能力',
          })
        }
      } finally {
        inflight = null
      }
    })()

    return inflight
  },

  capability: (name: string) => get().manifest?.capabilities[name] || unavailable(),
}))
