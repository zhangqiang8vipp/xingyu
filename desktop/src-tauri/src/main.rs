// 星屿节点 · Xingyu Node (desktop client v0)
// - 托盘常驻：关窗口只隐藏，退出走托盘菜单
// - 拉起并守护本机 relay（engine/scripts/xingyu.py up，或打包后的 xingyu-relay.exe）
// - 读取/保存 ~/.xingyu/config.json，一键打开 Web 指挥台

#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use serde::{Deserialize, Serialize};
use std::collections::{HashMap, VecDeque};
use std::io::{BufRead, BufReader, Write};
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};
use tauri::menu::{Menu, MenuItem, PredefinedMenuItem};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::{AppHandle, Emitter, Manager, State};
#[cfg(windows)]
use std::os::windows::process::CommandExt;

#[cfg(windows)]
mod single_instance {
    use std::ffi::c_void;

    type Handle = *mut c_void;

    #[link(name = "kernel32")]
    extern "system" {
        fn CreateMutexW(attrs: *mut c_void, initial_owner: i32, name: *const u16) -> Handle;
        fn GetLastError() -> u32;
        fn CreateEventW(attrs: *mut c_void, manual_reset: i32, initial_state: i32, name: *const u16) -> Handle;
        fn OpenEventW(desired_access: u32, inherit_handle: i32, name: *const u16) -> Handle;
        fn SetEvent(event: Handle) -> i32;
        fn ResetEvent(event: Handle) -> i32;
        fn WaitForSingleObject(handle: Handle, milliseconds: u32) -> u32;
        fn CloseHandle(handle: Handle) -> i32;
    }

    #[link(name = "user32")]
    extern "system" {
        fn FindWindowW(class: *const u16, title: *const u16) -> Handle;
        fn ShowWindow(hwnd: Handle, cmd: i32) -> i32;
        fn SetForegroundWindow(hwnd: Handle) -> i32;
    }

    pub struct Guard(#[allow(dead_code)] Handle);
    // The mutex handle is process-wide and only released when the process exits.
    unsafe impl Send for Guard {}

    const QUIT_EVENT_NAME: &str = "Local\\XingyuNode.Quit.v1";

    pub fn signal_quit() -> bool {
        let name: Vec<u16> = QUIT_EVENT_NAME.encode_utf16().chain(std::iter::once(0)).collect();
        unsafe {
            let h = OpenEventW(0x0002, 0, name.as_ptr()); // EVENT_MODIFY_STATE
            if h.is_null() {
                return false;
            }
            let ok = SetEvent(h) != 0;
            let _ = CloseHandle(h);
            ok
        }
    }

    pub fn wait_for_quit() {
        let name: Vec<u16> = QUIT_EVENT_NAME.encode_utf16().chain(std::iter::once(0)).collect();
        unsafe {
            let h = CreateEventW(std::ptr::null_mut(), 1, 0, name.as_ptr());
            if h.is_null() {
                return;
            }
            let _ = ResetEvent(h);
            let _ = WaitForSingleObject(h, 0xFFFF_FFFF);
            let _ = CloseHandle(h);
        }
    }

    pub fn acquire() -> Option<Guard> {
        let name: Vec<u16> = "Local\\XingyuNode.SingleInstance.v1"
            .encode_utf16()
            .chain(std::iter::once(0))
            .collect();
        unsafe {
            let h = CreateMutexW(std::ptr::null_mut(), 0, name.as_ptr());
            // Fail open on unexpected API errors so an OS quirk never blocks startup.
            if h.is_null() {
                return Some(Guard(h));
            }
            // ERROR_ALREADY_EXISTS = 183: another Xingyu Node instance owns the lock.
            if GetLastError() == 183 {
                return None;
            }
            Some(Guard(h))
        }
    }

    pub fn focus_existing() {
        for title_str in ["星屿 · Xingyu", "星屿节点 · Xingyu Node"] {
            let title: Vec<u16> = title_str
                .encode_utf16()
                .chain(std::iter::once(0))
                .collect();
            unsafe {
                let hwnd = FindWindowW(std::ptr::null(), title.as_ptr());
                if !hwnd.is_null() {
                    ShowWindow(hwnd, 5); // SW_SHOW
                    SetForegroundWindow(hwnd);
                    return;
                }
            }
        }
    }
}

const RUN_KEY: &str = r"HKCU\Software\Microsoft\Windows\CurrentVersion\Run";
const RUN_VALUE: &str = "XingyuNode";
const BUILTIN_ORDER: [&str; 12] = [
    "claude", "claude-us", "codex", "agy", "gemini", "grok", "dsh", "opencode", "qwen", "kimi", "hermes", "openclaw",
];

struct Inner {
    child: Option<Child>,
    logs: VecDeque<String>,
    last_error: Option<String>,
    clis: Option<Vec<CliDto>>,
    local_models: serde_json::Value,
    default_models: serde_json::Value,
    clis_at: Option<Instant>,
    probing: bool,
    autostart: Option<bool>,
    started: Option<Instant>,
}

#[derive(Clone)]
struct AppState(Arc<Mutex<Inner>>);

#[derive(Serialize, Deserialize, Clone)]
struct ProjectDto {
    #[serde(default)]
    room: String,
    #[serde(default)]
    path: String,
    #[serde(default)]
    exists: bool,
}

#[derive(Serialize, Clone)]
struct CliDto {
    name: String,
    ok: bool,
    note: String,
}

#[derive(Serialize)]
struct StateDto {
    hostname: String,
    running: bool,
    node_id: String,
    url: String,
    cockpit_url: String,
    has_pat: bool,
    pat_tail: String,
    projects: Vec<ProjectDto>,
    logs: Vec<String>,
    error: Option<String>,
    autostart: bool,
    version: String,
    runner: String,
    engine_ready: bool,
    clis: Vec<CliDto>,
    local_models: serde_json::Value,
    default_models: serde_json::Value,
    uptime_secs: u64,
    relay_pid: Option<u32>,
}

#[derive(Serialize, Deserialize, Clone, Default)]
struct SessionAgentDto {
    agent: String,
    count: u32,
}

#[derive(Serialize, Deserialize, Clone, Default)]
struct SessionBriefDto {
    agent: String,
    id: String,
    #[serde(default)]
    cwd: String,
    #[serde(default)]
    storage_path: String,
    title: String,
    updated_at: String,
    #[serde(default)]
    snippet: String,
    #[serde(default)]
    message_count: u32,
}

#[derive(Serialize, Deserialize, Clone, Default)]
#[serde(default)]
struct SessionMessageDto {
    role: String,
    text: String,
    time: String,
}

#[derive(Serialize, Deserialize, Clone, Default)]
#[serde(default)]
struct SessionDetailDto {
    agent: String,
    id: String,
    title: String,
    cwd: String,
    created_at: String,
    updated_at: String,
    message_count: u32,
    storage_path: String,
    messages: Vec<SessionMessageDto>,
    truncated: bool,
    has_more_older: bool,
    first_seq: i64,
    indexed: bool,
    resume_command: String,
    error: String,
}

#[derive(Serialize, Deserialize, Clone, Default)]
#[serde(default)]
struct SessionPageDto {
    total: u32,
    page: u32,
    page_size: u32,
    pages: u32,
    has_more: bool,
    has_prev: bool,
    next_cursor: String,
    agents: Vec<SessionAgentDto>,
    sessions: Vec<SessionBriefDto>,
    query_mode: String,
    source: String,
    error: String,
}

#[derive(Serialize, Deserialize, Clone, Default)]
struct SessionOverviewDto {
    #[serde(default)]
    count: u32,
    #[serde(default)]
    agents: Vec<SessionAgentDto>,
    #[serde(default)]
    sessions: Vec<SessionBriefDto>,
}

#[derive(Serialize, Deserialize, Clone)]
struct RoomDto {
    room: String,
    local_path: String,
    source: String, // config | auto | ""
    enabled: bool,
    has_relay: bool,
    workspace_name: Option<String>,
    space_count: u32,
    document_count: u32,
    project_spaces: Vec<String>,
    session_count: u32,
    session_agents: Vec<SessionAgentDto>,
    sessions: Vec<SessionBriefDto>,
}

#[derive(Clone)]
struct RoomProjectInfo {
    workspace_name: String,
    space_count: u32,
    document_count: u32,
    project_spaces: Vec<String>,
}

#[derive(Serialize, Deserialize, Clone)]
struct AccountDto {
    ok: bool,
    display_name: String,
    handle: String,
    role: String,
    email: String,
    rooms: Vec<RoomDto>,
    error: Option<String>,
}

#[derive(Serialize, Deserialize)]
struct AccountCache {
    url: String,
    pat_tail: String,
    account: AccountDto,
}

fn account_cache_path() -> PathBuf {
    xingyu_dir().join("account-cache.json")
}

fn account_cache_identity() -> (String, String) {
    let cfg = read_config();
    let url = cfg.get("url").and_then(|v| v.as_str()).unwrap_or("").trim().to_string();
    let pat = cfg.get("pat").and_then(|v| v.as_str()).unwrap_or("").trim().to_string();
    let tail = pat.chars().rev().take(6).collect::<String>().chars().rev().collect::<String>();
    (url, tail)
}

fn load_account_cache() -> Option<AccountDto> {
    let raw = std::fs::read_to_string(account_cache_path()).ok()?;
    let cache: AccountCache = serde_json::from_str(&raw).ok()?;
    let (url, tail) = account_cache_identity();
    if cache.url != url || cache.pat_tail != tail || !cache.account.ok {
        return None;
    }
    Some(cache.account)
}

fn save_account_cache(account: &AccountDto) {
    if !account.ok {
        return;
    }
    let (url, pat_tail) = account_cache_identity();
    let cache = AccountCache { url, pat_tail, account: account.clone() };
    if let Ok(raw) = serde_json::to_string(&cache) {
        let path = account_cache_path();
        if let Some(parent) = path.parent() {
            let _ = std::fs::create_dir_all(parent);
        }
        let tmp = path.with_extension("json.tmp");
        if std::fs::write(&tmp, raw).is_ok() {
            let _ = std::fs::remove_file(&path);
            let _ = std::fs::rename(&tmp, &path);
        }
    }
}

#[derive(Deserialize)]
struct BindingPayload {
    node_id: String,
    url: String,
    pat: String,
    projects: Vec<ProjectDto>,
}

#[derive(Deserialize)]
struct DeleteRoomPayload {
    room: String,
    #[serde(default)]
    delete_knowledge: bool,
    #[serde(default)]
    confirm_name: String,
}

#[derive(Deserialize)]
struct AutostartPayload {
    enabled: bool,
}

// ---------------------------------------------------------------- helpers

fn home_dir() -> PathBuf {
    std::env::var_os("USERPROFILE")
        .or_else(|| std::env::var_os("HOME"))
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("."))
}

