//! 系统托盘 + 原生菜单。
//!
//! 关键约束：
//! - 退出动作（菜单退出、托盘退出）必须先调用 `app::shutdown_runtime` 释放 Player 与 Go Sidecar，
//!   避免直接 `app.exit(0)` 绕过窗口关闭事件留下后台孤儿进程；
//! - macOS 菜单必须包含标准编辑菜单（复制/粘贴/全选/撤销），保证 WebView 输入框快捷键正常；
//! - 播放/暂停不绑定裸 Space 键到全局菜单栏，避免拦截页面搜索框与表单输入空格。

use anyhow::Result;
use tauri::{
    menu::{Menu, MenuItem, PredefinedMenuItem, Submenu},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    AppHandle, Emitter, Manager,
};

const REPO_URL: &str = "https://github.com/cropflre/nowen-video";
const ISSUES_URL: &str = "https://github.com/cropflre/nowen-video/issues";

/// 构建应用主菜单（顶部菜单栏，macOS 使用）。
#[allow(dead_code)]
pub fn build_app_menu(app: &AppHandle) -> Result<Menu<tauri::Wry>> {
    // 应用菜单（macOS 首个子菜单默认作为应用菜单显示）
    let settings = MenuItem::with_id(app, "menu_settings", "设置...", true, Some("CmdOrCtrl+,"))?;
    let about = MenuItem::with_id(app, "menu_about", "关于 Nowen Video", true, None::<&str>)?;
    let check_update =
        MenuItem::with_id(app, "menu_check_update", "检查更新...", true, None::<&str>)?;
    let exit = MenuItem::with_id(app, "menu_exit", "退出 Nowen Video", true, Some("CmdOrCtrl+Q"))?;

    let app_menu = Submenu::with_id_and_items(
        app,
        "menu_app",
        "Nowen Video",
        true,
        &[
            &about,
            &PredefinedMenuItem::separator(app)?,
            &settings,
            &check_update,
            &PredefinedMenuItem::separator(app)?,
            &PredefinedMenuItem::hide(app, Some("隐藏 Nowen Video"))?,
            &PredefinedMenuItem::hide_others(app, Some("隐藏其他"))?,
            &PredefinedMenuItem::show_all(app, Some("全部显示"))?,
            &PredefinedMenuItem::separator(app)?,
            &exit,
        ],
    )?;

    // 文件菜单
    let open_file = MenuItem::with_id(app, "menu_open_file", "打开本地视频...", true, Some("CmdOrCtrl+O"))?;
    let open_folder = MenuItem::with_id(
        app,
        "menu_open_folder",
        "添加媒体文件夹...",
        true,
        Some("CmdOrCtrl+Shift+O"),
    )?;
    let file_menu = Submenu::with_id_and_items(
        app,
        "menu_file",
        "文件",
        true,
        &[
            &open_file,
            &open_folder,
            &PredefinedMenuItem::separator(app)?,
            &PredefinedMenuItem::close_window(app, Some("关闭窗口"))?,
        ],
    )?;

    // 标准编辑菜单：保证 macOS WKWebView 输入框的 Cmd+C/V/X/A/Z 正常工作。
    let edit_menu = Submenu::with_id_and_items(
        app,
        "menu_edit",
        "编辑",
        true,
        &[
            &PredefinedMenuItem::undo(app, Some("撤销"))?,
            &PredefinedMenuItem::redo(app, Some("重做"))?,
            &PredefinedMenuItem::separator(app)?,
            &PredefinedMenuItem::cut(app, Some("剪切"))?,
            &PredefinedMenuItem::copy(app, Some("拷贝"))?,
            &PredefinedMenuItem::paste(app, Some("粘贴"))?,
            &PredefinedMenuItem::select_all(app, Some("全选"))?,
        ],
    )?;

    // 播放菜单：不占用裸 Space，避免截获表单/搜索框输入。
    let play_pause = MenuItem::with_id(
        app,
        "menu_play_pause",
        "播放/暂停",
        true,
        Some("CmdOrCtrl+Shift+P"),
    )?;
    let fullscreen = MenuItem::with_id(
        app,
        "menu_fullscreen",
        "切换全屏",
        true,
        Some(if cfg!(target_os = "macos") {
            "Ctrl+Cmd+F"
        } else {
            "F11"
        }),
    )?;
    let play_menu = Submenu::with_id_and_items(
        app,
        "menu_play",
        "播放",
        true,
        &[&play_pause, &fullscreen],
    )?;

    // 工具菜单
    let restart_backend =
        MenuItem::with_id(app, "menu_restart_backend", "重启本地媒体服务", true, None::<&str>)?;
    let switch_server =
        MenuItem::with_id(app, "menu_switch_server", "切换服务器...", true, None::<&str>)?;
    let tools_menu = Submenu::with_id_and_items(
        app,
        "menu_tools",
        "工具",
        true,
        &[&restart_backend, &switch_server],
    )?;

    // 帮助菜单
    let website = MenuItem::with_id(app, "menu_website", "访问项目主页", true, None::<&str>)?;
    let issues = MenuItem::with_id(app, "menu_issues", "反馈问题", true, None::<&str>)?;
    let help_menu = Submenu::with_id_and_items(
        app,
        "menu_help",
        "帮助",
        true,
        &[&website, &issues],
    )?;

    let menu = Menu::with_items(
        app,
        &[
            &app_menu,
            &file_menu,
            &edit_menu,
            &play_menu,
            &tools_menu,
            &help_menu,
        ],
    )?;
    Ok(menu)
}

