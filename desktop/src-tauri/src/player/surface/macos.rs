//! macOS Desktop Player Surface（双后端：优先 `gpu-next` Metal/MoltenVK EDR + 兼容 OpenGL Render API 回退）。
//!
//! 两种模式均保持“透明 Tauri 主窗口在上、原生视频层在 `NSWindowBelow` 正下方”的统一体验，
//! 确保弹幕、倍速、字幕选单与控制条全部透明叠加在视频上方，零画面跳动、零遮挡：
//!
//! - `SurfaceMode::GpuNext`（默认优先）：
//!   由 `libmpv` 的 `vo=gpu-next` + `gpu-api=vulkan` + `gpu-context=macvk` 创建硬件 Metal/MoltenVK
//!   表面（支持真 10-bit / EDR XDR HDR 输出、杜比视界与零拷贝/低开销 VideoToolbox 硬解）。
//!   宿主通过严格特征（`swift.Window` / `MacWindow` 类名或唯一窗口标题，零通用 fallback）锁定
//!   该窗口并挂载在主窗口正下方（`NSWindowBelow`），同时在主线程刷新 `CAMetalLayer` 的 EDR 标志，
//!   彻底杜绝历史误抓系统窗口（如 NSToolbarFullScreenWindow）与 EDR 首帧不点亮竞态。
//!
//! - `SurfaceMode::CompatOpenGL`（自动/手动兜底）：
//!   宿主自建无边框 `NSWindow` + `NSOpenGLContext`，专属渲染线程驱动 `vo=libmpv` Render API。

use super::SurfaceMode;
use anyhow::{anyhow, Context, Result};
#[cfg(feature = "embed-mpv")]
use libmpv2_sys as mpv;
use std::ffi::{c_char, c_void, CStr};
use std::ptr::null_mut;
use std::sync::{
    mpsc::{self, Receiver, Sender},
    Arc, Condvar, Mutex, OnceLock,
};
use std::thread::{self, JoinHandle};
use std::time::Duration;
use tauri::{AppHandle, Manager};

pub const MPV_GPUNEXT_WINDOW_TITLE: &str = "NowenVideoGpuNextSurface";

#[cfg(feature = "embed-mpv")]
const RENDER_PARAM_INVALID: u32 = 0;
#[cfg(feature = "embed-mpv")]
const RENDER_PARAM_API_TYPE: u32 = 1;
#[cfg(feature = "embed-mpv")]
const RENDER_PARAM_OPENGL_INIT_PARAMS: u32 = 2;
#[cfg(feature = "embed-mpv")]
const RENDER_PARAM_OPENGL_FBO: u32 = 3;
#[cfg(feature = "embed-mpv")]
const RENDER_PARAM_FLIP_Y: u32 = 4;

// Cocoa / NSOpenGL 常量
const NS_BACKING_STORE_BUFFERED: usize = 2;
const NS_WINDOW_BELOW: isize = -1;
const NS_WINDOW_COLLECTION_FULL_SCREEN_AUXILIARY: usize = 1 << 8;
const NS_WINDOW_COLLECTION_IGNORES_CYCLE: usize = 1 << 6;
const NS_OPENGL_PFA_DOUBLE_BUFFER: u32 = 5;
const NS_OPENGL_PFA_COLOR_SIZE: u32 = 8;
const NS_OPENGL_PFA_ALPHA_SIZE: u32 = 11;
const NS_OPENGL_PFA_ACCELERATED: u32 = 73;
const NS_OPENGL_PFA_OPENGL_PROFILE: u32 = 99;
const NS_OPENGL_PROFILE_VERSION_3_2_CORE: u32 = 0x3200;
const NS_OPENGL_CP_SWAP_INTERVAL: isize = 222;
const GL_COLOR_BUFFER_BIT: u32 = 0x0000_4000;
const RTLD_LAZY: i32 = 0x1;

#[repr(C)]
#[derive(Debug, Clone, Copy, Default)]
struct NSPoint {
    x: f64,
    y: f64,
}

#[repr(C)]
#[derive(Debug, Clone, Copy, Default)]
struct NSSize {
    width: f64,
    height: f64,
}

#[repr(C)]
#[derive(Debug, Clone, Copy, Default)]
struct NSRect {
    origin: NSPoint,
    size: NSSize,
}

#[link(name = "objc")]
extern "C" {
    fn objc_getClass(name: *const c_char) -> *mut c_void;
    fn sel_registerName(name: *const c_char) -> *const c_void;
    fn object_getClassName(obj: *mut c_void) -> *const c_char;
    fn objc_msgSend();
    #[cfg(target_arch = "x86_64")]
    fn objc_msgSend_stret();
}

#[link(name = "OpenGL", kind = "framework")]
extern "C" {
    fn CGLLockContext(ctx: *mut c_void) -> i32;
    fn CGLUnlockContext(ctx: *mut c_void) -> i32;
    fn glClearColor(red: f32, green: f32, blue: f32, alpha: f32);
    fn glClear(mask: u32);
    fn glViewport(x: i32, y: i32, width: i32, height: i32);
}

extern "C" {
    fn dlopen(filename: *const c_char, flag: i32) -> *mut c_void;
    fn dlsym(handle: *mut c_void, symbol: *const c_char) -> *mut c_void;
}

unsafe fn sel(name: &[u8]) -> *const c_void {
    sel_registerName(name.as_ptr() as *const c_char)
}

unsafe fn cls(name: &[u8]) -> *mut c_void {
    objc_getClass(name.as_ptr() as *const c_char)
}

unsafe fn msg_void(obj: *mut c_void, s: &[u8]) {
    let f: unsafe extern "C" fn(*mut c_void, *const c_void) =
        std::mem::transmute(objc_msgSend as *const c_void);
    f(obj, sel(s));
}

unsafe fn msg_void_ptr(obj: *mut c_void, s: &[u8]) -> *mut c_void {
    let f: unsafe extern "C" fn(*mut c_void, *const c_void) -> *mut c_void =
        std::mem::transmute(objc_msgSend as *const c_void);
    f(obj, sel(s))
}

unsafe fn msg_usize(obj: *mut c_void, s: &[u8]) -> usize {
    let f: unsafe extern "C" fn(*mut c_void, *const c_void) -> usize =
        std::mem::transmute(objc_msgSend as *const c_void);
    f(obj, sel(s))
}