fn xingyu_dir() -> PathBuf {
    home_dir().join(".xingyu")
}

fn config_path() -> PathBuf {
    xingyu_dir().join("config.json")
}

fn read_config() -> serde_json::Value {
    std::fs::read_to_string(config_path())
        .ok()
        .and_then(|s| serde_json::from_str::<serde_json::Value>(&s).ok())
        .unwrap_or_else(|| serde_json::json!({}))
}

fn clock() -> String {
    let secs = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0)
        + 8 * 3600;
    let s = secs % 86400;
    format!("{:02}:{:02}:{:02}", s / 3600, (s % 3600) / 60, s % 60)
}

fn push_log(inner: &Arc<Mutex<Inner>>, line: impl Into<String>) {
    if let Ok(mut g) = inner.lock() {
        g.logs.push_back(format!("{} {}", clock(), line.into()));
        while g.logs.len() > 320 {
            g.logs.pop_front();
        }
    }
}

fn pick_python_in_root(root: &PathBuf) -> Option<PathBuf> {
    let mut versions: Vec<(Vec<u32>, PathBuf)> = Vec::new();
    let rd = std::fs::read_dir(root).ok()?;
    for entry in rd.flatten() {
        let name = entry.file_name().to_string_lossy().to_string();
        let ver_part = name.strip_prefix("cpython-").unwrap_or(&name);
        let ver_head = ver_part.split('-').next().unwrap_or("");
        if !ver_head.chars().next().map(|c| c.is_ascii_digit()).unwrap_or(false) {
            continue; // 跳过 latest / 3.13 之类的别名目录
        }
        let cand = entry.path().join("python.exe");
        if cand.is_file() {
            let ver: Vec<u32> = ver_head
                .split('.')
                .filter_map(|s| s.parse::<u32>().ok())
                .collect();
            // xingyu.py / xingyu_sessions.py require Python 3.10+ (union syntax, modern stdlib)
            if ver.first().copied().unwrap_or(0) < 3
                || (ver.first().copied() == Some(3) && ver.get(1).copied().unwrap_or(0) < 10)
            {
                continue;
            }
            versions.push((ver, cand));
        }
    }
    versions.sort_by(|a, b| b.0.cmp(&a.0));
    versions.into_iter().next().map(|(_, p)| p)
}

/// 解析本机 Python：只做文件存在性检查，不拉起任何子进程（避免 mihome/mise 卡住与弹窗）
fn find_python() -> Option<PathBuf> {
    static CACHE: std::sync::OnceLock<Option<PathBuf>> = std::sync::OnceLock::new();
    CACHE
        .get_or_init(|| {
            if let Ok(p) = std::env::var("XINGYU_PYTHON") {
                let pb = PathBuf::from(p);
                if pb.is_file() {
                    return Some(pb);
                }
            }
            let mut roots: Vec<PathBuf> = Vec::new();
            if let Ok(d) = std::env::var("MISE_DATA_DIR") {
                roots.push(PathBuf::from(d).join("installs").join("python"));
            }
            if let Ok(h) = std::env::var("HOME").or_else(|_| std::env::var("USERPROFILE")) {
                roots.push(
                    PathBuf::from(h)
                        .join(".local")
                        .join("share")
                        .join("mise")
                        .join("installs")
                        .join("python"),
                );
            }
            if let Ok(l) = std::env::var("LOCALAPPDATA") {
                roots.push(PathBuf::from(&l).join("mise").join("installs").join("python"));
                roots.push(PathBuf::from(&l).join("uv").join("python"));
            }
            if let Ok(a) = std::env::var("APPDATA") {
                roots.push(PathBuf::from(a).join("uv").join("python"));
            }
            if let Ok(h) = std::env::var("HOME").or_else(|_| std::env::var("USERPROFILE")) {
                roots.push(PathBuf::from(h).join(".local").join("share").join("uv").join("python"));
            }
            // PATH 里的 mise shims 目录（…\data\shims）→ 推断同级 installs\python
            if let Some(paths) = std::env::var_os("PATH") {
                for dir in std::env::split_paths(&paths) {
                    let dir_s = dir.to_string_lossy().to_lowercase();
                    if dir_s.contains("sandbox_runtime") || dir_s.contains("windowsapps") {
                        continue;
                    }
                    if dir_s.ends_with("shims") {
                        if let Some(data_dir) = dir.parent() {
                            roots.push(data_dir.join("installs").join("python"));
                        }
                    }
                }
            }
            for r in &roots {
                if let Some(p) = pick_python_in_root(r) {
                    return Some(p);
                }
            }
            // 兜底：PATH 中的 python.exe（跳过 shim 与其它应用自带 runtime）
            if let Some(paths) = std::env::var_os("PATH") {
                for dir in std::env::split_paths(&paths) {
                    let dir_s = dir.to_string_lossy().to_lowercase();
                    if dir_s.contains("sandbox_runtime")
                        || dir_s.contains("windowsapps")
                        || dir_s.contains("\\shims")
                    {
                        continue;
                    }
                    let cand = dir.join("python.exe");
                    if cand.is_file() {
                        return Some(cand);
                    }
                }
            }
            None
        })
        .clone()
}

/// 找到 engine/scripts/xingyu.py（未打包时的开发 / 脚本模式）
fn find_engine_script() -> Option<PathBuf> {
    let mut cands: Vec<PathBuf> = Vec::new();
    if let Ok(v) = std::env::var("XINGYU_ENGINE_DIR") {
        let d = PathBuf::from(v);
        cands.push(d.join("xingyu.py"));
        cands.push(d.join("scripts").join("xingyu.py"));
    }
    if let Ok(cwd) = std::env::current_dir() {
        cands.push(cwd.join("engine").join("scripts").join("xingyu.py"));
        cands.push(cwd.join("..").join("engine").join("scripts").join("xingyu.py"));
        cands.push(cwd.join("..").join("..").join("engine").join("scripts").join("xingyu.py"));
        cands.push(cwd.join("..").join("..").join("..").join("engine").join("scripts").join("xingyu.py"));
    }
    if let Ok(exe) = std::env::current_exe() {
        let mut dir = exe.parent().map(|p| p.to_path_buf());
        for _ in 0..7 {
            if let Some(d) = dir.clone() {
                cands.push(d.join("engine").join("scripts").join("xingyu.py"));
                cands.push(d.join("xingyu.py"));
                dir = d.parent().map(|p| p.to_path_buf());
            }
        }
    }
    cands.into_iter().find(|p| p.is_file())
}

fn find_packaged_sidecar() -> Option<PathBuf> {
    let exe = std::env::current_exe().ok()?;
    let dir = exe.parent()?;
    for rel in [
        "xingyu-relay.exe",
        "sidecar/xingyu-relay.exe",
        "resources/xingyu-relay.exe",
        "resources/sidecar/xingyu-relay.exe",
    ] {
        let p = dir.join(rel);
        if p.is_file() {
            return Some(p);
        }
    }
    None
}

fn resolve_script(sub: &str) -> Result<(PathBuf, Vec<String>), String> {
    let script = find_engine_script().ok_or_else(|| {
        "未找到 engine/scripts/xingyu.py（开发模式请在仓库内运行，或设置 XINGYU_ENGINE_DIR）".to_string()
    })?;
    let py = find_python().ok_or_else(|| {
        "未找到 Python 运行时（设置 XINGYU_PYTHON 指向 python.exe，或安装 mise python）".to_string()
    })?;
    Ok((py, vec![script.to_string_lossy().to_string(), sub.to_string()]))
}

fn describe_runner() -> (String, bool) {
    if let Some(p) = find_packaged_sidecar() {
        return (format!("sidecar · {}", p.display()), true);
    }
    match (find_engine_script(), find_python()) {
        (Some(s), Some(py)) => (
            format!("script · {} → {}", py.display(), s.display()),
            true,
        ),
        (None, _) => ("未找到 engine/scripts/xingyu.py".into(), false),
        (_, None) => ("未找到 Python 运行时".into(), false),
    }
}

// ---------------------------------------------------------------- config

fn config_projects(cfg: &serde_json::Value) -> Vec<ProjectDto> {
    let mut out = Vec::new();
    if let Some(obj) = cfg.get("projects").and_then(|v| v.as_object()) {
        for (room, path) in obj {
            let p = path.as_str().unwrap_or("").to_string();
            let exists = !p.is_empty() && PathBuf::from(&p).is_dir();
            out.push(ProjectDto { room: room.clone(), path: p, exists });
        }
    }
    out
}

fn studio_url_for(cfg: &serde_json::Value, view: &str) -> String {
    let raw = cfg
        .get("url")
        .and_then(|v| v.as_str())
        .unwrap_or("https://zhangwansen.click/mcp")
        .trim()
        .trim_end_matches('/');
    let base = raw.strip_suffix("/mcp").unwrap_or(raw).trim_end_matches('/');
    let safe = match view {
        "chat" | "rooms" | "library" | "publish" => view,
        _ => "rooms",
    };
    format!("{base}/studio?view={safe}")
}

