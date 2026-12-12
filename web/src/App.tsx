import { BrowserRouter, Routes, Route, Navigate } from 'react-router-dom'
import { Fragment, lazy, Suspense, useEffect } from 'react'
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
import { DesktopEventBinder, DesktopHighlightComputeAgent, DesktopServerPicker, UpdateBanner } from '@/desktop'

// 懒加载页面组件 — 按需加载，减少首屏 JS 体积
const HomePage = lazy(() => import('@/pages/HomePage'))
const LibraryPage = lazy(() => import('@/pages/LibraryPage'))
const MediaDetailPage = lazy(() => import('@/pages/MediaDetailPage'))
const PlayerPage = lazy(() => import('@/pages/PlayerPage'))
const SearchPage = lazy(() => import('@/pages/SearchPage'))
const MyPage = lazy(() => import('@/pages/MyPage'))
const FavoritesPage = lazy(() => import('@/pages/FavoritesPage'))
const HistoryPage = lazy(() => import('@/pages/HistoryPage'))
const PlaylistsPage = lazy(() => import('@/pages/PlaylistsPage'))
const AdminPage = lazy(() => import('@/pages/AdminPage'))
const SeriesDetailPage = lazy(() => import('@/pages/SeriesDetailPage'))
const ProfilePage = lazy(() => import('@/pages/ProfilePage'))
const StatsPage = lazy(() => import('@/pages/StatsPage'))
const FileManagerPage = lazy(() => import('@/pages/FileManagerPage'))
const PreprocessPage = lazy(() => import('@/pages/PreprocessPage'))
const SubtitlePreprocessPage = lazy(() => import('@/pages/SubtitlePreprocessPage'))
const PreprocessLayout = lazy(() => import('@/pages/PreprocessLayout'))
const BrowsePage = lazy(() => import('@/pages/BrowsePage'))
const PersonDetailPage = lazy(() => import('@/pages/PersonDetailPage'))
const CollectionsPage = lazy(() => import('@/pages/CollectionsPage'))
const CollectionDetailPage = lazy(() => import('@/pages/CollectionDetailPage'))
const DeviceApprovalPage = lazy(() => import('@/pages/DeviceApprovalPage'))
const CloudflareLogin = lazy(() => import('@/cloudflare/CloudflareLogin'))
const CloudflareLibrary = lazy(() => import('@/cloudflare/CloudflareLibrary'))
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

function AdminRoute() {
  const user = useAuthStore((state) => state.user)
  return user?.role === 'admin' && !user.child_mode ? <AdminPage /> : <Navigate to="/" replace />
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
            v7_startTransition: true,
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

                    <Route path="library/:id" element={<LibraryPage />} />
                    <Route path="media/:id" element={<MediaDetailPage />} />
                    <Route path="series/:id" element={<SeriesDetailPage />} />
                    <Route path="person/:id" element={<PersonDetailPage />} />
                    <Route path="collections" element={<CollectionsPage />} />
                    <Route path="collections/:id" element={<CollectionDetailPage />} />

                    <Route path="favorites" element={<FavoritesPage />} />
                    <Route path="history" element={<HistoryPage />} />
                    <Route path="playlists" element={<PlaylistsPage />} />
                    <Route path="profile" element={demoMode || cloudflareMode ? <Navigate to="/my" replace /> : <ProfilePage />} />
                    <Route path="stats" element={cloudflareMode ? <Navigate to="/my" replace /> : <StatsPage />} />

                    <Route path="admin" element={<AdminRoute />} />
                    <Route path="files" element={cloudflareMode ? <Navigate to="/manage-library" replace /> : demoMode ? <Navigate to="/" replace /> : <FileManagerPage />} />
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