unsafe fn msg_bool_with_sel(obj: *mut c_void, s: &[u8], arg: *const c_void) -> bool {
    let f: unsafe extern "C" fn(*mut c_void, *const c_void, *const c_void) -> i8 =
        std::mem::transmute(objc_msgSend as *const c_void);
    f(obj, sel(s), arg) != 0
}

unsafe fn msg_set_ptr(obj: *mut c_void, s: &[u8], val: *mut c_void) {
    let f: unsafe extern "C" fn(*mut c_void, *const c_void, *mut c_void) =
        std::mem::transmute(objc_msgSend as *const c_void);
    f(obj, sel(s), val);
}

unsafe fn msg_set_bool(obj: *mut c_void, s: &[u8], val: bool) {
    let f: unsafe extern "C" fn(*mut c_void, *const c_void, i8) =
        std::mem::transmute(objc_msgSend as *const c_void);
    f(obj, sel(s), if val { 1 } else { 0 });
}

unsafe fn msg_set_usize(obj: *mut c_void, s: &[u8], val: usize) {
    let f: unsafe extern "C" fn(*mut c_void, *const c_void, usize) =
        std::mem::transmute(objc_msgSend as *const c_void);
    f(obj, sel(s), val);
}

unsafe fn msg_set_size(obj: *mut c_void, s: &[u8], val: NSSize) {
    let f: unsafe extern "C" fn(*mut c_void, *const c_void, NSSize) =
        std::mem::transmute(objc_msgSend as *const c_void);
    f(obj, sel(s), val);
}

unsafe fn get_rect(obj: *mut c_void, s: &[u8]) -> NSRect {
    #[cfg(target_arch = "x86_64")]
    {
        let mut rect = NSRect::default();
        let f: unsafe extern "C" fn(*mut NSRect, *mut c_void, *const c_void) =
            std::mem::transmute(objc_msgSend_stret as *const c_void);
        f(&mut rect, obj, sel(s));
        rect
    }
    #[cfg(not(target_arch = "x86_64"))]
    {
        let f: unsafe extern "C" fn(*mut c_void, *const c_void) -> NSRect =
            std::mem::transmute(objc_msgSend as *const c_void);
        f(obj, sel(s))
    }
}

unsafe fn get_rect_for_rect(obj: *mut c_void, s: &[u8], input: NSRect) -> NSRect {
    #[cfg(target_arch = "x86_64")]
    {
        let mut rect = NSRect::default();
        let f: unsafe extern "C" fn(*mut NSRect, *mut c_void, *const c_void, NSRect) =
            std::mem::transmute(objc_msgSend_stret as *const c_void);
        f(&mut rect, obj, sel(s), input);
        rect
    }
    #[cfg(not(target_arch = "x86_64"))]
    {
        let f: unsafe extern "C" fn(*mut c_void, *const c_void, NSRect) -> NSRect =
            std::mem::transmute(objc_msgSend as *const c_void);
        f(obj, sel(s), input)
    }
}

unsafe fn nswindow_title(win: *mut c_void) -> Option<String> {
    let ns_str = msg_void_ptr(win, b"title\0");
    if ns_str.is_null() {
        return None;
    }
    let utf8_fn: unsafe extern "C" fn(*mut c_void, *const c_void) -> *const c_char =
        std::mem::transmute(objc_msgSend as *const c_void);
    let cstr = utf8_fn(ns_str, sel(b"UTF8String\0"));
    if cstr.is_null() {
        return None;
    }
    Some(CStr::from_ptr(cstr).to_string_lossy().into_owned())
}

/// 严格定位 libmpv `macvk` 原生 Metal 窗口。
///
/// 绝不使用任何通用 fallback，只匹配确切的 mpv Swift 窗口类名或本项目唯一专属标题，
/// 彻底避免误抓系统辅助窗口（如 NSToolbarFullScreenWindow、Popover、Menu 等）。
unsafe fn find_macvk_window(main_ns: *mut c_void) -> *mut c_void {
    let ns_app_cls = cls(b"NSApplication\0");
    if ns_app_cls.is_null() {
        return null_mut();
    }
    let shared_app = msg_void_ptr(ns_app_cls, b"sharedApplication\0");
    if shared_app.is_null() {
        return null_mut();
    }
    let windows = msg_void_ptr(shared_app, b"windows\0");
    if windows.is_null() {
        return null_mut();
    }
    let count = msg_usize(windows, b"count\0");
    let obj_at: unsafe extern "C" fn(*mut c_void, *const c_void, usize) -> *mut c_void =
        std::mem::transmute(objc_msgSend as *const c_void);

    for i in 0..count {
        let win = obj_at(windows, sel(b"objectAtIndex:\0"), i);
        if win.is_null() || win == main_ns {
            continue;
        }
        let cls_cstr = object_getClassName(win);
        if cls_cstr.is_null() {
            continue;
        }
        let cls_name = CStr::from_ptr(cls_cstr).to_string_lossy();
        if cls_name.contains("_TtC5swift6Window")
            || cls_name.contains("swift.Window")
            || cls_name.contains("MacWindow")
        {
            return win;
        }
        if let Some(title) = nswindow_title(win) {
            if title == MPV_GPUNEXT_WINDOW_TITLE {
                return win;
            }
        }
    }
    null_mut()
}

