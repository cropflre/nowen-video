import { BrowserRouter, Routes, Route, Navigate } from 'react-router-dom'
import { Fragment, lazy, Suspense, useEffect, type ComponentType } from 'react'
import { useAuthStore } from '@/stores/auth'
import { useServerProfileStore } from '@/stores/serverProfile'
import { ToastProvider } from '@/components/Toast'
import { DialogProvider } from '@/components/Dialog'
import { Toaster } from 'react-hot-toast'
import { ViewingPreferenceBridge } from '@/components/ViewingPreferences'
import DeviceSessionBridge from '@/components/DeviceSessionBridge'
import Layout from '@/components/Layout'
import PageLoader from '@/components/PageLoader'
import TitleBar from '@/components/TitleBar'
import CapabilityAdminGuard from '@/components/CapabilityAdminGuard'
import PlaybackHistoryBridge from '@/components/PlaybackHistoryBridge'
import LoginPage from '@/pages/LoginPage'
import ForceChangePasswordPage from '@/pages/ForceChangePasswordPage'
import HomePage from '@/pages/HomePage'
import BrowsePage from '@/pages/BrowsePage'
import FavoritesPage from '@/pages/FavoritesPage'
import MyPage from '@/pages/MyPage'
import { DesktopEventBinder, DesktopHighlightComputeAgent, DesktopServerPicker, UpdateBanner } from '@/desktop'

const CHUNK_RELOAD_AT_KEY = 'nowen-chunk-reload-at'

function lazyWithRetry<T extends ComponentType<any>>(importer: () => Promise<{ default: T }>) {
  return lazy(async () => {
    try {
      return await importer()
    } catch (error) {
      try {
        const last = Number(sessionStorage.getItem(CHUNK_RELOAD_AT_KEY) || 0)
        if (Date.now() - last > 10_000) {
          sessionStorage.setItem(CHUNK_RELOAD_AT_KEY, String(Date.now()))
          window.location.reload()
          return await new Promise<never>(() => {})
        }
      } catch {
        // 隐私模式下忽略 sessionStorage 读写异常
      }
      throw error
    }
  })
}

// 懒加载次级页面组件（含过期分包自动刷新兜底）
const LibrariesPage = lazyWithRetry(() => import('@/pages/LibrariesPage'))
const LibraryPage = lazyWithRetry(() => import('@/pages/LibraryPage'))
const MediaDetailPage = lazyWithRetry(() => import('@/pages/MediaDetailPage'))
const PlayerPage = lazyWithRetry(() => import('@/pages/PlayerPage'))
const LocalPlayerPage = lazyWithRetry(() => import('@/pages/LocalPlayerPage'))
const SearchPage = lazyWithRetry(() => import('@/pages/SearchPage'))
const AdminPage = lazyWithRetry(() => import('@/pages/AdminPage'))
const SeriesDetailPage = lazyWithRetry(() => import('@/pages/SeriesDetailPage'))
const StatsPage = lazyWithRetry(() => import('@/pages/StatsPage'))
const FileManagerPage = lazyWithRetry(() => import('@/pages/FileManagerPage'))
const PreprocessPage = lazyWithRetry(() => import('@/pages/PreprocessPage'))
const SubtitlePreprocessPage = lazyWithRetry(() => import('@/pages/SubtitlePreprocessPage'))
const PreprocessLayout = lazyWithRetry(() => import('@/pages/PreprocessLayout'))
const PersonDetailPage = lazyWithRetry(() => import('@/pages/PersonDetailPage'))
const CollectionsPage = lazyWithRetry(() => import('@/pages/CollectionsPage'))
const CollectionDetailPage = lazyWithRetry(() => import('@/pages/CollectionDetailPage'))
const DeviceApprovalPage = lazyWithRetry(() => import('@/pages/DeviceApprovalPage'))
const CloudflareLogin = lazyWithRetry(() => import('@/cloudflare/CloudflareLogin'))
const CloudflareLibrary = lazyWithRetry(() => import('@/cloudflare/CloudflareLibrary'))
const HistoryPage = lazyWithRetry(() => import('@/pages/HistoryPage'))
const PlaylistsPage = lazyWithRetry(() => import('@/pages/PlaylistsPage'))
const demoMode = import.meta.env.MODE === 'demo'
const cloudflareMode = import.meta.env.MODE === 'cloudflare'

function ServerProfileLoader() {
  const load = useServerProfileStore((state) => state.load)
  useEffect(() => {
    void load()
  }, [load])
  return null
}

function ProtectedRoute({ children }: { children: React.ReactNode }) {
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated)
  const user = useAuthStore((s) => s.user)
  if (!isAuthenticated) {
    return <Navigate to="/login" replace />
  }
  if (user?.must_change_pwd && window.location.pathname !== '/force-change-password') {
    return <Navigate to="/force-change-password" replace />
  }
  if (user?.child_mode && ['/admin','/files','/preprocess','/stats','/playlists','/person/','/collections'].some((path) => window.location.pathname.startsWith(path))) {
    return <Navigate to="/" replace />
  }
  return <Fragment key={`${user?.id}:${user?.role}:${user?.child_mode}`}>{children}</Fragment>
}

