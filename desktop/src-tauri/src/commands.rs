//! Desktop 2.0 Tauri IPC。
//!
//! 对前端只暴露产品能力命名，不再暴露外部 mpv、播放内核决策、wid/hwnd 等实现细节。

use crate::player::{
    self,
    surface::SurfaceMode,
    AudioDeviceInfo, EnhancementPatch, PlayOptions, PlayerVideoInfo,
};
use crate::runtime::PendingLaunchEvents;
use crate::settings::{ServerMode, Settings};
use crate::sidecar::SidecarStatus;
use crate::updater::{self, UpdateInfo};
use crate::AppState;
use serde::Serialize;
use tauri::{AppHandle, LogicalSize, Manager, PhysicalPosition, State};
use url::Url;

#[tauri::command]
pub fn sidecar_status(state: State<AppState>) -> Result<SidecarStatus, String> {
    let mut manager = state.sidecar.lock().map_err(|error| error.to_string())?;
    Ok(manager.status())
}

#[tauri::command]
pub async fn sidecar_restart(app: AppHandle, state: State<'_, AppState>) -> Result<(), String> {
    let latest_settings = state
        .settings
        .lock()
        .map(|s| s.clone())
        .map_err(|error| error.to_string())?;
    {
        let mut manager = state.sidecar.lock().map_err(|error| error.to_string())?;
        manager.update_settings(latest_settings);
        manager.stop();
    }
    tokio::time::sleep(std::time::Duration::from_millis(350)).await;
    let mut manager = state.sidecar.lock().map_err(|error| error.to_string())?;
    manager.start(&app).map_err(|error| error.to_string())
}

#[tauri::command]
pub fn sidecar_stop(state: State<AppState>) -> Result<(), String> {
    let mut manager = state.sidecar.lock().map_err(|error| error.to_string())?;
    manager.stop();
    Ok(())
}

// ============ Desktop Player Core ============

#[tauri::command]
pub fn player_available() -> Result<bool, String> {
    Ok(cfg!(feature = "embed-mpv"))
}

async fn ensure_surface_for_mode(
    app: &AppHandle,
    mode: SurfaceMode,
) -> Result<player::surface::PlayerSurface, String> {
    let (tx, rx) = tokio::sync::oneshot::channel();
    let app_for_surface = app.clone();
    app.run_on_main_thread(move || {
        let res = player::surface::ensure_with_mode(&app_for_surface, mode)
            .map_err(|error| error.to_string());
        let _ = tx.send(res);
    })
    .map_err(|error| error.to_string())?;
    rx.await
        .map_err(|_| "创建 Player Surface 被取消".to_string())?
}

fn resolve_candidate_modes(configured: &str) -> Vec<SurfaceMode> {
    match configured.trim().to_ascii_lowercase().as_str() {
        "opengl" | "compat" => vec![SurfaceMode::CompatOpenGL],
        "gpu-next" | "gpunext" => vec![SurfaceMode::GpuNext, SurfaceMode::CompatOpenGL],
        _ => vec![SurfaceMode::GpuNext, SurfaceMode::CompatOpenGL],
    }
}

#[tauri::command]
pub async fn player_start(
    app: AppHandle,
    session_id: String,
    url: String,
    options: Option<PlayOptions>,
) -> Result<PlayerStartResult, String> {
    let configured_backend = app
        .state::<AppState>()
        .settings
        .lock()
        .map(|s| s.player.render_backend.clone())
        .unwrap_or_else(|_| "auto".to_string());
    let modes = resolve_candidate_modes(&configured_backend);
    let opts = options.unwrap_or_default();
    let mut last_error = String::from("播放器初始化失败");

    for (index, mode) in modes.iter().copied().enumerate() {
        let surface = match ensure_surface_for_mode(&app, mode).await {
            Ok(surface) => surface,
            Err(err) => {
                log::warn!("初始化 {:?} Player Surface 失败: {}", mode, err);
                last_error = err;
                continue;
            }
        };

        let app_clone = app.clone();
        let sid = session_id.clone();
        let url_clone = url.clone();
        let opts_clone = opts.clone();
        let start_res = tokio::task::spawn_blocking(move || {
            let state = app_clone.state::<AppState>();
            let mut player = state.player.lock().map_err(|error| error.to_string())?;
            player
                .start(&app_clone, &sid, &url_clone, surface, opts_clone)
                .map_err(|error| error.to_string())
        })
        .await
        .map_err(|error| error.to_string())?;

        match start_res {
            Ok(render_backend) => {
                return Ok(PlayerStartResult {
                    session_id,
                    render_backend,
                });
            }
            Err(err) => {
                log::warn!("使用 {:?} 启动 Player Core 失败: {}", mode, err);
                last_error = err;
                if index + 1 < modes.len() {
                    log::info!("自动回退至兼容渲染后端 {:?} 重试...", modes[index + 1]);
                }
            }
        }
    }

    Err(last_error)
}