/// 在主线程刷新 `CAMetalLayer` / `swift.MetalLayer` 的 EDR（Extended Dynamic Range）状态，
/// 避免 MoltenVK 后台线程修改 HDR 元数据时缺少主线程 `CATransaction` 提交导致首帧不亮 XDR HDR；
/// 同时保留 mpv 对 SDR/HDR 的自动判定，不会在 SDR 片源上强行拉亮 EDR。
unsafe fn nudge_metal_edr_layers(view: *mut c_void, depth: u8) {
    if view.is_null() || depth > 5 {
        return;
    }
    let layer = msg_void_ptr(view, b"layer\0");
    if !layer.is_null() {
        let cls_cstr = object_getClassName(layer);
        if !cls_cstr.is_null() {
            let cls_name = CStr::from_ptr(cls_cstr).to_string_lossy();
            if cls_name.contains("MetalLayer") {
                let get_sel = sel(b"wantsExtendedDynamicRangeContent\0");
                let set_sel = sel(b"setWantsExtendedDynamicRangeContent:\0");
                if msg_bool_with_sel(layer, b"respondsToSelector:\0", get_sel)
                    && msg_bool_with_sel(layer, b"respondsToSelector:\0", set_sel)
                {
                    let getter: unsafe extern "C" fn(*mut c_void, *const c_void) -> i8 =
                        std::mem::transmute(objc_msgSend as *const c_void);
                    let wants_edr = getter(layer, get_sel) != 0;
                    if wants_edr {
                        msg_set_bool(layer, b"setWantsExtendedDynamicRangeContent:\0", true);
                        msg_set_bool(view, b"setNeedsDisplay:\0", true);
                    }
                }
            }
        }
    }
    let subviews = msg_void_ptr(view, b"subviews\0");
    if subviews.is_null() {
        return;
    }
    let count = msg_usize(subviews, b"count\0");
    let obj_at: unsafe extern "C" fn(*mut c_void, *const c_void, usize) -> *mut c_void =
        std::mem::transmute(objc_msgSend as *const c_void);
    for i in 0..count {
        let child = obj_at(subviews, sel(b"objectAtIndex:\0"), i);
        nudge_metal_edr_layers(child, depth + 1);
    }
}

#[derive(Debug, Clone, Copy, Default)]
struct SurfaceLayout {
    x: i32,
    y: i32,
    width: u32,
    height: u32,
    visible: bool,
}

#[derive(Debug, Clone, Copy, Default)]
struct ViewportState {
    width: u32,
    height: u32,
    visible: bool,
}

#[derive(Default)]
struct WakeState {
    pending: Mutex<bool>,
    condvar: Condvar,
}

impl WakeState {
    fn wake(&self) {
        if let Ok(mut pending) = self.pending.lock() {
            *pending = true;
            self.condvar.notify_one();
        }
    }

    fn wait_for_work(&self) {
        if let Ok(pending) = self.pending.lock() {
            if !*pending {
                let _ = self
                    .condvar
                    .wait_timeout(pending, Duration::from_millis(16));
            }
        }
    }

    fn take_pending(&self) -> bool {
        match self.pending.lock() {
            Ok(mut pending) => {
                let value = *pending;
                *pending = false;
                value
            }
            Err(_) => true,
        }
    }
}

enum SurfaceCommand {
    SetViewport(ViewportState),
    #[cfg(feature = "embed-mpv")]
    AttachRenderer {
        mpv_handle: usize,
        reply: mpsc::SyncSender<std::result::Result<(), String>>,
    },
    #[cfg(feature = "embed-mpv")]
    DetachRenderer {
        reply: Option<mpsc::SyncSender<()>>,
    },
    Shutdown,
}

struct OpenGLSurfaceInner {
    surface_ns: usize,
    content_view: usize,
    gl_ctx: usize,
    cgl_ctx: usize,
    tx: Sender<SurfaceCommand>,
    wake: Arc<WakeState>,
    thread: Mutex<Option<JoinHandle<()>>>,
}

enum SurfaceBackend {
    GpuNextMacVk,
    CompatOpenGL(Arc<OpenGLSurfaceInner>),
}

#[derive(Clone)]
pub struct PlayerSurface {
    backend: Arc<SurfaceBackend>,
}

impl std::fmt::Debug for PlayerSurface {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("MacPlayerSurface")
            .field("mode", &self.mode())
            .finish()
    }
}

impl PlayerSurface {
    pub fn mode(&self) -> SurfaceMode {
        match self.backend.as_ref() {
            SurfaceBackend::GpuNextMacVk => SurfaceMode::GpuNext,
            SurfaceBackend::CompatOpenGL(_) => SurfaceMode::CompatOpenGL,
        }
    }

    #[cfg(feature = "embed-mpv")]
    pub(crate) fn attach_renderer(&self, mpv_handle: *mut mpv::mpv_handle) -> Result<()> {
        let SurfaceBackend::CompatOpenGL(inner) = self.backend.as_ref() else {
            return Ok(());
        };
        if mpv_handle.is_null() {
            return Err(anyhow!("Player Core mpv handle 为空"));
        }
        let (reply_tx, reply_rx) = mpsc::sync_channel(1);
        send_gl(
            inner,
            SurfaceCommand::AttachRenderer {
                mpv_handle: mpv_handle as usize,
                reply: reply_tx,
            },
        )?;
        match reply_rx.recv_timeout(Duration::from_secs(5)) {
            Ok(Ok(())) => Ok(()),
            Ok(Err(error)) => Err(anyhow!(error)),
            Err(error) => Err(anyhow!("等待 macOS Render API 初始化超时: {}", error)),
        }
    }

    #[cfg(feature = "embed-mpv")]
    pub(crate) fn detach_renderer(&self) {
        let SurfaceBackend::CompatOpenGL(inner) = self.backend.as_ref() else {
            return;
        };
        let (reply_tx, reply_rx) = mpsc::sync_channel(1);
        if let Err(error) = send_gl(
            inner,
            SurfaceCommand::DetachRenderer {
                reply: Some(reply_tx),
            },
        ) {
            log::warn!("请求释放 macOS Render Context 失败: {}", error);
            return;
        }
        if let Err(error) = reply_rx.recv_timeout(Duration::from_secs(5)) {
            log::warn!("等待 macOS Render Context 释放超时: {}", error);
        }
    }