fn cockpit_url_from(cfg: &serde_json::Value) -> String {
    studio_url_for(cfg, "rooms")
}

/// In-app Studio API proxy (uses the desktop node PAT; avoids browser CORS and external tabs).
#[tauri::command]
async fn studio_api(method: String, path: String, body: Option<serde_json::Value>) -> Result<serde_json::Value, String> {
    tauri::async_runtime::spawn_blocking(move || studio_request(method, path, body))
        .await.map_err(|e| e.to_string())?
}

fn studio_request(method: String, path: String, body: Option<serde_json::Value>) -> Result<serde_json::Value, String> {
    let cfg = read_config();
    let pat = cfg.get("pat").and_then(|v| v.as_str()).unwrap_or("").trim().to_string();
    if pat.is_empty() {
        return Err("还没有连接星屿账号，请先在「概览与连接」填写 PAT".into());
    }
    let Some(base) = api_base(&cfg) else {
        return Err("服务地址为空".into());
    };
    let clean = path.trim();
    if clean == "/__mcp" {
        let mcp_url = cfg
            .get("url")
            .and_then(|v| v.as_str())
            .unwrap_or("https://zhangwansen.click/mcp")
            .trim()
            .to_string();
        let agent = ureq::AgentBuilder::new()
            .timeout_connect(std::time::Duration::from_secs(6))
            .timeout(std::time::Duration::from_secs(30))
            .build();
        let auth = format!("Bearer {pat}");
        let req = agent.post(&mcp_url).set("Authorization", &auth).set("Accept", "application/json");
        let res = match body {
            Some(b) => req.send_json(b),
            None => return Err("MCP 请求缺少 body".into()),
        };
        return match res {
            Ok(resp) => {
                let text = resp.into_string().map_err(|e| format!("读取响应失败：{e}"))?;
                serde_json::from_str::<serde_json::Value>(&text).map_err(|e| format!("响应不是合法 JSON：{e}"))
            }
            Err(ureq::Error::Status(code, resp)) => {
                let text = resp.into_string().unwrap_or_default();
                Err(if text.trim().is_empty() { format!("MCP 返回错误（HTTP {code}）") } else { text })
            }
            Err(ureq::Error::Transport(t)) => Err(format!("无法连接 MCP：{t}")),
        };
    }
    if !clean.starts_with('/') || clean.contains("://") {
        return Err("非法的接口路径".into());
    }
    let url = format!("{base}{clean}");
    let agent = ureq::AgentBuilder::new()
        .timeout_connect(std::time::Duration::from_secs(6))
        .timeout(std::time::Duration::from_secs(30))
        .build();
    let m = method.to_uppercase();
    let auth = format!("Bearer {pat}");
    let result = match m.as_str() {
        "GET" => agent.get(&url).set("Authorization", &auth).set("Accept", "application/json").call(),
        "POST" => {
            let req = agent.post(&url).set("Authorization", &auth).set("Accept", "application/json");
            match body {
                Some(b) => req.send_json(b),
                None => req.send_string(""),
            }
        }
        "PATCH" => {
            let req = agent.patch(&url).set("Authorization", &auth).set("Accept", "application/json");
            match body {
                Some(b) => req.send_json(b),
                None => req.send_string(""),
            }
        }
        "PUT" => {
            let req = agent.put(&url).set("Authorization", &auth).set("Accept", "application/json");
            match body {
                Some(b) => req.send_json(b),
                None => req.send_string(""),
            }
        }
        "DELETE" => {
            let req = agent.delete(&url).set("Authorization", &auth).set("Accept", "application/json");
            match body {
                Some(b) => req.send_json(b),
                None => req.send_string(""),
            }
        }
        _ => return Err("不支持的方法".into()),
    };
    match result {
        Ok(resp) => {
            let text = resp.into_string().map_err(|e| format!("读取响应失败：{e}"))?;
            if text.trim().is_empty() {
                Ok(serde_json::json!({}))
            } else {
                serde_json::from_str::<serde_json::Value>(&text).map_err(|e| format!("响应不是合法 JSON：{e}"))
            }
        }
        Err(ureq::Error::Status(code, resp)) => {
            let text = resp.into_string().unwrap_or_default();
            let msg = serde_json::from_str::<serde_json::Value>(&text).ok().and_then(|v| {
                v.get("error").and_then(|e| e.as_str().map(|s| s.to_string()).or_else(|| e.get("message").and_then(|m| m.as_str()).map(|s| s.to_string())))
                    .or_else(|| v.get("message").and_then(|m| m.as_str()).map(|s| s.to_string()))
            }).filter(|s| !s.trim().is_empty());
            Err(msg.unwrap_or_else(|| format!("服务端返回错误（HTTP {code}）")))
        }
        Err(ureq::Error::Transport(t)) => Err(format!("无法连接星屿服务：{t}")),
    }
}
/// Starts a background SSE subscription to the engine event stream and forwards parsed events
/// to the webview as `studio-sse`. Re-invoking supersedes any previous subscription.
static SSE_GEN: AtomicU64 = AtomicU64::new(0);

#[tauri::command]
fn studio_sse_start(app: AppHandle) -> Result<(), String> {
    let cfg = read_config();
    let pat = cfg.get("pat").and_then(|v| v.as_str()).unwrap_or("").trim().to_string();
    if pat.is_empty() {
        return Err("还没有连接星屿账号".into());
    }
    let Some(base) = api_base(&cfg) else {
        return Err("服务地址为空".into());
    };
    let url = format!("{base}/events/stream");
    let generation = SSE_GEN.fetch_add(1, Ordering::SeqCst) + 1;
    std::thread::spawn(move || loop {
        if SSE_GEN.load(Ordering::SeqCst) != generation {
            return;
        }
        let agent = ureq::AgentBuilder::new()
            .timeout_connect(Duration::from_secs(6))
            .timeout_read(Duration::from_secs(120))
            .build();
        let resp = match agent.get(&url).set("Authorization", &format!("Bearer {pat}")).set("Accept", "text/event-stream").call() {
            Ok(r) => r,
            Err(_) => {
                std::thread::sleep(Duration::from_secs(3));
                continue;
            }
        };
        let mut reader = BufReader::new(resp.into_reader());
        let mut event_name = String::new();
        let mut data_lines: Vec<String> = Vec::new();
        loop {
            if SSE_GEN.load(Ordering::SeqCst) != generation {
                return;
            }
            let mut line = String::new();
            match reader.read_line(&mut line) {
                Ok(0) => break,
                Ok(_) => {}
                Err(_) => break,
            }
            let trimmed = line.trim_end_matches(['\r', '\n']);
            if trimmed.is_empty() {
                if !data_lines.is_empty() {
                    let raw = data_lines.join("\n");
                    let payload = serde_json::from_str::<serde_json::Value>(&raw)
                        .unwrap_or_else(|_| serde_json::Value::String(raw));
                    let _ = app.emit("studio-sse", serde_json::json!({ "event": event_name, "data": payload }));
                }
                event_name.clear();
                data_lines.clear();
                continue;
            }
            if let Some(rest) = trimmed.strip_prefix("event:") {
                event_name = rest.trim().to_string();
            } else if let Some(rest) = trimmed.strip_prefix("data:") {
                data_lines.push(rest.trim_start().to_string());
            }
        }
        std::thread::sleep(Duration::from_secs(2));
    });
    Ok(())
}

/// Open the unified cloud workspace in the system browser for a given studio view.
/// Lets the desktop node act as the entry point for Agent Desk (chat), Studio Room and knowledge.
#[tauri::command]
fn open_studio_view(view: String) -> Result<String, String> {
    let cfg = read_config();
    let url = studio_url_for(&cfg, &view);
    #[cfg(windows)]
    {
        Command::new("explorer")
            .arg(&url)
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .spawn()
            .map_err(|e| format!("打开浏览器失败: {e}"))?;
    }
    Ok(url)
}

// ---------------------------------------------------------------- cli probe

fn probe_clis() -> (Vec<CliDto>, serde_json::Value, serde_json::Value) {
    let empty_obj = serde_json::json!({});
    let (py, args) = match resolve_script("agents") {
        Ok(v) => v,
        Err(e) => {
            return (vec![CliDto { name: "probe".into(), ok: false, note: e }], empty_obj.clone(), empty_obj);
        }
    };
    let mut cmd = Command::new(&py);
    cmd.args(&args)
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .env("PYTHONIOENCODING", "utf-8");
    #[cfg(windows)]
    {
        cmd.creation_flags(0x08000000);
    }
    let output = match cmd.output() {
        Ok(o) => o,
        Err(e) => return (vec![CliDto { name: "probe".into(), ok: false, note: format!("探测失败: {e}") }], empty_obj.clone(), empty_obj),
    };
    let text = String::from_utf8_lossy(&output.stdout);
    let json_start = text.find('{').unwrap_or(0);
    let parsed: Option<serde_json::Value> = serde_json::from_str(&text[json_start..]).ok();
    let Some(v) = parsed else {
        return (vec![CliDto { name: "probe".into(), ok: false, note: "探测输出无法解析".into() }], empty_obj.clone(), empty_obj);
    };
    let local_models = v.get("local_models").cloned().unwrap_or_else(|| empty_obj.clone());
    let default_models = v.get("default_models").cloned().unwrap_or_else(|| empty_obj.clone());
    let active: Vec<String> = v
        .get("active_agents")
        .and_then(|a| a.as_array())
        .map(|arr| {
            arr.iter()
                .filter_map(|x| x.as_str().map(|s| s.to_lowercase()))
                .collect()
        })
        .unwrap_or_default();
    let report = v.get("probe_report").and_then(|r| r.as_object());
    let mut clis: Vec<CliDto> = Vec::new();
    let mut seen: Vec<String> = Vec::new();
    let mut push = |name: &str, note: &str, ok: bool| {
        let display_name = if name == "claude-us" { "claude-zh" } else { name };
        if seen.iter().any(|s| s == display_name) {
            return;
        }
        seen.push(display_name.to_string());
        clis.push(CliDto {
            name: display_name.to_string(),
            ok,
            note: note.to_string(),
        });
    };
    if let Some(rep) = report {
        for name in BUILTIN_ORDER {
            if let Some(note) = rep.get(name).and_then(|v| v.as_str()) {
                let ok = active.iter().any(|a| a == &name.to_lowercase());
                push(name, note, ok);
            }
        }
        for (name, val) in rep {
            if !BUILTIN_ORDER.contains(&name.as_str()) {
                let note = val.as_str().unwrap_or("");
                let ok = active.iter().any(|a| a == &name.to_lowercase());
                push(name, note, ok);
            }
        }
    }
    for a in &active {
        push(a, "ready", true);
    }
    if clis.is_empty() {
        clis.push(CliDto { name: "probe".into(), ok: false, note: "没有探测结果".into() });
    }
    (clis, local_models, default_models)
}

