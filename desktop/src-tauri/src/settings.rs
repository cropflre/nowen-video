//! Nowen Video Desktop 2.0 设置持久化。

use anyhow::{Context, Result};
use serde::{Deserialize, Serialize};
use std::fs;
use std::path::PathBuf;

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "lowercase")]
pub enum ServerMode {
    Embedded,
    Remote,
}

impl Default for ServerMode {
    fn default() -> Self {
        Self::Embedded
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct ServerSettings {
    #[serde(default)]
    pub mode: ServerMode,
    #[serde(default)]
    pub remote_url: String,
}

/// Desktop 2.0 原生播放器产品级设置。
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct PlayerSettings {
    /// 渲染后端：auto（优先 gpu-next 真 10-bit HDR，失败自动回落 opengl）| gpu-next | opengl
    #[serde(default = "default_render_backend")]
    pub render_backend: String,
    /// 启用 10-bit HDR 原色输出提示（target-colorspace-hint=yes）
    #[serde(default = "default_true")]
    pub hdr_passthrough: bool,
    #[serde(default = "default_true")]
    pub hardware_accel: bool,
    /// 暗部去色带：off | low | medium | high
    #[serde(default = "default_off")]
    pub deband_level: String,
    /// 实时清晰度增强：off | low | medium | high
    #[serde(default = "default_off")]
    pub sharpen_level: String,
    /// 夜间人声增强（动态响度压缩 + 人声频段提亮）
    #[serde(default)]
    pub night_mode: bool,
    /// 音频源码透传（AC3/DTS/TrueHD 等）。仅连接支持解码的 AV 功放时开启，
    /// 默认关闭，避免普通音箱/耳机出现无声或爆音。
    #[serde(default)]
    pub audio_passthrough: bool,
    /// Windows WASAPI 独占模式（配合无损 TrueHD/DTS-HD MA 直通时建议开启）
    #[serde(default)]
    pub audio_exclusive: bool,
    /// 指定音频输出设备（mpv audio-device 标识，默认 auto）
    #[serde(default = "default_auto")]
    pub audio_device: String,
    /// 外部系统播放器偏好：auto / iina / vlc / mpv / quicktime。
    #[serde(default = "default_auto")]
    pub external_player: String,
}

impl Default for PlayerSettings {
    fn default() -> Self {
        Self {
            render_backend: default_render_backend(),
            hdr_passthrough: true,
            hardware_accel: true,
            deband_level: default_off(),
            sharpen_level: default_off(),
            night_mode: false,
            audio_passthrough: false,
            audio_exclusive: false,
            audio_device: default_auto(),
            external_player: default_auto(),
        }
    }
}

fn default_true() -> bool {
    true
}

fn default_render_backend() -> String {
    "auto".to_string()
}

fn default_off() -> String {
    "off".to_string()
}

fn default_auto() -> String {
    "auto".to_string()
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct WindowSettings {
    #[serde(default = "default_window_width")]
    pub width: u32,
    #[serde(default = "default_window_height")]
    pub height: u32,
    #[serde(default = "default_true")]
    pub remember_size: bool,
    #[serde(default)]
    pub minimize_to_tray: bool,
}

fn default_window_width() -> u32 {
    1400
}

fn default_window_height() -> u32 {
    900
}

impl Default for WindowSettings {
    fn default() -> Self {
        Self {
            width: default_window_width(),
            height: default_window_height(),
            remember_size: true,
            minimize_to_tray: false,
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct Settings {
    #[serde(default)]
    pub server: ServerSettings,
    #[serde(default)]
    pub player: PlayerSettings,
    #[serde(default)]
    pub window: WindowSettings,
}

impl Settings {
    pub fn config_path() -> Result<PathBuf> {
        let mut path = dirs::config_dir().context("无法获取系统配置目录")?;
        path.push("nowen-video");
        fs::create_dir_all(&path).context("无法创建配置目录")?;
        path.push("settings.json");
        Ok(path)
    }

    pub fn load() -> Result<Self> {
        let path = Self::config_path()?;
        if !path.exists() {
            let settings = Self::default();
            settings.save()?;
            return Ok(settings);
        }

        let content = fs::read_to_string(&path).context("读取设置文件失败")?;
        serde_json::from_str(&content).context("解析设置文件失败")
    }

    pub fn save(&self) -> Result<()> {
        let path = Self::config_path()?;
        let content = serde_json::to_string_pretty(self).context("序列化设置失败")?;
        fs::write(path, content).context("写入设置文件失败")?;
        Ok(())
    }
}
