//! macOS Desktop Player Surface（App-Owned 底层 OpenGL + libmpv Render API）。
//!
//! 彻底取代旧版“mpv 自建上层浮窗 + 遍历查找窗口”的模式：
//! 1. 由宿主自己创建一个无边框、无阴影、鼠标穿透的纯 Cocoa `NSWindow` 与 `NSOpenGLContext`，
//!    以 `NSWindowBelow` 挂载在透明 Tauri 主窗口正下方；
//! 2. 专属渲染线程通过 libmpv Render API (`vo=libmpv`) 将视频帧绘制到 OpenGL framebuffer；
//! 3. 所有 React 控制条、弹幕、弹窗、音轨/字幕/倍速面板自然叠加在透明 WebView 上方，
//!    不再遮挡 UI、不再随控制栏显隐缩放跳动，也永远不会误抓系统窗口（如 NSToolbarFullScreenWindow）。

use anyhow::{anyhow, Context, Result};
#[cfg(feature = "embed-mpv")]
use libmpv2_sys as mpv;
use std::ffi::{c_char, c_void};
use std::ptr::null_mut;
use std::sync::{
    mpsc::{self, Receiver, Sender},
    Arc, Condvar, Mutex, OnceLock,
};
use std::thread::{self, JoinHandle};
use std::time::Duration;
use tauri::{AppHandle, Manager};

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

struct SurfaceInner {
    /// 宿主创建的底层 NSWindow 地址（仅在主线程访问）
    surface_ns: usize,
    /// contentView 地址（仅在主线程访问）
    content_view: usize,
    /// NSOpenGLContext 地址（跨线程操作受 CGLLockContext 保护）
    gl_ctx: usize,
    /// CGLContextObj 锁句柄
    cgl_ctx: usize,
    tx: Sender<SurfaceCommand>,
    wake: Arc<WakeState>,
    thread: Mutex<Option<JoinHandle<()>>>,
}

#[derive(Clone)]
pub struct PlayerSurface {
    inner: Arc<SurfaceInner>,
}

impl std::fmt::Debug for PlayerSurface {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("MacPlayerSurface")
            .finish_non_exhaustive()
    }
}

impl PlayerSurface {
    #[cfg(feature = "embed-mpv")]
    pub(crate) fn attach_renderer(&self, mpv_handle: *mut mpv::mpv_handle) -> Result<()> {
        if mpv_handle.is_null() {
            return Err(anyhow!("Player Core mpv handle 为空"));
        }
        let (reply_tx, reply_rx) = mpsc::sync_channel(1);
        self.send(SurfaceCommand::AttachRenderer {
            mpv_handle: mpv_handle as usize,
            reply: reply_tx,
        })?;
        match reply_rx.recv_timeout(Duration::from_secs(5)) {
            Ok(Ok(())) => Ok(()),
            Ok(Err(error)) => Err(anyhow!(error)),
            Err(error) => Err(anyhow!("等待 macOS Render API 初始化超时: {}", error)),
        }
    }

    #[cfg(feature = "embed-mpv")]
    pub(crate) fn detach_renderer(&self) {
        let (reply_tx, reply_rx) = mpsc::sync_channel(1);
        if let Err(error) = self.send(SurfaceCommand::DetachRenderer {
            reply: Some(reply_tx),
        }) {
            log::warn!("请求释放 macOS Render Context 失败: {}", error);
            return;
        }
        if let Err(error) = reply_rx.recv_timeout(Duration::from_secs(5)) {
            log::warn!("等待 macOS Render Context 释放超时: {}", error);
        }
    }

    fn send(&self, command: SurfaceCommand) -> Result<()> {
        self.inner
            .tx
            .send(command)
            .map_err(|error| anyhow!("macOS Player Surface 渲染线程不可用: {}", error))?;
        self.inner.wake.wake();
        Ok(())
    }