#[derive(Serialize)]
pub struct PlayerStartResult {
    pub session_id: String,
    pub render_backend: String,
}

#[tauri::command]
pub async fn player_apply_enhancements(
    app: AppHandle,
    session_id: String,
    patch: EnhancementPatch,
) -> Result<(), String> {
    // 同步持久化到 settings.json，使下次起播记住用户的画质与音效偏好
    {
        let state = app.state::<AppState>();
        let updated = {
            let mut cfg = state.settings.lock().map_err(|e| e.to_string())?;
            if let Some(level) = &patch.deband_level {
                cfg.player.deband_level = level.clone();
            }
            if let Some(level) = &patch.sharpen_level {
                cfg.player.sharpen_level = level.clone();
            }
            if let Some(night) = patch.night_mode {
                cfg.player.night_mode = night;
            }
            if let Some(dev) = &patch.audio_device {
                cfg.player.audio_device = dev.clone();
            }
            let _ = cfg.save();
            cfg.clone()
        };
        if let Ok(mut mgr) = state.player.lock() {
            mgr.update_settings(updated);
        };
    }

    tokio::task::spawn_blocking(move || {
        let state = app.state::<AppState>();
        let player = state.player.lock().map_err(|error| error.to_string())?;
        player
            .apply_enhancements(&session_id, &patch)
            .map_err(|error| error.to_string())
    })
    .await
    .map_err(|error| error.to_string())?
}

#[tauri::command]
pub async fn player_audio_devices(
    app: AppHandle,
    session_id: String,
) -> Result<Vec<AudioDeviceInfo>, String> {
    tokio::task::spawn_blocking(move || {
        let state = app.state::<AppState>();
        let player = state.player.lock().map_err(|error| error.to_string())?;
        player
            .audio_devices(&session_id)
            .map_err(|error| error.to_string())
    })
    .await
    .map_err(|error| error.to_string())?
}

#[tauri::command]
pub async fn player_stop(app: AppHandle, session_id: String) -> Result<(), String> {
    tokio::task::spawn_blocking(move || {
        let state = app.state::<AppState>();
        let mut player = state.player.lock().map_err(|error| error.to_string())?;
        player.stop(&session_id);
        Ok(())
    })
    .await
    .map_err(|error| error.to_string())?
}

#[tauri::command]
pub async fn player_stop_all(app: AppHandle) -> Result<(), String> {
    tokio::task::spawn_blocking(move || {
        let state = app.state::<AppState>();
        let mut player = state.player.lock().map_err(|error| error.to_string())?;
        player.stop_all();
        Ok(())
    })
    .await
    .map_err(|error| error.to_string())?
}

#[tauri::command]
pub async fn player_sync_surface(
    app: AppHandle,
    x: i32,
    y: i32,
    width: u32,
    height: u32,
    visible: bool,
) -> Result<(), String> {
    let (tx, rx) = tokio::sync::oneshot::channel();
    let app_for_main = app.clone();
    app.run_on_main_thread(move || {
        let res = player::surface::sync_bounds(&app_for_main, x, y, width, height, visible)
            .map_err(|error| error.to_string());
        let _ = tx.send(res);
    })
    .map_err(|error| error.to_string())?;
    rx.await.map_err(|_| "同步 Player Surface 被取消".to_string())?
}

