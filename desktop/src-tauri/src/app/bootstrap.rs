use tauri::{Emitter, LogicalSize, Manager};

use crate::{file_assoc, player, runtime::AppState, settings, tray, updater, vibrancy};

/// 完成 Desktop 2.0 应用级初始化。
pub fn setup(app: &mut tauri::App) -> Result<(), Box<dyn std::error::Error>> {
    let handle = app.handle().clone();

    restore_window_size(&handle);
    vibrancy::apply_main_window_effect(&handle);

    #[cfg(target_os = "macos")]
    {
        match tray::build_app_menu(&handle) {
            Ok(menu) => {
                let _ = app.set_menu(menu);
            }
            Err(error) => log::warn!("构建 macOS 主菜单失败: {}", error),
        }
    }

    if let Err(error) = tray::build_tray(&handle) {
        log::warn!("创建系统托盘失败: {}", error);
    }

    configure_deep_link(&handle);
    file_assoc::handle_startup_args(&handle);

    start_sidecar(handle.clone());
    start_update_check(handle);

    Ok(())
}

/// 若启用了 `remember_size`，在启动阶段恢复上次记住的逻辑窗口尺寸。
fn restore_window_size(handle: &tauri::AppHandle) {
    let Some(window) = handle.get_webview_window("main") else {
        return;
    };
    let state: tauri::State<AppState> = handle.state();
    let window_cfg = match state.settings.lock() {
        Ok(s) => s.window.clone(),
        Err(_) => return,
    };
    if !window_cfg.remember_size {
        return;
    }
    let width = f64::from(window_cfg.width.clamp(1024, 3840));
    let height = f64::from(window_cfg.height.clamp(600, 2160));
    if let Err(err) = window.set_size(LogicalSize::new(width, height)) {
        log::warn!("恢复窗口尺寸失败: {}", err);
    } else {
        let _ = window.center();
    }
}

/// 有序、幂等地释放所有 Desktop 运行时资源。
///
/// 顺序必须严格保证：
/// 1. 先同步释放全部 Player Core 会话（触发 `detach_renderer()` 同步 ACK）；
/// 2. 再销毁底层 Render Surface（关闭渲染线程与原生窗口）；
/// 3. 最后终止内嵌 Go Media Core sidecar，防止留下孤儿进程。
pub fn shutdown_runtime(app: &tauri::AppHandle) {
    let Some(state) = app.try_state::<AppState>() else {
        return;
    };
    if !state.mark_shutting_down() {
        return;
    }

    log::info!("开始有序释放 Desktop 运行时资源...");

    if let Ok(mut mgr) = state.player.lock() {
        mgr.stop_all();
    }

    if let Err(err) = player::surface::destroy(app) {
        log::warn!("销毁 Player Surface 失败: {}", err);
    }

    if let Ok(mut sidecar) = state.sidecar.lock() {
        sidecar.stop();
    }

    log::info!("Desktop 运行时资源释放完成");
}

fn configure_deep_link(handle: &tauri::AppHandle) {
    use tauri_plugin_deep_link::DeepLinkExt;

    let event_handle = handle.clone();
    handle.deep_link().on_open_url(move |event| {
        file_assoc::handle_deep_link(&event_handle, event.urls());
    });

    #[cfg(any(target_os = "windows", target_os = "linux"))]
    if let Err(error) = handle.deep_link().register("nowen-video") {
        log::warn!("注册 nowen-video Deep Link 失败: {}", error);
    }
}

fn start_sidecar(handle: tauri::AppHandle) {
    tauri::async_runtime::spawn(async move {
        let state: tauri::State<AppState> = handle.state();
        let current_settings = match state.settings.lock() {
            Ok(settings) => settings.clone(),
            Err(error) => {
                log::error!("读取桌面端设置失败: {}", error);
                return;
            }
        };

        if current_settings.server.mode != settings::ServerMode::Embedded {
            log::info!(
                "Desktop 使用远程服务器，跳过启动本地 Go Media Core: {}",
                current_settings.server.remote_url
            );
            return;
        }

        log::info!("启动 Desktop 内嵌 Go Media Core...");
        match state.sidecar.lock() {
            Ok(mut sidecar) => {
                if let Err(error) = sidecar.start(&handle) {
                    log::error!("Go Media Core 启动失败: {}", error);
                }
            }
            Err(error) => log::error!("获取 SidecarManager 失败: {}", error),
        };
    });
}

fn start_update_check(handle: tauri::AppHandle) {
    tauri::async_runtime::spawn(async move {
        tokio::time::sleep(std::time::Duration::from_secs(3)).await;
        match updater::check(&handle).await {
            Ok(info) if info.available => {
                log::info!("检测到 Desktop 新版本: {}", info.version);
                let _ = handle.emit("update-available", info);
            }
            Ok(_) => log::debug!("Desktop 当前已是最新版本"),
            Err(error) => log::debug!("检查 Desktop 更新失败: {}", error),
        }
    });
}

/// 在 Windows 生产环境中确保打包的 libmpv 动态库可被加载。
pub fn ensure_libmpv_runtime() {
    #[cfg(all(target_os = "windows", feature = "embed-mpv"))]
    ensure_windows_libmpv_runtime();
}

#[cfg(all(target_os = "windows", feature = "embed-mpv"))]
fn ensure_windows_libmpv_runtime() {
    use std::path::PathBuf;

    let mut candidates: Vec<PathBuf> = Vec::new();

    if let Some(manifest) = option_env!("CARGO_MANIFEST_DIR") {
        candidates.push(PathBuf::from(manifest).join("resources").join("mpv"));
    }

    if let Ok(exe) = std::env::current_exe() {
        if let Some(dir) = exe.parent() {
            candidates.push(dir.join("resources").join("mpv"));
            candidates.push(dir.to_path_buf());
        }
    }

    for dir in candidates {
        let dll = dir.join("libmpv-2.dll");
        if dll.exists() {
            log::info!("libmpv runtime: {}", dll.display());
            add_to_windows_dll_search_path(&dir);
            return;
        }
    }

    log::warn!("未找到 libmpv-2.dll，Desktop Player Core 将不可用");
}

#[cfg(all(target_os = "windows", feature = "embed-mpv"))]
fn add_to_windows_dll_search_path(dir: &std::path::Path) {
    use std::os::windows::ffi::OsStrExt;

    let wide: Vec<u16> = dir
        .as_os_str()
        .encode_wide()
        .chain(std::iter::once(0))
        .collect();

    unsafe {
        #[link(name = "kernel32")]
        extern "system" {
            fn SetDllDirectoryW(path: *const u16) -> i32;
        }

        if SetDllDirectoryW(wide.as_ptr()) == 0 {
            log::warn!("SetDllDirectoryW 配置 libmpv 搜索路径失败");
        }
    }

    let path = std::env::var_os("PATH").unwrap_or_default();
    let mut new_path = std::ffi::OsString::from(dir.as_os_str());
    new_path.push(";");
    new_path.push(path);
    std::env::set_var("PATH", new_path);
}