    fn shutdown(&self, main_ns: Option<*mut c_void>) {
        match self.backend.as_ref() {
            SurfaceBackend::GpuNextMacVk => {
                if let Some(main) = main_ns {
                    if !main.is_null() {
                        unsafe {
                            let mpv_win = find_macvk_window(main);
                            if !mpv_win.is_null() {
                                msg_set_ptr(main, b"removeChildWindow:\0", mpv_win);
                                msg_set_ptr(mpv_win, b"orderOut:\0", null_mut());
                            }
                        }
                    }
                }
            }
            SurfaceBackend::CompatOpenGL(inner) => {
                let _ = send_gl(inner, SurfaceCommand::Shutdown);
                if let Ok(mut thread) = inner.thread.lock() {
                    if let Some(handle) = thread.take() {
                        let _ = handle.join();
                    }
                }
                unsafe {
                    let surface_ns = inner.surface_ns as *mut c_void;
                    let gl_ctx = inner.gl_ctx as *mut c_void;
                    let cgl_ctx = inner.cgl_ctx as *mut c_void;
                    if let Some(main) = main_ns {
                        if !main.is_null() && !surface_ns.is_null() {
                            msg_set_ptr(main, b"removeChildWindow:\0", surface_ns);
                        }
                    }
                    if !gl_ctx.is_null() {
                        if !cgl_ctx.is_null() {
                            CGLLockContext(cgl_ctx);
                        }
                        msg_void(gl_ctx, b"clearDrawable\0");
                        if !cgl_ctx.is_null() {
                            CGLUnlockContext(cgl_ctx);
                        }
                        msg_void(gl_ctx, b"release\0");
                    }
                    if !surface_ns.is_null() {
                        msg_set_ptr(surface_ns, b"orderOut:\0", null_mut());
                        msg_void(surface_ns, b"close\0");
                        msg_void(surface_ns, b"release\0");
                    }
                }
            }
        }
    }
}

fn send_gl(inner: &OpenGLSurfaceInner, command: SurfaceCommand) -> Result<()> {
    inner
        .tx
        .send(command)
        .map_err(|error| anyhow!("macOS OpenGL Surface 渲染线程不可用: {}", error))?;
    inner.wake.wake();
    Ok(())
}

static SURFACE: OnceLock<Mutex<Option<PlayerSurface>>> = OnceLock::new();
static LAST_LAYOUT: OnceLock<Mutex<Option<SurfaceLayout>>> = OnceLock::new();
static OPENGL_LIB: OnceLock<usize> = OnceLock::new();

fn surface_slot() -> &'static Mutex<Option<PlayerSurface>> {
    SURFACE.get_or_init(|| Mutex::new(None))
}

fn layout_slot() -> &'static Mutex<Option<SurfaceLayout>> {
    LAST_LAYOUT.get_or_init(|| Mutex::new(None))
}

fn opengl_handle() -> *mut c_void {
    *OPENGL_LIB.get_or_init(|| unsafe {
        let path = b"/System/Library/Frameworks/OpenGL.framework/OpenGL\0";
        dlopen(path.as_ptr() as *const c_char, RTLD_LAZY) as usize
    }) as *mut c_void
}

/// 在主线程准备指定模式的 macOS 底层 Surface。若当前已有不同模式实例则先自动销毁切换。
pub fn ensure_with_mode(app: &AppHandle, mode: SurfaceMode) -> Result<PlayerSurface> {
    let mut slot = surface_slot()
        .lock()
        .map_err(|_| anyhow!("macOS Player Surface 状态锁已损坏"))?;
    if let Some(existing) = slot.as_ref() {
        if existing.mode() == mode {
            return Ok(existing.clone());
        }
        let main_ns = app
            .get_webview_window("main")
            .and_then(|win| win.ns_window().ok());
        existing.shutdown(main_ns);
        *slot = None;
    }

    match mode {
        SurfaceMode::GpuNext => {
            let surface = PlayerSurface {
                backend: Arc::new(SurfaceBackend::GpuNextMacVk),
            };
            *slot = Some(surface.clone());
            log::info!("macOS Player Surface 就绪: gpu-next (macvk / Metal EDR)");
            Ok(surface)
        }
        SurfaceMode::CompatOpenGL => {
            let main = app
                .get_webview_window("main")
                .ok_or_else(|| anyhow!("找不到主窗口"))?;
            let main_ns = main.ns_window().context("获取主窗口 NSWindow 失败")?;
            let (surface_ns, content_view, gl_ctx, cgl_ctx) =
                unsafe { create_cocoa_opengl_surface(main_ns)? };

            let (tx, rx) = mpsc::channel();
            let wake = Arc::new(WakeState::default());
            let thread_wake = Arc::clone(&wake);
            let gl_ctx_addr = gl_ctx as usize;
            let cgl_ctx_addr = cgl_ctx as usize;

            let thread = thread::Builder::new()
                .name("player-render-macos".into())
                .spawn(move || {
                    let mut renderer = RenderThread::new(
                        gl_ctx_addr as *mut c_void,
                        cgl_ctx_addr as *mut c_void,
                        thread_wake,
                    );
                    renderer.run(rx);
                })
                .context("创建 macOS OpenGL Render 线程失败")?;

            let surface = PlayerSurface {
                backend: Arc::new(SurfaceBackend::CompatOpenGL(Arc::new(
                    OpenGLSurfaceInner {
                        surface_ns: surface_ns as usize,
                        content_view: content_view as usize,
                        gl_ctx: gl_ctx_addr,
                        cgl_ctx: cgl_ctx_addr,
                        tx,
                        wake,
                        thread: Mutex::new(Some(thread)),
                    },
                ))),
            };
            *slot = Some(surface.clone());
            log::info!("macOS Player Surface 就绪: OpenGL Render API 兼容模式");
            Ok(surface)
        }
    }
}

