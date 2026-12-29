//! Nowen Video Desktop 2.0 Player Core。
//!
//! Desktop 正式运行时只有一个原生播放内核：libmpv。
//! 支持双渲染后端自动调度：
//! - 优先 `SurfaceMode::GpuNext`（`vo=gpu-next` / libplacebo，支持 Windows D3D11 10-bit HDR +
//!   零拷贝 `d3d11va`、macOS `macvk`/Metal EDR XDR HDR + `videotoolbox`）；
//! - 保留 `SurfaceMode::CompatOpenGL`（`vo=libmpv` + OpenGL Render API）作为自动/手动兼容兜底。
//!
//! 同时支持播放中实时调节：暗部去色带（Deband）、实时清晰度增强（Sharpen + EWA Lanczos）、
//! 夜间人声增强（动态响度压缩 + 人声频段提亮）、无损音频直通/WASAPI 独占与音频设备切换。

pub mod surface;

use crate::settings::Settings;
use anyhow::{anyhow, Result};
use std::collections::HashMap;

#[derive(Debug, Clone, serde::Serialize, Default)]
pub struct AudioDeviceInfo {
    pub name: String,
    pub description: String,
}

#[derive(Debug, Clone, serde::Deserialize)]
pub struct EnhancementPatch {
    pub deband_level: Option<String>,
    pub sharpen_level: Option<String>,
    pub night_mode: Option<bool>,
    pub audio_device: Option<String>,
}

pub struct PlayerManager {
    settings: Settings,
    #[cfg(feature = "embed-mpv")]
    sessions: HashMap<String, native::NativePlayer>,
}

impl PlayerManager {
    pub fn new(settings: Settings) -> Self {
        Self {
            settings,
            #[cfg(feature = "embed-mpv")]
            sessions: HashMap::new(),
        }
    }

    pub fn update_settings(&mut self, settings: Settings) {
        self.settings = settings;
    }

    pub fn is_available(&self) -> bool {
        cfg!(feature = "embed-mpv")
    }

    pub fn has_active_sessions(&self) -> bool {
        #[cfg(feature = "embed-mpv")]
        {
            !self.sessions.is_empty()
        }
        #[cfg(not(feature = "embed-mpv"))]
        {
            false
        }
    }

    pub fn stop(&mut self, session_id: &str) {
        #[cfg(feature = "embed-mpv")]
        if self.sessions.remove(session_id).is_some() {
            log::info!("已释放 Player Core 会话: {}", session_id);
        }
    }

    pub fn stop_all(&mut self) {
        #[cfg(feature = "embed-mpv")]
        {
            if !self.sessions.is_empty() {
                log::info!("释放全部 Player Core 会话: {}", self.sessions.len());
            }
            self.sessions.clear();
        }
    }

    #[cfg(feature = "embed-mpv")]
    pub fn start(
        &mut self,
        app: &tauri::AppHandle,
        session_id: &str,
        url: &str,
        surface: surface::PlayerSurface,
        options: PlayOptions,
    ) -> Result<String> {
        self.stop_all();

        let player = native::NativePlayer::new(
            app.clone(),
            session_id,
            surface,
            &options,
            &self.settings,
        )?;
        let backend_label = player.backend_label().to_string();
        player.load(url)?;
        self.sessions.insert(session_id.to_string(), player);
        Ok(backend_label)
    }

    #[cfg(not(feature = "embed-mpv"))]
    pub fn start(
        &mut self,
        _app: &tauri::AppHandle,
        _session_id: &str,
        _url: &str,
        _surface: surface::PlayerSurface,
        _options: PlayOptions,
    ) -> Result<String> {
        Err(anyhow!("当前构建未启用 Desktop Player Core"))
    }

    #[cfg(feature = "embed-mpv")]
    pub fn command(&self, session_id: &str, command: &str, args: &[String]) -> Result<()> {
        self.session(session_id)?.command(command, args)
    }

    #[cfg(not(feature = "embed-mpv"))]
    pub fn command(&self, _session_id: &str, _command: &str, _args: &[String]) -> Result<()> {
        Err(anyhow!("当前构建未启用 Desktop Player Core"))
    }

    #[cfg(feature = "embed-mpv")]
    pub fn set_property(&self, session_id: &str, name: &str, value: &str) -> Result<()> {
        self.session(session_id)?.set_property(name, value)
    }

    #[cfg(not(feature = "embed-mpv"))]
    pub fn set_property(&self, _session_id: &str, _name: &str, _value: &str) -> Result<()> {
        Err(anyhow!("当前构建未启用 Desktop Player Core"))
    }

    #[cfg(feature = "embed-mpv")]
    pub fn apply_enhancements(&self, session_id: &str, patch: &EnhancementPatch) -> Result<()> {
        self.session(session_id)?
            .apply_enhancements(patch, &self.settings)
    }

    #[cfg(not(feature = "embed-mpv"))]
    pub fn apply_enhancements(&self, _session_id: &str, _patch: &EnhancementPatch) -> Result<()> {
        Err(anyhow!("当前构建未启用 Desktop Player Core"))
    }

    #[cfg(feature = "embed-mpv")]
    pub fn audio_devices(&self, session_id: &str) -> Result<Vec<AudioDeviceInfo>> {
        Ok(self.session(session_id)?.audio_devices())
    }

    #[cfg(not(feature = "embed-mpv"))]
    pub fn audio_devices(&self, _session_id: &str) -> Result<Vec<AudioDeviceInfo>> {
        Err(anyhow!("当前构建未启用 Desktop Player Core"))
    }

    #[cfg(feature = "embed-mpv")]
    pub fn video_info(&self, session_id: &str) -> Result<PlayerVideoInfo> {
        Ok(self.session(session_id)?.video_info())
    }

    #[cfg(not(feature = "embed-mpv"))]
    pub fn video_info(&self, _session_id: &str) -> Result<PlayerVideoInfo> {
        Err(anyhow!("当前构建未启用 Desktop Player Core"))
    }

    #[cfg(feature = "embed-mpv")]
    pub fn media_info(&self, session_id: &str) -> Result<PlayerMediaInfo> {
        Ok(self.session(session_id)?.media_info())
    }

    #[cfg(not(feature = "embed-mpv"))]
    pub fn media_info(&self, _session_id: &str) -> Result<PlayerMediaInfo> {
        Err(anyhow!("当前构建未启用 Desktop Player Core"))
    }

