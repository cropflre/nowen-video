//! Desktop Player Surface 边界。

#[cfg(target_os = "windows")]
mod windows;

#[cfg(target_os = "windows")]
pub use windows::{destroy, ensure, resync, sync_bounds, PlayerSurface};

#[cfg(target_os = "macos")]
mod macos;

#[cfg(target_os = "macos")]
pub use macos::{destroy, ensure, resync, sync_bounds, PlayerSurface};

#[cfg(not(any(target_os = "windows", target_os = "macos")))]
mod native_window {
    use anyhow::Result;
    use std::sync::{Mutex, OnceLock};
    use tauri::AppHandle;

    #[derive(Debug, Clone, Copy, Default)]
    pub struct PlayerSurface;

    #[derive(Debug, Clone, Copy, Default)]
    struct SurfaceLayout {
        x: i32,
        y: i32,
        width: u32,
        height: u32,
        visible: bool,
    }

    static LAST_LAYOUT: OnceLock<Mutex<Option<SurfaceLayout>>> = OnceLock::new();

    fn layout_slot() -> &'static Mutex<Option<SurfaceLayout>> {
        LAST_LAYOUT.get_or_init(|| Mutex::new(None))
    }

    pub fn ensure(_app: &AppHandle) -> Result<PlayerSurface> {
        Ok(PlayerSurface)
    }

    pub fn sync_bounds(
        _app: &AppHandle,
        x: i32,
        y: i32,
        width: u32,
        height: u32,
        visible: bool,
    ) -> Result<()> {
        if let Ok(mut slot) = layout_slot().lock() {
            *slot = Some(SurfaceLayout {
                x,
                y,
                width: width.max(1),
                height: height.max(1),
                visible,
            });
        }
        Ok(())
    }

    pub fn resync(_app: &AppHandle) -> Result<()> {
        Ok(())
    }

    pub fn destroy(_app: &AppHandle) -> Result<()> {
        if let Ok(mut slot) = layout_slot().lock() {
            *slot = None;
        }
        Ok(())
    }
}

#[cfg(not(any(target_os = "windows", target_os = "macos")))]
pub use native_window::{destroy, ensure, resync, sync_bounds, PlayerSurface};