#[tauri::command]
pub async fn player_command(
    app: AppHandle,
    session_id: String,
    command: String,
    args: Option<Vec<String>>,
) -> Result<(), String> {
    tokio::task::spawn_blocking(move || {
        let state = app.state::<AppState>();
        let player = state.player.lock().map_err(|error| error.to_string())?;
        player
            .command(&session_id, &command, &args.unwrap_or_default())
            .map_err(|error| error.to_string())
    })
    .await
    .map_err(|error| error.to_string())?
}

#[tauri::command]
pub async fn player_set_property(
    app: AppHandle,
    session_id: String,
    name: String,
    value: String,
) -> Result<(), String> {
    tokio::task::spawn_blocking(move || {
        let state = app.state::<AppState>();
        let player = state.player.lock().map_err(|error| error.to_string())?;
        player
            .set_property(&session_id, &name, &value)
            .map_err(|error| error.to_string())
    })
    .await
    .map_err(|error| error.to_string())?
}

/// 销毁 Player Surface。
///
/// 当指定 `session_id` 时，先停止该会话，并仅在没有任何其他活跃会话时才销毁 Surface，
/// 彻底避免切集/换片时旧组件卸载竞态销毁新组件的 Surface。
/// 返回 `true` 表示确实已销毁 Surface（无活跃播放），前端可安全恢复窗口毛玻璃特效。
#[tauri::command]
pub async fn player_destroy(
    app: AppHandle,
    session_id: Option<String>,
) -> Result<bool, String> {
    let app_for_stop = app.clone();
    let should_destroy = tokio::task::spawn_blocking(move || {
        let state = app_for_stop.state::<AppState>();
        let mut player = state.player.lock().map_err(|error| error.to_string())?;
        match session_id {
            Some(sid) => {
                player.stop(&sid);
                Ok::<bool, String>(!player.has_active_sessions())
            }
            None => {
                player.stop_all();
                Ok::<bool, String>(true)
            }
        }
    })
    .await
    .map_err(|error| error.to_string())??;

    if !should_destroy {
        return Ok(false);
    }

    let (tx, rx) = tokio::sync::oneshot::channel();
    let app_for_main = app.clone();
    app.run_on_main_thread(move || {
        let res = player::surface::destroy(&app_for_main).map_err(|error| error.to_string());
        let _ = tx.send(res);
    })
    .map_err(|error| error.to_string())?;
    rx.await
        .map_err(|_| "销毁 Player Surface 被取消".to_string())??;
    Ok(true)
}

/// 单次读取 Player Core 当前缓存快照。
#[tauri::command]
pub async fn player_video_info(
    app: AppHandle,
    session_id: String,
) -> Result<PlayerVideoInfo, String> {
    tokio::task::spawn_blocking(move || {
        let state = app.state::<AppState>();
        let player = state.player.lock().map_err(|error| error.to_string())?;
        player
            .video_info(&session_id)
            .map_err(|error| error.to_string())
    })
    .await
    .map_err(|error| error.to_string())?
}

// ============ 启动队列（文件关联 / Deep Link） ============

#[tauri::command]
pub fn take_pending_launch_events(state: State<AppState>) -> Result<PendingLaunchEvents, String> {
    let mut pending = state
        .pending_launch
        .lock()
        .map_err(|error| error.to_string())?;
    let snapshot = PendingLaunchEvents {
        open_files: std::mem::take(&mut pending.open_files),
        deep_links: std::mem::take(&mut pending.deep_links),
    };
    Ok(snapshot)
}

// ============ 更新 ============

#[tauri::command]
pub async fn check_update(app: AppHandle) -> Result<UpdateInfo, String> {
    updater::check(&app).await.map_err(|error| error.to_string())
}

#[tauri::command]
pub async fn install_update(app: AppHandle) -> Result<(), String> {
    updater::download_and_install(&app)
        .await
        .map_err(|error| error.to_string())
}

// ============ 设置 ============