unsafe fn create_cocoa_opengl_surface(
    _main_ns: *mut c_void,
) -> Result<(*mut c_void, *mut c_void, *mut c_void, *mut c_void)> {
    let ns_window_cls = cls(b"NSWindow\0");
    if ns_window_cls.is_null() {
        return Err(anyhow!("找不到 NSWindow 类"));
    }

    let initial_rect = NSRect {
        origin: NSPoint { x: 0.0, y: 0.0 },
        size: NSSize {
            width: 16.0,
            height: 16.0,
        },
    };
    let alloc_win = msg_void_ptr(ns_window_cls, b"alloc\0");
    let init_win: unsafe extern "C" fn(
        *mut c_void,
        *const c_void,
        NSRect,
        usize,
        usize,
        i8,
    ) -> *mut c_void = std::mem::transmute(objc_msgSend as *const c_void);
    let surface_ns = init_win(
        alloc_win,
        sel(b"initWithContentRect:styleMask:backing:defer:\0"),
        initial_rect,
        0,
        NS_BACKING_STORE_BUFFERED,
        0,
    );
    if surface_ns.is_null() {
        return Err(anyhow!("创建底层 NSWindow 失败"));
    }

    msg_set_bool(surface_ns, b"setReleasedWhenClosed:\0", false);
    msg_set_bool(surface_ns, b"setHasShadow:\0", false);
    msg_set_bool(surface_ns, b"setIgnoresMouseEvents:\0", true);
    msg_set_bool(surface_ns, b"setOpaque:\0", true);
    msg_set_usize(
        surface_ns,
        b"setCollectionBehavior:\0",
        NS_WINDOW_COLLECTION_FULL_SCREEN_AUXILIARY | NS_WINDOW_COLLECTION_IGNORES_CYCLE,
    );

    let ns_color_cls = cls(b"NSColor\0");
    if !ns_color_cls.is_null() {
        let black = msg_void_ptr(ns_color_cls, b"blackColor\0");
        if !black.is_null() {
            msg_set_ptr(surface_ns, b"setBackgroundColor:\0", black);
        }
    }

    let content_view = msg_void_ptr(surface_ns, b"contentView\0");
    if content_view.is_null() {
        msg_void(surface_ns, b"close\0");
        msg_void(surface_ns, b"release\0");
        return Err(anyhow!("获取底层 NSWindow contentView 失败"));
    }
    msg_set_bool(content_view, b"setWantsBestResolutionOpenGLSurface:\0", true);

    let pf_cls = cls(b"NSOpenGLPixelFormat\0");
    let init_pf: unsafe extern "C" fn(*mut c_void, *const c_void, *const u32) -> *mut c_void =
        std::mem::transmute(objc_msgSend as *const c_void);

    let attrs_hw: [u32; 9] = [
        NS_OPENGL_PFA_OPENGL_PROFILE,
        NS_OPENGL_PROFILE_VERSION_3_2_CORE,
        NS_OPENGL_PFA_DOUBLE_BUFFER,
        NS_OPENGL_PFA_ACCELERATED,
        NS_OPENGL_PFA_COLOR_SIZE,
        24,
        NS_OPENGL_PFA_ALPHA_SIZE,
        8,
        0,
    ];
    let attrs_fallback: [u32; 8] = [
        NS_OPENGL_PFA_OPENGL_PROFILE,
        NS_OPENGL_PROFILE_VERSION_3_2_CORE,
        NS_OPENGL_PFA_DOUBLE_BUFFER,
        NS_OPENGL_PFA_COLOR_SIZE,
        24,
        NS_OPENGL_PFA_ALPHA_SIZE,
        8,
        0,
    ];

    let mut pf = init_pf(
        msg_void_ptr(pf_cls, b"alloc\0"),
        sel(b"initWithAttributes:\0"),
        attrs_hw.as_ptr(),
    );
    if pf.is_null() {
        pf = init_pf(
            msg_void_ptr(pf_cls, b"alloc\0"),
            sel(b"initWithAttributes:\0"),
            attrs_fallback.as_ptr(),
        );
    }
    if pf.is_null() {
        msg_void(surface_ns, b"close\0");
        msg_void(surface_ns, b"release\0");
        return Err(anyhow!("创建 NSOpenGLPixelFormat 失败"));
    }

    let ctx_cls = cls(b"NSOpenGLContext\0");
    let init_ctx: unsafe extern "C" fn(
        *mut c_void,
        *const c_void,
        *mut c_void,
        *mut c_void,
    ) -> *mut c_void = std::mem::transmute(objc_msgSend as *const c_void);
    let gl_ctx = init_ctx(
        msg_void_ptr(ctx_cls, b"alloc\0"),
        sel(b"initWithFormat:shareContext:\0"),
        pf,
        null_mut(),
    );
    msg_void(pf, b"release\0");

    if gl_ctx.is_null() {
        msg_void(surface_ns, b"close\0");
        msg_void(surface_ns, b"release\0");
        return Err(anyhow!("创建 NSOpenGLContext 失败"));
    }

    msg_set_ptr(gl_ctx, b"setView:\0", content_view);

    let swap_interval: i32 = 1;
    let set_values: unsafe extern "C" fn(*mut c_void, *const c_void, *const i32, isize) =
        std::mem::transmute(objc_msgSend as *const c_void);
    set_values(
        gl_ctx,
        sel(b"setValues:forParameter:\0"),
        &swap_interval,
        NS_OPENGL_CP_SWAP_INTERVAL,
    );

    let cgl_ctx = msg_void_ptr(gl_ctx, b"CGLContextObj\0");
    msg_set_ptr(surface_ns, b"orderOut:\0", null_mut());

    Ok((surface_ns, content_view, gl_ctx, cgl_ctx))
}

pub fn sync_bounds(
    app: &AppHandle,
    x: i32,
    y: i32,
    width: u32,
    height: u32,
    visible: bool,
) -> Result<()> {
    let layout = SurfaceLayout {
        x,
        y,
        width: width.max(1),
        height: height.max(1),
        visible,
    };
    if let Ok(mut last) = layout_slot().lock() {
        *last = Some(layout);
    }
    apply_layout(app, layout)
}

pub fn resync(app: &AppHandle) -> Result<()> {
    let cached_layout = layout_slot()
        .lock()
        .map_err(|_| anyhow!("macOS Player Surface 布局锁已损坏"))?
        .as_ref()
        .copied();
    let app_for_main = app.clone();
    app.run_on_main_thread(move || {
        let layout = match cached_layout {
            Some(l) => l,
            None => {
                // 首帧在前端尚未发来 playerSyncSurface 前，先按主窗口内容区全幅将 gpu-next 窗口压到正下方，避免短暂浮出。
                let Some(main) = app_for_main.get_webview_window("main") else {
                    return;
                };
                let size = main.inner_size().unwrap_or_default();
                SurfaceLayout {
                    x: 0,
                    y: 0,
                    width: size.width.max(1),
                    height: size.height.max(1),
                    visible: true,
                }
            }
        };
        if let Err(error) = apply_layout(&app_for_main, layout) {
            log::debug!("macOS Surface 重同步跳过: {}", error);
        }
    })
    .map_err(|error| anyhow!(error.to_string()))
}