// ---------------------------------------------------------------- local sessions

fn scan_local_sessions(paths: &[String]) -> HashMap<String, SessionOverviewDto> {
    if paths.is_empty() {
        return HashMap::new();
    }
    let (py, args) = match resolve_script("local-sessions") {
        Ok(v) => v,
        Err(_) => return HashMap::new(),
    };
    let mut cmd = Command::new(&py);
    cmd.args(&args)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .env("PYTHONIOENCODING", "utf-8");
    #[cfg(windows)]
    {
        cmd.creation_flags(0x08000000);
    }
    let Ok(mut child) = cmd.spawn() else {
        return HashMap::new();
    };
    if let Some(mut stdin) = child.stdin.take() {
        let payload = serde_json::json!({ "paths": paths });
        let _ = stdin.write_all(payload.to_string().as_bytes());
    }
    let Ok(output) = child.wait_with_output() else {
        return HashMap::new();
    };
    let text = String::from_utf8_lossy(&output.stdout);
    let start = text.find('{').unwrap_or(0);
    serde_json::from_str::<HashMap<String, SessionOverviewDto>>(&text[start..]).unwrap_or_default()
}

fn stop_relay_inner(inner: &Arc<Mutex<Inner>>) {
    let taken = inner.lock().ok().and_then(|mut g| {
        g.started = None;
        g.child.take()
    });
    if let Some(mut child) = taken {
        let pid = child.id();
        #[cfg(windows)]
        {
            let _ = Command::new("taskkill")
                .args(["/PID", &pid.to_string(), "/T", "/F"])
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .creation_flags(0x08000000)
                .status();
        }
        let _ = child.kill();
        let _ = child.wait();
        push_log(inner, format!("[node] 已停止 relay (pid {pid})"));
    }
}

fn child_running(inner: &mut Inner) -> bool {
    let mut exited: Option<String> = None;
    if let Some(child) = inner.child.as_mut() {
        match child.try_wait() {
            Ok(Some(status)) => exited = Some(status.to_string()),
            Ok(None) => {}
            Err(e) => exited = Some(format!("wait error: {e}")),
        }
    }
    if let Some(s) = exited {
        inner.child = None;
        inner.started = None;
        inner
            .logs
            .push_back(format!("{} [node] relay 已退出（{}）", clock(), s));
    }
    inner.child.is_some()
}

fn spawn_relay(state: &AppState) -> Result<(), String> {
    let arc = state.0.clone();
    let stdout;
    let stderr;
    {
        let mut inner = arc.lock().map_err(|_| "state lock poisoned".to_string())?;
        if child_running(&mut inner) {
            return Ok(());
        }
        let cfg = read_config();
        let has_pat = cfg
            .get("pat")
            .and_then(|v| v.as_str())
            .map(|s| !s.trim().is_empty())
            .unwrap_or(false);
        if !has_pat {
            let msg = "缺少绑定：请先填写并保存 PAT（~/.xingyu/config.json）".to_string();
            inner.last_error = Some(msg.clone());
            return Err(msg);
        }
        if config_projects(&cfg).is_empty() {
            let msg = "缺少项目映射：请至少绑定一个 项目工作室 → 本地目录".to_string();
            inner.last_error = Some(msg.clone());
            return Err(msg);
        }

        let (program, args) = if let Some(exe) = find_packaged_sidecar() {
            (exe, Vec::<String>::new())
        } else {
            resolve_script("up")?
        };

        let mut cmd = Command::new(&program);
        cmd.args(&args)
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .env("PYTHONIOENCODING", "utf-8");
        #[cfg(windows)]
        {
            cmd.creation_flags(0x08000000);
        }
        let mut child = cmd.spawn().map_err(|e| format!("启动 relay 失败: {e}"))?;
        stdout = child.stdout.take();
        stderr = child.stderr.take();
        let pid = child.id();
        inner.child = Some(child);
        inner.started = Some(Instant::now());
        inner.last_error = None;
        inner
            .logs
            .push_back(format!("{} [node] 启动 relay (pid {pid}) ← {}", clock(), program.display()));
    }

    if let Some(s) = stdout {
        pump_stream(s, "[relay]", arc.clone());
    }
    if let Some(s) = stderr {
        pump_stream(s, "[relay:err]", arc.clone());
    }
    Ok(())
}

fn pump_stream<R: std::io::Read + Send + 'static>(stream: R, tag: &'static str, arc: Arc<Mutex<Inner>>) {
    std::thread::spawn(move || {
        for line in BufReader::new(stream).lines().map_while(Result::ok) {
            push_log(&arc, format!("{tag} {line}"));
        }
    });
}

fn hostname() -> String {
    std::env::var("COMPUTERNAME")
        .or_else(|_| std::env::var("HOSTNAME"))
        .unwrap_or_else(|_| "我的电脑".to_string())
}

fn api_base(cfg: &serde_json::Value) -> Option<String> {
    let raw = cfg.get("url").and_then(|v| v.as_str()).unwrap_or("").trim();
    if raw.is_empty() {
        return None;
    }
    let b = raw.trim_end_matches('/');
    let b = b.strip_suffix("/mcp").unwrap_or(b).trim_end_matches('/');
    if b.ends_with("/api/engine/api/v1") || b.ends_with("/api/v1") {
        return Some(b.to_string());
    }
    let lower = b.to_lowercase();
    if (lower.starts_with("http://127.0.0.1:8080")
        || lower.starts_with("http://localhost:8080")
        || lower.starts_with("http://127.0.0.1:17890")
        || lower.starts_with("http://localhost:17890"))
        && !lower.contains("/api/engine")
    {
        return Some(format!("{b}/api/v1"));
    }
    Some(format!("{b}/api/engine/api/v1"))
}

fn run_git_silent(dir: &PathBuf, args: &[&str]) -> Option<String> {
    let mut cmd = Command::new("git");
    cmd.args(["-c", "core.quotepath=false"])
        .args(args)
        .current_dir(dir)
        .env("LC_ALL", "C")
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::null());
    #[cfg(windows)]
    {
        cmd.creation_flags(0x08000000);
    }
    let out = cmd.output().ok()?;
    if !out.status.success() {
        return None;
    }
    Some(String::from_utf8_lossy(&out.stdout).to_string())
}

fn parse_unified_diff_files(raw: &str) -> Vec<serde_json::Value> {
    let mut files: Vec<serde_json::Value> = Vec::new();
    let mut cur_path = String::new();
    let mut cur_tag = "M".to_string();
    let mut cur_add: usize = 0;
    let mut cur_del: usize = 0;
    let mut cur_rows: Vec<serde_json::Value> = Vec::new();
    let mut old_ln: usize = 0;
    let mut new_ln: usize = 0;
    let mut in_hunk = false;

    let flush = |files: &mut Vec<serde_json::Value>,
                 path: &mut String,
                 tag: &mut String,
                 add: &mut usize,
                 del: &mut usize,
                 rows: &mut Vec<serde_json::Value>| {
        if !path.is_empty() {
            files.push(serde_json::json!({
                "path": path.clone(),
                "tag": tag.clone(),
                "add": *add,
                "del": *del,
                "rows": rows.clone(),
            }));
        }
        path.clear();
        *tag = "M".to_string();
        *add = 0;
        *del = 0;
        rows.clear();
    };

    for line in raw.lines() {
        if let Some(rest) = line.strip_prefix("diff --git ") {
            flush(&mut files, &mut cur_path, &mut cur_tag, &mut cur_add, &mut cur_del, &mut cur_rows);
            in_hunk = false;
            if let Some(idx) = rest.rfind(" b/") {
                cur_path = rest[idx + 3..].trim().to_string();
            } else {
                cur_path = rest.split_whitespace().last().unwrap_or("").trim_start_matches("b/").to_string();
            }
            continue;
        }
        if line.starts_with("new file mode") {
            cur_tag = "A".to_string();
            continue;
        }
        if line.starts_with("deleted file mode") {
            cur_tag = "D".to_string();
            continue;
        }
        if let Some(rest) = line.strip_prefix("@@ ") {
            in_hunk = true;
            if let Some(end) = rest.find(" @@") {
                let header = &rest[..end];
                for part in header.split_whitespace() {
                    if let Some(o) = part.strip_prefix('-') {
                        old_ln = o.split(',').next().and_then(|s| s.parse::<usize>().ok()).unwrap_or(1);
                    } else if let Some(n) = part.strip_prefix('+') {
                        new_ln = n.split(',').next().and_then(|s| s.parse::<usize>().ok()).unwrap_or(1);
                    }
                }
            }
            if !cur_rows.is_empty() && cur_rows.len() < 400 {
                cur_rows.push(serde_json::json!({ "t": "hunk", "o": serde_json::Value::Null, "n": serde_json::Value::Null, "c": line }));
            }
            continue;
        }
        if !in_hunk || cur_rows.len() >= 400 {
            continue;
        }
        if let Some(c) = line.strip_prefix('+') {
            cur_add += 1;
            cur_rows.push(serde_json::json!({ "t": "add", "o": serde_json::Value::Null, "n": new_ln, "c": c }));
            new_ln += 1;
        } else if let Some(c) = line.strip_prefix('-') {
            cur_del += 1;
            cur_rows.push(serde_json::json!({ "t": "del", "o": old_ln, "n": serde_json::Value::Null, "c": c }));
            old_ln += 1;
        } else if let Some(c) = line.strip_prefix(' ') {
            cur_rows.push(serde_json::json!({ "t": "ctx", "o": old_ln, "n": new_ln, "c": c }));
            old_ln += 1;
            new_ln += 1;
        }
    }
    flush(&mut files, &mut cur_path, &mut cur_tag, &mut cur_add, &mut cur_del, &mut cur_rows);
    files
}

