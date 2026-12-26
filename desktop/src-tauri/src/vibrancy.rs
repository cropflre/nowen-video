//! 窗口视觉特效（M1 Hills 化核心视觉）
//!
//! - Windows 11：默认 **Mica**（云母），主题跟随系统；失败回退 **Acrylic**
//! - Windows 10：**Acrylic**（不支持 Mica）
//! - macOS：**HUD Window Vibrancy**（类毛玻璃）
//! - Linux：无操作（GTK 原生支持有限）
//!
//! 主窗口采用无边框 + 特效背景 + 前端自绘标题栏。
//! 播放期间关闭特效，并确保 macOS 清除全部叠加的 NSVisualEffectView、
//! 保持主窗口透明，以便底层 Render Surface 正常透出。

use tauri::{AppHandle, Manager, WebviewWindow};

#[cfg(target_os = "windows")]
use window_vibrancy::{apply_acrylic, apply_mica, clear_acrylic, clear_mica};

#[cfg(target_os = "macos")]
use window_vibrancy::{apply_vibrancy, clear_vibrancy, NSVisualEffectMaterial, NSVisualEffectState};

/// 应用主窗口的默认视觉特效。按“Mica → Acrylic → 透明回退”的优先级尝试。
pub fn apply_main_window_effect(app: &AppHandle) {
    let Some(win) = app.get_webview_window("main") else {
        log::warn!("vibrancy: 主窗口未找到，跳过视觉特效应用");
        return;
    };
    apply_effect(&win);
}

/// 运行时启用/禁用主窗口特效（保证在主线程执行）。
pub fn set_main_window_effect(app: &AppHandle, enabled: bool) -> Result<(), String> {
    let app_for_main = app.clone();
    app.run_on_main_thread(move || {
        let Some(window) = app_for_main.get_webview_window("main") else {
            return;
        };
        if enabled {
            apply_effect(&window);
        } else {
            clear_effect(&window);
        }
    })
    .map_err(|error| error.to_string())
}

/// 应用效果到指定窗口。
pub fn apply_effect(window: &WebviewWindow) {
    #[cfg(target_os = "windows")]
    {
        if is_win11_or_newer() {
            match apply_mica(window, None) {
                Ok(_) => {
                    log::info!("vibrancy: 已应用 Mica（Windows 11）");
                    return;
                }
                Err(e) => {
                    log::warn!("vibrancy: Mica 应用失败，回退 Acrylic: {}", e);
                }
            }
        }

        match apply_acrylic(window, Some((18, 18, 18, 125))) {
            Ok(_) => log::info!("vibrancy: 已应用 Acrylic"),
            Err(e) => log::warn!("vibrancy: Acrylic 应用失败: {}", e),
        }
    }

    #[cfg(target_os = "macos")]
    {
        // 先清除所有旧的 NSVisualEffectView，避免重复调用造成毛玻璃叠层，
        // 后续 clear_effect 无法彻底透明。
        clear_effect(window);
        match apply_vibrancy(
            window,
            NSVisualEffectMaterial::HudWindow,
            Some(NSVisualEffectState::Active),
            Some(12.0),
        ) {
            Ok(_) => log::debug!("vibrancy: 已应用 macOS HUD Window Vibrancy"),
            Err(e) => log::warn!("vibrancy: macOS Vibrancy 应用失败: {}", e),
        }
    }

    #[cfg(not(any(target_os = "windows", target_os = "macos")))]
    {
        let _ = window;
        log::debug!("vibrancy: 当前平台未实现窗口特效");
    }
}

/// 清除窗口特效（用于播放器沉浸模式切换）。
pub fn clear_effect(window: &WebviewWindow) {
    #[cfg(target_os = "windows")]
    {
        let _ = clear_mica(window);
        let _ = clear_acrylic(window);
    }

    #[cfg(target_os = "macos")]
    {
        // window-vibrancy 的 clear_vibrancy 每次只移除一个带 tag 的视图；
        // 循环清除确保彻底透明，避免残留遮挡底层视频。
        for _ in 0..8 {
            match clear_vibrancy(window) {
                Ok(true) => continue,
                _ => break,
            }
        }
        ensure_macos_window_transparent(window);
    }

    #[cfg(not(any(target_os = "windows", target_os = "macos")))]
    {
        let _ = window;
    }
}

#[cfg(target_os = "macos")]
fn ensure_macos_window_transparent(window: &WebviewWindow) {
    use std::ffi::{c_char, c_void};

    #[link(name = "objc")]
    extern "C" {
        fn objc_getClass(name: *const c_char) -> *mut c_void;
        fn sel_registerName(name: *const c_char) -> *const c_void;
        fn objc_msgSend();
    }

    let Ok(ns_window) = window.ns_window() else {
        return;
    };

    unsafe {
        let sel = |name: &[u8]| sel_registerName(name.as_ptr() as *const c_char);
        let set_bool: unsafe extern "C" fn(*mut c_void, *const c_void, i8) =
            std::mem::transmute(objc_msgSend as *const c_void);
        let get_ptr: unsafe extern "C" fn(*mut c_void, *const c_void) -> *mut c_void =
            std::mem::transmute(objc_msgSend as *const c_void);
        let set_ptr: unsafe extern "C" fn(*mut c_void, *const c_void, *mut c_void) =
            std::mem::transmute(objc_msgSend as *const c_void);

        set_bool(ns_window, sel(b"setOpaque:\0"), 0);
        let ns_color_cls = objc_getClass(b"NSColor\0".as_ptr() as *const c_char);
        if !ns_color_cls.is_null() {
            let clear = get_ptr(ns_color_cls, sel(b"clearColor\0"));
            if !clear.is_null() {
                set_ptr(ns_window, sel(b"setBackgroundColor:\0"), clear);
            }
        }
    }
}

/// 是否 Windows 11 或更新版本（build ≥ 22000）。
#[cfg(target_os = "windows")]
fn is_win11_or_newer() -> bool {
    use std::mem::MaybeUninit;
    #[link(name = "ntdll")]
    extern "system" {
        fn RtlGetVersion(lpVersionInformation: *mut OsVersionInfoW) -> i32;
    }

    #[repr(C)]
    struct OsVersionInfoW {
        dw_os_version_info_size: u32,
        dw_major_version: u32,
        dw_minor_version: u32,
        dw_build_number: u32,
        dw_platform_id: u32,
        sz_csd_version: [u16; 128],
    }

    unsafe {
        let mut info: MaybeUninit<OsVersionInfoW> = MaybeUninit::zeroed();
        let ptr = info.as_mut_ptr();
        (*ptr).dw_os_version_info_size = std::mem::size_of::<OsVersionInfoW>() as u32;
        if RtlGetVersion(ptr) == 0 {
            let v = info.assume_init();
            v.dw_major_version >= 10 && v.dw_build_number >= 22000
        } else {
            false
        }
    }
}