/// 处理菜单点击
pub fn handle_menu_event(app: &AppHandle, event_id: &str) {
    log::info!("菜单点击: {}", event_id);

    match event_id {
        "menu_exit" => {
            crate::app::shutdown_runtime(app);
            app.exit(0);
            return;
        }
        "menu_website" => {
            let _ = crate::commands::open_url_internal(REPO_URL);
            return;
        }
        "menu_issues" => {
            let _ = crate::commands::open_url_internal(ISSUES_URL);
            return;
        }
        "menu_check_update" => {
            let handle = app.clone();
            tauri::async_runtime::spawn(async move {
                match crate::updater::check(&handle).await {
                    Ok(info) => {
                        let _ = handle.emit("update-available", info);
                    }
                    Err(e) => log::error!("检查更新失败: {}", e),
                }
            });
        }
        _ => {}
    }

    if let Some(win) = app.get_webview_window("main") {
        let _ = win.emit("menu-action", event_id.to_string());
        let _ = win.show();
        let _ = win.unminimize();
        let _ = win.set_focus();
    }
}

/// 创建唯一系统托盘（已移除 tauri.conf.json 中重复的 trayIcon 声明）。
pub fn build_tray(app: &AppHandle) -> Result<()> {
    let show = MenuItem::with_id(app, "tray_show", "显示主窗口", true, None::<&str>)?;
    let hide = MenuItem::with_id(app, "tray_hide", "隐藏到托盘", true, None::<&str>)?;
    let quit = MenuItem::with_id(app, "tray_quit", "退出 Nowen Video", true, None::<&str>)?;

    let menu = Menu::with_items(
        app,
        &[&show, &hide, &PredefinedMenuItem::separator(app)?, &quit],
    )?;

    let mut builder = TrayIconBuilder::with_id("main-tray")
        .tooltip("Nowen Video")
        .menu(&menu)
        .on_menu_event(|app, event| match event.id.as_ref() {
            "tray_show" => {
                if let Some(win) = app.get_webview_window("main") {
                    let _ = win.show();
                    let _ = win.unminimize();
                    let _ = win.set_focus();
                    let _ = crate::player::surface::resync(app);
                }
            }
            "tray_hide" => {
                if let Some(win) = app.get_webview_window("main") {
                    let _ = win.hide();
                    let _ = crate::player::surface::sync_bounds(app, 0, 0, 1, 1, false);
                }
            }
            "tray_quit" => {
                crate::app::shutdown_runtime(app);
                app.exit(0);
            }
            _ => {}
        })
        .on_tray_icon_event(|tray, event| {
            if let TrayIconEvent::Click {
                button: MouseButton::Left,
                button_state: MouseButtonState::Up,
                ..
            } = event
            {
                let app = tray.app_handle();
                if let Some(win) = app.get_webview_window("main") {
                    let _ = win.show();
                    let _ = win.unminimize();
                    let _ = win.set_focus();
                    let _ = crate::player::surface::resync(app);
                }
            }
        });

    if let Some(icon) = app.default_window_icon() {
        builder = builder.icon(icon.clone());
    }

    builder.build(app)?;
    Ok(())
}