#[tauri::command]
fn get_project_git_diff(project_dir: String) -> Result<serde_json::Value, String> {
    let dir = PathBuf::from(project_dir.trim());
    if !config_projects(&read_config()).iter().any(|p| PathBuf::from(&p.path) == dir) {
        return Err("只能查看已绑定的本地项目".into());
    }
    if !dir.is_dir() {
        return Err(format!("项目目录不存在：{}", dir.display()));
    }
    let branch = run_git_silent(&dir, &["rev-parse", "--abbrev-ref", "HEAD"])
        .map(|s| s.trim().to_string())
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| "HEAD".to_string());

    let mut worktrees: Vec<serde_json::Value> = Vec::new();
    if let Some(wt_raw) = run_git_silent(&dir, &["worktree", "list", "--porcelain"]) {
        let mut wt_path = String::new();
        let mut wt_head = String::new();
        let mut wt_branch = String::new();
        for line in wt_raw.lines() {
            if let Some(p) = line.strip_prefix("worktree ") {
                if !wt_path.is_empty() {
                    worktrees.push(serde_json::json!({ "path": wt_path, "head": wt_head, "branch": wt_branch }));
                }
                wt_path = p.trim().to_string();
                wt_head.clear();
                wt_branch.clear();
            } else if let Some(h) = line.strip_prefix("HEAD ") {
                wt_head = h.trim().chars().take(8).collect();
            } else if let Some(b) = line.strip_prefix("branch ") {
                wt_branch = b.trim().strip_prefix("refs/heads/").unwrap_or(b.trim()).to_string();
            }
        }
        if !wt_path.is_empty() {
            worktrees.push(serde_json::json!({ "path": wt_path, "head": wt_head, "branch": wt_branch }));
        }
    }

    let diff_raw = run_git_silent(&dir, &["diff", "HEAD", "--unified=3"])
        .or_else(|| run_git_silent(&dir, &["diff", "--unified=3"]))
        .ok_or_else(|| "无法读取 Git 变更，请检查项目目录和 Git 安装".to_string())?;
    let capped = if diff_raw.len() > 512 * 1024 {
        &diff_raw[..diff_raw.floor_char_boundary(512 * 1024)]
    } else {
        diff_raw.as_str()
    };
    let mut files = parse_unified_diff_files(capped);
    let mut seen_paths: std::collections::HashSet<String> = files
        .iter()
        .filter_map(|f| f.get("path").and_then(|v| v.as_str()).map(|s| s.to_string()))
        .collect();

    if let Some(status_raw) = run_git_silent(&dir, &["status", "--porcelain"]) {
        for line in status_raw.lines() {
            if files.len() >= 60 {
                break;
            }
            if !line.starts_with("?? ") {
                continue;
            }
            let rel = line[3..].trim().trim_matches('"').to_string();
            if rel.is_empty() || seen_paths.contains(&rel) {
                continue;
            }
            let full = dir.join(&rel);
            if !matches!((full.canonicalize(), dir.canonicalize()), (Ok(file), Ok(root)) if file.starts_with(&root)) {
                continue;
            }
            let mut rows: Vec<serde_json::Value> = Vec::new();
            let mut add_cnt: usize = 0;
            if let Ok(meta) = std::fs::metadata(&full) {
                if meta.is_file() && meta.len() <= 64 * 1024 {
                    if let Ok(bytes) = std::fs::read(&full) {
                        if !bytes.contains(&0) {
                            let txt = String::from_utf8_lossy(&bytes);
                            for (i, l) in txt.lines().take(80).enumerate() {
                                add_cnt += 1;
                                rows.push(serde_json::json!({ "t": "add", "o": serde_json::Value::Null, "n": i + 1, "c": l }));
                            }
                        }
                    }
                }
            }
            seen_paths.insert(rel.clone());
            files.push(serde_json::json!({
                "path": rel,
                "tag": "A",
                "add": add_cnt,
                "del": 0,
                "rows": rows,
            }));
        }
    }

    Ok(serde_json::json!({
        "project_dir": dir.to_string_lossy().to_string(),
        "truncated": capped.len() < diff_raw.len(),
        "branch": branch,
        "worktrees": worktrees,
        "files": files,
    }))
}

#[tauri::command]
fn discover_lan_peers() -> Vec<serde_json::Value> {
    let mut peers: Vec<serde_json::Value> = Vec::new();
    let cfg = read_config();
    let local_node = cfg
        .get("node_id")
        .and_then(|v| v.as_str())
        .filter(|s| !s.trim().is_empty())
        .map(|s| s.to_string())
        .unwrap_or_else(hostname);
    let mut local_ip = String::new();
    if let Ok(sock) = std::net::UdpSocket::bind("0.0.0.0:0") {
        let _ = sock.connect("8.8.8.8:80");
        if let Ok(addr) = sock.local_addr() {
            local_ip = addr.ip().to_string();
        }
    }
    let rooms: Vec<String> = config_projects(&cfg).into_iter().map(|p| p.room).collect();
    peers.push(serde_json::json!({
        "node_id": local_node,
        "hostname": hostname(),
        "address": if local_ip.is_empty() { "127.0.0.1".to_string() } else { local_ip },
        "source": "self",
        "online": true,
        "rooms": rooms,
    }));
    peers
}

fn candidate_dirs(room: &str) -> Vec<PathBuf> {
    let mut v = Vec::new();
    v.push(PathBuf::from(r"D:\ai").join(room));
    v.push(PathBuf::from(r"D:\projects").join(room));
    if let Some(h) = std::env::var_os("USERPROFILE").or_else(|| std::env::var_os("HOME")) {
        let h = PathBuf::from(h);
        v.push(h.join("ai").join(room));
        v.push(h.join("projects").join(room));
        v.push(h.join("source").join("repos").join(room));
        v.push(h.join(room));
    }
    v
}

fn detect_local_dir(room: &str) -> Option<String> {
    if room.is_empty() || room.contains('/') || room.contains('\\') || room.contains("..") {
        return None;
    }
    candidate_dirs(room)
        .into_iter()
        .find(|p| p.is_dir())
        .map(|p| p.to_string_lossy().to_string())
}

fn http_delete_json(url: &str, pat: &str, body: &serde_json::Value) -> Result<serde_json::Value, String> {
    let agent = ureq::AgentBuilder::new()
        .timeout_connect(std::time::Duration::from_secs(6))
        .timeout(std::time::Duration::from_secs(20))
        .build();
    match agent
        .delete(url)
        .set("Authorization", &format!("Bearer {pat}"))
        .set("Accept", "application/json")
        .send_json(body.clone())
    {
        Ok(resp) => resp
            .into_json::<serde_json::Value>()
            .map_err(|e| format!("响应不是合法 JSON：{e}")),
        Err(ureq::Error::Status(401, _)) => Err("PAT 无效或已过期（401）".into()),
        Err(ureq::Error::Status(403, _)) => Err("当前账号没有删除该项目的权限（403）".into()),
        Err(ureq::Error::Status(code, resp)) => {
            let text = resp.into_string().unwrap_or_default();
            let msg = serde_json::from_str::<serde_json::Value>(&text)
                .ok()
                .and_then(|v| {
                    let err = v.get("error")?;
                    err.as_str()
                        .map(|s| s.to_string())
                        .or_else(|| err.get("message").and_then(|m| m.as_str()).map(|s| s.to_string()))
                })
                .filter(|s| !s.trim().is_empty());
            Err(msg.unwrap_or_else(|| format!("服务端返回错误（HTTP {code}）")))
        }
        Err(ureq::Error::Transport(t)) => Err(format!("无法连接星屿服务：{t}")),
    }
}

fn path_escape(s: &str) -> String {
    let mut out = String::new();
    for b in s.as_bytes() {
        match *b {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'_' | b'.' | b'~' => out.push(*b as char),
            other => out.push_str(&format!("%{other:02X}")),
        }
    }
    out
}

fn http_get_json(url: &str, pat: &str) -> Result<serde_json::Value, String> {
    let agent = ureq::AgentBuilder::new()
        .timeout_connect(std::time::Duration::from_secs(6))
        .timeout(std::time::Duration::from_secs(12))
        .build();
    match agent
        .get(url)
        .set("Authorization", &format!("Bearer {pat}"))
        .set("Accept", "application/json")
        .call()
    {
        Ok(resp) => resp
            .into_json::<serde_json::Value>()
            .map_err(|e| format!("响应不是合法 JSON：{e}")),
        Err(ureq::Error::Status(401, _)) => Err("PAT 无效或已过期（401）".into()),
        Err(ureq::Error::Status(403, _)) => Err("当前令牌无权访问该资源（403）".into()),
        Err(ureq::Error::Status(code, _)) => Err(format!("服务端返回错误（HTTP {code}）")),
        Err(ureq::Error::Transport(t)) => Err(format!("无法连接星屿服务：{t}")),
    }
}