fn apply_layout(app: &AppHandle, layout: SurfaceLayout) -> Result<()> {
    let surface = {
        let slot = surface_slot()
            .lock()
            .map_err(|_| anyhow!("macOS Player Surface 状态锁已损坏"))?;
        match slot.as_ref() {
            Some(surface) => surface.clone(),
            None => return Ok(()),
        }
    };

    let main = app
        .get_webview_window("main")
        .ok_or_else(|| anyhow!("找不到主窗口"))?;
    let scale = main.scale_factor().unwrap_or(1.0).max(1.0);
    let minimized = main.is_minimized().unwrap_or(false);
    let main_visible = main.is_visible().unwrap_or(true);
    let main_ns = main.ns_window().context("获取主窗口 NSWindow 失败")?;
    let should_show = layout.visible && !minimized && main_visible;

    let main_frame = unsafe { get_rect(main_ns, b"frame\0") };
    let content_rect = unsafe { get_rect_for_rect(main_ns, b"contentRectForFrameRect:\0", main_frame) };

    let lx = f64::from(layout.x) / scale;
    let ly = f64::from(layout.y) / scale;
    let lw = f64::from(layout.width.max(1)) / scale;
    let lh = f64::from(layout.height.max(1)) / scale;

    let target_rect = NSRect {
        origin: NSPoint {
            x: content_rect.origin.x + lx,
            y: content_rect.origin.y + content_rect.size.height - ly - lh,
        },
        size: NSSize {
            width: lw.max(1.0),
            height: lh.max(1.0),
        },
    };

    match surface.backend.as_ref() {
        SurfaceBackend::GpuNextMacVk => {
            let hdr_enabled = app
                .try_state::<crate::AppState>()
                .and_then(|s| s.settings.lock().ok().map(|cfg| cfg.player.hdr_passthrough))
                .unwrap_or(true);
            unsafe {
                let mpv_win = find_macvk_window(main_ns);
                if mpv_win.is_null() {
                    log::debug!("macos gpu-next surface: Metal 窗口尚未创建完成，等待下一次同步");
                    return Ok(());
                }

                if msg_usize(mpv_win, b"styleMask\0") != 0 {
                    msg_set_usize(mpv_win, b"setStyleMask:\0", 0);
                }
                msg_set_bool(mpv_win, b"setHasShadow:\0", false);
                msg_set_bool(mpv_win, b"setIgnoresMouseEvents:\0", true);
                msg_set_usize(
                    mpv_win,
                    b"setCollectionBehavior:\0",
                    NS_WINDOW_COLLECTION_FULL_SCREEN_AUXILIARY | NS_WINDOW_COLLECTION_IGNORES_CYCLE,
                );
                msg_set_size(mpv_win, b"setContentAspectRatio:\0", NSSize { width: 0.0, height: 0.0 });
                msg_set_size(mpv_win, b"setAspectRatio:\0", NSSize { width: 0.0, height: 0.0 });
                msg_set_size(mpv_win, b"setResizeIncrements:\0", NSSize { width: 1.0, height: 1.0 });
                msg_set_size(mpv_win, b"setContentMinSize:\0", NSSize { width: 64.0, height: 64.0 });
                msg_set_size(mpv_win, b"setContentMaxSize:\0", NSSize { width: 100000.0, height: 100000.0 });

                if !should_show {
                    msg_set_ptr(main_ns, b"removeChildWindow:\0", mpv_win);
                    msg_set_ptr(mpv_win, b"orderOut:\0", null_mut());
                    return Ok(());
                }

                let set_frame: unsafe extern "C" fn(*mut c_void, *const c_void, NSRect, i8) =
                    std::mem::transmute(objc_msgSend as *const c_void);
                set_frame(mpv_win, sel(b"setFrame:display:\0"), target_rect, 1);

                let parent_win = msg_void_ptr(mpv_win, b"parentWindow\0");
                if parent_win != main_ns {
                    let cls_cstr = object_getClassName(mpv_win);
                    let cls_name = if cls_cstr.is_null() {
                        "<unknown>".to_string()
                    } else {
                        CStr::from_ptr(cls_cstr).to_string_lossy().into_owned()
                    };
                    let add_child: unsafe extern "C" fn(*mut c_void, *const c_void, *mut c_void, isize) =
                        std::mem::transmute(objc_msgSend as *const c_void);
                    add_child(
                        main_ns,
                        sel(b"addChildWindow:ordered:\0"),
                        mpv_win,
                        NS_WINDOW_BELOW,
                    );
                    log::info!(
                        "macOS gpu-next 窗口已挂载至主窗口正下方 (NSWindowBelow): class={}",
                        cls_name
                    );
                }

                // 若 mpv 窗口意外抢占了焦点，立即归还给 Tauri 主窗口以保持快捷键与交互畅通
                let is_key: unsafe extern "C" fn(*mut c_void, *const c_void) -> i8 =
                    std::mem::transmute(objc_msgSend as *const c_void);
                if is_key(mpv_win, sel(b"isKeyWindow\0")) != 0 {
                    msg_void(main_ns, b"makeKeyWindow\0");
                }

                let order_win: unsafe extern "C" fn(*mut c_void, *const c_void, isize, isize) =
                    std::mem::transmute(objc_msgSend as *const c_void);
                let main_num: unsafe extern "C" fn(*mut c_void, *const c_void) -> isize =
                    std::mem::transmute(objc_msgSend as *const c_void);
                let main_window_number = main_num(main_ns, sel(b"windowNumber\0"));
                order_win(
                    mpv_win,
                    sel(b"orderWindow:relativeTo:\0"),
                    NS_WINDOW_BELOW,
                    main_window_number,
                );

                // 确保精确坐标生效，防止系统约束偏移
                let actual = get_rect(mpv_win, b"frame\0");
                if (actual.origin.x - target_rect.origin.x).abs() > 1.0
                    || (actual.origin.y - target_rect.origin.y).abs() > 1.0
                {
                    let set_origin: unsafe extern "C" fn(*mut c_void, *const c_void, NSPoint) =
                        std::mem::transmute(objc_msgSend as *const c_void);
                    set_origin(mpv_win, sel(b"setFrameOrigin:\0"), target_rect.origin);
                    msg_set_size(mpv_win, b"setContentSize:\0", target_rect.size);
                }

                if hdr_enabled {
                    let cv = msg_void_ptr(mpv_win, b"contentView\0");
                    nudge_metal_edr_layers(cv, 0);
                }

                log::debug!(
                    "macos gpu-next surface: target=({:.0},{:.0} {:.0}x{:.0})",
                    target_rect.origin.x,
                    target_rect.origin.y,
                    target_rect.size.width,
                    target_rect.size.height
                );
            }
        }
        SurfaceBackend::CompatOpenGL(inner) => {
            let surface_ns = inner.surface_ns as *mut c_void;
            let content_view = inner.content_view as *mut c_void;
            let gl_ctx = inner.gl_ctx as *mut c_void;
            let cgl_ctx = inner.cgl_ctx as *mut c_void;

            unsafe {
                if !should_show {
                    msg_set_ptr(main_ns, b"removeChildWindow:\0", surface_ns);
                    msg_set_ptr(surface_ns, b"orderOut:\0", null_mut());
                    let _ = send_gl(
                        inner,
                        SurfaceCommand::SetViewport(ViewportState {
                            width: layout.width,
                            height: layout.height,
                            visible: false,
                        }),
                    );
                    return Ok(());
                }

                let set_frame: unsafe extern "C" fn(*mut c_void, *const c_void, NSRect, i8) =
                    std::mem::transmute(objc_msgSend as *const c_void);
                set_frame(surface_ns, sel(b"setFrame:display:\0"), target_rect, 1);

                let parent_win = msg_void_ptr(surface_ns, b"parentWindow\0");
                if parent_win != main_ns {
                    let add_child: unsafe extern "C" fn(*mut c_void, *const c_void, *mut c_void, isize) =
                        std::mem::transmute(objc_msgSend as *const c_void);
                    add_child(
                        main_ns,
                        sel(b"addChildWindow:ordered:\0"),
                        surface_ns,
                        NS_WINDOW_BELOW,
                    );
                }

                let order_win: unsafe extern "C" fn(*mut c_void, *const c_void, isize, isize) =
                    std::mem::transmute(objc_msgSend as *const c_void);
                let main_num: unsafe extern "C" fn(*mut c_void, *const c_void) -> isize =
                    std::mem::transmute(objc_msgSend as *const c_void);
                let main_window_number = main_num(main_ns, sel(b"windowNumber\0"));
                order_win(
                    surface_ns,
                    sel(b"orderWindow:relativeTo:\0"),
                    NS_WINDOW_BELOW,
                    main_window_number,
                );

                let bounds = get_rect(content_view, b"bounds\0");
                let backing = get_rect_for_rect(content_view, b"convertRectToBacking:\0", bounds);
                let backing_w = (backing.size.width.round() as i64).max(1) as u32;
                let backing_h = (backing.size.height.round() as i64).max(1) as u32;

                if !cgl_ctx.is_null() {
                    CGLLockContext(cgl_ctx);
                }
                msg_void(gl_ctx, b"update\0");
                if !cgl_ctx.is_null() {
                    CGLUnlockContext(cgl_ctx);
                }

                let _ = send_gl(
                    inner,
                    SurfaceCommand::SetViewport(ViewportState {
                        width: backing_w,
                        height: backing_h,
                        visible: true,
                    }),
                );
            }
        }
    }

    Ok(())
}

