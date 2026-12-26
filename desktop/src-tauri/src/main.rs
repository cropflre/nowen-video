// Prevents additional console window on Windows in release, DO NOT REMOVE!!
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod app;
mod commands;
mod file_assoc;
mod highlight_compute;
mod player;
mod player_commands;
mod resources;
mod runtime;
mod settings;
mod sidecar;
mod system_player;
mod tray;
mod updater;
mod vibrancy;

pub use runtime::AppState;

use tauri::{Manager, RunEvent};
use tauri_plugin_global_shortcut::{Code, Modifiers, Shortcut, ShortcutState};

fn persist_window_size_if_needed(window: &tauri::Window) {
    if window.label() != "main" {
        return;
    }
    let app = window.app_handle();
    let Some(state) = app.try_state::<AppState>() else {
        return;
    };
    if state.pip.lock().map(|p| p.active).unwrap_or(false) {
        return;
    }
    if window.is_fullscreen().unwrap_or(false)
        || window.is_maximized().unwrap_or(false)
        || window.is_minimized().unwrap_or(false)
    {
        return;
    }
    let Ok(size) = window.inner_size() else {
        return;
    };
    let scale = window.scale_factor().unwrap_or(1.0).max(1.0);
    let logical_w = (f64::from(size.width) / scale).round() as u32;
    let logical_h = (f64::from(size.height) / scale).round() as u32;
    if logical_w < 1024 || logical_h < 600 {
        return;
    }
    if let Ok(mut cfg) = state.settings.lock() {
        if !cfg.window.remember_size {
            return;
        }
        if cfg.window.width == logical_w && cfg.window.height == logical_h {
            return;
        }
        cfg.window.width = logical_w;
        cfg.window.height = logical_h;
        let _ = cfg.save();
    };
}

fn main() {
    env_logger::Builder::from_env(env_logger::Env::default().default_filter_or("info")).init();

    log::info!("========================================");
    log::info!(
        " Nowen Video Desktop 2.0 runtime {}",
        env!("CARGO_PKG_VERSION")
    );
    log::info!("========================================");

    app::ensure_libmpv_runtime();

    let settings = settings::Settings::load().unwrap_or_else(|error| {
        log::warn!("加载应用设置失败，使用默认值: {}", error);
        settings::Settings::default()
    });

    let state = AppState::new(settings);

    let tauri_app = tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, argv, cwd| {
            file_assoc::handle_single_instance(app, argv, cwd);
        }))
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_updater::Builder::new().build())
        .plugin(tauri_plugin_deep_link::init())
        .plugin(
            tauri_plugin_global_shortcut::Builder::new()
                .with_shortcuts([Shortcut::new(
                    Some(Modifiers::CONTROL | Modifiers::SHIFT),
                    Code::KeyN,
                )])
                .expect("注册 Desktop 全局快捷键失败")
                .with_handler(|app, shortcut, event| {
                    if event.state != ShortcutState::Pressed {
                        return;
                    }
                    log::info!("全局快捷键触发: {:?}", shortcut);
                    if let Some(window) = app.get_webview_window("main") {
                        let _ = window.show();
                        let _ = window.unminimize();
                        let _ = window.set_focus();
                        let _ = player::surface::resync(app);
                    }
                })
                .build(),
        )
        .manage(state)
        .on_menu_event(|app, event| {
            tray::handle_menu_event(app, event.id().as_ref());
        })
        .setup(app::setup)
        .on_window_event(|window, event| {
            let app = window.app_handle();

            if window.label() == "main" {
                match event {
                    tauri::WindowEvent::Moved(_)
                    | tauri::WindowEvent::Resized(_)
                    | tauri::WindowEvent::ScaleFactorChanged { .. }
                    | tauri::WindowEvent::Focused(true) => {
                        if let Err(error) = player::surface::resync(app) {
                            log::debug!("同步 Player Surface 位置失败: {}", error);
                        }
                        if matches!(event, tauri::WindowEvent::Resized(_)) {
                            persist_window_size_if_needed(window);
                        }
                    }
                    _ => {}
                }
            }

            if let tauri::WindowEvent::CloseRequested { api, .. } = event {
                if window.label() == "main" {
                    let state: tauri::State<AppState> = app.state();
                    let minimize_to_tray = state
                        .settings
                        .lock()
                        .map(|settings| settings.window.minimize_to_tray)
                        .unwrap_or(false);

                    if minimize_to_tray {
                        log::info!("主窗口关闭请求转为隐藏到托盘");
                        let _ = window.hide();
                        let _ = player::surface::sync_bounds(app, 0, 0, 1, 1, false);
                        api.prevent_close();
                        return;
                    }

                    log::info!("窗口 main 关闭，有序释放 Desktop 运行时资源");
                    app::shutdown_runtime(app);
                }
            }
        })
        .invoke_handler(tauri::generate_handler![
            commands::sidecar_status,
            commands::sidecar_restart,
            commands::sidecar_stop,
            commands::player_available,
            commands::player_start,
            commands::player_stop,
            commands::player_stop_all,
            commands::player_sync_surface,
            commands::player_command,
            commands::player_set_property,
            commands::player_destroy,
            commands::player_video_info,
            commands::player_apply_enhancements,
            commands::player_audio_devices,
            player_commands::player_media_info,
            commands::take_pending_launch_events,
            // Media Compute Node V2：只复用 libmpv 的无窗口稀疏抽帧能力，不恢复旧播放器架构。
            highlight_compute::highlight_capture_frame,
            commands::check_update,
            commands::install_update,
            commands::get_settings,
            commands::save_settings,
            commands::open_url,
            system_player::open_system_player,
            commands::platform_info,
            commands::pick_file,
            commands::pick_folder,
            commands::window_minimize,
            commands::window_toggle_fullscreen,
            commands::window_is_fullscreen,
            commands::window_set_fullscreen,
            commands::window_hide_to_tray,
            commands::window_toggle_maximize,
            commands::window_is_maximized,
            commands::window_close,
            commands::window_set_effect,
            commands::window_pip_enter,
            commands::window_pip_exit,
            commands::window_pip_is_active,
            commands::window_set_always_on_top,
        ])
        .build(tauri::generate_context!())
        .expect("Tauri 应用构建失败");

    tauri_app.run(|app_handle, event| match event {
        #[cfg(target_os = "macos")]
        RunEvent::Opened { urls } => {
            file_assoc::handle_opened_urls(app_handle, urls);
        }
        RunEvent::Exit => {
            app::shutdown_runtime(app_handle);
        }
        _ => {}
    });
}