fn fetch_account_inner() -> AccountDto {
    let mut out = AccountDto {
        ok: false,
        display_name: String::new(),
        handle: String::new(),
        role: String::new(),
        email: String::new(),
        rooms: Vec::new(),
        error: None,
    };
    let cfg = read_config();
    let pat = cfg.get("pat").and_then(|v| v.as_str()).unwrap_or("").trim().to_string();
    if pat.is_empty() {
        out.error = Some("还没有连接账号".into());
        return out;
    }
    let Some(base) = api_base(&cfg) else {
        out.error = Some("服务地址为空".into());
        return out;
    };

    match http_get_json(&format!("{base}/me"), &pat) {
        Ok(me) => {
            out.display_name = me
                .get("display_name")
                .and_then(|v| v.as_str())
                .unwrap_or("")
                .to_string();
            out.handle = me.get("handle").and_then(|v| v.as_str()).unwrap_or("").to_string();
            out.role = me.get("role").and_then(|v| v.as_str()).unwrap_or("").to_string();
            out.email = me.get("email").and_then(|v| v.as_str()).unwrap_or("").to_string();
        }
        Err(e) => {
            out.error = Some(e);
            return out;
        }
    }

    let configured = config_projects(&cfg);
    let configured_map: std::collections::HashMap<String, String> = configured
        .iter()
        .map(|p| (p.room.to_lowercase(), p.path.clone()))
        .collect();

    let mut rooms: Vec<String> = Vec::new();
    let mut relay_nodes: std::collections::HashMap<String, Vec<String>> = std::collections::HashMap::new();
    // 房间 → 绑定工作区（知识空间）概况，供删除时提示与二次确认
    let mut room_projects: std::collections::HashMap<String, RoomProjectInfo> = std::collections::HashMap::new();

    if let Ok(ov) = http_get_json(&format!("{base}/war-room/overview"), &pat) {
        if let Some(map) = ov.get("room_projects").and_then(|v| v.as_object()) {
            for (room_key, val) in map {
                let name = val
                    .get("workspace_name")
                    .and_then(|v| v.as_str())
                    .unwrap_or("")
                    .to_string();
                let count = val.get("space_count").and_then(|v| v.as_u64()).unwrap_or(0) as u32;
                let doc_count = val.get("document_count").and_then(|v| v.as_u64()).unwrap_or(0) as u32;
                let project_spaces: Vec<String> = val
                    .get("spaces")
                    .and_then(|v| v.as_array())
                    .map(|arr| {
                        arr.iter()
                            .filter(|sp| !sp.get("is_log").and_then(|b| b.as_bool()).unwrap_or(false))
                            .filter_map(|sp| sp.get("name").and_then(|n| n.as_str()).map(|s| s.to_string()))
                            .filter(|s| !s.trim().is_empty())
                            .collect()
                    })
                    .unwrap_or_default();
                room_projects.insert(
                    room_key.to_lowercase(),
                    RoomProjectInfo {
                        workspace_name: name,
                        space_count: count,
                        document_count: doc_count,
                        project_spaces,
                    },
                );
            }
        }
        if let Some(arr) = ov.get("active_rooms").and_then(|v| v.as_array()) {
            for r in arr {
                if let Some(s) = r.as_str() {
                    let s = s.trim().to_string();
                    if !s.is_empty() {
                        rooms.push(s);
                    }
                }
            }
        }
        if let Some(relays) = ov.get("online_relays").and_then(|v| v.as_array()) {
            for relay in relays {
                let node = relay
                    .get("node_id")
                    .and_then(|v| v.as_str())
                    .unwrap_or("")
                    .to_string();
                if let Some(arr) = relay.get("rooms").and_then(|v| v.as_array()) {
                    for r in arr {
                        if let Some(s) = r.as_str() {
                            let s = s.trim().to_string();
                            if !s.is_empty() {
                                relay_nodes.entry(s.clone()).or_default().push(node.clone());
                                rooms.push(s);
                            }
                        }
                    }
                }
            }
        }
    }
    for p in &configured {
        rooms.push(p.room.clone());
    }

    // 去重（不区分大小写），保留第一次出现的写法
    let mut seen: std::collections::HashSet<String> = std::collections::HashSet::new();
    let mut unique: Vec<String> = Vec::new();
    for r in rooms {
        let k = r.to_lowercase();
        if seen.insert(k) {
            unique.push(r);
        }
    }

    let mut list: Vec<RoomDto> = unique
        .into_iter()
        .map(|room| {
            let key = room.to_lowercase();
            let cfg_path = configured_map.get(&key).cloned().unwrap_or_default();
            let (workspace_name, space_count, document_count, project_spaces) = room_projects
                .get(&key)
                .map(|info| {
                    (
                        if info.workspace_name.trim().is_empty() { None } else { Some(info.workspace_name.clone()) },
                        info.space_count,
                        info.document_count,
                        info.project_spaces.clone(),
                    )
                })
                .unwrap_or((None, 0, 0, Vec::new()));
            if !cfg_path.is_empty() {
                RoomDto {
                    has_relay: relay_nodes.contains_key(&room) || relay_nodes.contains_key(&key),
                    room,
                    local_path: cfg_path,
                    source: "config".into(),
                    enabled: true,
                    workspace_name,
                    space_count,
                    document_count,
                    project_spaces,
                    session_count: 0,
                    session_agents: Vec::new(),
                    sessions: Vec::new(),
                }
            } else if let Some(auto) = detect_local_dir(&room) {
                RoomDto {
                    has_relay: relay_nodes.contains_key(&room) || relay_nodes.contains_key(&key),
                    room,
                    local_path: auto,
                    source: "auto".into(),
                    enabled: true,
                    workspace_name,
                    space_count,
                    document_count,
                    project_spaces,
                    session_count: 0,
                    session_agents: Vec::new(),
                    sessions: Vec::new(),
                }
            } else {
                RoomDto {
                    has_relay: relay_nodes.contains_key(&room) || relay_nodes.contains_key(&key),
                    room,
                    local_path: String::new(),
                    source: String::new(),
                    enabled: false,
                    workspace_name,
                    space_count,
                    document_count,
                    project_spaces,
                    session_count: 0,
                    session_agents: Vec::new(),
                    sessions: Vec::new(),
                }
            }
        })
        .collect();

    let paths: Vec<String> = list
        .iter()
        .filter(|r| !r.local_path.trim().is_empty())
        .map(|r| r.local_path.clone())
        .collect();
    let overviews = scan_local_sessions(&paths);
    for r in list.iter_mut() {
        if let Some(ov) = overviews.get(&r.local_path) {
            r.session_count = ov.count;
            r.session_agents = ov.agents.clone();
            r.sessions = ov.sessions.clone();
        }
    }

    list.sort_by(|a, b| {
        let rank = |r: &RoomDto| if r.enabled { 0 } else if r.has_relay { 1 } else { 2 };
        rank(a)
            .cmp(&rank(b))
            .then_with(|| a.room.to_lowercase().cmp(&b.room.to_lowercase()))
    });

    out.rooms = list;
    out.ok = true;
    out
}

#[tauri::command]
fn fetch_account(fast: Option<bool>) -> AccountDto {
    if fast.unwrap_or(false) {
        if let Some(cached) = load_account_cache() {
            return cached;
        }
    }
    let account = fetch_account_inner();
    if account.ok {
        save_account_cache(&account);
    }
    account
}

#[tauri::command]
async fn list_project_sessions(
    project_dir: String,
    query: Option<String>,
    agent: Option<String>,
    page: Option<u32>,
    page_size: Option<u32>,
    refresh: Option<bool>,
    cursor: Option<String>,
) -> Result<SessionPageDto, String> {
    let (py, args) = resolve_script("session-query")?;
    let mut cmd = Command::new(&py);
    cmd.args(&args)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .env("PYTHONIOENCODING", "utf-8");
    #[cfg(windows)]
    {
        cmd.creation_flags(0x08000000);
    }
    let mut child = cmd.spawn().map_err(|e| format!("无法查询会话索引：{e}"))?;
    if let Some(mut stdin) = child.stdin.take() {
        let payload = serde_json::json!({
            "project_dir": project_dir,
            "query": query.unwrap_or_default(),
            "agent": agent.unwrap_or_default(),
            "page": page.unwrap_or(1),
            "page_size": page_size.unwrap_or(25),
            "refresh": refresh.unwrap_or(false),
            "cursor": cursor.unwrap_or_default(),
        });
        let _ = stdin.write_all(payload.to_string().as_bytes());
    }
    let output = child.wait_with_output().map_err(|e| format!("读取会话索引失败：{e}"))?;
    let text = String::from_utf8_lossy(&output.stdout);
    let start = text.find('{').ok_or_else(|| "会话索引返回为空".to_string())?;
    let dto: SessionPageDto = serde_json::from_str(&text[start..]).map_err(|e| format!("解析会话索引失败：{e}"))?;
    if !dto.error.trim().is_empty() {
        return Err(dto.error);
    }
    Ok(dto)
}

#[tauri::command]
async fn get_session_detail(
    agent: String,
    id: String,
    cwd: String,
    before_seq: Option<i64>,
    limit: Option<u32>,
) -> Result<SessionDetailDto, String> {
    let (py, args) = resolve_script("session-detail")?;
    let mut cmd = Command::new(&py);
    cmd.args(&args)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .env("PYTHONIOENCODING", "utf-8");
    #[cfg(windows)]
    {
        cmd.creation_flags(0x08000000);
    }
    let mut child = cmd.spawn().map_err(|e| format!("无法读取会话详情：{e}"))?;
    if let Some(mut stdin) = child.stdin.take() {
        let mut payload = serde_json::json!({ "agent": agent, "id": id, "cwd": cwd });
        if let Some(l) = limit {
            payload["limit"] = serde_json::json!(l);
        }
        if let Some(b) = before_seq {
            payload["before_seq"] = serde_json::json!(b);
        }
        let _ = stdin.write_all(payload.to_string().as_bytes());
    }
    let output = child.wait_with_output().map_err(|e| format!("读取会话详情失败：{e}"))?;
    let text = String::from_utf8_lossy(&output.stdout);
    let start = text.find('{').ok_or_else(|| "会话详情返回为空".to_string())?;
    serde_json::from_str::<SessionDetailDto>(&text[start..]).map_err(|e| format!("解析会话详情失败：{e}"))
}