#[tauri::command]
pub fn get_settings(state: State<AppState>) -> Result<Settings, String> {
    let settings = state.settings.lock().map_err(|error| error.to_string())?;
    Ok(settings.clone())
}

#[tauri::command]
pub fn save_settings(
    app: AppHandle,
    state: State<AppState>,
    new_settings: Settings,
) -> Result<(), String> {
    new_settings.save().map_err(|error| error.to_string())?;

    let prev_mode = {
        let mut settings = state.settings.lock().map_err(|error| error.to_string())?;
        let old = settings.server.mode.clone();
        *settings = new_settings.clone();
        old
    };

    if let Ok(mut player) = state.player.lock() {
        player.update_settings(new_settings.clone());
    }

    if let Ok(mut sidecar) = state.sidecar.lock() {
        sidecar.update_settings(new_settings.clone());
        // 服务器模式切换时自动启停本地 Sidecar，避免配了远程地址却仍空跑本地 Go 进程。
        if new_settings.server.mode == ServerMode::Remote && sidecar.is_running() {
            sidecar.stop();
        } else if new_settings.server.mode == ServerMode::Embedded
            && (prev_mode != ServerMode::Embedded || !sidecar.is_running())
        {
            if let Err(err) = sidecar.start(&app) {
                log::warn!("切回内嵌模式后启动 Go Media Core 失败: {}", err);
            }
        }
    }

    Ok(())
}

// ============ 系统 ============

/// 严格校验外链 URL：只放行无控制字符的 http:// / https:// 地址，杜绝命令注入与任意本地协议执行。
fn validate_external_http_url(raw: &str) -> Result<Url, String> {
    let trimmed = raw.trim();
    if trimmed.is_empty() || trimmed.chars().any(char::is_control) {
        return Err("无效的外部链接".to_string());
    }
    let parsed = Url::parse(trimmed).map_err(|_| "外部链接格式无效".to_string())?;
    if !matches!(parsed.scheme(), "http" | "https") || parsed.host_str().is_none() {
        return Err("仅允许打开 http:// 或 https:// 外部链接".to_string());
    }
    Ok(parsed)
}

pub fn open_url_internal(url: &str) -> Result<(), String> {
    let safe_url = validate_external_http_url(url)?;
    let target = safe_url.as_str();

    #[cfg(target_os = "windows")]
    {
        use std::os::windows::ffi::OsStrExt;
        use windows::core::{w, PCWSTR};
        use windows::Win32::UI::{Shell::ShellExecuteW, WindowsAndMessaging::SW_SHOWNORMAL};

        // 使用 ShellExecuteW 直接打开已校验的 URL，彻底取代存在注入风险的 cmd /c start。
        let wide: Vec<u16> = std::ffi::OsStr::new(target)
            .encode_wide()
            .chain(Some(0))
            .collect();
        let res = unsafe {
            ShellExecuteW(
                None,
                w!("open"),
                PCWSTR(wide.as_ptr()),
                PCWSTR::null(),
                PCWSTR::null(),
                SW_SHOWNORMAL,
            )
        };
        if res.0 as isize <= 32 {
            return Err("无法使用系统默认浏览器打开链接".to_string());
        }
    }
    #[cfg(target_os = "macos")]
    {
        std::process::Command::new("/usr/bin/open")
            .arg(target)
            .spawn()
            .map_err(|error| error.to_string())?;
    }
    #[cfg(target_os = "linux")]
    {
        std::process::Command::new("xdg-open")
            .arg(target)
            .spawn()
            .map_err(|error| error.to_string())?;
    }
    Ok(())
}

#[tauri::command]
pub fn open_url(url: String) -> Result<(), String> {
    open_url_internal(&url)
}

#[tauri::command]
pub fn platform_info() -> PlatformInfo {
    PlatformInfo {
        os: std::env::consts::OS.to_string(),
        arch: std::env::consts::ARCH.to_string(),
        family: std::env::consts::FAMILY.to_string(),
        is_desktop: true,
    }
}

#[derive(Serialize)]
pub struct PlatformInfo {
    pub os: String,
    pub arch: String,
    pub family: String,
    pub is_desktop: bool,
}