pub fn destroy(app: &AppHandle) -> Result<()> {
    if let Ok(mut layout) = layout_slot().lock() {
        *layout = None;
    }
    let surface = surface_slot()
        .lock()
        .map_err(|_| anyhow!("macOS Player Surface 状态锁已损坏"))?
        .take();
    if let Some(surface) = surface {
        let main_ns = app
            .get_webview_window("main")
            .and_then(|win| win.ns_window().ok());
        surface.shutdown(main_ns);
        log::info!("macOS Player Surface 已销毁 ({:?})", surface.mode());
    }
    Ok(())
}

struct RenderThread {
    gl_ctx: *mut c_void,
    cgl_ctx: *mut c_void,
    viewport: ViewportState,
    force_redraw: bool,
    #[cfg(feature = "embed-mpv")]
    render_context: *mut mpv::mpv_render_context,
    #[cfg(feature = "embed-mpv")]
    callback_ctx: *mut c_void,
    wake: Arc<WakeState>,
}

impl RenderThread {
    fn new(gl_ctx: *mut c_void, cgl_ctx: *mut c_void, wake: Arc<WakeState>) -> Self {
        Self {
            gl_ctx,
            cgl_ctx,
            viewport: ViewportState::default(),
            force_redraw: false,
            #[cfg(feature = "embed-mpv")]
            render_context: null_mut(),
            #[cfg(feature = "embed-mpv")]
            callback_ctx: null_mut(),
            wake,
        }
    }

    fn run(&mut self, rx: Receiver<SurfaceCommand>) {
        let mut running = true;
        while running {
            self.wake.wait_for_work();

            while let Ok(command) = rx.try_recv() {
                match command {
                    SurfaceCommand::SetViewport(vp) => {
                        let changed = self.viewport.width != vp.width
                            || self.viewport.height != vp.height
                            || self.viewport.visible != vp.visible;
                        self.viewport = vp;
                        if changed && vp.visible {
                            self.force_redraw = true;
                        }
                    }
                    #[cfg(feature = "embed-mpv")]
                    SurfaceCommand::AttachRenderer { mpv_handle, reply } => {
                        let result = self.attach_renderer(mpv_handle as *mut mpv::mpv_handle);
                        let _ = reply.send(result.map_err(|error| error.to_string()));
                    }
                    #[cfg(feature = "embed-mpv")]
                    SurfaceCommand::DetachRenderer { reply } => {
                        self.detach_renderer();
                        if let Some(reply) = reply {
                            let _ = reply.send(());
                        }
                    }
                    SurfaceCommand::Shutdown => {
                        running = false;
                        break;
                    }
                }
            }

            let woken = self.wake.take_pending();
            #[cfg(feature = "embed-mpv")]
            if running
                && (woken || self.force_redraw)
                && !self.render_context.is_null()
                && self.viewport.visible
            {
                if let Err(error) = self.render_frame() {
                    log::error!("macOS Player Render API 绘制失败: {}", error);
                }
            }
            #[cfg(not(feature = "embed-mpv"))]
            let _ = woken;
        }

        #[cfg(feature = "embed-mpv")]
        self.detach_renderer();

        unsafe {
            let ctx_cls = cls(b"NSOpenGLContext\0");
            if !ctx_cls.is_null() {
                msg_void(ctx_cls, b"clearCurrentContext\0");
            }
        }
    }