    #[cfg(feature = "embed-mpv")]
    fn session(&self, session_id: &str) -> Result<&native::NativePlayer> {
        self.sessions
            .get(session_id)
            .ok_or_else(|| anyhow!("Player Core 会话不存在: {}", session_id))
    }
}

#[derive(Debug, Default, Clone, serde::Deserialize)]
pub struct PlayOptions {
    #[serde(default)]
    pub title: Option<String>,
    #[serde(default)]
    pub start_time: Option<f64>,
    #[serde(default)]
    pub subtitles: Vec<String>,
    #[serde(default)]
    pub audio_lang: Option<String>,
    #[serde(default)]
    pub sub_lang: Option<String>,
    #[serde(default)]
    pub fullscreen: bool,
    #[serde(default)]
    pub http_headers: HashMap<String, String>,
    #[serde(default)]
    pub user_agent: Option<String>,
}

#[derive(Debug, Clone, serde::Serialize, Default)]
pub struct PlayerTrack {
    pub id: i64,
    pub kind: String,
    pub title: String,
    pub language: String,
    pub codec: String,
    pub codec_desc: String,
    pub selected: bool,
    pub is_default: bool,
    pub forced: bool,
    pub external: bool,
}

#[derive(Debug, Clone, serde::Serialize, Default)]
pub struct PlayerChapter {
    pub index: i64,
    pub title: String,
    pub time: f64,
}

#[derive(Debug, Clone, serde::Serialize, Default)]
pub struct PlayerMediaInfo {
    pub tracks: Vec<PlayerTrack>,
    pub chapters: Vec<PlayerChapter>,
    pub current_chapter: i64,
}

#[cfg(feature = "embed-mpv")]
pub type PlayerVideoInfo = native::VideoInfo;

#[cfg(not(feature = "embed-mpv"))]
#[derive(Debug, Clone, serde::Serialize, Default)]
pub struct PlayerVideoInfo {
    pub width: u32,
    pub height: u32,
    pub codec: String,
    pub container: String,
    pub duration: f64,
    pub position: f64,
    pub pixel_format: String,
    pub primaries: String,
    pub gamma: String,
    pub hdr: String,
    pub paused: bool,
    pub volume: f64,
    pub mute: bool,
    pub speed: f64,
    pub render_backend: String,
    pub hwdec_current: String,
    pub hdr_passthrough: bool,
}

#[cfg(feature = "embed-mpv")]
pub(crate) use native::set_string_list_property;

#[cfg(feature = "embed-mpv")]
mod native {
    use super::{
        surface::{self, SurfaceMode},
        AudioDeviceInfo, EnhancementPatch, PlayOptions, PlayerChapter, PlayerMediaInfo,
        PlayerTrack,
    };
    use crate::settings::Settings;
    use anyhow::{anyhow, Result};
    use libmpv2::Mpv;
    use libmpv2_sys as sys;
    use std::ffi::{CStr, CString};
    use std::os::raw::{c_char, c_void};
    use std::sync::{
        atomic::{AtomicBool, Ordering},
        Arc, RwLock,
    };
    use std::thread::{self, JoinHandle};
    use std::time::{Duration, Instant};
    use tauri::{AppHandle, Emitter};

    const OBS_POSITION: u64 = 1;
    const OBS_DURATION: u64 = 2;
    const OBS_PAUSE: u64 = 3;
    const OBS_VOLUME: u64 = 4;
    const OBS_MUTE: u64 = 5;
    const OBS_WIDTH: u64 = 6;
    const OBS_HEIGHT: u64 = 7;
    const OBS_CODEC: u64 = 8;
    const OBS_CONTAINER: u64 = 9;
    const OBS_PIXEL_FORMAT: u64 = 10;
    const OBS_PRIMARIES: u64 = 11;
    const OBS_GAMMA: u64 = 12;
    const OBS_COLOR_MATRIX: u64 = 13;
    const OBS_AUDIO_SELECTION: u64 = 14;
    const OBS_SUB_SELECTION: u64 = 15;
    const OBS_CHAPTER_SELECTION: u64 = 16;
    const OBS_TRACK_LIST: u64 = 17;
    const OBS_CHAPTER_LIST: u64 = 18;
    const OBS_SPEED: u64 = 19;
    const OBS_HWDEC_CURRENT: u64 = 20;

    /// 夜间人声增强滤镜：动态响度压缩（抑制大动态爆炸/轰鸣）+ 2.2kHz 中频对白温和提亮。
    const NIGHT_MODE_AUDIO_FILTER: &str =
        "lavfi=[dynaudnorm=f=150:g=15:p=0.9:m=10,equalizer=f=2200:t=q:w=1.2:g=3.5]";

    fn map_err<T>(
        result: std::result::Result<T, libmpv2::Error>,
        message: impl std::fmt::Display,
    ) -> Result<T> {
        result.map_err(|error| anyhow!("{}: {:?}", message, error))
    }

    /// libmpv2::Mpv::command in 4.1 joins arguments with spaces and calls
    /// mpv_command_string. Paths (including quotes, spaces, and non-ASCII),
    /// subtitle names, and URLs must instead be passed as literal argv values.
    fn command_argv(mpv: &Mpv, command: &str, args: &[&str]) -> Result<()> {
        let values: Vec<CString> = std::iter::once(command)
            .chain(args.iter().copied())
            .map(CString::new)
            .collect::<std::result::Result<_, _>>()
            .map_err(|error| anyhow!("播放器命令含无效字符: {}", error))?;
        let mut argv: Vec<*const c_char> = values.iter().map(|arg| arg.as_ptr()).collect();
        argv.push(std::ptr::null());
        let status = unsafe { sys::mpv_command(mpv.ctx.as_ptr(), argv.as_mut_ptr()) };
        if status < 0 {
            let message = unsafe { CStr::from_ptr(sys::mpv_error_string(status)) };
            return Err(anyhow!(
                "libmpv command {}: {} ({})",
                command,
                message.to_string_lossy(),
                status
            ));
        }
        Ok(())
    }

    #[cfg(test)]
    mod command_argv_tests {
        use super::*;
        use std::fs;
        use std::time::{SystemTime, UNIX_EPOCH};