#[tauri::command]
pub async fn pick_file(app: AppHandle) -> Result<Option<String>, String> {
    use tauri_plugin_dialog::DialogExt;

    let (sender, receiver) = tokio::sync::oneshot::channel::<Option<String>>();
    app.dialog()
        .file()
        .add_filter(
            "视频文件",
            &[
                "mp4", "mkv", "avi", "mov", "wmv", "flv", "webm", "ts", "m2ts", "mts", "rm",
                "rmvb", "m4v",
            ],
        )
        .pick_file(move |path| {
            let value = path.map(|path| path.to_string());
            let _ = sender.send(value);
        });

    receiver.await.map_err(|error| error.to_string())
}

#[tauri::command]
pub async fn pick_folder(app: AppHandle) -> Result<Option<String>, String> {
    use tauri_plugin_dialog::DialogExt;

    let (sender, receiver) = tokio::sync::oneshot::channel::<Option<String>>();
    app.dialog().file().pick_folder(move |path| {
        let value = path.map(|path| path.to_string());
        let _ = sender.send(value);
    });

    receiver.await.map_err(|error| error.to_string())
}

#[tauri::command]
pub fn window_minimize(app: AppHandle) -> Result<(), String> {
    app.get_webview_window("main")
        .ok_or_else(|| "主窗口不存在".to_string())?
        .minimize()
        .map_err(|error| error.to_string())
}

#[tauri::command]
pub fn window_toggle_fullscreen(app: AppHandle) -> Result<bool, String> {
    let window = app
        .get_webview_window("main")
        .ok_or_else(|| "主窗口不存在".to_string())?;
    let next = !window.is_fullscreen().map_err(|error| error.to_string())?;
    window
        .set_fullscreen(next)
        .map_err(|error| error.to_string())?;
    Ok(next)
}

#[tauri::command]
pub fn window_is_fullscreen(app: AppHandle) -> Result<bool, String> {
    let window = app
        .get_webview_window("main")
        .ok_or_else(|| "主窗口不存在".to_string())?;
    window.is_fullscreen().map_err(|error| error.to_string())
}

#[tauri::command]
pub fn window_set_fullscreen(app: AppHandle, fullscreen: bool) -> Result<bool, String> {
    let window = app
        .get_webview_window("main")
        .ok_or_else(|| "主窗口不存在".to_string())?;
    let current = window.is_fullscreen().unwrap_or(false);
    if current != fullscreen {
        window
            .set_fullscreen(fullscreen)
            .map_err(|error| error.to_string())?;
    }
    Ok(window.is_fullscreen().unwrap_or(fullscreen))
}

#[tauri::command]
pub fn window_hide_to_tray(app: AppHandle) -> Result<(), String> {
    let _ = player::surface::sync_bounds(&app, 0, 0, 1, 1, false);
    app.get_webview_window("main")
        .ok_or_else(|| "主窗口不存在".to_string())?
        .hide()
        .map_err(|error| error.to_string())
}

#[tauri::command]
pub fn window_toggle_maximize(app: AppHandle) -> Result<bool, String> {
    let window = app
        .get_webview_window("main")
        .ok_or_else(|| "主窗口不存在".to_string())?;
    let maximized = window.is_maximized().map_err(|error| error.to_string())?;
    if maximized {
        window.unmaximize().map_err(|error| error.to_string())?;
    } else {
        window.maximize().map_err(|error| error.to_string())?;
    }
    Ok(!maximized)
}

#[tauri::command]
pub fn window_is_maximized(app: AppHandle) -> Result<bool, String> {
    app.get_webview_window("main")
        .ok_or_else(|| "主窗口不存在".to_string())?
        .is_maximized()
        .map_err(|error| error.to_string())
}

#[tauri::command]
pub fn window_close(app: AppHandle) -> Result<(), String> {
    app.get_webview_window("main")
        .ok_or_else(|| "主窗口不存在".to_string())?
        .close()
        .map_err(|error| error.to_string())
}

#[tauri::command]
pub fn window_set_effect(app: AppHandle, enabled: bool) -> Result<(), String> {
    crate::vibrancy::set_main_window_effect(&app, enabled)
}