function CapabilityRoute({
  capability,
  fallback,
  children,
}: {
  capability: string
  fallback: string
  children: React.ReactNode
}) {
  const loaded = useServerProfileStore((state) => state.loaded)
  const available = useServerProfileStore(
    (state) => state.manifest?.capabilities[capability]?.available === true,
  )
  if (!loaded) return <PageLoader />
  if (!available) return <Navigate to={fallback} replace />
  return <>{children}</>
}

function ForceChangePasswordRoute() {
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated)
  if (!isAuthenticated) return <Navigate to="/login" replace />
  return <ForceChangePasswordPage />
}

function AdminGuard({ children }: { children: React.ReactNode }) {
  const user = useAuthStore((state) => state.user)
  return user?.role === 'admin' && !user.child_mode ? <>{children}</> : <Navigate to="/" replace />
}

function AdminRoute() {
  return (
    <AdminGuard>
      <AdminPage />
    </AdminGuard>
  )
}

function DeviceApprovalRoute() {
  const identity = useAuthStore(state => `${state.user?.id}:${state.user?.role}:${state.user?.child_mode}`)
  return (
    <div className="nv-auth-scroll">
      <main className="w-full max-w-3xl">
        <DeviceApprovalPage key={identity} />
      </main>
    </div>
  )
}

export default function App() {
  return (
    <ToastProvider>
      <DialogProvider>
        <Toaster
          position="top-right"
          containerStyle={{
            top: 'max(12px, env(safe-area-inset-top, 0px))',
            right: 'max(12px, env(safe-area-inset-right, 0px))',
          }}
        />
        <BrowserRouter
          future={{
            v7_relativeSplatPath: true,
          }}
        >
          <ServerProfileLoader />
          <ViewingPreferenceBridge />
          <DeviceSessionBridge />
          <CapabilityAdminGuard />
          <DesktopServerPicker />
          <DesktopEventBinder />
          <DesktopHighlightComputeAgent />
          <PlaybackHistoryBridge />
          <UpdateBanner />
          <div className="nv-app-shell flex h-dvh min-h-0 flex-col overflow-hidden">
            <TitleBar />
            <div className="nv-app-body min-h-0 flex-1 overflow-hidden">
              <Suspense fallback={<PageLoader />}>
                <Routes>
                  <Route path="/login" element={cloudflareMode ? <CloudflareLogin /> : demoMode ? <Navigate to="/" replace /> : <LoginPage />} />
                  <Route path="/pair" element={demoMode || cloudflareMode ? <Navigate to="/" replace /> : <DeviceApprovalRoute />} />
                  <Route path="/force-change-password" element={demoMode || cloudflareMode ? <Navigate to="/" replace /> : <ForceChangePasswordRoute />} />

                  <Route
                    path="/play/local"
                    element={<LocalPlayerPage />}
                  />

                  <Route
                    path="/play/:id"
                    element={
                      <ProtectedRoute>
                        <PlayerPage />
                      </ProtectedRoute>
                    }
                  />

                  <Route
                    path="/"
                    element={
                      <ProtectedRoute>
                        <Layout />
                      </ProtectedRoute>
                    }
                  >
                    <Route index element={<HomePage />} />
                    <Route path="browse" element={<BrowsePage />} />
                    <Route path="search" element={<SearchPage />} />
                    <Route path="my" element={<MyPage />} />
                    {cloudflareMode && <Route path="manage-library" element={<CloudflareLibrary />} />}

                    <Route path="library" element={<LibrariesPage />} />
                    <Route path="library/:id" element={<LibraryPage />} />
                    <Route path="media/:id" element={<MediaDetailPage />} />
                    <Route path="series/:id" element={<SeriesDetailPage />} />
                    <Route path="person/:id" element={<PersonDetailPage />} />
                    <Route path="collections" element={<CollectionsPage />} />
                    <Route path="collections/:id" element={<CollectionDetailPage />} />

                    <Route path="favorites" element={<FavoritesPage />} />
                    <Route path="history" element={<HistoryPage />} />
                    <Route path="playlists" element={<PlaylistsPage />} />
                    <Route path="profile" element={demoMode || cloudflareMode ? <Navigate to="/my" replace /> : <MyPage openProfile />} />
                    <Route path="stats" element={cloudflareMode ? <Navigate to="/my" replace /> : <StatsPage />} />

                    <Route path="admin" element={<AdminRoute />} />
                    <Route path="files" element={cloudflareMode ? <Navigate to="/manage-library" replace /> : demoMode ? <Navigate to="/" replace /> : <AdminGuard><FileManagerPage /></AdminGuard>} />
                    <Route path="scrape" element={<Navigate to="/files?tab=scrape" replace />} />

                    <Route
                      path="preprocess"
                      element={
                        <CapabilityRoute capability="preprocess" fallback="/admin">
                          <PreprocessLayout />
                        </CapabilityRoute>
                      }
                    >
                      <Route index element={<PreprocessPage />} />
                      <Route path="subtitle" element={<SubtitlePreprocessPage />} />
                    </Route>
                    <Route
                      path="subtitle-preprocess"
                      element={
                        <CapabilityRoute capability="preprocess" fallback="/admin">
                          <Navigate to="/preprocess/subtitle" replace />
                        </CapabilityRoute>
                      }
                    />
                  </Route>

                  <Route path="*" element={<Navigate to="/" replace />} />
                </Routes>
              </Suspense>
            </div>
          </div>
        </BrowserRouter>
      </DialogProvider>
    </ToastProvider>
  )
}