        #[test]
        fn loadfile_preserves_literal_local_path_with_spaces_unicode_and_quotes() {
            let unique = SystemTime::now()
                .duration_since(UNIX_EPOCH)
                .unwrap()
                .as_nanos();
            let dir = std::env::temp_dir().join(format!(
                "nowen-mpv-argv-{}-{}",
                std::process::id(),
                unique
            ));
            fs::create_dir_all(&dir).unwrap();
            let file = dir.join("QA 样本 'quote' ;.y4m");
            // Tiny self-contained generated YUV video; no external media required.
            let mut y4m = b"YUV4MPEG2 W2 H2 F25:1 Ip A1:1 C420jpeg\n".to_vec();
            for _ in 0..25 {
                y4m.extend_from_slice(b"FRAME\n");
                y4m.extend_from_slice(&[16, 16, 16, 16, 128, 128]);
            }
            fs::write(&file, y4m).unwrap();
            let mpv = Mpv::with_initializer(|init| {
                init.set_option("vo", "null")?;
                init.set_option("ao", "null")?;
                init.set_option("idle", "yes")?;
                init.set_option("keep-open", "yes")?;
                init.set_option("pause", "yes")?;
                Ok(())
            })
            .unwrap();
            let expected = file.to_str().unwrap();
            let result = command_argv(&mpv, "loadfile", &[expected, "replace"]);
            let mut loaded = false;
            if result.is_ok() {
                for _ in 0..100 {
                    if mpv.get_property::<String>("path").ok().as_deref() == Some(expected) {
                        loaded = true;
                        break;
                    }
                    thread::sleep(Duration::from_millis(10));
                }
            }
            drop(mpv);
            fs::remove_dir_all(&dir).unwrap();
            result.unwrap();
            assert!(loaded, "libmpv must receive the exact literal path");
        }

        #[test]
        fn command_argv_rejects_embedded_nul_instead_of_truncation() {
            let mpv = Mpv::with_initializer(|init| {
                init.set_option("vo", "null")?;
                init.set_option("ao", "null")?;
                Ok(())
            })
            .unwrap();
            assert!(command_argv(&mpv, "loadfile", &["bad\0path", "replace"]).is_err());
        }
    }

    pub(crate) fn set_string_list_property(mpv: &Mpv, name: &str, items: &[String]) -> Result<()> {
        let prop_name = CString::new(name).map_err(|e| anyhow!("无效属性名 {}: {}", name, e))?;
        let c_items: Vec<CString> = items
            .iter()
            .filter_map(|item| CString::new(item.as_str()).ok())
            .collect();
        let mut nodes: Vec<sys::mpv_node> = c_items
            .iter()
            .map(|c| sys::mpv_node {
                u: sys::mpv_node__bindgen_ty_1 {
                    string: c.as_ptr() as *mut c_char,
                },
                format: sys::mpv_format_MPV_FORMAT_STRING,
            })
            .collect();
        let mut list = sys::mpv_node_list {
            num: nodes.len() as std::os::raw::c_int,
            values: if nodes.is_empty() {
                std::ptr::null_mut()
            } else {
                nodes.as_mut_ptr()
            },
            keys: std::ptr::null_mut(),
        };
        let mut root = sys::mpv_node {
            u: sys::mpv_node__bindgen_ty_1 { list: &mut list },
            format: sys::mpv_format_MPV_FORMAT_NODE_ARRAY,
        };
        let rc = unsafe {
            sys::mpv_set_property(
                mpv.ctx.as_ptr(),
                prop_name.as_ptr(),
                sys::mpv_format_MPV_FORMAT_NODE,
                &mut root as *mut _ as *mut c_void,
            )
        };
        if rc < 0 {
            return Err(anyhow!("设置列表属性 {} 失败，错误码 {}", name, rc));
        }
        Ok(())
    }

    fn apply_deband(mpv: &Mpv, level: &str) {
        match level.trim().to_ascii_lowercase().as_str() {
            "low" => {
                mpv.set_property("deband", "yes").ok();
                mpv.set_property("deband-iterations", "1").ok();
                mpv.set_property("deband-threshold", "32").ok();
                mpv.set_property("deband-range", "16").ok();
                mpv.set_property("deband-grain", "16").ok();
            }
            "medium" => {
                mpv.set_property("deband", "yes").ok();
                mpv.set_property("deband-iterations", "2").ok();
                mpv.set_property("deband-threshold", "48").ok();
                mpv.set_property("deband-range", "16").ok();
                mpv.set_property("deband-grain", "24").ok();
            }
            "high" => {
                mpv.set_property("deband", "yes").ok();
                mpv.set_property("deband-iterations", "3").ok();
                mpv.set_property("deband-threshold", "64").ok();
                mpv.set_property("deband-range", "20").ok();
                mpv.set_property("deband-grain", "36").ok();
            }
            _ => {
                mpv.set_property("deband", "no").ok();
            }
        }
    }

    fn apply_sharpen(mpv: &Mpv, level: &str) {
        match level.trim().to_ascii_lowercase().as_str() {
            "low" => {
                mpv.set_property("scale", "ewa_lanczossharp").ok();
                mpv.set_property("cscale", "ewa_lanczos").ok();
                mpv.set_property("dscale", "mitchell").ok();
                mpv.set_property("sharpen", "0.25").ok();
            }
            "medium" => {
                mpv.set_property("scale", "ewa_lanczossharp").ok();
                mpv.set_property("cscale", "ewa_lanczos").ok();
                mpv.set_property("dscale", "mitchell").ok();
                mpv.set_property("sharpen", "0.5").ok();
            }
            "high" => {
                mpv.set_property("scale", "ewa_lanczossharp").ok();
                mpv.set_property("cscale", "ewa_lanczos").ok();
                mpv.set_property("dscale", "mitchell").ok();
                mpv.set_property("sharpen", "0.85").ok();
            }
            _ => {
                mpv.set_property("scale", "spline36").ok();
                mpv.set_property("cscale", "spline36").ok();
                mpv.set_property("dscale", "mitchell").ok();
                mpv.set_property("sharpen", "0").ok();
            }
        }
    }

    fn apply_night_mode(mpv: &Mpv, enabled: bool, passthrough: bool) {
        if enabled && !passthrough {
            mpv.set_property("af", NIGHT_MODE_AUDIO_FILTER).ok();
        } else {
            mpv.set_property("af", "").ok();
        }
    }

