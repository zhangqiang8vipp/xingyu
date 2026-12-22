// 星屿节点 · Xingyu Node (desktop client v0)
// - 托盘常驻：关窗口只隐藏，退出走托盘菜单
// - 拉起并守护本机 relay（engine/scripts/xingyu.py up，或打包后的 xingyu-relay.exe）
// - 读取/保存 ~/.xingyu/config.json，一键打开 Web 指挥台

#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use serde::{Deserialize, Serialize};
use std::collections::VecDeque;
use std::io::{BufRead, BufReader};
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};
use std::sync::{Arc, Mutex};
use std::time::{Instant, SystemTime, UNIX_EPOCH};
use tauri::menu::{Menu, MenuItem, PredefinedMenuItem};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::{AppHandle, Manager, State};
#[cfg(windows)]
use std::os::windows::process::CommandExt;

const RUN_KEY: &str = r"HKCU\Software\Microsoft\Windows\CurrentVersion\Run";
const RUN_VALUE: &str = "XingyuNode";
const BUILTIN_ORDER: [&str; 11] = [
    "claude", "claude-us", "codex", "agy", "gemini", "grok", "dsh", "opencode", "qwen", "kimi", "hermes",
];

struct Inner {
    child: Option<Child>,
    logs: VecDeque<String>,
    last_error: Option<String>,
    clis: Option<Vec<CliDto>>,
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
    uptime_secs: u64,
    relay_pid: Option<u32>,
}

#[derive(Serialize, Clone)]
struct RoomDto {
    room: String,
    local_path: String,
    source: String, // config | auto | ""
    enabled: bool,
    has_relay: bool,
}

#[derive(Serialize, Clone)]
struct AccountDto {
    ok: bool,
    display_name: String,
    handle: String,
    role: String,
    email: String,
    rooms: Vec<RoomDto>,
    error: Option<String>,
}

#[derive(Deserialize)]
struct BindingPayload {
    node_id: String,
    url: String,
    pat: String,
    projects: Vec<ProjectDto>,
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
        if !name.chars().next().map(|c| c.is_ascii_digit()).unwrap_or(false) {
            continue; // 跳过 latest / 3.13 之类的别名目录
        }
        let cand = entry.path().join("python.exe");
        if cand.is_file() {
            let ver: Vec<u32> = name
                .split('.')
                .filter_map(|s| s.parse::<u32>().ok())
                .collect();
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
                roots.push(PathBuf::from(l).join("mise").join("installs").join("python"));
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

fn cockpit_url_from(cfg: &serde_json::Value) -> String {
    let raw = cfg
        .get("url")
        .and_then(|v| v.as_str())
        .unwrap_or("https://zhangwansen.click/mcp")
        .trim()
        .trim_end_matches('/');
    let base = raw.strip_suffix("/mcp").unwrap_or(raw).trim_end_matches('/');
    format!("{base}/studio?view=rooms")
}

// ---------------------------------------------------------------- cli probe

fn probe_clis() -> Vec<CliDto> {
    let (py, args) = match resolve_script("agents") {
        Ok(v) => v,
        Err(e) => {
            return vec![CliDto { name: "probe".into(), ok: false, note: e }];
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
        Err(e) => return vec![CliDto { name: "probe".into(), ok: false, note: format!("探测失败: {e}") }],
    };
    let text = String::from_utf8_lossy(&output.stdout);
    let json_start = text.find('{').unwrap_or(0);
    let parsed: Option<serde_json::Value> = serde_json::from_str(&text[json_start..]).ok();
    let Some(v) = parsed else {
        return vec![CliDto { name: "probe".into(), ok: false, note: "探测输出无法解析".into() }];
    };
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
    let mut push = |name: &str, note: &str| {
        if seen.iter().any(|s| s == name) {
            return;
        }
        seen.push(name.to_string());
        clis.push(CliDto {
            name: name.to_string(),
            ok: active.iter().any(|a| a == &name.to_lowercase()),
            note: note.to_string(),
        });
    };
    if let Some(rep) = report {
        for name in BUILTIN_ORDER {
            if let Some(note) = rep.get(name).and_then(|v| v.as_str()) {
                push(name, note);
            }
        }
        for (name, val) in rep {
            if !BUILTIN_ORDER.contains(&name.as_str()) {
                push(name, val.as_str().unwrap_or(""));
            }
        }
    }
    for a in &active {
        push(a, "ready");
    }
    if clis.is_empty() {
        clis.push(CliDto { name: "probe".into(), ok: false, note: "没有探测结果".into() });
    }
    clis
}

// ---------------------------------------------------------------- relay process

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
            let msg = "缺少项目映射：请至少绑定一个 项目房间 → 本地目录".to_string();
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
    Some(format!("{b}/api/engine/api/v1"))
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

    if let Ok(ov) = http_get_json(&format!("{base}/war-room/overview"), &pat) {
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
            if !cfg_path.is_empty() {
                RoomDto {
                    has_relay: relay_nodes.contains_key(&room) || relay_nodes.contains_key(&key),
                    room,
                    local_path: cfg_path,
                    source: "config".into(),
                    enabled: true,
                }
            } else if let Some(auto) = detect_local_dir(&room) {
                RoomDto {
                    has_relay: relay_nodes.contains_key(&room) || relay_nodes.contains_key(&key),
                    room,
                    local_path: auto,
                    source: "auto".into(),
                    enabled: true,
                }
            } else {
                RoomDto {
                    has_relay: relay_nodes.contains_key(&room) || relay_nodes.contains_key(&key),
                    room,
                    local_path: String::new(),
                    source: String::new(),
                    enabled: false,
                }
            }
        })
        .collect();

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
fn fetch_account() -> AccountDto {
    fetch_account_inner()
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
            let clis = probe_clis();
            if let Ok(mut inner) = arc.lock() {
                inner.clis = Some(clis);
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
    let clis = probe_clis();
    if let Ok(mut inner) = state.0.lock() {
        inner.clis = Some(clis.clone());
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
    let state = AppState(Arc::new(Mutex::new(Inner {
        child: None,
        logs: VecDeque::new(),
        last_error: None,
        clis: None,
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
            open_config_dir,
            save_binding,
            set_autostart,
            fetch_account,
            pick_folder
        ])
        .setup(move |app| {
            let handle = app.handle().clone();
            build_tray(&handle)?;

            if let Some(w) = app.get_webview_window("main") {
                if std::env::args().any(|a| a == "--minimized") {
                    let _ = w.hide();
                }
            }

            // 启动时：缓存开机自启状态 + 若有配置则自动拉起 relay（失败写入日志，不阻塞界面）
            let st = state_for_setup.clone();
            std::thread::spawn(move || {
                let enabled = autostart_enabled();
                if let Ok(mut inner) = st.0.lock() {
                    inner.autostart = Some(enabled);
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
    let cockpit = MenuItem::with_id(app, "cockpit", "打开指挥台", true, None::<&str>)?;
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