    #[cfg(feature = "embed-mpv")]
    fn attach_renderer(&mut self, mpv_handle: *mut mpv::mpv_handle) -> Result<()> {
        self.detach_renderer();
        if mpv_handle.is_null() {
            return Err(anyhow!("Render API mpv handle 为空"));
        }

        unsafe {
            if !self.cgl_ctx.is_null() {
                CGLLockContext(self.cgl_ctx);
            }
            msg_void(self.gl_ctx, b"makeCurrentContext\0");

            let mut init = mpv::mpv_opengl_init_params {
                get_proc_address: Some(gl_get_proc_address),
                get_proc_address_ctx: null_mut(),
            };
            let mut params = [
                mpv::mpv_render_param {
                    type_: RENDER_PARAM_API_TYPE,
                    data: mpv::MPV_RENDER_API_TYPE_OPENGL.as_ptr() as *mut c_void,
                },
                mpv::mpv_render_param {
                    type_: RENDER_PARAM_OPENGL_INIT_PARAMS,
                    data: &mut init as *mut _ as *mut c_void,
                },
                mpv::mpv_render_param {
                    type_: RENDER_PARAM_INVALID,
                    data: null_mut(),
                },
            ];

            let mut context: *mut mpv::mpv_render_context = null_mut();
            let result =
                mpv::mpv_render_context_create(&mut context, mpv_handle, params.as_mut_ptr());

            if !self.cgl_ctx.is_null() {
                CGLUnlockContext(self.cgl_ctx);
            }

            if result < 0 || context.is_null() {
                return Err(anyhow!(
                    "创建 macOS libmpv Render Context 失败，错误码 {}",
                    result
                ));
            }

            let callback_ctx = Box::into_raw(Box::new(Arc::clone(&self.wake))) as *mut c_void;
            mpv::mpv_render_context_set_update_callback(
                context,
                Some(render_update_callback),
                callback_ctx,
            );
            self.render_context = context;
            self.callback_ctx = callback_ctx;
            self.force_redraw = true;
            self.wake.wake();
        }
        Ok(())
    }

    #[cfg(feature = "embed-mpv")]
    fn detach_renderer(&mut self) {
        unsafe {
            if !self.render_context.is_null() {
                mpv::mpv_render_context_set_update_callback(
                    self.render_context,
                    None,
                    null_mut(),
                );
                if !self.cgl_ctx.is_null() {
                    CGLLockContext(self.cgl_ctx);
                }
                msg_void(self.gl_ctx, b"makeCurrentContext\0");
                mpv::mpv_render_context_free(self.render_context);
                glClearColor(0.0, 0.0, 0.0, 1.0);
                glClear(GL_COLOR_BUFFER_BIT);
                msg_void(self.gl_ctx, b"flushBuffer\0");
                if !self.cgl_ctx.is_null() {
                    CGLUnlockContext(self.cgl_ctx);
                }
                self.render_context = null_mut();
            }
            if !self.callback_ctx.is_null() {
                drop(Box::from_raw(self.callback_ctx as *mut Arc<WakeState>));
                self.callback_ctx = null_mut();
            }
        }
    }

    #[cfg(feature = "embed-mpv")]
    fn render_frame(&mut self) -> Result<()> {
        if self.render_context.is_null() {
            return Ok(());
        }

        let flags = unsafe { mpv::mpv_render_context_update(self.render_context) };
        let has_frame = (flags & u64::from(mpv::mpv_render_update_flag_MPV_RENDER_UPDATE_FRAME)) != 0;
        if !has_frame && !self.force_redraw {
            return Ok(());
        }
        self.force_redraw = false;

        let w = self.viewport.width.max(1) as i32;
        let h = self.viewport.height.max(1) as i32;

        unsafe {
            if !self.cgl_ctx.is_null() {
                CGLLockContext(self.cgl_ctx);
            }
            msg_void(self.gl_ctx, b"makeCurrentContext\0");
            glViewport(0, 0, w, h);

            let mut fbo = mpv::mpv_opengl_fbo {
                fbo: 0,
                w,
                h,
                internal_format: 0,
            };
            let mut flip_y: i32 = 1;
            let mut params = [
                mpv::mpv_render_param {
                    type_: RENDER_PARAM_OPENGL_FBO,
                    data: &mut fbo as *mut _ as *mut c_void,
                },
                mpv::mpv_render_param {
                    type_: RENDER_PARAM_FLIP_Y,
                    data: &mut flip_y as *mut _ as *mut c_void,
                },
                mpv::mpv_render_param {
                    type_: RENDER_PARAM_INVALID,
                    data: null_mut(),
                },
            ];
            let result = mpv::mpv_render_context_render(self.render_context, params.as_mut_ptr());
            if result >= 0 {
                msg_void(self.gl_ctx, b"flushBuffer\0");
            }
            if !self.cgl_ctx.is_null() {
                CGLUnlockContext(self.cgl_ctx);
            }

            if result < 0 {
                return Err(anyhow!("mpv_render_context_render 失败，错误码 {}", result));
            }
            mpv::mpv_render_context_report_swap(self.render_context);
        }
        Ok(())
    }
}

impl Drop for RenderThread {
    fn drop(&mut self) {
        #[cfg(feature = "embed-mpv")]
        self.detach_renderer();
    }
}

#[cfg(feature = "embed-mpv")]
unsafe extern "C" fn render_update_callback(ctx: *mut c_void) {
    if ctx.is_null() {
        return;
    }
    let wake = &*(ctx as *const Arc<WakeState>);
    wake.wake();
}

#[cfg(feature = "embed-mpv")]
unsafe extern "C" fn gl_get_proc_address(_ctx: *mut c_void, name: *const c_char) -> *mut c_void {
    if name.is_null() {
        return null_mut();
    }
    let lib = opengl_handle();
    if !lib.is_null() {
        let ptr = dlsym(lib, name);
        if !ptr.is_null() {
            return ptr;
        }
    }
    dlsym(-2isize as *mut c_void, name)
}