    pub struct NativePlayer {
        mpv: Mpv,
        backend_label: String,
        state: Arc<RwLock<NativeState>>,
        stop_events: Arc<AtomicBool>,
        event_thread: Option<JoinHandle<()>>,
        #[cfg(any(target_os = "windows", target_os = "macos"))]
        surface: surface::PlayerSurface,
    }

    impl NativePlayer {
        pub fn new(
            app: AppHandle,
            session_id: &str,
            surface: surface::PlayerSurface,
            options: &PlayOptions,
            settings: &Settings,
        ) -> Result<Self> {
            let mode = surface.mode();
            let hdr_hint = if settings.player.hdr_passthrough {
                "yes"
            } else {
                "no"
            };

            let (mpv, backend_label) = match mode {
                SurfaceMode::GpuNext => {
                    #[cfg(target_os = "windows")]
                    let result = {
                        let hwnd = surface.native_hwnd();
                        let hwdec = if settings.player.hardware_accel {
                            "d3d11va,d3d11va-copy"
                        } else {
                            "no"
                        };
                        let m = map_err(
                            Mpv::with_initializer(|init| {
                                init.set_option("wid", hwnd)?;
                                init.set_option("vo", "gpu-next")?;
                                init.set_option("gpu-api", "d3d11")?;
                                init.set_option("gpu-context", "d3d11")?;
                                init.set_option("target-colorspace-hint", hdr_hint)?;
                                init.set_option("hwdec", hwdec)?;
                                Ok(())
                            }),
                            "创建 Windows gpu-next (D3D11) 实例失败",
                        )?;
                        (m, "gpu-next (d3d11)".to_string())
                    };

                    #[cfg(target_os = "macos")]
                    let result = {
                        let hwdec = if settings.player.hardware_accel {
                            "videotoolbox,videotoolbox-copy"
                        } else {
                            "no"
                        };
                        let m = map_err(
                            Mpv::with_initializer(|init| {
                                init.set_option("vo", "gpu-next")?;
                                init.set_option("gpu-api", "vulkan")?;
                                init.set_option("gpu-context", "macvk")?;
                                init.set_option("border", "no")?;
                                init.set_option("osc", "no")?;
                                init.set_option("force-window", "yes")?;
                                init.set_option("auto-window-resize", "no")?;
                                init.set_option("keepaspect-window", "no")?;
                                init.set_option("title", "NowenVideoGpuNextSurface")?;
                                init.set_option("focus-on", "never")?;
                                init.set_option("macos-menu-shortcuts", "no")?;
                                init.set_option("input-default-bindings", "no")?;
                                init.set_option("input-vo-keyboard", "no")?;
                                init.set_option("target-colorspace-hint", hdr_hint)?;
                                init.set_option("hwdec", hwdec)?;
                                Ok(())
                            }),
                            "创建 macOS gpu-next (macvk / Metal EDR) 实例失败",
                        )?;
                        (m, "gpu-next (macvk)".to_string())
                    };

                    #[cfg(not(any(target_os = "windows", target_os = "macos")))]
                    let result = {
                        let hwdec = if settings.player.hardware_accel {
                            "auto-safe"
                        } else {
                            "no"
                        };
                        let m = map_err(
                            Mpv::with_initializer(|init| {
                                init.set_option("vo", "gpu-next")?;
                                init.set_option("border", "no")?;
                                init.set_option("osc", "no")?;
                                init.set_option("force-window", "yes")?;
                                init.set_option("auto-window-resize", "no")?;
                                init.set_option("keepaspect-window", "no")?;
                                init.set_option("title", "Nowen Video Player")?;
                                init.set_option("target-colorspace-hint", hdr_hint)?;
                                init.set_option("hwdec", hwdec)?;
                                Ok(())
                            }),
                            "创建 Linux gpu-next 实例失败",
                        )?;
                        (m, "gpu-next".to_string())
                    };

                    result
                }
                SurfaceMode::CompatOpenGL => {
                    #[cfg(any(target_os = "windows", target_os = "macos"))]
                    let m = map_err(
                        Mpv::with_initializer(|init| {
                            // OpenGL 兼容 Render API 模式必须在 mpv_initialize 前选择 libmpv VO。
                            init.set_option("vo", "libmpv")?;
                            Ok(())
                        }),
                        "创建 libmpv OpenGL Render API 实例失败",
                    )?;

                    #[cfg(not(any(target_os = "windows", target_os = "macos")))]
                    let m = map_err(Mpv::new(), "创建 libmpv 实例失败")?;

                    let hwdec_value = if settings.player.hardware_accel {
                        #[cfg(target_os = "windows")]
                        {
                            "d3d11va-copy"
                        }
                        #[cfg(target_os = "macos")]
                        {
                            "videotoolbox-copy"
                        }
                        #[cfg(not(any(target_os = "windows", target_os = "macos")))]
                        {
                            "auto-safe"
                        }
                    } else {
                        "no"
                    };
                    m.set_property("hwdec", hwdec_value).ok();
                    m.set_property("target-colorspace-hint", hdr_hint).ok();
                    (m, "opengl (compat)".to_string())
                }
            };

            #[cfg(not(any(target_os = "windows", target_os = "macos")))]
            let _ = surface;

            mpv.set_property("keep-open", "yes").ok();
            mpv.set_property("osd-bar", "no").ok();
            mpv.set_property("osd-level", "0").ok();
            mpv.set_property("osc", "no").ok();
            mpv.set_property("idle", "yes").ok();
            mpv.set_property("msg-level", "all=warn").ok();
            mpv.set_property("background-color", "#000000").ok();

            // 高精度 HDR 色调映射与色彩管理（HDR 直通未开启或 SDR 显示器时生效）
            mpv.set_property("tone-mapping", "bt.2446a").ok();
            mpv.set_property("tone-mapping-mode", "rgb").ok();
            mpv.set_property("hdr-compute-peak", "yes").ok();
            mpv.set_property("icc-profile-auto", "yes").ok();

            // 应用暗部去色带与实时清晰度增强配置
            apply_deband(&mpv, &settings.player.deband_level);
            apply_sharpen(&mpv, &settings.player.sharpen_level);

            mpv.set_property("cache", "yes").ok();
            mpv.set_property("demuxer-max-bytes", "400MiB").ok();
            mpv.set_property("demuxer-max-back-bytes", "100MiB").ok();
            mpv.set_property("cache-secs", "30").ok();

            mpv.set_property("sub-auto", "fuzzy").ok();
            mpv.set_property("sub-font-provider", "auto").ok();
            mpv.set_property("blend-subtitles", "yes").ok();
            if let Some(fonts) = crate::resources::font_dir() {
                if fonts.exists() {
                    let path = fonts.to_string_lossy().to_string();
                    mpv.set_property("sub-fonts-dir", path.clone()).ok();
                    mpv.set_property("osd-fonts-dir", path).ok();
                }
            }

            // 音频：输出设备、无损直通、WASAPI 独占与夜间人声增强
            mpv.set_property("audio-channels", "auto-safe").ok();
            let audio_dev = settings.player.audio_device.trim();
            if !audio_dev.is_empty() && audio_dev != "auto" {
                mpv.set_property("audio-device", audio_dev).ok();
            }
            if settings.player.audio_passthrough {
                mpv.set_property("audio-spdif", "ac3,dts,eac3,truehd,dts-hd")
                    .ok();
            } else {
                mpv.set_property("audio-spdif", "").ok();
            }
            mpv.set_property(
                "audio-exclusive",
                if settings.player.audio_exclusive {
                    "yes"
                } else {
                    "no"
                },
            )
            .ok();
            apply_night_mode(
                &mpv,
                settings.player.night_mode,
                settings.player.audio_passthrough,
            );

            if let Some(start) = options.start_time {
                if start.is_finite() && start > 0.0 {
                    mpv.set_property("start", format!("+{:.3}", start)).ok();
                }
            }
            if let Some(language) = &options.audio_lang {
                mpv.set_property("alang", language.clone()).ok();
            }
            if let Some(language) = &options.sub_lang {
                mpv.set_property("slang", language.clone()).ok();
            }
            if let Some(user_agent) = &options.user_agent {
                mpv.set_property("user-agent", user_agent.clone()).ok();
            }
            if !options.http_headers.is_empty() {
                let header_list: Vec<String> = options
                    .http_headers
                    .iter()
                    .filter(|(k, v)| {
                        !k.contains('\r')
                            && !k.contains('\n')
                            && !v.contains('\r')
                            && !v.contains('\n')
                    })
                    .map(|(key, value)| format!("{}: {}", key.trim(), value.trim()))
                    .collect();
                if let Err(err) = set_string_list_property(&mpv, "http-header-fields", &header_list)
                {
                    log::warn!("设置 http-header-fields 失败: {}", err);
                }
            }

            #[cfg(any(target_os = "windows", target_os = "macos"))]
            surface.attach_renderer(mpv.ctx.as_ptr())?;

            let mut initial_state = NativeState::default();
            initial_state.info.speed = 1.0;
            initial_state.info.render_backend = backend_label.clone();
            initial_state.info.hdr_passthrough = settings.player.hdr_passthrough;
            let state = Arc::new(RwLock::new(initial_state));
            let stop_events = Arc::new(AtomicBool::new(false));
            let pending_subtitles = options.subtitles.clone();
            let app_for_resync = app.clone();
            let event_thread = match spawn_event_pump(
                &mpv,
                app,
                session_id.to_string(),
                mode,
                Arc::clone(&state),
                Arc::clone(&stop_events),
                pending_subtitles,
            ) {
                Ok(thread) => thread,
                Err(error) => {
                    #[cfg(any(target_os = "windows", target_os = "macos"))]
                    surface.detach_renderer();
                    return Err(error);
                }
            };

            if mode == SurfaceMode::GpuNext {
                let _ = surface::resync(&app_for_resync);
            }

            log::info!(
                "Player Core 启动成功: session={} backend={} hdr_passthrough={} hwdec={}",
                session_id,
                backend_label,
                settings.player.hdr_passthrough,
                settings.player.hardware_accel
            );

            Ok(Self {
                mpv,
                backend_label,
                state,
                stop_events,
                event_thread: Some(event_thread),
                #[cfg(any(target_os = "windows", target_os = "macos"))]
                surface,
            })
        }

