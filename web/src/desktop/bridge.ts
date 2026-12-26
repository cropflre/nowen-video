import { invoke as tauriInvoke } from '@tauri-apps/api/core'
import { desktop as platformDesktop } from '../platform/desktop/bridge'

// Desktop 2.0 的正式平台实现位于 platform/desktop。
// 本兼容入口挂接 Media Compute Node V2 抽帧能力，并用串行生命周期队列保护
// playerStart / playerStop / playerDestroy，彻底消除切集/换片时的并发竞态。
export * from '../platform/desktop/bridge'

export interface HighlightCaptureFrameRequest {
  url: string
  time: number
  headers?: Record<string, string>
  max_width?: number
}

export interface HighlightCaptureFrameResult {
  data_base64: string
  mime: string
  byte_size: number
  max_width: number
}

export interface MpvAvailability {
  available: boolean
  embed_available: boolean
}

let lifecycleQueue: Promise<unknown> = Promise.resolve()

function enqueueLifecycle<T>(task: () => Promise<T>): Promise<T> {
  const next = lifecycleQueue.then(task, task)
  lifecycleQueue = next.then(
    () => undefined,
    () => undefined,
  )
  return next
}

async function highlightCaptureFrame(
  request: HighlightCaptureFrameRequest,
): Promise<HighlightCaptureFrameResult | null> {
  if (!platformDesktop.isDesktop) return null
  try {
    return await tauriInvoke<HighlightCaptureFrameResult>('highlight_capture_frame', { request })
  } catch (error) {
    console.warn('[desktop] invoke highlight_capture_frame 失败:', error)
    return null
  }
}

export const desktop = {
  ...platformDesktop,

  // Windows / macOS Render Surface 均位于透明 Tauri WebView 下方。
  // Mica/Acrylic/Vibrancy 会占据透明像素并遮住原生视频，因此原生播放生命周期内必须关闭窗口特效。
  async playerStart(params: Parameters<typeof platformDesktop.playerStart>[0]) {
    return enqueueLifecycle(async () => {
      await platformDesktop.windowSetEffect(false)
      const result = await platformDesktop.playerStart(params)
      if (!result) {
        await platformDesktop.windowSetEffect(true)
      }
      return result
    })
  },

  async playerStop(sessionId: string): Promise<void> {
    await enqueueLifecycle(() => platformDesktop.playerStop(sessionId))
  },

  async playerDestroy(sessionId?: string): Promise<boolean> {
    return enqueueLifecycle(async () => {
      const destroyed = await platformDesktop.playerDestroy(sessionId)
      if (destroyed) {
        await platformDesktop.windowSetEffect(true)
      }
      return destroyed
    })
  },

  highlightCaptureFrame,

  // 仅兼容现有 Media Compute Agent 的能力探测命名。
  // Desktop 2.0 正常播放仍只使用 playerAvailable / Player Core。
  async mpvAvailable(): Promise<MpvAvailability> {
    const available = await platformDesktop.playerAvailable()
    return { available, embed_available: available }
  },
}

export default desktop
