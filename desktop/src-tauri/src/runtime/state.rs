use std::sync::{
    atomic::{AtomicBool, Ordering},
    Arc, Mutex,
};

use crate::{player, settings, sidecar};

/// 画中画（PiP）独立状态，不再与普通“窗口置顶”混淆。
#[derive(Debug, Default, Clone)]
pub struct PipState {
    pub active: bool,
    pub prev_logical_width: f64,
    pub prev_logical_height: f64,
    pub prev_x: i32,
    pub prev_y: i32,
    pub prev_maximized: bool,
    pub prev_always_on_top: bool,
}

/// 启动阶段/窗口就绪前缓存的文件关联与 Deep Link 事件，避免盲等 sleep 丢事件。
#[derive(Debug, Default, Clone, serde::Serialize)]
pub struct PendingLaunchEvents {
    pub open_files: Vec<String>,
    pub deep_links: Vec<String>,
}

/// Desktop 2.0 全局运行时状态。
pub struct AppState {
    /// Go Media Core sidecar 生命周期管理器。
    pub sidecar: Arc<Mutex<sidecar::SidecarManager>>,
    /// Desktop 2.0 唯一原生 Player Core。
    pub player: Arc<Mutex<player::PlayerManager>>,
    /// 桌面端持久化设置。
    pub settings: Arc<Mutex<settings::Settings>>,
    /// 画中画模式状态与退出前窗口快照。
    pub pip: Arc<Mutex<PipState>>,
    /// 冷启动尚未被前端消费的文件/DeepLink 队列。
    pub pending_launch: Arc<Mutex<PendingLaunchEvents>>,
    /// 防重入清理标志。
    shutdown_flag: Arc<AtomicBool>,
}

impl AppState {
    pub fn new(settings: settings::Settings) -> Self {
        Self {
            sidecar: Arc::new(Mutex::new(sidecar::SidecarManager::new(settings.clone()))),
            player: Arc::new(Mutex::new(player::PlayerManager::new(settings.clone()))),
            settings: Arc::new(Mutex::new(settings)),
            pip: Arc::new(Mutex::new(PipState::default())),
            pending_launch: Arc::new(Mutex::new(PendingLaunchEvents::default())),
            shutdown_flag: Arc::new(AtomicBool::new(false)),
        }
    }

    pub fn mark_shutting_down(&self) -> bool {
        !self.shutdown_flag.swap(true, Ordering::SeqCst)
    }
}
