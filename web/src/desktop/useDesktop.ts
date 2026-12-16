import { useEffect, useState } from 'react'
import { desktop, PlatformInfo } from './bridge'

/**
 * Desktop 2.0 环境 Hook。
 *
 * 这里只探测原生 Player Core 的可用性，播放页按设备偏好选择播放器。
 */
export function useDesktop() {
  const [platform, setPlatform] = useState<PlatformInfo | null>(null)
  const [playerAvailable, setPlayerAvailable] = useState(false)
  const [serverBaseUrl, setServerBaseUrl] = useState<string | null>(null)
  const [ready, setReady] = useState(false)

  useEffect(() => {
    if (!desktop.isDesktop) {
      setReady(true)
      return
    }

    let canceled = false
    ;(async () => {
      const [platformInfo, available, baseUrl] = await Promise.all([
        desktop.platformInfo(),
        desktop.playerAvailable(),
        desktop.serverBaseUrl(),
      ])
      if (canceled) return

      setPlatform(platformInfo)
      setPlayerAvailable(available)
      setServerBaseUrl(baseUrl)
      setReady(true)
    })()

    return () => {
      canceled = true
    }
  }, [])

  return {
    isDesktop: desktop.isDesktop,
    platform,
    playerAvailable,
    serverBaseUrl,
    ready,
  }
}