    fn shutdown(&self, main_ns: Option<*mut c_void>) {
        let _ = self.send(SurfaceCommand::Shutdown);
        if let Ok(mut thread) = self.inner.thread.lock() {
            if let Some(handle) = thread.take() {
                let _ = handle.join();
            }
        }
        unsafe {
            let surface_ns = self.inner.surface_ns as *mut c_void;
            let gl_ctx = self.inner.gl_ctx as *mut c_void;
            let cgl_ctx = self.inner.cgl_ctx as *mut c_void;
            if let Some(main) = main_ns {
                if !main.is_null() && !surface_ns.is_null() {
                    msg_set_ptr(main, sel_bytes(b"removeChildWindow:\0"), surface_ns);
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

#[inline]
fn sel_bytes(s: &[u8]) -> &[u8] {
    s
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

/// 在主线程创建 App-Owned 底层渲染窗口与 OpenGL 上下文。
pub fn ensure(app: &AppHandle) -> Result<PlayerSurface> {
    let mut slot = surface_slot()
        .lock()
        .map_err(|_| anyhow!("macOS Player Surface 状态锁已损坏"))?;
    if let Some(surface) = slot.as_ref() {
        return Ok(surface.clone());
    }

    let main = app
        .get_webview_window("main")
        .ok_or_else(|| anyhow!("找不到主窗口"))?;
    let main_ns = main.ns_window().context("获取主窗口 NSWindow 失败")?;

    let (surface_ns, content_view, gl_ctx, cgl_ctx) = unsafe { create_cocoa_surface(main_ns)? };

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
        .context("创建 macOS Player Render 线程失败")?;

    let surface = PlayerSurface {
        inner: Arc::new(SurfaceInner {
            surface_ns: surface_ns as usize,
            content_view: content_view as usize,
            gl_ctx: gl_ctx_addr,
            cgl_ctx: cgl_ctx_addr,
            tx,
            wake,
            thread: Mutex::new(Some(thread)),
        }),
    };
    *slot = Some(surface.clone());
    log::info!("macOS App-Owned Render Surface 初始化完成");
    Ok(surface)
}

unsafe fn create_cocoa_surface(
    main_ns: *mut c_void,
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

    // 初始保持隐藏，待 sync_bounds(visible=true) 时再挂载在主窗口下方并显示。
    let _ = main_ns;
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
    let layout = layout_slot()
        .lock()
        .map_err(|_| anyhow!("macOS Player Surface 布局锁已损坏"))?
        .as_ref()
        .copied();
    let Some(layout) = layout else {
        return Ok(());
    };
    let app_for_main = app.clone();
    app.run_on_main_thread(move || {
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
    let surface_ns = surface.inner.surface_ns as *mut c_void;
    let content_view = surface.inner.content_view as *mut c_void;
    let gl_ctx = surface.inner.gl_ctx as *mut c_void;
    let cgl_ctx = surface.inner.cgl_ctx as *mut c_void;

    unsafe {
        if !should_show {
            msg_set_ptr(main_ns, b"removeChildWindow:\0", surface_ns);
            msg_set_ptr(surface_ns, b"orderOut:\0", null_mut());
            let _ = surface.send(SurfaceCommand::SetViewport(ViewportState {
                width: layout.width,
                height: layout.height,
                visible: false,
            }));
            return Ok(());
        }

        let main_frame = get_rect(main_ns, b"frame\0");
        let content_rect = get_rect_for_rect(main_ns, b"contentRectForFrameRect:\0", main_frame);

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

        // 确保 Surface 紧贴在主窗口正下方并随主窗口处于同一层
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

        let _ = surface.send(SurfaceCommand::SetViewport(ViewportState {
            width: backing_w,
            height: backing_h,
            visible: true,
        }));

        log::debug!(
            "macos surface: content=({:.0},{:.0} {:.0}x{:.0}) target=({:.0},{:.0} {:.0}x{:.0}) backing={}x{}",
            content_rect.origin.x,
            content_rect.origin.y,
            content_rect.size.width,
            content_rect.size.height,
            target_rect.origin.x,
            target_rect.origin.y,
            target_rect.size.width,
            target_rect.size.height,
            backing_w,
            backing_h
        );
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
        log::info!("macOS App-Owned Render Surface 已销毁");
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
                // 释放后将背景清黑，避免残留上一部影片最后一帧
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
    // macOS RTLD_DEFAULT = (void *)-2
    dlsym(-2isize as *mut c_void, name)
}
