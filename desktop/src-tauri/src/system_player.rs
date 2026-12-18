//! Hand one temporary stream to the OS. Never accept a file path, arbitrary
//! playlist contents, credentials or a command line from the WebView.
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
pub async fn open_system_player(url: String) -> bool {
    let Some(stream) = stream_url(&url) else {
        return false;
    };
    launch(stream).await.unwrap_or(false)
}

#[cfg(target_os = "macos")]
async fn launch(stream: Url) -> std::io::Result<bool> {
    Ok(tokio::process::Command::new("/usr/bin/open")
        .args(["-b", "com.apple.QuickTimePlayerX", stream.as_str()])
        .status()
        .await?
        .success())
}

#[cfg(not(target_os = "macos"))]
async fn launch(stream: Url) -> std::io::Result<bool> {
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
        // The generated path is NUL-terminated and valid for the duration of the call.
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