        pub fn backend_label(&self) -> &str {
            &self.backend_label
        }

        pub fn load(&self, url: &str) -> Result<()> {
            command_argv(&self.mpv, "loadfile", &[url, "replace"])
                .map_err(|error| anyhow!("加载媒体失败: {}", error))
        }

        pub fn command(&self, command: &str, args: &[String]) -> Result<()> {
            let refs: Vec<&str> = args.iter().map(String::as_str).collect();
            let res = command_argv(&self.mpv, command, &refs)
                .map_err(|error| anyhow!("执行播放器命令 {} 失败: {}", command, error));
            if let Err(err) = &res {
                log::warn!("player command {} ({} args) 失败: {}", command, args.len(), err);
            }
            res
        }

        pub fn set_property(&self, name: &str, value: &str) -> Result<()> {
            let res = map_err(
                self.mpv.set_property(name, value.to_string()),
                format!("设置播放器属性 {} 失败", name),
            );
            if name == "keepaspect" || name == "panscan" || name == "speed" {
                log::debug!(
                    "player set_property {}={} -> {:?}",
                    name,
                    value,
                    res.as_ref().map(|_| "ok")
                );
            }
            res
        }

        pub fn apply_enhancements(
            &self,
            patch: &EnhancementPatch,
            settings: &Settings,
        ) -> Result<()> {
            if let Some(level) = &patch.deband_level {
                apply_deband(&self.mpv, level);
            }
            if let Some(level) = &patch.sharpen_level {
                apply_sharpen(&self.mpv, level);
            }
            if let Some(night) = patch.night_mode {
                apply_night_mode(&self.mpv, night, settings.player.audio_passthrough);
            }
            if let Some(device) = &patch.audio_device {
                let target = if device.trim().is_empty() {
                    "auto"
                } else {
                    device.trim()
                };
                map_err(
                    self.mpv.set_property("audio-device", target.to_string()),
                    "切换音频输出设备失败",
                )?;
            }
            Ok(())
        }

