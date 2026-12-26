//! Hand one temporary stream to an external OS player.
//! Never accept a file path, arbitrary playlist contents, credentials or a command line from the WebView.

use crate::AppState;
use tauri::State;
use url::Url;

fn stream_url(raw: &str) -> Option<Url> {
    let url = Url::parse(raw).ok()?;
    let path = url.path().strip_suffix("/player-helper/video")?;
    let (_, id) = path.rsplit_once("/api/stream/")?;
    let ticket = url.query()?.strip_prefix("ticket=")?;
    if !matches!(url.scheme(), "http" | "https")
        || url.host().is_none()
        || !url.username().is_empty()
        || url.password().is_some()
        || url.fragment().is_some()
        || id.is_empty()
        || id.contains('/')
        || ticket.len() != 26
        || !ticket.bytes().all(|b| b.is_ascii_alphanumeric())
        || raw.chars().any(char::is_control)
    {
        return None;
    }
    Some(url)
}

#[tauri::command]
pub async fn open_system_player(state: State<'_, AppState>, url: String) -> Result<bool, String> {
    let Some(stream) = stream_url(&url) else {
        return Ok(false);
    };
    let preferred = state
        .settings
        .lock()
        .map(|s| s.player.external_player.clone())
        .unwrap_or_else(|_| "auto".to_string());
    Ok(launch(stream, &preferred).await.unwrap_or(false))
}

#[cfg(target_os = "macos")]
fn resolve_macos_bundle(preferred: &str) -> &'static str {
    let has_app = |app_name: &str| {
        let sys = std::path::Path::new("/Applications").join(app_name);
        if sys.exists() {
            return true;
        }
        dirs::home_dir()
            .map(|h| h.join("Applications").join(app_name).exists())
            .unwrap_or(false)
    };

    match preferred.trim().to_ascii_lowercase().as_str() {
        "iina" => "com.colliderli.iina",
        "vlc" => "org.videolan.vlc",
        "mpv" => "io.mpv",
        "quicktime" => "com.apple.QuickTimePlayerX",
        _ => {
            // 自动优先选择支持 MKV/多音轨/字幕的主流 macOS 播放器，均未安装时回退 QuickTime。
            if has_app("IINA.app") {
                "com.colliderli.iina"
            } else if has_app("VLC.app") {
                "org.videolan.vlc"
            } else if has_app("mpv.app") {
                "io.mpv"
            } else {
                "com.apple.QuickTimePlayerX"
            }
        }
    }
}

#[cfg(target_os = "macos")]
async fn launch(stream: Url, preferred: &str) -> std::io::Result<bool> {
    let bundle = resolve_macos_bundle(preferred);
    let ok = tokio::process::Command::new("/usr/bin/open")
        .args(["-b", bundle, stream.as_str()])
        .status()
        .await?
        .success();
    if ok || bundle == "com.apple.QuickTimePlayerX" {
        return Ok(ok);
    }
    // 用户指定播放器不可用时回退 QuickTime
    Ok(tokio::process::Command::new("/usr/bin/open")
        .args(["-b", "com.apple.QuickTimePlayerX", stream.as_str()])
        .status()
        .await?
        .success())
}

#[cfg(not(target_os = "macos"))]
async fn launch(stream: Url, _preferred: &str) -> std::io::Result<bool> {
    use std::io::Write;
    let mut file = tempfile::Builder::new()
        .prefix("nowen-")
        .suffix(".m3u8")
        .tempfile()?;
    writeln!(file, "#EXTM3U\n{stream}")?;
    let path = file.into_temp_path();

    #[cfg(target_os = "windows")]
    let opened = {
        use std::os::windows::ffi::OsStrExt;
        use windows::core::{w, PCWSTR};
        use windows::Win32::UI::{Shell::ShellExecuteW, WindowsAndMessaging::SW_SHOWNORMAL};
        let name: Vec<_> = path.as_os_str().encode_wide().chain(Some(0)).collect();
        let result = unsafe {
            ShellExecuteW(
                None,
                w!("open"),
                PCWSTR(name.as_ptr()),
                PCWSTR::null(),
                PCWSTR::null(),
                SW_SHOWNORMAL,
            )
        };
        result.0 as isize > 32
    };
    #[cfg(not(target_os = "windows"))]
    let opened = tokio::process::Command::new("xdg-open")
        .arg(&path)
        .status()
        .await?
        .success();
    if opened {
        tokio::spawn(async move {
            tokio::time::sleep(std::time::Duration::from_secs(180)).await;
            drop(path);
        });
    }
    Ok(opened)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_accept_single_ticket_streams() {
        let path = "/api/stream/movie-1/player-helper/video?ticket=ABCDEFGHIJKLMNOPQRSTUVWXYZ";
        let good = format!("https://example.org{path}");
        assert!(stream_url(&good).is_some());
        assert!(stream_url(&format!("http://127.0.0.1:28555{path}")).is_some());
        for bad in [
            format!("file://{path}"),
            format!("https://user:pass@example.org{path}"),
            format!("{good}\nfile:///tmp/example"),
            format!("{good}&token=secret"),
            good.replace("movie-1", "a/b"),
            good.replace("video?", "report?"),
        ] {
            assert!(stream_url(&bad).is_none());
        }
    }
}