#[tauri::command]
async fn resume_session(agent: String, id: String, cwd: String) -> Result<(), String> {
    let a = agent.trim().to_lowercase();
    let sid = id.trim();
    if sid.is_empty()
        || sid.len() > 160
        || !sid.chars().all(|c| c.is_ascii_alphanumeric() || matches!(c, '-' | '_' | '.'))
    {
        return Err("会话 ID 不合法".into());
    }
    let dir = PathBuf::from(cwd.trim());
    if !dir.is_dir() {
        return Err(format!("项目目录不存在：{}", dir.display()));
    }
    let (label, cli_args): (&str, Vec<String>) = match a.as_str() {
        "claude" | "claude-zh" => ("Claude", vec!["claude".into(), "--resume".into(), sid.into()]),
        "codex" => ("Codex", vec!["codex".into(), "resume".into(), "--no-daemon".into(), sid.into()]),
        "grok" => ("Grok", vec!["grok".into(), "--resume".into(), sid.into()]),
        "opencode" => ("OpenCode", vec!["opencode".into(), "--session".into(), sid.into()]),
        _ => return Err(format!("暂不支持从星屿一键继续 {} 会话", a)),
    };
    let short = sid.chars().take(8).collect::<String>();
    let _title = format!("{label} · {short}");
    // 这台机器上 wt.exe 的参数化启动会报 0xd0000008（连 wt new-tab cmd.exe 都失败），
    // 直接用 CREATE_NEW_CONSOLE 起 cmd.exe，由 Windows 默认终端托管，稳定且不经过 wt 命令行解析。
    Command::new("cmd.exe")
        .arg("/k")
        .args(&cli_args)
        .current_dir(&dir)
        .creation_flags(0x00000010)
        .spawn()
        .map(|_| ())
        .map_err(|e| format!("无法打开终端：{e}"))
}

#[tauri::command]
async fn delete_session(agent: String, id: String, cwd: String) -> Result<serde_json::Value, String> {
    let sid = id.trim().to_string();
    if sid.is_empty()
        || sid.len() > 160
        || !sid.chars().all(|c| c.is_ascii_alphanumeric() || matches!(c, '-' | '_' | '.'))
    {
        return Err("会话 ID 不合法".into());
    }
    let (py, args) = resolve_script("session-delete")?;
    let mut cmd = Command::new(&py);
    cmd.args(&args)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .env("PYTHONIOENCODING", "utf-8");
    #[cfg(windows)]
    {
        cmd.creation_flags(0x08000000);
    }
    let mut child = cmd.spawn().map_err(|e| format!("无法删除会话：{e}"))?;
    if let Some(mut stdin) = child.stdin.take() {
        let payload = serde_json::json!({ "agent": agent, "id": sid, "cwd": cwd });
        let _ = stdin.write_all(payload.to_string().as_bytes());
    }
    let output = child.wait_with_output().map_err(|e| format!("删除会话失败：{e}"))?;
    let text = String::from_utf8_lossy(&output.stdout);
    let start = text.find('{').ok_or_else(|| "删除会话返回为空".to_string())?;
    let value: serde_json::Value = serde_json::from_str(&text[start..]).map_err(|e| format!("解析删除结果失败：{e}"))?;
    if value.get("ok").and_then(|v| v.as_bool()) == Some(false) {
        return Err(value.get("error").and_then(|v| v.as_str()).unwrap_or("删除会话失败").to_string());
    }
    Ok(value)
}

#[tauri::command]
fn delete_room(state: State<'_, AppState>, payload: DeleteRoomPayload) -> Result<serde_json::Value, String> {
    let room = payload.room.trim().to_string();
    if room.is_empty() {
        return Err("项目名不能为空".into());
    }
    let delete_knowledge = payload.delete_knowledge;
    let confirm = payload.confirm_name.trim().to_string();
    if delete_knowledge && confirm != room {
        return Err(format!("项目名不匹配：需要输入「{room}」才能同时删除知识空间"));
    }
    let cfg = read_config();
    let pat = cfg.get("pat").and_then(|v| v.as_str()).unwrap_or("").trim().to_string();
    if pat.is_empty() {
        return Err("还没有连接账号（缺少 PAT）".into());
    }
    let Some(base) = api_base(&cfg) else {
        return Err("服务地址为空".into());
    };
    let url = format!("{base}/war-room/rooms/{}", path_escape(&room));
    let body = serde_json::json!({
        "delete_knowledge": delete_knowledge,
        "confirm_name": if delete_knowledge { confirm } else { String::new() },
    });
    let res = http_delete_json(&url, &pat, &body)?;

    // 从本机 config 的项目映射里移除（不区分大小写），避免删除后列表残留
    let mut cfg2 = read_config();
    let mut changed = false;
    if let Some(projects) = cfg2.get_mut("projects").and_then(|v| v.as_object_mut()) {
        let keys: Vec<String> = projects
            .keys()
            .filter(|k| k.eq_ignore_ascii_case(&room))
            .cloned()
            .collect();
        for k in keys {
            projects.remove(&k);
            changed = true;
        }
    }
    if changed {
        if let Ok(text) = serde_json::to_string_pretty(&cfg2) {
            let _ = std::fs::write(config_path(), text);
        }
    }

    // 若本机节点正在运行，重启以移除已删除项目的本地映射
    let was_running = state.0.lock().map(|mut g| child_running(&mut g)).unwrap_or(false);
    if was_running {
        stop_relay_inner(&state.0);
        std::thread::sleep(std::time::Duration::from_millis(200));
        let _ = spawn_relay(&state);
    }
    push_log(&state.0, format!("[node] 已删除项目 {room}（delete_knowledge={delete_knowledge}）"));
    Ok(res)
}

#[tauri::command]
fn pick_folder(initial: Option<String>) -> Option<String> {
    let mut d = rfd::FileDialog::new().set_title("选择项目在本机的目录");
    if let Some(p) = initial {
        let pb = PathBuf::from(&p);
        if pb.is_dir() {
            d = d.set_directory(&pb);
        } else if let Some(parent) = pb.parent() {
            if parent.is_dir() {
                d = d.set_directory(parent);
            }
        }
    }
    d.pick_folder().map(|p| p.to_string_lossy().to_string())
}

// ---------------------------------------------------------------- commands

#[tauri::command]
fn get_state(state: State<'_, AppState>) -> StateDto {
    // 刷新子进程状态 + 判断是否需要后台重探 CLI（绝不阻塞本命令）
    let need_probe = {
        let mut inner = state.0.lock().unwrap();
        let _ = child_running(&mut inner);
        let stale = inner
            .clis_at
            .map(|t| t.elapsed().as_secs() > 45)
            .unwrap_or(true);
        if (inner.clis.is_none() || stale) && !inner.probing {
            inner.probing = true;
            true
        } else {
            false
        }
    };
    if need_probe {
        let arc = state.0.clone();
        std::thread::spawn(move || {
            let (clis, local_models, default_models) = probe_clis();
            if let Ok(mut inner) = arc.lock() {
                inner.clis = Some(clis);
                inner.local_models = local_models;
                inner.default_models = default_models;
                inner.clis_at = Some(Instant::now());
                inner.probing = false;
            }
        });
    }

    let cfg = read_config();
    let (runner, engine_ready) = describe_runner();
    let inner = state.0.lock().unwrap();
    let running = inner.child.is_some();
    let autostart = inner.autostart.unwrap_or(false);
    let uptime_secs = inner.started.map(|t| t.elapsed().as_secs()).unwrap_or(0);
    let relay_pid = inner.child.as_ref().map(|c| c.id());
    let pat = cfg.get("pat").and_then(|v| v.as_str()).unwrap_or("").to_string();
    let pat_tail = if pat.len() > 8 {
        format!("…{}", &pat[pat.len() - 4..])
    } else {
        String::new()
    };
    StateDto {
        hostname: hostname(),
        running,
        node_id: cfg.get("node_id").and_then(|v| v.as_str()).unwrap_or("").to_string(),
        url: cfg
            .get("url")
            .and_then(|v| v.as_str())
            .unwrap_or("https://zhangwansen.click/mcp")
            .to_string(),
        cockpit_url: cockpit_url_from(&cfg),
        has_pat: !pat.trim().is_empty(),
        pat_tail,
        projects: config_projects(&cfg),
        logs: inner.logs.iter().cloned().collect(),
        error: inner.last_error.clone(),
        autostart,
        version: env!("CARGO_PKG_VERSION").to_string(),
        runner,
        engine_ready,
        clis: inner.clis.clone().unwrap_or_default(),
        local_models: inner.local_models.clone(),
        default_models: inner.default_models.clone(),
        uptime_secs,
        relay_pid,
    }
}

#[tauri::command]
fn start_relay(state: State<'_, AppState>) -> Result<(), String> {
    spawn_relay(&state)
}

#[tauri::command]
fn stop_relay(state: State<'_, AppState>) -> Result<(), String> {
    stop_relay_inner(&state.0);
    Ok(())
}

#[tauri::command]
fn restart_relay(state: State<'_, AppState>) -> Result<(), String> {
    stop_relay_inner(&state.0);
    std::thread::sleep(std::time::Duration::from_millis(250));
    spawn_relay(&state)
}