        pub fn audio_devices(&self) -> Vec<AudioDeviceInfo> {
            let count = self
                .mpv
                .get_property::<i64>("audio-device-list/count")
                .unwrap_or(0)
                .clamp(0, 64);
            let mut list = Vec::with_capacity(count as usize);
            for index in 0..count {
                let prefix = format!("audio-device-list/{index}");
                let name = self
                    .mpv
                    .get_property::<String>(&format!("{prefix}/name"))
                    .unwrap_or_default();
                if name.is_empty() {
                    continue;
                }
                let description = self
                    .mpv
                    .get_property::<String>(&format!("{prefix}/description"))
                    .unwrap_or_else(|_| name.clone());
                list.push(AudioDeviceInfo { name, description });
            }
            list
        }

        pub fn video_info(&self) -> VideoInfo {
            self.state
                .read()
                .map(|state| state.info.clone())
                .unwrap_or_default()
        }

        pub fn media_info(&self) -> PlayerMediaInfo {
            let track_count = self
                .mpv
                .get_property::<i64>("track-list/count")
                .unwrap_or(0)
                .clamp(0, 256);
            let mut tracks = Vec::with_capacity(track_count as usize);

            for index in 0..track_count {
                let prefix = format!("track-list/{index}");
                let kind = self
                    .mpv
                    .get_property::<String>(&format!("{prefix}/type"))
                    .unwrap_or_default();
                if kind.is_empty() {
                    continue;
                }

                tracks.push(PlayerTrack {
                    id: self
                        .mpv
                        .get_property::<i64>(&format!("{prefix}/id"))
                        .unwrap_or(0),
                    kind,
                    title: self
                        .mpv
                        .get_property::<String>(&format!("{prefix}/title"))
                        .unwrap_or_default(),
                    language: self
                        .mpv
                        .get_property::<String>(&format!("{prefix}/lang"))
                        .unwrap_or_default(),
                    codec: self
                        .mpv
                        .get_property::<String>(&format!("{prefix}/codec"))
                        .unwrap_or_default(),
                    codec_desc: self
                        .mpv
                        .get_property::<String>(&format!("{prefix}/codec-desc"))
                        .unwrap_or_default(),
                    selected: self
                        .mpv
                        .get_property::<bool>(&format!("{prefix}/selected"))
                        .unwrap_or(false),
                    is_default: self
                        .mpv
                        .get_property::<bool>(&format!("{prefix}/default"))
                        .unwrap_or(false),
                    forced: self
                        .mpv
                        .get_property::<bool>(&format!("{prefix}/forced"))
                        .unwrap_or(false),
                    external: self
                        .mpv
                        .get_property::<bool>(&format!("{prefix}/external"))
                        .unwrap_or(false),
                });
            }

            let chapter_count = self
                .mpv
                .get_property::<i64>("chapter-list/count")
                .unwrap_or(0)
                .clamp(0, 4096);
            let mut chapters = Vec::with_capacity(chapter_count as usize);
            for index in 0..chapter_count {
                let prefix = format!("chapter-list/{index}");
                let title = self
                    .mpv
                    .get_property::<String>(&format!("{prefix}/title"))
                    .unwrap_or_else(|_| format!("章节 {}", index + 1));
                chapters.push(PlayerChapter {
                    index,
                    title: if title.trim().is_empty() {
                        format!("章节 {}", index + 1)
                    } else {
                        title
                    },
                    time: self
                        .mpv
                        .get_property::<f64>(&format!("{prefix}/time"))
                        .unwrap_or(0.0),
                });
            }

            PlayerMediaInfo {
                tracks,
                chapters,
                current_chapter: self.mpv.get_property::<i64>("chapter").unwrap_or(-1),
            }
        }
    }

    impl Drop for NativePlayer {
        fn drop(&mut self) {
            self.stop_events.store(true, Ordering::Release);
            if let Some(thread) = self.event_thread.take() {
                let _ = thread.join();
            }
            #[cfg(any(target_os = "windows", target_os = "macos"))]
            self.surface.detach_renderer();
        }
    }

    #[derive(Debug, Clone, serde::Serialize)]
    pub struct VideoInfo {
        pub width: u32,
        pub height: u32,
        pub codec: String,
        pub container: String,
        pub duration: f64,
        pub position: f64,
        pub pixel_format: String,
        pub primaries: String,
        pub gamma: String,
        pub hdr: String,
        pub paused: bool,
        pub volume: f64,
        pub mute: bool,
        pub speed: f64,
        pub render_backend: String,
        pub hwdec_current: String,
        pub hdr_passthrough: bool,
    }

    impl Default for VideoInfo {
        fn default() -> Self {
            Self {
                width: 0,
                height: 0,
                codec: String::new(),
                container: String::new(),
                duration: 0.0,
                position: 0.0,
                pixel_format: String::new(),
                primaries: String::new(),
                gamma: String::new(),
                hdr: String::new(),
                paused: false,
                volume: 80.0,
                mute: false,
                speed: 1.0,
                render_backend: String::new(),
                hwdec_current: String::new(),
                hdr_passthrough: true,
            }
        }
    }

    #[derive(Debug, Default)]
    struct NativeState {
        info: VideoInfo,
        color_matrix: String,
    }

    #[derive(Debug, Clone, serde::Serialize)]
    struct PlayerStatePayload {
        session_id: String,
        event: String,
        state: VideoInfo,
        #[serde(skip_serializing_if = "Option::is_none")]
        end_reason: Option<String>,
        #[serde(skip_serializing_if = "Option::is_none")]
        end_error: Option<i32>,
    }

    fn spawn_event_pump(
        mpv: &Mpv,
        app: AppHandle,
        session_id: String,
        mode: SurfaceMode,
        state: Arc<RwLock<NativeState>>,
        stop: Arc<AtomicBool>,
        pending_subtitles: Vec<String>,
    ) -> Result<JoinHandle<()>> {
        let client_name = CString::new("nowen_player_state").expect("固定 client 名称无 NUL");
        let client = unsafe { sys::mpv_create_client(mpv.ctx.as_ptr(), client_name.as_ptr()) };
        if client.is_null() {
            return Err(anyhow!("创建 Player Core 事件 client 失败"));
        }

        let client_addr = client as usize;
        match thread::Builder::new()
            .name(format!("player-events-{}", session_id))
            .spawn(move || {
                let client = client_addr as *mut sys::mpv_handle;
                run_event_pump(client, app, session_id, mode, state, stop, pending_subtitles);
                unsafe { sys::mpv_destroy(client) };
            })
        {
            Ok(handle) => Ok(handle),
            Err(error) => {
                unsafe { sys::mpv_destroy(client) };
                Err(anyhow!("创建 Player Core 事件线程失败: {}", error))
            }
        }
    }

