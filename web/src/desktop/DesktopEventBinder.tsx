/**
 * DesktopEventBinder —— 在根组件挂一个，统一处理桌面端事件
 *
 * - 启动时主动消费 Rust 缓存队列（冷启动文件关联 / macOS OpenEvent / Deep Link）
 * - 菜单点击 → 打开本地视频直播、打开桌面设置、切换服务器、全屏、播放暂停、重启后端
 * - 文件关联打开 → 直接跳至 /play/local 原画播放
 * - Deep Link → 解析 URL 并导航
 */

import { useEffect, useRef } from 'react'
import { useNavigate } from 'react-router-dom'
import { toast } from 'react-hot-toast'
import { useSettingsModalStore } from '@/stores/settingsModal'
import { desktop } from './bridge'

export default function DesktopEventBinder() {
  const navigate = useNavigate()
  const recentLaunchRef = useRef<{ key: string; at: number } | null>(null)

  useEffect(() => {
    if (!desktop.isDesktop) return
    const cleanups: Array<() => void> = []

    const isDuplicate = (key: string) => {
      const now = Date.now()
      if (recentLaunchRef.current && recentLaunchRef.current.key === key && now - recentLaunchRef.current.at < 1500) {
        return true
      }
      recentLaunchRef.current = { key, at: now }
      return false
    }

    const openLocalFile = (filePath: string) => {
      const trimmed = filePath.trim()
      if (!trimmed || isDuplicate(`file:${trimmed}`)) return
      navigate(`/play/local?path=${encodeURIComponent(trimmed)}`)
    }

    const handleDeepLinkUrl = (urlStr: string) => {
      if (!urlStr || isDuplicate(`link:${urlStr}`)) return
      try {
        const u = new URL(urlStr)
        if (u.protocol !== 'nowen-video:') return
        const mediaId = u.searchParams.get('media_id')
        const localPath = u.searchParams.get('path')
        const hostOrPath = `${u.hostname}${u.pathname}`.replace(/^\/+/, '').replace(/\/+$/, '')
        if (hostOrPath === 'play' && mediaId) {
          navigate(`/play/${encodeURIComponent(mediaId)}`)
        } else if (hostOrPath === 'play-local' && localPath) {
          openLocalFile(localPath)
        } else if (hostOrPath === 'settings') {
          useSettingsModalStore.getState().openSettings('desktop')
        } else {
          toast(`收到链接: ${urlStr}`)
        }
      } catch (e) {
        console.warn('deep-link 解析失败:', e)
      }
    }

    // 1. 菜单事件
    desktop
      .onMenuAction((actionId) => {
        switch (actionId) {
          case 'menu_open_file':
            void desktop.pickFile().then((p) => {
              if (p) openLocalFile(p)
            })
            break
          case 'menu_open_folder':
            void desktop.pickFolder().then((p) => {
              if (p) {
                useSettingsModalStore.getState().openSettings('library')
                toast(`已选择目录: ${p}\n请在媒体库配置中保存此路径`, { duration: 4500 })
              }
            })
            break
          case 'menu_settings':
            useSettingsModalStore.getState().openSettings('desktop')
            break
          case 'menu_switch_server':
            window.dispatchEvent(new CustomEvent('nowen:open-server-picker'))
            break
          case 'menu_fullscreen':
            void desktop.windowToggleFullscreen()
            break
          case 'menu_play_pause':
            window.dispatchEvent(new CustomEvent('nowen:desktop-play-pause'))
            break
          case 'menu_restart_backend':
            void toast.promise(desktop.sidecarRestart(), {
              loading: '正在重启本地媒体服务...',
              success: '本地媒体服务已重启',
              error: '重启失败',
            })
            break
          case 'menu_about':
            useSettingsModalStore.getState().openSettings('about')
            break
          default:
            break
        }
      })
      .then((u) => cleanups.push(u))

    // 2. 文件打开事件（双击 / 命令行 / macOS RunEvent::Opened）
    desktop
      .onOpenFiles((paths) => {
        if (!paths || !paths.length) return
        openLocalFile(paths[0])
      })
      .then((u) => cleanups.push(u))

    // 3. Deep Link 事件
    desktop
      .onDeepLink((urlStr) => {
        handleDeepLinkUrl(urlStr)
      })
      .then((u) => cleanups.push(u))

    // 4. 主动拉取冷启动期间暂存的文件与 Deep Link，彻底避免盲等丢事件
    void desktop.takePendingLaunchEvents().then((pending) => {
      if (!pending) return
      if (pending.open_files?.length) {
        openLocalFile(pending.open_files[0])
      } else if (pending.deep_links?.length) {
        handleDeepLinkUrl(pending.deep_links[0])
      }
    })

    return () => {
      cleanups.forEach((f) => f())
    }
  }, [navigate])

  return null
}