#[tauri::command]
fn refresh_clis(state: State<'_, AppState>) -> Vec<CliDto> {
    let (clis, local_models, default_models) = probe_clis();
    if let Ok(mut inner) = state.0.lock() {
        inner.clis = Some(clis.clone());
        inner.local_models = local_models;
        inner.default_models = default_models;
        inner.clis_at = Some(Instant::now());
        inner.probing = false;
    }
    clis
}

#[tauri::command]
fn open_cockpit() -> Result<String, String> {
    let cfg = read_config();
    let url = cockpit_url_from(&cfg);
    #[cfg(windows)]
    {
        // explorer.exe 是 GUI 子系统程序，不会像 cmd /C start 那样闪黑窗
        Command::new("explorer")
            .arg(&url)
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .spawn()
            .map_err(|e| format!("打开浏览器失败: {e}"))?;
    }
    Ok(url)
}

#[tauri::command]
fn open_config_dir() -> Result<String, String> {
    let dir = xingyu_dir();
    let _ = std::fs::create_dir_all(&dir);
    #[cfg(windows)]
    {
        Command::new("explorer")
            .arg(&dir)
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .spawn()
            .map_err(|e| format!("打开目录失败: {e}"))?;
    }
    Ok(dir.to_string_lossy().to_string())
}

#[tauri::command]
fn save_binding(state: State<'_, AppState>, payload: BindingPayload) -> Result<(), String> {
    let mut cfg = read_config();
    let obj = cfg
        .as_object_mut()
        .ok_or_else(|| "config.json 内容不是对象".to_string())?;

    let url = payload.url.trim();
    if !url.is_empty() {
        obj.insert("url".into(), serde_json::Value::String(url.to_string()));
    }
    let node_id = payload.node_id.trim();
    if !node_id.is_empty() {
        obj.insert("node_id".into(), serde_json::Value::String(node_id.to_string()));
    }
    let pat = payload.pat.trim();
    if !pat.is_empty() {
        obj.insert("pat".into(), serde_json::Value::String(pat.to_string()));
    }
    let mut projects = serde_json::Map::new();
    for p in payload.projects {
        let room = p.room.trim().to_lowercase();
        let path = p.path.trim().to_string();
        if room.is_empty() || path.is_empty() {
            continue;
        }
        projects.insert(room, serde_json::Value::String(path));
    }
    if !projects.is_empty() {
        obj.insert("projects".into(), serde_json::Value::Object(projects));
    }
    if !obj.contains_key("agents") {
        obj.insert("agents".into(), serde_json::Value::String("auto".into()));
    }

    let dir = xingyu_dir();
    std::fs::create_dir_all(&dir).map_err(|e| format!("创建 ~/.xingyu 失败: {e}"))?;
    let text = serde_json::to_string_pretty(&cfg).map_err(|e| e.to_string())?;
    std::fs::write(config_path(), text).map_err(|e| format!("写入 config.json 失败: {e}"))?;
    if !node_id.is_empty() {
        let node_cfg = serde_json::json!({ "node_id": node_id });
        let _ = std::fs::write(
            dir.join("relay-node.json"),
            serde_json::to_string_pretty(&node_cfg).unwrap_or_default(),
        );
    }
    if let Ok(mut inner) = state.0.lock() {
        inner.last_error = None;
    }
    push_log(&state.0, "[node] 已保存绑定到 ~/.xingyu/config.json");
    Ok(())
}

#[tauri::command]
fn set_autostart(state: State<'_, AppState>, payload: AutostartPayload) -> Result<bool, String> {
    #[cfg(windows)]
    {
        if payload.enabled {
            let exe = std::env::current_exe().map_err(|e| e.to_string())?;
            let cmdline = format!("\"{}\" --minimized", exe.display());
            let status = Command::new("reg")
                .args([
                    "add", RUN_KEY, "/v", RUN_VALUE, "/t", "REG_SZ", "/d", &cmdline, "/f",
                ])
                .stdin(Stdio::null())
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .creation_flags(0x08000000)
                .status()
                .map_err(|e| format!("写入开机自启失败: {e}"))?;
            if !status.success() {
                return Err("写入开机自启失败（reg add 非零退出）".into());
            }
        } else {
            let _ = Command::new("reg")
                .args(["delete", RUN_KEY, "/v", RUN_VALUE, "/f"])
                .stdin(Stdio::null())
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .creation_flags(0x08000000)
                .status();
        }
    }
    let enabled = autostart_enabled();
    if let Ok(mut inner) = state.0.lock() {
        inner.autostart = Some(enabled);
    }
    Ok(enabled)
}

fn autostart_enabled() -> bool {
    #[cfg(windows)]
    {
        Command::new("reg")
            .args(["query", RUN_KEY, "/v", RUN_VALUE])
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .creation_flags(0x08000000)
            .status()
            .map(|s| s.success())
            .unwrap_or(false)
    }
    #[cfg(not(windows))]
    {
        false
    }
}

// ---------------------------------------------------------------- app

fn main() {
    #[cfg(windows)]
    if std::env::args().any(|a| a == "--quit") {
        let _ = single_instance::signal_quit();
        return;
    }

    // Only one tray client may run per Windows session. A second launch brings
    // the existing window forward instead of stacking duplicate tray icons/relays.
    #[cfg(windows)]
    let _instance_guard = match single_instance::acquire() {
        Some(guard) => guard,
        None => {
            single_instance::focus_existing();
            return;
        }
    };

    let state = AppState(Arc::new(Mutex::new(Inner {
        child: None,
        logs: VecDeque::new(),
        last_error: None,
        clis: None,
        local_models: serde_json::json!({}),
        default_models: serde_json::json!({}),
        clis_at: None,
        probing: false,
        autostart: None,
        started: None,
    })));
    let state_for_setup = state.clone();

    tauri::Builder::default()
        .manage(state)
        .invoke_handler(tauri::generate_handler![
            get_state,
            start_relay,
            stop_relay,
            restart_relay,
            refresh_clis,
            open_cockpit,
        open_studio_view,
        studio_api,
        studio_sse_start,
            open_config_dir,
            save_binding,
            set_autostart,
            fetch_account,
            delete_room,
            resume_session,
            get_session_detail,
            list_project_sessions,
            delete_session,
            pick_folder,
            get_project_git_diff,
            discover_lan_peers
        ])
        .setup(move |app| {
            let handle = app.handle().clone();
            build_tray(&handle)?;
            let _ = app.remove_tray_by_id("main");

            #[cfg(windows)]
            {
                let handle_for_quit = app.handle().clone();
                let st_for_quit = state_for_setup.clone();
                std::thread::spawn(move || {
                    single_instance::wait_for_quit();
                    stop_relay_inner(&st_for_quit.0);
                    handle_for_quit.exit(0);
                });
            }

            if let Some(w) = app.get_webview_window("main") {
                if std::env::args().any(|a| a == "--minimized") {
                    let _ = w.hide();
                }
            }

            // 启动时：缓存开机自启状态 + 立即探测本机 CLI 与真实模型 + 自动拉起 relay
            let st = state_for_setup.clone();
            std::thread::spawn(move || {
                let enabled = autostart_enabled();
                if let Ok(mut inner) = st.0.lock() {
                    inner.autostart = Some(enabled);
                    inner.probing = true;
                }
                let (clis, local_models, default_models) = probe_clis();
                if let Ok(mut inner) = st.0.lock() {
                    inner.clis = Some(clis);
                    inner.local_models = local_models;
                    inner.default_models = default_models;
                    inner.clis_at = Some(Instant::now());
                    inner.probing = false;
                }
                if let Err(e) = spawn_relay(&st) {
                    push_log(&st.0, format!("[node] 自动启动跳过：{e}"));
                }
            });
            Ok(())
        })
        .on_window_event(|window, event| {
            if let tauri::WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = window.hide();
            }
        })
        .run(tauri::generate_context!())
        .expect("error while running xingyu-node");
}

fn toggle_main_window(app: &AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        match w.is_visible() {
            Ok(true) => {
                let _ = w.hide();
            }
            _ => {
                let _ = w.show();
                let _ = w.set_focus();
            }
        }
    }
}

fn build_tray(app: &AppHandle) -> tauri::Result<()> {
    let show = MenuItem::with_id(app, "show", "显示主窗口", true, None::<&str>)?;
    let cockpit = MenuItem::with_id(app, "cockpit", "打开工作室", true, None::<&str>)?;
    let restart = MenuItem::with_id(app, "restart", "重启节点", true, None::<&str>)?;
    let quit = MenuItem::with_id(app, "quit", "退出星屿节点", true, None::<&str>)?;
    let sep1 = PredefinedMenuItem::separator(app)?;
    let sep2 = PredefinedMenuItem::separator(app)?;
    let menu = Menu::with_items(app, &[&show, &sep1, &cockpit, &restart, &sep2, &quit])?;

    let mut builder = TrayIconBuilder::with_id("xingyu-node-tray")
        .tooltip("星屿节点 · Xingyu Node")
        .menu(&menu)
        .show_menu_on_left_click(false)
        .on_menu_event(|app, event| match event.id.as_ref() {
            "show" => {
                if let Some(w) = app.get_webview_window("main") {
                    let _ = w.show();
                    let _ = w.set_focus();
                }
            }
            "cockpit" => {
                let _ = open_cockpit();
            }
            "restart" => {
                if let Some(st) = app.try_state::<AppState>() {
                    stop_relay_inner(&st.0);
                    std::thread::sleep(std::time::Duration::from_millis(250));
                    if let Err(e) = spawn_relay(&st) {
                        push_log(&st.0, format!("[node] 重启失败：{e}"));
                    }
                }
            }
            "quit" => {
                if let Some(st) = app.try_state::<AppState>() {
                    stop_relay_inner(&st.0);
                }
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
                toggle_main_window(tray.app_handle());
            }
        });

    if let Some(icon) = app.default_window_icon().cloned() {
        builder = builder.icon(icon);
    }
    builder.build(app)?;
    Ok(())
}