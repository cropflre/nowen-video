//! 文件关联 + Deep Link 处理。
//!
//! - 命令行参数（Windows 注册表 / Linux .desktop / 终端传参，支持基于 cwd 解析相对路径）
//! - macOS 原生 `RunEvent::Opened`（双击关联视频文件或 `nowen-video://` URL）
//! - 冷启动队列：前端就绪前收到的文件/Deep Link 先写入 `AppState.pending_launch`，
//!   由前端挂载后主动调用 `take_pending_launch_events` 拉取，彻底告别 2 秒盲等丢事件。

use crate::AppState;
use std::path::PathBuf;
use tauri::{AppHandle, Emitter, Manager};

/// 支持打开的媒体扩展名
pub const SUPPORTED_EXTS: &[&str] = &[
    "mp4", "mkv", "avi", "mov", "wmv", "flv", "webm", "ts", "m2ts", "mts",
    "rm", "rmvb", "asf", "m4v", "3gp", "f4v", "vob", "iso",
];

fn is_supported_media_file(path: &PathBuf) -> bool {
    if !path.exists() || !path.is_file() {
        return false;
    }
    let ext = path
        .extension()
        .and_then(|s| s.to_str())
        .map(|s| s.to_lowercase())
        .unwrap_or_default();
    SUPPORTED_EXTS.contains(&ext.as_str())
}

/// 从命令行参数提取媒体文件路径（支持结合第二实例传入的 cwd 解析相对路径）。
pub fn extract_media_paths(args: &[String], cwd: Option<&str>) -> Vec<PathBuf> {
    let base_dir = cwd
        .filter(|s| !s.trim().is_empty())
        .map(PathBuf::from);

    args.iter()
        .skip(1)
        .filter_map(|arg| {
            if arg.starts_with('-') {
                return None;
            }
            let raw = PathBuf::from(arg);
            let resolved = if raw.is_relative() {
                if let Some(dir) = &base_dir {
                    dir.join(&raw)
                } else {
                    raw
                }
            } else {
                raw
            };
            if is_supported_media_file(&resolved) {
                Some(resolved.canonicalize().unwrap_or(resolved))
            } else {
                None
            }
        })
        .collect()
}

fn queue_or_emit_files(app: &AppHandle, paths: Vec<String>, defer_only: bool) {
    if paths.is_empty() {
        return;
    }

    if defer_only {
        if let Some(state) = app.try_state::<AppState>() {
            if let Ok(mut pending) = state.pending_launch.lock() {
                pending.open_files.extend(paths.clone());
            }
        }
        return;
    }

    if let Some(win) = app.get_webview_window("main") {
        let _ = win.show();
        let _ = win.unminimize();
        let _ = win.set_focus();
        let _ = win.emit("open-files", paths);
    } else if let Some(state) = app.try_state::<AppState>() {
        if let Ok(mut pending) = state.pending_launch.lock() {
            pending.open_files.extend(paths);
        }
    }
}

fn queue_or_emit_deep_link(app: &AppHandle, url: String, defer_only: bool) {
    if defer_only {
        if let Some(state) = app.try_state::<AppState>() {
            if let Ok(mut pending) = state.pending_launch.lock() {
                pending.deep_links.push(url);
            }
        }
        return;
    }

    if let Some(win) = app.get_webview_window("main") {
        let _ = win.show();
        let _ = win.unminimize();
        let _ = win.set_focus();
        let _ = win.emit("deep-link", url);
    } else if let Some(state) = app.try_state::<AppState>() {
        if let Ok(mut pending) = state.pending_launch.lock() {
            pending.deep_links.push(url);
        }
    }
}

/// 处理启动时命令行参数 —— 写入冷启动待消费队列，等待前端挂载后立刻拉取。
pub fn handle_startup_args(app: &AppHandle) {
    let args: Vec<String> = std::env::args().collect();
    let cwd = std::env::current_dir()
        .ok()
        .map(|p| p.to_string_lossy().to_string());
    let paths: Vec<String> = extract_media_paths(&args, cwd.as_deref())
        .into_iter()
        .map(|p| p.to_string_lossy().to_string())
        .collect();

    if !paths.is_empty() {
        log::info!("启动携带 {} 个媒体文件，已加入待播放队列", paths.len());
        queue_or_emit_files(app, paths, true);
    }

    // 同步检查启动参数中的 nowen-video:// deep link
    for arg in args.iter().skip(1) {
        if arg.starts_with("nowen-video://") {
            log::info!("启动携带 Deep Link: {}", arg);
            queue_or_emit_deep_link(app, arg.clone(), true);
        }
    }
}

/// 处理单实例 —— 第二次启动时激活主窗口并把路径（基于第二实例 cwd 解析）或 Deep Link 转发给前端。
pub fn handle_single_instance(app: &AppHandle, argv: Vec<String>, cwd: String) {
    log::info!("收到第二实例调用: {:?} (cwd={})", argv, cwd);

    if let Some(win) = app.get_webview_window("main") {
        let _ = win.show();
        let _ = win.unminimize();
        let _ = win.set_focus();
    }

    let paths: Vec<String> = extract_media_paths(&argv, Some(&cwd))
        .into_iter()
        .map(|p| p.to_string_lossy().to_string())
        .collect();
    if !paths.is_empty() {
        queue_or_emit_files(app, paths, false);
    }

    for arg in argv.iter().skip(1) {
        if arg.starts_with("nowen-video://") {
            queue_or_emit_deep_link(app, arg.clone(), false);
        }
    }
}

/// 处理 Deep Link —— nowen-video://play?media_id=...
pub fn handle_deep_link(app: &AppHandle, urls: Vec<url::Url>) {
    for url in urls {
        log::info!("收到 deep link: {}", url);
        queue_or_emit_deep_link(app, url.to_string(), false);
    }
}

/// 处理 macOS `RunEvent::Opened`（双击关联视频文件或点击 `nowen-video://` 协议）。
#[cfg(target_os = "macos")]
pub fn handle_opened_urls(app: &AppHandle, urls: Vec<url::Url>) {
    let mut media_paths = Vec::new();
    let mut deep_links = Vec::new();

    for url in urls {
        match url.scheme() {
            "file" => {
                if let Ok(path) = url.to_file_path() {
                    if is_supported_media_file(&path) {
                        let resolved = path.canonicalize().unwrap_or(path);
                        media_paths.push(resolved.to_string_lossy().to_string());
                    }
                }
            }
            "nowen-video" => {
                deep_links.push(url);
            }
            _ => {}
        }
    }

    if !media_paths.is_empty() {
        log::info!("macOS 打开 {} 个关联媒体文件", media_paths.len());
        // 同时写入队列并向主窗口广播（前端会去重），兼容冷启动与已运行两种场景。
        if let Some(state) = app.try_state::<AppState>() {
            if let Ok(mut pending) = state.pending_launch.lock() {
                pending.open_files.extend(media_paths.clone());
            }
        }
        queue_or_emit_files(app, media_paths, false);
    }

    if !deep_links.is_empty() {
        handle_deep_link(app, deep_links);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn resolves_relative_media_paths_against_cwd() {
        let dir = tempfile::tempdir().expect("tempdir");
        let file = dir.path().join("sample.mkv");
        std::fs::write(&file, b"demo").expect("write");

        let argv = vec!["nowen-video-desktop".to_string(), "sample.mkv".to_string()];
        let extracted = extract_media_paths(&argv, dir.path().to_str());
        assert_eq!(extracted.len(), 1);
        assert!(extracted[0].ends_with("sample.mkv"));
    }
}