#[tauri::command]
pub fn window_pip_enter(app: AppHandle, state: State<AppState>) -> Result<(), String> {
    let window = app
        .get_webview_window("main")
        .ok_or_else(|| "主窗口不存在".to_string())?;

    let mut pip = state.pip.lock().map_err(|error| error.to_string())?;
    if pip.active {
        return Ok(());
    }

    // 退出全屏以便缩小为画中画浮窗
    if window.is_fullscreen().unwrap_or(false) {
        let _ = window.set_fullscreen(false);
    }

    let scale = window.scale_factor().unwrap_or(1.0).max(1.0);
    let was_maximized = window.is_maximized().unwrap_or(false);
    let was_on_top = window.is_always_on_top().unwrap_or(false);
    if was_maximized {
        let _ = window.unmaximize();
    }

    let size = window
        .inner_size()
        .map_err(|error| error.to_string())?;
    let pos = window
        .outer_position()
        .unwrap_or(PhysicalPosition::new(100, 100));

    pip.prev_logical_width = (f64::from(size.width) / scale).max(1024.0);
    pip.prev_logical_height = (f64::from(size.height) / scale).max(600.0);
    pip.prev_x = pos.x;
    pip.prev_y = pos.y;
    pip.prev_maximized = was_maximized;
    pip.prev_always_on_top = was_on_top;
    pip.active = true;

    // 临时放开最小尺寸限制，确保画中画小窗可缩至 480x270 逻辑像素（适配 1x/2x 高 DPI）。
    let _ = window.set_min_size(Some(LogicalSize::new(320.0, 180.0)));
    window
        .set_always_on_top(true)
        .map_err(|error| error.to_string())?;
    window
        .set_size(LogicalSize::new(480.0, 270.0))
        .map_err(|error| error.to_string())?;
    Ok(())
}

#[tauri::command]
pub fn window_pip_exit(app: AppHandle, state: State<AppState>) -> Result<(), String> {
    let window = app
        .get_webview_window("main")
        .ok_or_else(|| "主窗口不存在".to_string())?;

    let snapshot = {
        let mut pip = state.pip.lock().map_err(|error| error.to_string())?;
        if !pip.active {
            return Ok(());
        }
        pip.active = false;
        pip.clone()
    };

    let _ = window.set_min_size(Some(LogicalSize::new(1024.0, 600.0)));
    window
        .set_always_on_top(snapshot.prev_always_on_top)
        .map_err(|error| error.to_string())?;
    window
        .set_size(LogicalSize::new(
            snapshot.prev_logical_width.max(1024.0),
            snapshot.prev_logical_height.max(600.0),
        ))
        .map_err(|error| error.to_string())?;
    let _ = window.set_position(PhysicalPosition::new(snapshot.prev_x, snapshot.prev_y));
    if snapshot.prev_maximized {
        let _ = window.maximize();
    }
    Ok(())
}

#[tauri::command]
pub fn window_pip_is_active(state: State<AppState>) -> Result<bool, String> {
    let pip = state.pip.lock().map_err(|error| error.to_string())?;
    Ok(pip.active)
}

#[tauri::command]
pub fn window_set_always_on_top(app: AppHandle, enabled: bool) -> Result<(), String> {
    app.get_webview_window("main")
        .ok_or_else(|| "主窗口不存在".to_string())?
        .set_always_on_top(enabled)
        .map_err(|error| error.to_string())
}

#[cfg(test)]
mod tests {
    use super::validate_external_http_url;

    #[test]
    fn rejects_non_http_and_injected_urls() {
        assert!(validate_external_http_url("https://github.com/cropflre/nowen-video").is_ok());
        assert!(validate_external_http_url("http://127.0.0.1:8080/play/1").is_ok());
        assert!(validate_external_http_url("file:///etc/passwd").is_err());
        assert!(validate_external_http_url("javascript:alert(1)").is_err());
        assert!(validate_external_http_url("https://example.com\ncalc.exe").is_err());
        assert!(validate_external_http_url("").is_err());
    }
}