    unsafe fn add_external_subtitle(client: *mut sys::mpv_handle, sub: &str) {
        let Ok(cmd) = CString::new("sub-add") else {
            return;
        };
        let Ok(path) = CString::new(sub) else {
            return;
        };
        let Ok(flag) = CString::new("auto") else {
            return;
        };
        let mut args = [cmd.as_ptr(), path.as_ptr(), flag.as_ptr(), std::ptr::null()];
        let _ = sys::mpv_command_async(client, 0, args.as_mut_ptr());
    }

    fn run_event_pump(
        client: *mut sys::mpv_handle,
        app: AppHandle,
        session_id: String,
        mode: SurfaceMode,
        state: Arc<RwLock<NativeState>>,
        stop: Arc<AtomicBool>,
        mut pending_subtitles: Vec<String>,
    ) {
        register_observations(client);

        let emit_interval = Duration::from_millis(33);
        let mut last_emit = Instant::now() - emit_interval;
        let mut dirty = true;
        let mut event_kind = "state";
        let mut end_reason: Option<String> = None;
        let mut end_error: Option<i32> = None;

        while !stop.load(Ordering::Acquire) {
            let event_ptr = unsafe { sys::mpv_wait_event(client, 0.05) };
            if event_ptr.is_null() {
                continue;
            }
            let event = unsafe { &*event_ptr };

            match event.event_id {
                sys::mpv_event_id_MPV_EVENT_NONE => {}
                sys::mpv_event_id_MPV_EVENT_PROPERTY_CHANGE => {
                    if is_media_info_observation(event.reply_userdata) {
                        dirty = true;
                        event_kind = "media-info-change";
                    } else if event.error >= 0
                        && apply_property_change(event.reply_userdata, event.data, &state)
                    {
                        dirty = true;
                        event_kind = "state";
                    }
                }
                sys::mpv_event_id_MPV_EVENT_FILE_LOADED => {
                    if !pending_subtitles.is_empty() {
                        for sub in pending_subtitles.drain(..) {
                            unsafe { add_external_subtitle(client, &sub) };
                        }
                    }
                    if mode == SurfaceMode::GpuNext {
                        let _ = surface::resync(&app);
                    }
                    dirty = true;
                    event_kind = "file-loaded";
                }
                sys::mpv_event_id_MPV_EVENT_VIDEO_RECONFIG => {
                    if mode == SurfaceMode::GpuNext {
                        let _ = surface::resync(&app);
                    }
                    dirty = true;
                    event_kind = "video-reconfig";
                }
                sys::mpv_event_id_MPV_EVENT_PLAYBACK_RESTART => {
                    dirty = true;
                    event_kind = "playback-restart";
                }
                sys::mpv_event_id_MPV_EVENT_END_FILE => {
                    if let Ok(mut current) = state.write() {
                        current.info.paused = true;
                    }
                    if !event.data.is_null() {
                        let ef = unsafe { &*(event.data as *const sys::mpv_event_end_file) };
                        end_reason = Some(
                            match ef.reason {
                                sys::mpv_end_file_reason_MPV_END_FILE_REASON_EOF => "eof",
                                sys::mpv_end_file_reason_MPV_END_FILE_REASON_STOP => "stop",
                                sys::mpv_end_file_reason_MPV_END_FILE_REASON_QUIT => "quit",
                                sys::mpv_end_file_reason_MPV_END_FILE_REASON_ERROR => "error",
                                sys::mpv_end_file_reason_MPV_END_FILE_REASON_REDIRECT => "redirect",
                                _ => "unknown",
                            }
                            .to_string(),
                        );
                        if ef.error < 0 {
                            end_error = Some(ef.error);
                        }
                    }
                    dirty = true;
                    event_kind = "end-file";
                }
                sys::mpv_event_id_MPV_EVENT_QUEUE_OVERFLOW => {
                    log::warn!("Player Core 事件队列溢出: {}", session_id);
                    dirty = true;
                    event_kind = "queue-overflow";
                }
                sys::mpv_event_id_MPV_EVENT_SHUTDOWN => break,
                _ => {}
            }

            let force_emit = event_kind != "state";
            if dirty
                && (force_emit
                    || last_emit.elapsed() >= emit_interval
                    || event.event_id == sys::mpv_event_id_MPV_EVENT_NONE)
            {
                emit_state(
                    &app,
                    &session_id,
                    event_kind,
                    &state,
                    end_reason.take(),
                    end_error.take(),
                );
                dirty = false;
                event_kind = "state";
                last_emit = Instant::now();
            }
        }

        if dirty {
            emit_state(
                &app,
                &session_id,
                event_kind,
                &state,
                end_reason.take(),
                end_error.take(),
            );
        }
    }

    fn register_observations(client: *mut sys::mpv_handle) {
        let observations = [
            (OBS_POSITION, "time-pos", sys::mpv_format_MPV_FORMAT_DOUBLE),
            (OBS_DURATION, "duration", sys::mpv_format_MPV_FORMAT_DOUBLE),
            (OBS_PAUSE, "pause", sys::mpv_format_MPV_FORMAT_FLAG),
            (OBS_VOLUME, "volume", sys::mpv_format_MPV_FORMAT_DOUBLE),
            (OBS_MUTE, "mute", sys::mpv_format_MPV_FORMAT_FLAG),
            (OBS_SPEED, "speed", sys::mpv_format_MPV_FORMAT_DOUBLE),
            (OBS_HWDEC_CURRENT, "hwdec-current", sys::mpv_format_MPV_FORMAT_STRING),
            (OBS_WIDTH, "video-params/w", sys::mpv_format_MPV_FORMAT_INT64),
            (OBS_HEIGHT, "video-params/h", sys::mpv_format_MPV_FORMAT_INT64),
            (OBS_CODEC, "video-codec-name", sys::mpv_format_MPV_FORMAT_STRING),
            (OBS_CONTAINER, "file-format", sys::mpv_format_MPV_FORMAT_STRING),
            (
                OBS_PIXEL_FORMAT,
                "video-params/pixelformat",
                sys::mpv_format_MPV_FORMAT_STRING,
            ),
            (
                OBS_PRIMARIES,
                "video-params/primaries",
                sys::mpv_format_MPV_FORMAT_STRING,
            ),
            (OBS_GAMMA, "video-params/gamma", sys::mpv_format_MPV_FORMAT_STRING),
            (
                OBS_COLOR_MATRIX,
                "video-params/colormatrix",
                sys::mpv_format_MPV_FORMAT_STRING,
            ),
            (OBS_AUDIO_SELECTION, "aid", sys::mpv_format_MPV_FORMAT_NONE),
            (OBS_SUB_SELECTION, "sid", sys::mpv_format_MPV_FORMAT_NONE),
            (
                OBS_CHAPTER_SELECTION,
                "chapter",
                sys::mpv_format_MPV_FORMAT_NONE,
            ),
            (OBS_TRACK_LIST, "track-list", sys::mpv_format_MPV_FORMAT_NONE),
            (
                OBS_CHAPTER_LIST,
                "chapter-list",
                sys::mpv_format_MPV_FORMAT_NONE,
            ),
        ];

        for (id, name, format) in observations {
            let Ok(name_c) = CString::new(name) else {
                continue;
            };
            let result = unsafe { sys::mpv_observe_property(client, id, name_c.as_ptr(), format) };
            if result < 0 {
                log::warn!("订阅 Player Core 属性失败: {} ({})", name, result);
            }
        }
    }

    fn is_media_info_observation(id: u64) -> bool {
        matches!(
            id,
            OBS_AUDIO_SELECTION
                | OBS_SUB_SELECTION
                | OBS_CHAPTER_SELECTION
                | OBS_TRACK_LIST
                | OBS_CHAPTER_LIST
        )
    }

    fn apply_property_change(
        id: u64,
        data: *mut c_void,
        state: &Arc<RwLock<NativeState>>,
    ) -> bool {
        if data.is_null() {
            return false;
        }
        let property = unsafe { &*(data as *const sys::mpv_event_property) };
        if property.data.is_null() || property.format == sys::mpv_format_MPV_FORMAT_NONE {
            return false;
        }

        let Ok(mut current) = state.write() else {
            return false;
        };

        match id {
            OBS_POSITION => {
                current.info.position = unsafe { read_double(property.data) }.unwrap_or(0.0)
            }
            OBS_DURATION => {
                current.info.duration = unsafe { read_double(property.data) }.unwrap_or(0.0)
            }
            OBS_PAUSE => {
                current.info.paused = unsafe { read_flag(property.data) }.unwrap_or(false)
            }
            OBS_VOLUME => {
                current.info.volume = unsafe { read_double(property.data) }.unwrap_or(0.0)
            }
            OBS_MUTE => current.info.mute = unsafe { read_flag(property.data) }.unwrap_or(false),
            OBS_SPEED => {
                let spd = unsafe { read_double(property.data) }.unwrap_or(1.0);
                current.info.speed = if spd.is_finite() && spd > 0.0 { spd } else { 1.0 };
            }
            OBS_HWDEC_CURRENT => {
                current.info.hwdec_current =
                    unsafe { read_string(property.data) }.unwrap_or_default()
            }
            OBS_WIDTH => {
                current.info.width = unsafe { read_i64(property.data) }.unwrap_or(0).max(0) as u32
            }
            OBS_HEIGHT => {
                current.info.height = unsafe { read_i64(property.data) }.unwrap_or(0).max(0) as u32
            }
            OBS_CODEC => {
                current.info.codec = unsafe { read_string(property.data) }.unwrap_or_default()
            }
            OBS_CONTAINER => {
                current.info.container = unsafe { read_string(property.data) }.unwrap_or_default()
            }
            OBS_PIXEL_FORMAT => {
                current.info.pixel_format =
                    unsafe { read_string(property.data) }.unwrap_or_default()
            }
            OBS_PRIMARIES => {
                current.info.primaries = unsafe { read_string(property.data) }.unwrap_or_default()
            }
            OBS_GAMMA => {
                current.info.gamma = unsafe { read_string(property.data) }.unwrap_or_default()
            }
            OBS_COLOR_MATRIX => {
                current.color_matrix = unsafe { read_string(property.data) }.unwrap_or_default()
            }
            _ => return false,
        }

        refresh_hdr(&mut current);
        true
    }

    fn refresh_hdr(state: &mut NativeState) {
        let gamma = state.info.gamma.to_ascii_lowercase();
        let primaries = state.info.primaries.to_ascii_lowercase();
        let matrix = state.color_matrix.to_ascii_lowercase();
        state.info.hdr = if gamma.contains("dolbyvision") || matrix.contains("dovi") {
            "DoVi"
        } else if gamma.contains("pq") && primaries.contains("bt.2020") {
            "HDR10"
        } else if gamma.contains("hlg") {
            "HLG"
        } else {
            "SDR"
        }
        .to_string();
    }

    fn emit_state(
        app: &AppHandle,
        session_id: &str,
        event: &str,
        state: &Arc<RwLock<NativeState>>,
        end_reason: Option<String>,
        end_error: Option<i32>,
    ) {
        let Ok(current) = state.read() else {
            return;
        };
        let payload = PlayerStatePayload {
            session_id: session_id.to_string(),
            event: event.to_string(),
            state: current.info.clone(),
            end_reason,
            end_error,
        };
        if let Err(error) = app.emit("player-state", payload) {
            log::debug!("发送 Player Core 状态事件失败: {}", error);
        }
    }

    unsafe fn read_double(data: *mut c_void) -> Option<f64> {
        (!data.is_null()).then(|| *(data as *const f64))
    }

    unsafe fn read_i64(data: *mut c_void) -> Option<i64> {
        (!data.is_null()).then(|| *(data as *const i64))
    }

    unsafe fn read_flag(data: *mut c_void) -> Option<bool> {
        (!data.is_null()).then(|| *(data as *const i32) != 0)
    }

    unsafe fn read_string(data: *mut c_void) -> Option<String> {
        if data.is_null() {
            return None;
        }
        let value = *(data as *const *const c_char);
        if value.is_null() {
            return None;
        }
        Some(CStr::from_ptr(value).to_string_lossy().into_owned())
    }
}
