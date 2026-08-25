mod features;
mod nearby;

use features::DesktopFeatures;

use base64::{engine::general_purpose::STANDARD as BASE64, Engine as _};
use chrono::Utc;
use image::{DynamicImage, ImageFormat, Luma};
use nearby::{NearbyFile, NearbyPeer, NearbyService, NearbySession, NearbySnapshot};
use qrcode::QrCode;
use reqwest::blocking::Client;
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use std::{
    collections::HashMap,
    env,
    fs::{self, OpenOptions},
    io::Cursor,
    path::{Path, PathBuf},
    process::{Child, Command, Stdio},
    sync::{Arc, Mutex},
    time::Duration,
};
#[cfg(desktop)]
use tauri::{menu::MenuBuilder, tray::TrayIconBuilder, Manager, WindowEvent};
use tauri::{AppHandle, State};
use tauri_plugin_dialog::DialogExt;
use tauri_plugin_opener::OpenerExt;

const GATEWAY_URL: &str = "http://127.0.0.1:8090";
const XALLET_RUNTIME_PROTOCOL: &str = "xallet.runtime/v1";
#[cfg(target_os = "macos")]
const MACOS_LAUNCH_AGENT_LABEL: &str = "com.xallet.runtime";
#[cfg(target_os = "windows")]
const WINDOWS_RUNTIME_TASK_NAME: &str = "Xallet Runtime";

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
struct DesktopPort {
    name: String,
    port: u16,
    protocol: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
struct DesktopTarget {
    id: String,
    name: String,
    kind: String,
    driver: String,
    action: String,
    command: String,
    supported: bool,
    message: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
struct DesktopService {
    id: String,
    name: String,
    summary: String,
    category: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    features: Vec<String>,
    status: String,
    message: String,
    #[serde(default)]
    ports: Vec<DesktopPort>,
    #[serde(default)]
    targets: Vec<DesktopTarget>,
    #[serde(default)]
    logs: Vec<String>,
    updated_at: String,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
struct DesktopRuntimeWorker {
    #[serde(default)]
    schema: String,
    id: String,
    package_id: String,
    #[serde(default)]
    container_id: String,
    #[serde(default)]
    manager_package_id: String,
    #[serde(default)]
    status: String,
    ownership: String,
    #[serde(default)]
    observed_at: String,
    #[serde(default)]
    cpu_percent: f64,
    #[serde(default)]
    memory_bytes: u64,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
struct DesktopRuntimePackage {
    #[serde(default)]
    schema: String,
    id: String,
    #[serde(default)]
    name: String,
    #[serde(default)]
    source_kind: String,
    #[serde(default)]
    version: String,
    #[serde(default)]
    roles: Vec<String>,
    #[serde(default)]
    capabilities: Vec<String>,
    #[serde(default)]
    observed_at: String,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
struct DesktopRuntimeRelation {
    #[serde(default)]
    schema: String,
    from: String,
    to: String,
    kind: String,
    #[serde(default)]
    evidence: Vec<String>,
    #[serde(default)]
    confidence: String,
    #[serde(default)]
    observed_at: String,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
struct DesktopRuntimeInventory {
    #[serde(default)]
    schema: String,
    node_id: String,
    entity_id: String,
    #[serde(default)]
    workers: Vec<DesktopRuntimeWorker>,
    #[serde(default)]
    containers: Vec<DesktopRuntimeContainer>,
    #[serde(default)]
    relations: Vec<DesktopRuntimeRelation>,
    #[serde(default)]
    packages: Vec<DesktopRuntimePackage>,
    observed_at: String,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
struct DesktopRuntimeContainer {
    id: String,
    manager_package_id: String,
    status: String,
    #[serde(default)]
    health: String,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
struct RegistryHealth {
    #[serde(default)]
    url: String,
}

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase")]
struct GatewayRuntimeInfo {
    #[serde(default)]
    ok: bool,
    #[serde(default)]
    service: String,
    #[serde(default)]
    protocol: String,
    #[serde(default)]
    version: String,
}

enum GatewayProbe {
    Compatible(GatewayRuntimeInfo),
    Occupied(String),
    Unavailable,
}

#[derive(Debug, Clone, Deserialize, Default)]
struct InstallConfig {
    #[serde(default)]
    binary: String,
    #[serde(default)]
    args: Vec<String>,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
struct TargetConfig {
    #[serde(skip)]
    id: String,
    #[serde(default)]
    name: String,
    driver: String,
    #[serde(default)]
    supported: Option<bool>,
    #[serde(default)]
    message: String,
    #[serde(default)]
    action: String,
    #[serde(default)]
    command: String,
    #[serde(default)]
    cwd: String,
    #[serde(default)]
    binary: String,
    #[serde(default)]
    args: Vec<String>,
    #[serde(default)]
    detached: bool,
    #[serde(default, rename = "timeoutSeconds")]
    _timeout_seconds: u64,
    #[serde(default)]
    env: HashMap<String, String>,
    #[serde(default)]
    install: InstallConfig,
}

#[derive(Debug, Clone, Deserialize)]
struct ServiceConfig {
    id: String,
    name: String,
    #[serde(default)]
    summary: String,
    #[serde(default)]
    category: String,
    #[serde(default)]
    features: Vec<String>,
    #[serde(default)]
    ports: Vec<DesktopPort>,
    #[serde(default)]
    health: RegistryHealth,
    runners: HashMap<String, TargetConfig>,
}

struct DesktopState {
    root: PathBuf,
    features: DesktopFeatures,
    catalog: Mutex<Vec<ServiceConfig>>,
    services: Mutex<HashMap<String, DesktopService>>,
    daemon: Mutex<Option<Child>>,
    #[allow(dead_code)]
    daemon_status: Mutex<String>,
    nearby: Arc<NearbyService>,
}

impl DesktopState {
    fn new() -> Self {
        let root = find_workspace_root().unwrap_or_else(desktop_data_root);
        let features = DesktopFeatures::load(&root);
        let (daemon, daemon_status) = start_daemon_if_needed(&root, &features);
        let catalog = load_registry_from_gateway().unwrap_or_default();
        let services = catalog
            .iter()
            .map(|config| {
                (
                    config.id.clone(),
                    initial_service(config, "loaded from registry"),
                )
            })
            .collect();
        let nearby = NearbyService::new(client_config_root());
        Self {
            root,
            features,
            catalog: Mutex::new(catalog),
            services: Mutex::new(services),
            daemon: Mutex::new(daemon),
            daemon_status: Mutex::new(daemon_status),
            nearby,
        }
    }
}

impl Drop for DesktopState {
    fn drop(&mut self) {
        let _ = self.nearby.stop();
        // xalletd is the per-user runtime, not a child process owned by the
        // desktop window. A desktop-launched fallback remains available for
        // other Link peers after this UI closes.
    }
}

fn client_config_root() -> PathBuf {
    if cfg!(target_os = "windows") {
        if let Some(path) = env::var_os("APPDATA") {
            return PathBuf::from(path).join("Xallet");
        }
    }
    if cfg!(target_os = "macos") {
        if let Some(path) = env::var_os("HOME") {
            return PathBuf::from(path)
                .join("Library")
                .join("Application Support")
                .join("Xallet");
        }
    }
    if let Some(path) = env::var_os("XDG_CONFIG_HOME") {
        return PathBuf::from(path).join("xallet");
    }
    env::var_os("HOME")
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("."))
        .join(".config")
        .join("xallet")
}

fn now() -> String {
    Utc::now().to_rfc3339()
}

fn initial_service(config: &ServiceConfig, message: &str) -> DesktopService {
    DesktopService {
        id: config.id.clone(),
        name: config.name.clone(),
        summary: config.summary.clone(),
        category: if config.category.is_empty() {
            "service".into()
        } else {
            config.category.clone()
        },
        features: config.features.clone(),
        status: "stopped".into(),
        message: message.into(),
        ports: config.ports.clone(),
        targets: public_targets(&config.runners),
        logs: Vec::new(),
        updated_at: now(),
    }
}

fn sync_service_shape(service: &mut DesktopService, config: &ServiceConfig) {
    service.name.clone_from(&config.name);
    service.summary.clone_from(&config.summary);
    service.category = if config.category.is_empty() {
        "service".into()
    } else {
        config.category.clone()
    };
    service.features.clone_from(&config.features);
    service.ports.clone_from(&config.ports);
    service.targets = public_targets(&config.runners);
}

fn public_targets(runners: &HashMap<String, TargetConfig>) -> Vec<DesktopTarget> {
    let mut entries: Vec<_> = runners.iter().collect();
    entries.sort_by_key(|(id, _)| *id);
    entries
        .into_iter()
        .map(|(id, target)| DesktopTarget {
            id: id.clone(),
            name: target_name(id, target),
            kind: if id == "local" {
                "local".into()
            } else {
                id.clone()
            },
            driver: target.driver.clone(),
            action: target_action(target),
            command: target_command(target),
            supported: target_supported(target),
            message: target_message(target),
        })
        .collect()
}

fn target_name(id: &str, target: &TargetConfig) -> String {
    if !target.name.is_empty() {
        return target.name.clone();
    }
    id.split('-')
        .map(|word| {
            let mut chars = word.chars();
            chars
                .next()
                .map(|first| first.to_uppercase().collect::<String>() + chars.as_str())
                .unwrap_or_default()
        })
        .collect::<Vec<_>>()
        .join(" ")
}

fn target_action(target: &TargetConfig) -> String {
    if !target.action.is_empty() {
        return target.action.clone();
    }
    match target.driver.as_str() {
        "cloudflare-worker" | "vercel" | "deploy-command" => "deploy".into(),
        _ if target.detached => "start".into(),
        _ => "run".into(),
    }
}

fn target_supported(target: &TargetConfig) -> bool {
    target.supported.unwrap_or(matches!(
        target.driver.as_str(),
        "oci" | "process" | "deploy-command" | "cloudflare-worker" | "vercel"
    ))
}

fn target_message(target: &TargetConfig) -> String {
    if !target.message.is_empty() {
        target.message.clone()
    } else if target_supported(target) {
        "Loaded from registry".into()
    } else {
        "This runner is advertised by the registry but is not executable by the desktop host."
            .into()
    }
}

fn target_command(target: &TargetConfig) -> String {
    if !target.command.is_empty() {
        return target.command.clone();
    }
    if target.driver == "oci" {
        return "desired state: running".into();
    }
    format!("{} {}", target.binary, target.args.join(" "))
        .trim()
        .to_string()
}

fn find_workspace_root() -> Option<PathBuf> {
    let mut candidates = Vec::new();
    if let Ok(root) = env::var("XALLET_ROOT") {
        candidates.push(PathBuf::from(root));
    }
    if let Ok(current) = env::current_dir() {
        candidates.push(current);
    }
    if let Ok(executable) = env::current_exe() {
        if let Some(parent) = executable.parent() {
            candidates.push(parent.to_path_buf());
        }
    }
    for candidate in candidates {
        for ancestor in candidate.ancestors() {
            if ancestor.join("backend/go.mod").is_file()
                || ancestor.join("backend/cmd/xalletd").is_dir()
                || ancestor.join(".xallet").is_dir()
            {
                return Some(ancestor.to_path_buf());
            }
        }
    }
    None
}

// A packaged desktop application has no workspace root. Keep its mutable
// control-plane state in the user's application-support directory; bundled
// registry files and xalletd itself are resolved separately from Resources.
fn desktop_data_root() -> PathBuf {
    if let Some(root) = env::var_os("XALLET_DATA_ROOT") {
        return PathBuf::from(root);
    }
    #[cfg(target_os = "macos")]
    if let Some(home) = env::var_os("HOME") {
        return PathBuf::from(home)
            .join("Library")
            .join("Application Support")
            .join("Xallet");
    }
    #[cfg(target_os = "windows")]
    if let Some(local_app_data) = env::var_os("LOCALAPPDATA") {
        return PathBuf::from(local_app_data).join("Xallet");
    }
    #[cfg(target_os = "windows")]
    if let Some(app_data) = env::var_os("APPDATA") {
        return PathBuf::from(app_data).join("Xallet");
    }
    #[cfg(target_os = "linux")]
    if let Some(state_home) = env::var_os("XDG_STATE_HOME") {
        return PathBuf::from(state_home).join("xallet");
    }
    #[cfg(target_os = "linux")]
    if let Some(home) = env::var_os("HOME") {
        return PathBuf::from(home)
            .join(".local")
            .join("state")
            .join("xallet");
    }
    env::current_dir()
        .unwrap_or_else(|_| PathBuf::from("."))
        .join(".xallet")
}

fn bundled_resource_root() -> Option<PathBuf> {
    let executable = env::current_exe().ok()?;
    #[cfg(target_os = "macos")]
    {
        return executable
            .parent()?
            .parent()
            .map(|contents| contents.join("Resources"));
    }
    #[cfg(not(target_os = "macos"))]
    {
        executable.parent().map(|parent| parent.join("resources"))
    }
}

fn gateway_client() -> Result<Client, String> {
    Client::builder()
        .timeout(Duration::from_secs(5))
        .build()
        .map_err(|error| error.to_string())
}

fn gateway_request(
    method: reqwest::Method,
    path: &str,
    body: Option<Value>,
) -> Result<Value, String> {
    let client = gateway_client()?;
    let mut request = client.request(method, format!("{GATEWAY_URL}{path}"));
    if let Some(body) = body {
        request = request.json(&body);
    }
    let response = request.send().map_err(|error| error.to_string())?;
    let status = response.status();
    if !status.is_success() {
        let message = response.text().unwrap_or_default();
        return Err(format!("xalletd returned {status}: {}", message.trim()));
    }
    response.json().map_err(|error| error.to_string())
}

fn load_registry_from_gateway() -> Result<Vec<ServiceConfig>, String> {
    let payload = gateway_request(reqwest::Method::GET, "/api/registry/services", None)?;
    let services = payload
        .get("services")
        .cloned()
        .unwrap_or_else(|| Value::Array(Vec::new()));
    let mut catalog: Vec<ServiceConfig> = serde_json::from_value(services)
        .map_err(|error| format!("decode registry catalog: {error}"))?;
    for config in &mut catalog {
        for (id, target) in &mut config.runners {
            target.id = id.clone();
        }
    }
    Ok(catalog)
}

fn probe_gateway() -> GatewayProbe {
    let client = match gateway_client() {
        Ok(client) => client,
        Err(error) => return GatewayProbe::Occupied(error),
    };
    let response = match client.get(format!("{GATEWAY_URL}/healthz")).send() {
        Ok(response) => response,
        Err(error) if error.is_connect() || error.is_timeout() => return GatewayProbe::Unavailable,
        Err(error) => return GatewayProbe::Occupied(error.to_string()),
    };
    if !response.status().is_success() {
        return GatewayProbe::Occupied(format!("HTTP {}", response.status()));
    }
    let payload = match response.json::<GatewayRuntimeInfo>() {
        Ok(payload) => payload,
        Err(error) => return GatewayProbe::Occupied(format!("invalid runtime identity: {error}")),
    };
    if !payload.ok || payload.service != "xalletd" || payload.protocol != XALLET_RUNTIME_PROTOCOL {
        return GatewayProbe::Occupied(format!(
            "incompatible runtime service={} protocol={} version={}",
            payload.service, payload.protocol, payload.version
        ));
    }
    GatewayProbe::Compatible(payload)
}

fn gateway_available() -> bool {
    matches!(probe_gateway(), GatewayProbe::Compatible(_))
}

fn daemon_log_tail(path: &Path) -> String {
    fs::read_to_string(path)
        .ok()
        .and_then(|contents| {
            contents
                .lines()
                .rev()
                .find(|line| !line.trim().is_empty())
                .map(str::trim)
                .map(ToOwned::to_owned)
        })
        .unwrap_or_default()
}

fn runtime_binary(root: &Path) -> Option<PathBuf> {
    let executable_name = if cfg!(windows) {
        "xalletd.exe"
    } else {
        "xalletd"
    };
    if let Ok(binary) = env::var("XALLET_DAEMON") {
        let path = PathBuf::from(binary);
        if path.is_file() {
            return Some(path);
        }
    }
    let development_binary = root.join("dist/desktop/daemon").join(executable_name);
    if development_binary.is_file() {
        return Some(development_binary);
    }
    if let Some(binary) = bundled_resource_root().map(|resources| resources.join(executable_name)) {
        if binary.is_file() {
            return Some(binary);
        }
    }
    env::current_exe()
        .ok()
        .and_then(|path| path.parent().map(|parent| parent.join(executable_name)))
        .filter(|path| path.is_file())
}

fn xml_escape(value: &str) -> String {
    value
        .replace('&', "&amp;")
        .replace('<', "&lt;")
        .replace('>', "&gt;")
        .replace('"', "&quot;")
        .replace('\'', "&apos;")
}

#[cfg(target_os = "macos")]
fn launch_agent_domain() -> Result<String, String> {
    let output = Command::new("id")
        .arg("-u")
        .output()
        .map_err(|error| format!("find macOS user id: {error}"))?;
    if !output.status.success() {
        return Err("macOS user id lookup failed".into());
    }
    let uid = String::from_utf8_lossy(&output.stdout).trim().to_string();
    if uid.is_empty() || !uid.chars().all(|character| character.is_ascii_digit()) {
        return Err("macOS user id was invalid".into());
    }
    Ok(format!("gui/{uid}"))
}

#[cfg(target_os = "macos")]
fn launch_agent_path() -> Result<PathBuf, String> {
    let home = env::var_os("HOME")
        .map(PathBuf::from)
        .ok_or_else(|| "HOME is not set; cannot install Xallet LaunchAgent".to_string())?;
    Ok(home
        .join("Library")
        .join("LaunchAgents")
        .join(format!("{MACOS_LAUNCH_AGENT_LABEL}.plist")))
}

#[cfg(target_os = "macos")]
fn launch_agent_plist(root: &Path, binary: &Path) -> Result<String, String> {
    let launch_root = root.display().to_string();
    let binary = binary.display().to_string();
    let data_root = root.display().to_string();
    let log_root = PathBuf::from(&data_root).join(".xallet").join("logs");
    fs::create_dir_all(&log_root)
        .map_err(|error| format!("create LaunchAgent log directory: {error}"))?;
    let registry_root = bundled_resource_root()
        .filter(|path| path.join("infra/registry/services").is_dir())
        .map(|path| path.display().to_string());
    let stdout = log_root
        .join("xalletd-launchagent.log")
        .display()
        .to_string();
    let stderr = log_root
        .join("xalletd-launchagent.error.log")
        .display()
        .to_string();

    let mut environment = vec![
        ("XALLET_ROOT", launch_root.clone()),
        ("XALLET_DATA_ROOT", data_root),
        ("XALLET_BIND", "127.0.0.1:8090".into()),
        (
            "XALLET_PASSKEY_RP_ID",
            env::var("XALLET_PASSKEY_RP_ID").unwrap_or_else(|_| "localhost".into()),
        ),
        (
            "XALLET_PASSKEY_ORIGINS",
            env::var("XALLET_PASSKEY_ORIGINS")
                .unwrap_or_else(|_| "http://localhost:8090,tauri://localhost".into()),
        ),
        (
            "PATH",
            "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin".into(),
        ),
    ];
    if let Some(registry_root) = registry_root {
        environment.push(("XALLET_REGISTRY_ROOT", registry_root));
        environment.push(("XALLET_REGISTRY_SOURCE", "filesystem".into()));
    }
    let environment_xml = environment
        .into_iter()
        .map(|(key, value)| {
            format!(
                "        <key>{}</key>\n        <string>{}</string>",
                xml_escape(key),
                xml_escape(&value)
            )
        })
        .collect::<Vec<_>>()
        .join("\n");
    Ok(format!(
        r#"<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>{label}</string>
    <key>ProgramArguments</key>
    <array>
        <string>{binary}</string>
    </array>
    <key>WorkingDirectory</key>
    <string>{root}</string>
    <key>EnvironmentVariables</key>
    <dict>
{environment}
    </dict>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>ProcessType</key>
    <string>Interactive</string>
    <key>ThrottleInterval</key>
    <integer>5</integer>
    <key>StandardOutPath</key>
    <string>{stdout}</string>
    <key>StandardErrorPath</key>
    <string>{stderr}</string>
</dict>
</plist>
"#,
        label = xml_escape(MACOS_LAUNCH_AGENT_LABEL),
        binary = xml_escape(&binary),
        root = xml_escape(&launch_root),
        environment = environment_xml,
        stdout = xml_escape(&stdout),
        stderr = xml_escape(&stderr),
    ))
}

#[cfg(target_os = "macos")]
fn install_runtime_service(root: &Path) -> Result<String, String> {
    let binary = runtime_binary(root).ok_or_else(|| {
        "xalletd binary is not available for LaunchAgent installation".to_string()
    })?;
    let plist_path = launch_agent_path()?;
    if let Some(parent) = plist_path.parent() {
        fs::create_dir_all(parent)
            .map_err(|error| format!("create LaunchAgent directory: {error}"))?;
    }
    let plist = launch_agent_plist(root, &binary)?;
    fs::write(&plist_path, plist).map_err(|error| format!("write Xallet LaunchAgent: {error}"))?;
    use std::os::unix::fs::PermissionsExt;
    fs::set_permissions(&plist_path, fs::Permissions::from_mode(0o600))
        .map_err(|error| format!("protect Xallet LaunchAgent: {error}"))?;

    let domain = launch_agent_domain()?;
    let service = format!("{domain}/{MACOS_LAUNCH_AGENT_LABEL}");
    let loaded = Command::new("launchctl")
        .args(["print", service.as_str()])
        .status()
        .map(|status| status.success())
        .unwrap_or(false);
    if !loaded {
        let status = Command::new("launchctl")
            .args([
                "bootstrap",
                domain.as_str(),
                plist_path.to_string_lossy().as_ref(),
            ])
            .status()
            .map_err(|error| format!("bootstrap Xallet LaunchAgent: {error}"))?;
        if !status.success() {
            return Err(format!("launchctl bootstrap exited with {status}"));
        }
    }
    Ok(format!("LaunchAgent active: {}", plist_path.display()))
}

#[cfg(target_os = "macos")]
fn remove_runtime_service() -> Result<String, String> {
    let plist_path = launch_agent_path()?;
    let domain = launch_agent_domain()?;
    let service = format!("{domain}/{MACOS_LAUNCH_AGENT_LABEL}");
    let _ = Command::new("launchctl")
        .args([
            "bootout",
            domain.as_str(),
            plist_path.to_string_lossy().as_ref(),
        ])
        .status();
    if plist_path.exists() {
        fs::remove_file(&plist_path)
            .map_err(|error| format!("remove Xallet LaunchAgent: {error}"))?;
    }
    Ok(format!("LaunchAgent removed: {service}"))
}

#[cfg(target_os = "linux")]
const LINUX_RUNTIME_SERVICE_NAME: &str = "xalletd.service";

#[cfg(target_os = "linux")]
fn systemd_escape(value: &str) -> String {
    value
        .replace('\\', "\\\\")
        .replace('"', "\\\"")
        .replace('$', "\\$")
        .replace('`', "\\`")
}

#[cfg(target_os = "linux")]
fn systemd_unit(root: &Path, binary: &Path) -> String {
    let root = systemd_escape(&root.display().to_string());
    let binary = systemd_escape(&binary.display().to_string());
    let registry = bundled_resource_root()
        .filter(|path| path.join("infra/registry/services").is_dir())
        .map(|path| systemd_escape(&path.display().to_string()));
    let mut environment = vec![
        format!("Environment=\"XALLET_ROOT={root}\""),
        format!("Environment=\"XALLET_DATA_ROOT={root}\""),
        "Environment=\"XALLET_BIND=127.0.0.1:8090\"".into(),
        format!(
            "Environment=\"XALLET_PASSKEY_RP_ID={}\"",
            systemd_escape(
                &env::var("XALLET_PASSKEY_RP_ID").unwrap_or_else(|_| "localhost".into())
            )
        ),
        format!(
            "Environment=\"XALLET_PASSKEY_ORIGINS={}\"",
            systemd_escape(
                &env::var("XALLET_PASSKEY_ORIGINS")
                    .unwrap_or_else(|_| "http://localhost:8090".into())
            )
        ),
        "Environment=\"PATH=/usr/local/bin:/usr/bin:/bin\"".into(),
    ];
    if let Some(registry) = registry {
        environment.push(format!("Environment=\"XALLET_REGISTRY_ROOT={registry}\""));
        environment.push("Environment=\"XALLET_REGISTRY_SOURCE=filesystem\"".into());
    }
    format!(
        "[Unit]\nDescription=Xallet Runtime\nAfter=graphical-session.target\n\n[Service]\nExecStart=\"{binary}\"\nWorkingDirectory=\"{root}\"\n{}\nRestart=on-failure\nRestartSec=5\n\n[Install]\nWantedBy=default.target\n",
        environment.join("\n")
    )
}

#[cfg(target_os = "linux")]
fn install_runtime_service(root: &Path) -> Result<String, String> {
    let binary = runtime_binary(root)
        .ok_or_else(|| "xalletd binary is not available for systemd installation".to_string())?;
    let home = env::var_os("HOME")
        .map(PathBuf::from)
        .ok_or_else(|| "HOME is not set; cannot install the Xallet user service".to_string())?;
    let unit_directory = home.join(".config/systemd/user");
    fs::create_dir_all(&unit_directory)
        .map_err(|error| format!("create systemd user unit directory: {error}"))?;
    let unit_path = unit_directory.join(LINUX_RUNTIME_SERVICE_NAME);
    fs::write(&unit_path, systemd_unit(root, &binary))
        .map_err(|error| format!("write Xallet systemd user unit: {error}"))?;

    let reload = Command::new("systemctl")
        .args(["--user", "daemon-reload"])
        .status()
        .map_err(|error| format!("reload systemd user units: {error}"))?;
    if !reload.success() {
        return Err(format!(
            "systemctl --user daemon-reload exited with {reload}"
        ));
    }
    let enable = Command::new("systemctl")
        .args(["--user", "enable", "--now", LINUX_RUNTIME_SERVICE_NAME])
        .status()
        .map_err(|error| format!("enable Xallet systemd user unit: {error}"))?;
    if !enable.success() {
        return Err(format!(
            "systemctl --user enable --now exited with {enable}"
        ));
    }
    Ok(format!(
        "systemd user service active: {}",
        unit_path.display()
    ))
}

#[cfg(target_os = "linux")]
fn remove_runtime_service() -> Result<String, String> {
    let home = env::var_os("HOME")
        .map(PathBuf::from)
        .ok_or_else(|| "HOME is not set; cannot remove the Xallet user service".to_string())?;
    let unit_path = home
        .join(".config/systemd/user")
        .join(LINUX_RUNTIME_SERVICE_NAME);
    let _ = Command::new("systemctl")
        .args(["--user", "disable", "--now", LINUX_RUNTIME_SERVICE_NAME])
        .status();
    if unit_path.exists() {
        fs::remove_file(&unit_path)
            .map_err(|error| format!("remove Xallet systemd user unit: {error}"))?;
        let _ = Command::new("systemctl")
            .args(["--user", "daemon-reload"])
            .status();
    }
    Ok(format!(
        "systemd user service removed: {}",
        unit_path.display()
    ))
}

#[cfg(target_os = "windows")]
fn windows_batch_escape(value: &str) -> String {
    value.replace('%', "%%")
}

#[cfg(target_os = "windows")]
fn windows_runtime_files(root: &Path) -> (PathBuf, PathBuf) {
    let runtime_directory = root.join(".xallet");
    (
        runtime_directory.join("start-xallet-runtime.cmd"),
        runtime_directory.join("xallet-runtime-task.xml"),
    )
}

#[cfg(target_os = "windows")]
fn windows_runtime_script(root: &Path, binary: &Path) -> String {
    let root = windows_batch_escape(&root.display().to_string());
    let binary = windows_batch_escape(&binary.display().to_string());
    let registry = bundled_resource_root()
        .filter(|path| path.join("infra/registry/services").is_dir())
        .map(|path| windows_batch_escape(&path.display().to_string()));
    let mut lines = vec![
        "@echo off".into(),
        "setlocal".into(),
        format!("set \"XALLET_ROOT={root}\""),
        format!("set \"XALLET_DATA_ROOT={root}\""),
        "set \"XALLET_BIND=127.0.0.1:8090\"".into(),
        format!(
            "set \"XALLET_PASSKEY_RP_ID={}\"",
            windows_batch_escape(
                &env::var("XALLET_PASSKEY_RP_ID").unwrap_or_else(|_| "localhost".into())
            )
        ),
        format!(
            "set \"XALLET_PASSKEY_ORIGINS={}\"",
            windows_batch_escape(
                &env::var("XALLET_PASSKEY_ORIGINS")
                    .unwrap_or_else(|_| "http://localhost:8090".into())
            )
        ),
    ];
    if let Some(registry) = registry {
        lines.push(format!("set \"XALLET_REGISTRY_ROOT={registry}\""));
        lines.push("set \"XALLET_REGISTRY_SOURCE=filesystem\"".into());
    }
    lines.push(format!("cd /d \"{root}\""));
    lines.push(format!("\"{binary}\""));
    lines.join("\r\n") + "\r\n"
}

#[cfg(target_os = "windows")]
fn windows_task_xml(root: &Path, script: &Path) -> String {
    let root = xml_escape(&root.display().to_string());
    let script = xml_escape(&script.display().to_string());
    format!(
        r#"<?xml version="1.0" encoding="UTF-8"?>
<Task version="1.4" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Xallet per-user runtime</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger><Enabled>true</Enabled></LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>999</Count>
    </RestartOnFailure>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>cmd.exe</Command>
      <Arguments>/d /c call &quot;{script}&quot;</Arguments>
      <WorkingDirectory>{root}</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
"#
    )
}

#[cfg(target_os = "windows")]
fn install_runtime_service(root: &Path) -> Result<String, String> {
    let binary = runtime_binary(root).ok_or_else(|| {
        "xalletd.exe is not available for Task Scheduler installation".to_string()
    })?;
    let (script_path, task_path) = windows_runtime_files(root);
    if let Some(parent) = script_path.parent() {
        fs::create_dir_all(parent)
            .map_err(|error| format!("create Xallet runtime directory: {error}"))?;
    }
    fs::write(&script_path, windows_runtime_script(root, &binary))
        .map_err(|error| format!("write Xallet runtime script: {error}"))?;
    fs::write(&task_path, windows_task_xml(root, &script_path))
        .map_err(|error| format!("write Xallet scheduled task: {error}"))?;
    let create = Command::new("schtasks.exe")
        .args([
            "/Create",
            "/TN",
            WINDOWS_RUNTIME_TASK_NAME,
            "/XML",
            task_path.to_string_lossy().as_ref(),
            "/F",
        ])
        .status()
        .map_err(|error| format!("create Xallet scheduled task: {error}"))?;
    if !create.success() {
        return Err(format!("schtasks /Create exited with {create}"));
    }
    let run = Command::new("schtasks.exe")
        .args(["/Run", "/TN", WINDOWS_RUNTIME_TASK_NAME])
        .status()
        .map_err(|error| format!("start Xallet scheduled task: {error}"))?;
    if !run.success() {
        return Err(format!("schtasks /Run exited with {run}"));
    }
    Ok(format!(
        "Windows scheduled task active: {WINDOWS_RUNTIME_TASK_NAME}"
    ))
}

#[cfg(target_os = "windows")]
fn remove_runtime_service() -> Result<String, String> {
    let _ = Command::new("schtasks.exe")
        .args(["/Delete", "/TN", WINDOWS_RUNTIME_TASK_NAME, "/F"])
        .status();
    let root = desktop_data_root();
    let (script_path, task_path) = windows_runtime_files(&root);
    for path in [script_path, task_path] {
        if path.exists() {
            let _ = fs::remove_file(path);
        }
    }
    Ok(format!(
        "Windows scheduled task removed: {WINDOWS_RUNTIME_TASK_NAME}"
    ))
}

#[cfg(not(any(target_os = "macos", target_os = "linux", target_os = "windows")))]
fn install_runtime_service(_root: &Path) -> Result<String, String> {
    Err("per-user background service installation is not implemented for this platform".into())
}

#[cfg(not(any(target_os = "macos", target_os = "linux", target_os = "windows")))]
fn remove_runtime_service() -> Result<String, String> {
    Err("per-user background service removal is not implemented for this platform".into())
}

fn start_daemon_if_needed(root: &Path, features: &DesktopFeatures) -> (Option<Child>, String) {
    if !features.host {
        return (
            None,
            "host feature off: running as a link node without a local xalletd gateway".into(),
        );
    }

    match probe_gateway() {
        GatewayProbe::Compatible(info) => {
            return (
                None,
                format!(
                    "attached to existing xalletd {}/{} on {GATEWAY_URL}",
                    info.protocol, info.version
                ),
            )
        }
        GatewayProbe::Occupied(reason) => {
            return (
                None,
                format!("cannot start xalletd: {GATEWAY_URL} is already occupied ({reason})"),
            )
        }
        GatewayProbe::Unavailable => {}
    }

    if let Ok(message) = install_runtime_service(root) {
        for _ in 0..50 {
            match probe_gateway() {
                GatewayProbe::Compatible(info) => {
                    return (
                        None,
                        format!(
                            "{}; attached to xalletd {}/{} on {GATEWAY_URL}",
                            message, info.protocol, info.version
                        ),
                    )
                }
                GatewayProbe::Occupied(reason) => {
                    return (None, format!("{message}; gateway occupied ({reason})"))
                }
                GatewayProbe::Unavailable => {}
            }
            std::thread::sleep(Duration::from_millis(100));
        }
        return (
            None,
            format!("{message}; xalletd did not become ready on {GATEWAY_URL}"),
        );
    }

    if features.macos_virtualization && cfg!(target_os = "macos") {
        // The vz VM adapter needs the com.apple.security.virtualization
        // entitlement; this desktop build opts into it at build time.
    }

    let executable_name = if cfg!(windows) {
        "xalletd.exe"
    } else {
        "xalletd"
    };
    let development_binary = root.join("dist/desktop/daemon").join(executable_name);
    let bundled_resources = bundled_resource_root();
    let bundled_binary = bundled_resources
        .as_ref()
        .map(|resources| resources.join(executable_name));
    let (mut command, description) = if let Ok(binary) = env::var("XALLET_DAEMON") {
        let description = binary.clone();
        (Command::new(binary), description)
    } else if development_binary.is_file() {
        (
            Command::new(&development_binary),
            development_binary.display().to_string(),
        )
    } else if let Some(binary) = bundled_binary.filter(|path| path.is_file()) {
        let description = binary.display().to_string();
        (Command::new(binary), description)
    } else {
        let sibling = env::current_exe()
            .ok()
            .and_then(|path| path.parent().map(|parent| parent.join(executable_name)));
        if let Some(binary) = sibling.filter(|path| path.is_file()) {
            let description = binary.display().to_string();
            (Command::new(binary), description)
        } else if root.join("backend/cmd/xalletd").is_dir() {
            let go = [
                env::var_os("GO_BINARY").map(PathBuf::from),
                Some(PathBuf::from("/usr/local/go/bin/go")),
                Some(PathBuf::from("/opt/homebrew/bin/go")),
                Some(PathBuf::from("go")),
            ]
            .into_iter()
            .flatten()
            .find(|path| path.is_file() || path.components().count() == 1)
            .unwrap_or_else(|| PathBuf::from("go"));
            let mut command = Command::new(&go);
            command.args(["run", "./cmd/xalletd"]);
            command.current_dir(root.join("backend"));
            (command, format!("{} run ./cmd/xalletd", go.to_string_lossy()))
        } else {
            return (
                None,
                "xalletd was not found; run npm run daemon:build in the desktop workspace".into(),
            );
        }
    };

    let log_path = root.join(".xallet/xalletd-desktop.log");
    if let Some(parent) = log_path.parent() {
        let _ = fs::create_dir_all(parent);
    }
    let log = match OpenOptions::new().create(true).append(true).open(&log_path) {
        Ok(log) => log,
        Err(error) => {
            return (
                None,
                format!("cannot open daemon log {}: {error}", log_path.display()),
            )
        }
    };
    let stderr = match log.try_clone() {
        Ok(stderr) => stderr,
        Err(error) => return (None, format!("cannot clone daemon log: {error}")),
    };

    let child = command
        .env("XALLET_ROOT", root)
        .env("XALLET_DATA_ROOT", root)
        .env("XALLET_BIND", "127.0.0.1:8090")
        .env(
            "XALLET_PASSKEY_RP_ID",
            env::var("XALLET_PASSKEY_RP_ID").unwrap_or_else(|_| "localhost".into()),
        )
        .env(
            "XALLET_PASSKEY_ORIGINS",
            env::var("XALLET_PASSKEY_ORIGINS").unwrap_or_else(|_| {
                "http://localhost:8090,http://localhost:5190,tauri://localhost".into()
            }),
        );
    if let Some(resources) =
        bundled_resources.filter(|path| path.join("infra/registry/services").is_dir())
    {
        child
            .env("XALLET_REGISTRY_ROOT", resources)
            .env("XALLET_REGISTRY_SOURCE", "filesystem");
    }
    let mut child = match child
        .stdout(Stdio::from(log))
        .stderr(Stdio::from(stderr))
        .spawn()
    {
        Ok(child) => child,
        Err(error) => return (None, format!("failed to start {description}: {error}")),
    };

    for _ in 0..50 {
        if gateway_available() {
            return (
                Some(child),
                format!("gateway listening on {GATEWAY_URL} via {description}"),
            );
        }
        match child.try_wait() {
            Ok(Some(status)) => {
                let detail = daemon_log_tail(&log_path);
                return (
                    None,
                    format!(
                        "xalletd exited with {status}{}; log: {}",
                        if detail.is_empty() {
                            String::new()
                        } else {
                            format!(": {detail}")
                        },
                        log_path.display()
                    ),
                );
            }
            Ok(None) => {}
            Err(error) => return (None, format!("could not inspect xalletd process: {error}")),
        }
        std::thread::sleep(Duration::from_millis(100));
    }

    (
        Some(child),
        format!(
            "xalletd started via {description}, but {GATEWAY_URL} did not become ready; log: {}",
            log_path.display()
        ),
    )
}

fn config_for(state: &DesktopState, service_id: &str) -> Result<ServiceConfig, String> {
    state
        .catalog
        .lock()
        .map_err(|_| "registry lock is poisoned".to_string())?
        .iter()
        .find(|config| config.id == service_id)
        .cloned()
        .ok_or_else(|| format!("unknown service: {service_id}"))
}

fn target_for(
    state: &DesktopState,
    service_id: &str,
    target_id: &str,
) -> Result<(ServiceConfig, TargetConfig), String> {
    let config = config_for(state, service_id)?;
    let mut target = config
        .runners
        .get(target_id)
        .cloned()
        .ok_or_else(|| format!("unknown target {target_id} for {service_id}"))?;
    target.id = target_id.into();
    Ok((config, target))
}

fn execute(
    root: &Path,
    cwd: &str,
    binary: &str,
    args: &[String],
    variables: &HashMap<String, String>,
    detached: bool,
) -> Result<String, String> {
    if binary.is_empty() {
        return Err("runner has no binary".into());
    }
    let mut command = Command::new(binary);
    command.args(args).current_dir(if cwd.is_empty() {
        root.to_path_buf()
    } else {
        root.join(cwd)
    });
    command.envs(variables);
    if detached {
        let child = command
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .spawn()
            .map_err(|error| error.to_string())?;
        return Ok(format!("started detached process pid={}", child.id()));
    }
    let output = command.output().map_err(|error| error.to_string())?;
    let mut text = String::from_utf8_lossy(&output.stdout).to_string();
    text.push_str(&String::from_utf8_lossy(&output.stderr));
    if output.status.success() {
        Ok(text)
    } else {
        Err(if text.trim().is_empty() {
            format!("{binary} exited with {}", output.status)
        } else {
            text
        })
    }
}

fn run_target_process(root: &Path, target: &TargetConfig) -> Result<String, String> {
    if !matches!(
        target.driver.as_str(),
        "process" | "deploy-command" | "cloudflare-worker" | "vercel"
    ) {
        return Err(format!(
            "runner driver {} is not executable by the desktop host yet",
            target.driver
        ));
    }
    if !target.cwd.is_empty() && !target.install.binary.is_empty() {
        execute(
            root,
            &target.cwd,
            &target.install.binary,
            &target.install.args,
            &HashMap::new(),
            false,
        )?;
    }
    execute(
        root,
        &target.cwd,
        &target.binary,
        &target.args,
        &target.env,
        target.detached,
    )
}

fn update_service(
    state: &DesktopState,
    config: &ServiceConfig,
    status: &str,
    message: &str,
    log: Option<&str>,
) -> Result<DesktopService, String> {
    let mut services = state
        .services
        .lock()
        .map_err(|_| "service lock is poisoned".to_string())?;
    let service = services
        .entry(config.id.clone())
        .or_insert_with(|| initial_service(config, message));
    sync_service_shape(service, config);
    service.status = status.into();
    service.message = message.into();
    if let Some(log) = log {
        service.logs.extend(
            log.lines()
                .map(str::trim)
                .filter(|line| !line.is_empty())
                .map(ToOwned::to_owned),
        );
        if service.logs.len() > 200 {
            service.logs.drain(..service.logs.len() - 200);
        }
    }
    service.updated_at = now();
    Ok(service.clone())
}

fn sync_gateway_load(
    state: &DesktopState,
    config: &ServiceConfig,
    payload: &Value,
) -> Result<DesktopService, String> {
    let runtime = payload
        .get("observation")
        .or_else(|| payload.get("state"))
        .unwrap_or(payload);
    let status = runtime
        .get("status")
        .and_then(Value::as_str)
        .unwrap_or("stopped");
    let message = runtime
        .get("message")
        .and_then(Value::as_str)
        .unwrap_or("managed by xalletd");
    let mut service = update_service(state, config, status, message, None)?;
    if let Some(logs) = runtime.get("logs").and_then(Value::as_array) {
        service.logs = logs
            .iter()
            .filter_map(Value::as_str)
            .map(ToOwned::to_owned)
            .collect();
    }
    if let Some(updated_at) = runtime.get("updatedAt").and_then(Value::as_str) {
        service.updated_at = updated_at.to_owned();
    }
    state
        .services
        .lock()
        .map_err(|_| "service lock is poisoned".to_string())?
        .insert(config.id.clone(), service.clone());
    Ok(service)
}

fn refresh_one(state: &DesktopState, config: &ServiceConfig) -> Result<DesktopService, String> {
    if let Some(local) = config.runners.get("local") {
        if local.driver == "oci" {
            return gateway_request(
                reqwest::Method::GET,
                &format!("/api/loads/by-service-id/{}", config.id),
                None,
            )
            .and_then(|payload| sync_gateway_load(state, config, &payload));
        }
    }
    if !config.health.url.is_empty()
        && gateway_client()
            .and_then(|client| {
                client
                    .get(&config.health.url)
                    .send()
                    .map_err(|e| e.to_string())
            })
            .is_ok()
    {
        return update_service(state, config, "running", "health check passed", None);
    }
    update_service(
        state,
        config,
        "stopped",
        "choose a registry target to run or deploy",
        None,
    )
}

#[tauri::command]
fn get_services(state: State<'_, DesktopState>) -> Result<Vec<DesktopService>, String> {
    let catalog = load_registry_from_gateway()?;
    *state
        .catalog
        .lock()
        .map_err(|_| "registry lock is poisoned".to_string())? = catalog.clone();
    let mut services = catalog
        .iter()
        .map(|config| refresh_one(&state, config))
        .collect::<Result<Vec<_>, _>>()?;
    services.sort_by(|left, right| left.name.cmp(&right.name));
    Ok(services)
}

#[tauri::command]
fn get_gateway_status(state: State<'_, DesktopState>) -> String {
    if gateway_available() {
        format!("gateway listening on {GATEWAY_URL}")
    } else {
        if let Ok(mut daemon) = state.daemon.lock() {
            if let Some(child) = daemon.as_mut() {
                if let Ok(Some(status)) = child.try_wait() {
                    *daemon = None;
                    if let Ok(mut message) = state.daemon_status.lock() {
                        *message = format!("xalletd exited with {status}");
                    }
                }
            }
        }
        state
            .daemon_status
            .lock()
            .map(|status| status.clone())
            .unwrap_or_else(|_| format!("gateway unavailable on {GATEWAY_URL}"))
    }
}

#[tauri::command]
fn uninstall_runtime_service() -> Result<String, String> {
    remove_runtime_service()
}

#[tauri::command]
fn get_desktop_profile(state: State<'_, DesktopState>) -> Value {
    let mut capabilities = vec![
        "desktop.runtime".to_string(),
        "desktop.ui".to_string(),
        "nearby.share".to_string(),
    ];
    if state.features.host {
        capabilities.push("runtime.host".to_string());
        capabilities.push("gateway.control".to_string());
    } else {
        capabilities.push("link.node".to_string());
    }
    if state.features.macos_virtualization && cfg!(target_os = "macos") {
        capabilities.push("vm.virtualization".to_string());
    }
    let parent_node_id = ensure_desktop_link_peer(&state.features, &capabilities);
    json!({
        "peerRole": "link",
        "parentNodeId": parent_node_id,
        "features": state.features.summary(),
        "host": state.features.host,
        "macosVirtualization": state.features.macos_virtualization,
        "capabilities": capabilities,
        "gatewayUrl": GATEWAY_URL,
    })
}

// The desktop UI is a Link peer even when it launches the local xalletd Main
// peer. The deterministic peer ID is appropriate here because both processes
// share one trusted operating-system user boundary.
fn ensure_desktop_link_peer(features: &DesktopFeatures, capabilities: &[String]) -> Option<String> {
    if !features.host {
        return None;
    }
    let identity = gateway_request(reqwest::Method::GET, "/api/identity", None).ok()?;
    let parent_node_id = identity.get("nodeId")?.as_str()?.trim().to_string();
    if parent_node_id.is_empty() {
        return None;
    }
    let entity = gateway_request(reqwest::Method::GET, "/api/entity", None).ok()?;
    let entity_id = entity.get("id")?.as_str()?.trim();
    if entity_id.is_empty() {
        return Some(parent_node_id);
    }
    let peer_id = format!("desktop-link-{parent_node_id}");
    let _ = gateway_request(
        reqwest::Method::POST,
        "/api/nodes",
        Some(json!({
            "nodeId": peer_id,
            "entityId": entity_id,
            "peerRole": "link",
            "parentNodeId": parent_node_id,
            "placement": "device",
            "platform": std::env::consts::OS,
            "capabilities": capabilities,
            "trustLevel": "trusted",
        })),
    );
    Some(parent_node_id)
}

#[tauri::command]
fn get_node_identity() -> Result<Value, String> {
    gateway_request(reqwest::Method::GET, "/api/identity", None)
}

#[tauri::command]
fn get_nodes() -> Result<Value, String> {
    gateway_request(reqwest::Method::GET, "/api/nodes", None)
        .map(|payload| payload.get("nodes").cloned().unwrap_or_else(|| json!([])))
}

#[tauri::command]
fn get_runtime_inventories() -> Result<Vec<DesktopRuntimeInventory>, String> {
    let payload = gateway_request(reqwest::Method::GET, "/api/inventories", None)?;
    let inventories = payload
        .get("inventories")
        .cloned()
        .unwrap_or_else(|| json!([]));
    serde_json::from_value(inventories)
        .map_err(|error| format!("decode runtime inventory: {error}"))
}

#[tauri::command]
fn create_pairing_token(entity_id: String, peer_role: String) -> Result<Value, String> {
    if entity_id.trim().is_empty() {
        return Err("entity id is required".into());
    }
    let peer_roles: Vec<_> = peer_role
        .split(',')
        .map(str::trim)
        .filter(|value| !value.is_empty() && *value != "any")
        .collect();
    gateway_request(
        reqwest::Method::POST,
        "/api/pairing/tokens",
        Some(json!({
            "entityId": entity_id.trim(),
            "ttlSeconds": 600,
            "allowedPeerRoles": peer_roles
        })),
    )
}

#[tauri::command]
fn get_sync_events() -> Result<Value, String> {
    gateway_request(reqwest::Method::GET, "/api/sync/events?limit=100", None)
        .map(|payload| payload.get("events").cloned().unwrap_or_else(|| json!([])))
}

#[tauri::command]
fn run_target(
    state: State<'_, DesktopState>,
    service_id: String,
    target_id: String,
) -> Result<DesktopService, String> {
    let (config, target) = target_for(&state, &service_id, &target_id)?;
    if !target_supported(&target) {
        return Err(target_message(&target));
    }
    update_service(
        &state,
        &config,
        "running",
        &format!("executing {}", target_name(&target_id, &target)),
        None,
    )?;
    if target_id == "local" && target.driver == "oci" {
        let load_id = load_id_for_service_id(&service_id)?;
        return gateway_request(
            reqwest::Method::PUT,
            &format!("/api/loads/{load_id}/desired"),
            Some(json!({ "status": "running" })),
        )
        .and_then(|payload| sync_gateway_load(&state, &config, &payload));
    }
    match run_target_process(&state.root, &target) {
        Ok(output) => {
            let status = match target_action(&target).as_str() {
                "pull" | "install" | "check" => "stopped",
                "deploy" => "deployed",
                _ => "running",
            };
            update_service(
                &state,
                &config,
                status,
                &format!("completed {}", target_name(&target_id, &target)),
                Some(&format!("{}\n{output}", target_command(&target))),
            )
        }
        Err(error) => {
            let _ = update_service(&state, &config, "failed", &error, Some(&error));
            Err(error)
        }
    }
}

#[tauri::command]
fn stop_local(
    state: State<'_, DesktopState>,
    service_id: String,
) -> Result<DesktopService, String> {
    let (config, target) = target_for(&state, &service_id, "local")?;
    if target.driver != "oci" {
        return Err(format!("{} has no managed OCI runner to stop", config.name));
    }
    let load_id = load_id_for_service_id(&service_id)?;
    match gateway_request(
        reqwest::Method::PUT,
        &format!("/api/loads/{load_id}/desired"),
        Some(json!({ "status": "stopped" })),
    ) {
        Ok(payload) => sync_gateway_load(&state, &config, &payload),
        Err(error) => {
            let _ = update_service(&state, &config, "failed", &error, Some(&error));
            Err(error)
        }
    }
}

#[tauri::command]
fn refresh_service(
    state: State<'_, DesktopState>,
    service_id: String,
) -> Result<DesktopService, String> {
    let config = config_for(&state, &service_id)?;
    refresh_one(&state, &config)
}

#[tauri::command]
fn refresh_logs(
    state: State<'_, DesktopState>,
    service_id: String,
) -> Result<DesktopService, String> {
    let config = config_for(&state, &service_id)?;
    let Some(target) = config.runners.get("local") else {
        return update_service(&state, &config, "stopped", "no local runner", None);
    };
    if target.driver != "oci" {
        return update_service(&state, &config, "stopped", "no managed OCI logs", None);
    }
    let load_id = load_id_for_service_id(&service_id)?;
    match gateway_request(
        reqwest::Method::GET,
        &format!("/api/loads/{load_id}/logs"),
        None,
    ) {
        Ok(payload) => {
            let status = state
                .services
                .lock()
                .ok()
                .and_then(|services| {
                    services
                        .get(&config.id)
                        .map(|service| service.status.clone())
                })
                .unwrap_or_else(|| "stopped".into());
            let mut service = update_service(&state, &config, &status, "logs refreshed", None)?;
            service.logs = payload
                .get("logs")
                .and_then(Value::as_array)
                .into_iter()
                .flatten()
                .filter_map(Value::as_str)
                .map(ToOwned::to_owned)
                .collect();
            state
                .services
                .lock()
                .map_err(|_| "service lock is poisoned".to_string())?
                .insert(config.id.clone(), service.clone());
            Ok(service)
        }
        Err(error) => {
            let _ = update_service(&state, &config, "failed", &error, Some(&error));
            Err(error)
        }
    }
}

fn load_id_for_service_id(service_id: &str) -> Result<String, String> {
    let payload = gateway_request(
        reqwest::Method::GET,
        &format!("/api/loads/by-service-id/{service_id}"),
        None,
    )?;
    payload
        .get("loadId")
        .and_then(Value::as_str)
        .filter(|load_id| !load_id.is_empty())
        .map(ToOwned::to_owned)
        .ok_or_else(|| format!("xalletd returned no loadId for service id {service_id}"))
}

#[tauri::command]
fn nearby_qr_code(address: String) -> Result<String, String> {
    if !address.starts_with("http://") {
        return Err("invalid nearby address".into());
    }
    let code = QrCode::new(address.as_bytes()).map_err(|error| error.to_string())?;
    let image = code.render::<Luma<u8>>().min_dimensions(256, 256).build();
    let mut png = Cursor::new(Vec::new());
    DynamicImage::ImageLuma8(image)
        .write_to(&mut png, ImageFormat::Png)
        .map_err(|error| error.to_string())?;
    Ok(format!(
        "data:image/png;base64,{}",
        BASE64.encode(png.into_inner())
    ))
}

#[tauri::command]
fn start_nearby_session(state: State<'_, DesktopState>) -> Result<NearbySession, String> {
    let identity = gateway_request(reqwest::Method::GET, "/api/identity", None)?;
    let node_id = identity
        .get("nodeId")
        .and_then(Value::as_str)
        .filter(|value| !value.is_empty())
        .ok_or_else(|| "xalletd returned no local node identity".to_string())?;
    state.nearby.start(node_id.to_string())
}

#[tauri::command]
fn stop_nearby_session(state: State<'_, DesktopState>) -> Result<(), String> {
    state.nearby.stop()
}

#[tauri::command]
fn get_nearby_snapshot(state: State<'_, DesktopState>) -> Result<NearbySnapshot, String> {
    state.nearby.snapshot()
}

#[tauri::command]
fn approve_nearby_peer(
    state: State<'_, DesktopState>,
    peer_id: String,
    approve: bool,
) -> Result<NearbyPeer, String> {
    state.nearby.approve(&peer_id, approve)
}

#[tauri::command]
fn select_nearby_files(
    app: AppHandle,
    state: State<'_, DesktopState>,
) -> Result<Vec<NearbyFile>, String> {
    let files = app
        .dialog()
        .file()
        .blocking_pick_files()
        .unwrap_or_default()
        .into_iter()
        .filter_map(|file| file.into_path().ok())
        .collect::<Vec<_>>();
    if files.is_empty() {
        return Ok(Vec::new());
    }
    state.nearby.offer_files(files)
}

// Offers exactly one Xallet-owned XSI snapshot archive to the already-active
// Nearby session. The daemon never returns a file path or streams this archive
// over its control API: the Desktop Link derives the fixed local archive path
// from the opaque snapshot UUID it already received in handoff metadata.
#[tauri::command]
fn offer_nearby_volume_snapshot(
    state: State<'_, DesktopState>,
    snapshot_id: String,
) -> Result<NearbyFile, String> {
    let archive = local_snapshot_archive(&state.root, &snapshot_id)?;
    let mut offered = state.nearby.offer_files(vec![archive])?;
    offered
        .pop()
        .ok_or_else(|| "Nearby did not offer the snapshot archive".to_string())
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct NearbyVolumeSnapshotImportInput {
    volume_id: String,
    snapshot_id: String,
    nearby_file_id: String,
    expected_size_bytes: u64,
    expected_sha256: String,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct NearbyVolumeSnapshotHandoffAttestationInput {
    target_volume_id: String,
    snapshot_id: String,
    source_computer_node_id: String,
    source_snapshot: Value,
    handoff: Value,
    stage: String,
}

// Receives an already-transferred Nearby snapshot into the target Computer's
// fixed Xallet snapshot store, then asks xalletd to independently admit its
// metadata after the daemon verifies the staged digest. No archive path or
// bytes are supplied to the daemon API.
#[tauri::command]
fn import_nearby_volume_snapshot(
    state: State<'_, DesktopState>,
    input: NearbyVolumeSnapshotImportInput,
) -> Result<Value, String> {
    if !is_uuid_like(&input.volume_id) || !is_uuid_like(&input.snapshot_id) {
        return Err("volume and snapshot ids are invalid".into());
    }
    if input.expected_sha256.len() != 64
        || !input
            .expected_sha256
            .bytes()
            .all(|byte| byte.is_ascii_hexdigit())
    {
        return Err("snapshot digest is invalid".into());
    }
    let staged = state.nearby.stage_received_snapshot(
        &input.nearby_file_id,
        &input.snapshot_id,
        &state.root,
        input.expected_size_bytes,
        &input.expected_sha256,
    )?;
    gateway_request(
        reqwest::Method::POST,
        &format!("/api/volumes/{}/snapshots/import", input.volume_id),
        Some(json!({
            "id": input.snapshot_id,
            "sizeBytes": staged.size,
            "sha256": staged.sha256,
        })),
    )
}

// Delegates an imported/restored XSI handoff result to the target's own
// xalletd. The daemon validates the source handoff, verifies its local snapshot
// state, signs as the target Computer, and posts the result to the source.
#[tauri::command]
fn submit_nearby_volume_snapshot_handoff_attestation(
    input: NearbyVolumeSnapshotHandoffAttestationInput,
) -> Result<Value, String> {
    if !is_uuid_like(&input.target_volume_id) || !is_uuid_like(&input.snapshot_id) {
        return Err("target volume and snapshot ids are invalid".into());
    }
    if !matches!(input.stage.as_str(), "imported" | "restored") {
        return Err("snapshot handoff stage must be imported or restored".into());
    }
    if input.source_snapshot.get("id").and_then(Value::as_str) != Some(input.snapshot_id.as_str()) {
        return Err("source snapshot does not match the staged snapshot".into());
    }
    gateway_request(
        reqwest::Method::POST,
        &format!(
            "/api/volumes/{}/snapshots/{}/handoff-attestations",
            input.target_volume_id, input.snapshot_id
        ),
        Some(json!({
            "sourceComputerNodeId": input.source_computer_node_id,
            "sourceSnapshot": input.source_snapshot,
            "handoff": input.handoff,
            "stage": input.stage,
        })),
    )
}

fn local_snapshot_archive(root: &Path, snapshot_id: &str) -> Result<PathBuf, String> {
    if !is_uuid_like(snapshot_id) {
        return Err("snapshot id is invalid".into());
    }
    let archive = root
        .join(".xallet")
        .join("storage")
        .join("snapshots")
        .join(format!("{snapshot_id}.tar.gz"));
    let metadata = fs::symlink_metadata(&archive)
        .map_err(|_| "snapshot archive is not available".to_string())?;
    if metadata.file_type().is_symlink() || !metadata.file_type().is_file() {
        return Err("snapshot archive is not a regular local file".into());
    }
    Ok(archive)
}

fn is_uuid_like(value: &str) -> bool {
    value.len() == 36
        && value.bytes().enumerate().all(|(index, byte)| {
            if matches!(index, 8 | 13 | 18 | 23) {
                byte == b'-'
            } else {
                byte.is_ascii_hexdigit()
            }
        })
}

#[tauri::command]
async fn save_entity_recovery_file(
    app: AppHandle,
    file_name: String,
    bundle: Value,
) -> Result<Option<String>, String> {
    let safe_name = Path::new(&file_name)
        .file_name()
        .and_then(|name| name.to_str())
        .filter(|name| !name.is_empty())
        .ok_or_else(|| "recovery file name is invalid".to_string())?;
    let content = serde_json::to_vec_pretty(&bundle).map_err(|error| error.to_string())?;
    let (result_sender, result_receiver) = tokio::sync::oneshot::channel();

    // Tauri commands can be invoked from the WebView main thread. Keep the
    // native panel asynchronous or macOS can deadlock while it is presented.
    app.dialog()
        .file()
        .set_file_name(safe_name)
        .add_filter("Xallet recovery kit", &["json"])
        .save_file(move |file| {
            let result = (|| -> Result<Option<String>, String> {
                match file {
                    None => Ok(None),
                    Some(file) => {
                        let path = file.into_path().map_err(|error| error.to_string())?;
                        fs::write(&path, content).map_err(|error| error.to_string())?;
                        Ok(Some(path.to_string_lossy().to_string()))
                    }
                }
            })();
            let _ = result_sender.send(result);
        });

    result_receiver
        .await
        .map_err(|_| "recovery-kit save dialog closed unexpectedly".to_string())?
}

#[tauri::command]
fn open_nearby_inbox(app: AppHandle, state: State<'_, DesktopState>) -> Result<(), String> {
    let inbox = state.nearby.inbox_root().join("Nearby Inbox");
    fs::create_dir_all(&inbox).map_err(|error| error.to_string())?;
    app.opener()
        .open_path(inbox.to_string_lossy(), None::<String>)
        .map_err(|error| error.to_string())
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
struct BrowserExtensionDir {
    id: String,
    package: String,
    name: String,
    path: String,
    browser: String,
}

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ExtensionCatalog {
    #[serde(default)]
    extensions: Vec<ExtensionCatalogEntry>,
}

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ExtensionCatalogEntry {
    id: String,
    package: String,
    name: String,
    browser: String,
    relative_path: String,
    #[serde(default)]
    installable: bool,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
struct BrowserInfo {
    id: String,
    name: String,
    kind: String,
    detected: bool,
    path: Option<String>,
    extension_url: String,
    load_steps: Vec<String>,
    output_dir: Option<String>,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
struct BrowserLinksState {
    browsers: Vec<BrowserInfo>,
    extensions: Vec<BrowserExtensionDir>,
    any_built: bool,
    build_command: String,
}

fn built_extension_dirs(root: &Path) -> Vec<BrowserExtensionDir> {
    let ext_root = bundled_resource_root()
        .map(|resources| resources.join("extensions"))
        .filter(|path| path.join("catalog.json").is_file())
        .unwrap_or_else(|| root.join("dist/extensions"));
    let catalog_path = ext_root.join("catalog.json");
    let mut dirs = Vec::new();
    let Ok(raw_catalog) = fs::read_to_string(catalog_path) else {
        return dirs;
    };
    let Ok(catalog) = serde_json::from_str::<ExtensionCatalog>(&raw_catalog) else {
        return dirs;
    };
    for entry in catalog.extensions {
        if !entry.installable || !matches!(entry.browser.as_str(), "chromium" | "firefox") {
            continue;
        }
        let relative_path = Path::new(&entry.relative_path);
        if relative_path.is_absolute()
            || relative_path
                .components()
                .any(|component| matches!(component, std::path::Component::ParentDir))
        {
            continue;
        }
        let path = ext_root.join(relative_path);
        if !path.join("manifest.json").is_file() {
            continue;
        }
        dirs.push(BrowserExtensionDir {
            id: entry.id,
            package: entry.package,
            name: entry.name,
            path: path.display().to_string(),
            browser: entry.browser,
        });
    }
    dirs.sort_by(|left, right| {
        left.name
            .cmp(&right.name)
            .then_with(|| left.browser.cmp(&right.browser))
    });
    dirs
}

fn browser_load_steps(browser: &str) -> Vec<String> {
    match browser {
        "chrome" => vec![
            "Save Xallet Browser Link to your Desktop below.".into(),
            "Open chrome://extensions in Chrome.".into(),
            "Turn on Developer mode (top-right toggle).".into(),
            "Click \u{201c}Load unpacked\u{201d} and select the saved Xallet Browser Link folder."
                .into(),
        ],
        "edge" => vec![
            "Save Xallet Browser Link to your Desktop below.".into(),
            "Open edge://extensions in Microsoft Edge.".into(),
            "Turn on Developer mode (left sidebar).".into(),
            "Click \u{201c}Load unpacked\u{201d} and select the saved Xallet Browser Link folder."
                .into(),
        ],
        "brave" => vec![
            "Save Xallet Browser Link to your Desktop below.".into(),
            "Open brave://extensions in Brave.".into(),
            "Turn on Developer mode (top-right toggle).".into(),
            "Click \u{201c}Load unpacked\u{201d} and select the saved Xallet Browser Link folder."
                .into(),
        ],
        "arc" => vec![
            "Save Xallet Browser Link to your Desktop below.".into(),
            "Open chrome://extensions in Arc.".into(),
            "Turn on Developer mode (top-right toggle).".into(),
            "Click \u{201c}Load unpacked\u{201d} and select the saved Xallet Browser Link folder."
                .into(),
        ],
        "firefox" => vec![
            "Save Xallet Browser Link to your Desktop below.".into(),
            "Open about:debugging#/runtime/this-firefox in Firefox.".into(),
            "Click \u{201c}Load Temporary Add-on\u{201d}.".into(),
            "Select manifest.json inside the saved Xallet Browser Link folder.".into(),
        ],
        _ => Vec::new(),
    }
}

fn detected_browsers(root: &Path) -> Vec<BrowserInfo> {
    let output_dirs = built_extension_dirs(root);
    let chrome_dir = output_dirs
        .iter()
        .find(|dir| dir.id == "browser-extension" && dir.browser == "chromium")
        .map(|dir| dir.path.clone());
    let firefox_dir = output_dirs
        .iter()
        .find(|dir| dir.id == "browser-extension" && dir.browser == "firefox")
        .map(|dir| dir.path.clone());

    let mut browsers = Vec::new();

    let chromium_apps: &[(&str, &str, &str, &str)] = &[
        ("chrome", "Google Chrome", "chrome://extensions", "chromium"),
        ("edge", "Microsoft Edge", "edge://extensions", "chromium"),
        ("brave", "Brave Browser", "brave://extensions", "chromium"),
        ("arc", "Arc", "chrome://extensions", "chromium"),
    ];
    for (id, name, url, kind) in chromium_apps {
        let (detected, path) = find_browser_app(id, name);
        browsers.push(BrowserInfo {
            id: (*id).into(),
            name: (*name).into(),
            kind: (*kind).into(),
            detected,
            path,
            extension_url: (*url).into(),
            load_steps: browser_load_steps(id),
            output_dir: chrome_dir.clone(),
        });
    }

    let (firefox_detected, firefox_path) = find_browser_app("firefox", "Firefox");
    browsers.push(BrowserInfo {
        id: "firefox".into(),
        name: "Firefox".into(),
        kind: "firefox".into(),
        detected: firefox_detected,
        path: firefox_path,
        extension_url: "about:debugging#/runtime/this-firefox".into(),
        load_steps: browser_load_steps("firefox"),
        output_dir: firefox_dir,
    });

    browsers.push(BrowserInfo {
        id: "safari".into(),
        name: "Safari".into(),
        kind: "safari".into(),
        detected: Path::new("/Applications/Safari.app").exists(),
        path: Some("/Applications/Safari.app".into()),
        extension_url: "system settings > privacy & security > extensions".into(),
        load_steps: vec![
            "Safari needs a separately signed native Safari extension app.".into(),
            "It is not included in this unpacked-extension package yet.".into(),
            "When available, install it like a normal macOS app, then enable it here.".into(),
        ],
        output_dir: None,
    });

    browsers
}

fn find_browser_app(id: &str, name: &str) -> (bool, Option<String>) {
    #[cfg(target_os = "macos")]
    {
        return find_macos_browser_app(id, name);
    }

    #[cfg(target_os = "windows")]
    {
        return find_windows_browser_app(id);
    }

    #[cfg(not(any(target_os = "macos", target_os = "windows")))]
    find_linux_browser_app(id)
}

#[cfg(target_os = "windows")]
fn find_windows_browser_app(id: &str) -> (bool, Option<String>) {
    let programs = [
        std::env::var("ProgramFiles").unwrap_or_default(),
        std::env::var("ProgramFiles(x86)").unwrap_or_default(),
        std::env::var("LOCALAPPDATA").unwrap_or_default(),
    ];
    let entries = match id {
        "chrome" => vec![
            ("Google/Chrome/Application/chrome.exe", 0),
            ("Google/Chrome/Application/chrome.exe", 1),
        ],
        "edge" => vec![("Microsoft/Edge/Application/msedge.exe", 1)],
        "brave" => vec![
            ("BraveSoftware/Brave-Browser/Application/brave.exe", 0),
            ("BraveSoftware/Brave-Browser/Application/brave.exe", 1),
        ],
        "firefox" => vec![("Mozilla Firefox/firefox.exe", 0)],
        _ => Vec::new(),
    };
    for (relative, index) in entries {
        let base = programs.get(index).map(String::as_str).unwrap_or("");
        let path = PathBuf::from(base).join(relative.trim_start_matches('/'));
        if path.is_file() {
            return (true, Some(path.display().to_string()));
        }
    }
    // Also search LOCALAPPDATA\...\Application
    let local = programs.get(2).map(String::as_str).unwrap_or("");
    let local_entries = match id {
        "chrome" => vec!["Google/Chrome/Application/chrome.exe"],
        "edge" => vec!["Microsoft/Edge/Application/msedge.exe"],
        "brave" => vec!["BraveSoftware/Brave-Browser/Application/brave.exe"],
        _ => Vec::new(),
    };
    for relative in local_entries {
        let path = PathBuf::from(local).join(relative);
        if path.is_file() {
            return (true, Some(path.display().to_string()));
        }
    }
    (false, None)
}

#[cfg(not(any(target_os = "macos", target_os = "windows")))]
fn find_linux_browser_app(id: &str) -> (bool, Option<String>) {
    let candidates = match id {
        "chrome" => vec![
            "google-chrome",
            "google-chrome-stable",
            "chromium",
            "chromium-browser",
        ],
        "edge" => vec!["microsoft-edge", "microsoft-edge-stable"],
        "brave" => vec!["brave-browser", "brave"],
        "firefox" => vec!["firefox", "firefox-esr"],
        _ => Vec::new(),
    };
    for candidate in candidates {
        if let Ok(value) = std::env::var("PATH") {
            for dir in value.split(':') {
                if dir.is_empty() {
                    continue;
                }
                let path = PathBuf::from(dir).join(candidate);
                if path.is_file() {
                    return (true, Some(path.display().to_string()));
                }
            }
        }
    }
    (false, None)
}

#[cfg(target_os = "macos")]
fn find_macos_browser_app(id: &str, name: &str) -> (bool, Option<String>) {
    let Some(bundle_id) = browser_bundle_identifier(id) else {
        return (false, None);
    };

    // Spotlight knows applications registered outside the usual folders. It is a
    // fast first pass, but an app can be runnable before Spotlight has indexed it.
    if let Some(path) = macos_spotlight_bundle_path(bundle_id) {
        return (true, Some(path.display().to_string()));
    }

    // Do not use the bundle's display filename as its identity. In particular,
    // users commonly rename Google Chrome.app to Chrome.app. Read the immutable
    // CFBundleIdentifier from each local application bundle instead.
    for applications_dir in macos_applications_directories() {
        let Ok(entries) = fs::read_dir(applications_dir) else {
            continue;
        };
        for entry in entries.flatten() {
            let path = entry.path();
            if !path.is_dir() || path.extension().and_then(|value| value.to_str()) != Some("app") {
                continue;
            }
            if macos_bundle_identifier(&path).as_deref() == Some(bundle_id) {
                return (true, Some(path.display().to_string()));
            }
        }
    }

    // A small compatibility fallback covers older or malformed application
    // bundles whose Info.plist cannot be read by the metadata lookup above.
    for applications_dir in macos_applications_directories() {
        let path = applications_dir.join(format!("{name}.app"));
        if path.is_dir() {
            return (true, Some(path.display().to_string()));
        }
    }

    (false, None)
}

#[cfg(target_os = "macos")]
fn browser_bundle_identifier(id: &str) -> Option<&'static str> {
    match id {
        "chrome" => Some("com.google.Chrome"),
        "edge" => Some("com.microsoft.edgemac"),
        "brave" => Some("com.brave.Browser"),
        "arc" => Some("company.thebrowser.Browser"),
        "firefox" => Some("org.mozilla.firefox"),
        _ => None,
    }
}

#[cfg(target_os = "macos")]
fn macos_applications_directories() -> Vec<PathBuf> {
    let mut directories = vec![
        PathBuf::from("/Applications"),
        PathBuf::from("/Applications/Utilities"),
    ];
    if let Some(home) = env::var_os("HOME") {
        directories.push(PathBuf::from(home).join("Applications"));
    }
    directories
}

#[cfg(target_os = "macos")]
fn macos_spotlight_bundle_path(bundle_id: &str) -> Option<PathBuf> {
    let query = format!("kMDItemCFBundleIdentifier == '{bundle_id}'");
    let output = Command::new("/usr/bin/mdfind").arg(query).output().ok()?;
    if !output.status.success() {
        return None;
    }
    String::from_utf8_lossy(&output.stdout)
        .lines()
        .map(PathBuf::from)
        .find(|path| path.is_dir())
}

#[cfg(target_os = "macos")]
fn macos_bundle_identifier(app_path: &Path) -> Option<String> {
    let info_plist = app_path.join("Contents/Info.plist");
    let output = Command::new("/usr/libexec/PlistBuddy")
        .args(["-c", "Print :CFBundleIdentifier"])
        .arg(info_plist)
        .output()
        .ok()?;
    if !output.status.success() {
        return None;
    }
    let identifier = String::from_utf8(output.stdout).ok()?;
    let identifier = identifier.trim();
    (!identifier.is_empty()).then(|| identifier.to_owned())
}

fn browser_link_state(root: &Path) -> BrowserLinksState {
    let browsers = detected_browsers(root);
    let extensions = built_extension_dirs(root);
    BrowserLinksState {
        any_built: !extensions.is_empty(),
        build_command: "Extensions are bundled with this Xallet app.".into(),
        browsers,
        extensions,
    }
}

#[tauri::command]
fn get_browser_links(state: State<'_, DesktopState>) -> BrowserLinksState {
    browser_link_state(&state.root)
}

#[tauri::command]
fn open_browser_path(app: AppHandle, path: String) -> Result<(), String> {
    if !Path::new(&path).exists() {
        return Err(format!("path does not exist: {path}"));
    }
    app.opener()
        .open_path(path, None::<String>)
        .map_err(|error| error.to_string())
}

#[tauri::command]
fn launch_browser_extension(
    state: State<'_, DesktopState>,
    browser_id: String,
) -> Result<(), String> {
    let browsers = detected_browsers(&state.root);
    let Some(browser) = browsers.iter().find(|item| item.id == browser_id) else {
        return Err(format!("unknown browser: {browser_id}"));
    };
    if !browser.detected {
        return Err(format!("{} is not installed on this device.", browser.name));
    }
    let Some(path) = browser.path.as_deref() else {
        return Err(format!("{} has no launch path.", browser.name));
    };
    let Some(output_dir) = browser.output_dir.as_deref() else {
        return Err(format!(
            "No bundled extension is available for {}. Reinstall a complete Xallet desktop build.",
            browser.name
        ));
    };

    let extension_flag = if browser.kind == "firefox" {
        return Err(format!(
            "Firefox does not support `--load-extension`. Open {} and load manifest.json manually.",
            browser.extension_url
        ));
    } else {
        "--load-extension"
    };

    launch_extension_in_browser(path, output_dir, extension_flag)
}

fn desktop_export_root() -> PathBuf {
    #[cfg(target_os = "macos")]
    if let Some(home) = env::var_os("HOME") {
        return PathBuf::from(home)
            .join("Desktop")
            .join("Xallet Extensions");
    }
    desktop_data_root()
        .join("Exports")
        .join("Xallet Extensions")
}

fn filesystem_safe_name(name: &str) -> String {
    let name = name
        .chars()
        .map(|character| {
            if matches!(
                character,
                '/' | '\\' | ':' | '*' | '?' | '"' | '<' | '>' | '|'
            ) {
                '-'
            } else {
                character
            }
        })
        .collect::<String>();
    let trimmed = name.trim();
    if trimmed.is_empty() {
        "Xallet Extension".into()
    } else {
        trimmed.into()
    }
}

fn available_export_destination(root: &Path, name: &str) -> PathBuf {
    let base = root.join(name);
    if !base.exists() {
        return base;
    }
    for suffix in 2..10_000 {
        let candidate = root.join(format!("{name} {suffix}"));
        if !candidate.exists() {
            return candidate;
        }
    }
    root.join(format!("{name} {}", Utc::now().timestamp()))
}

fn copy_directory(source: &Path, destination: &Path) -> Result<(), String> {
    fs::create_dir_all(destination).map_err(|error| error.to_string())?;
    for entry in fs::read_dir(source).map_err(|error| error.to_string())? {
        let entry = entry.map_err(|error| error.to_string())?;
        let source_path = entry.path();
        let destination_path = destination.join(entry.file_name());
        if source_path.is_dir() {
            copy_directory(&source_path, &destination_path)?;
        } else if source_path.is_file() {
            fs::copy(&source_path, &destination_path).map_err(|error| error.to_string())?;
        }
    }
    Ok(())
}

#[tauri::command]
fn export_browser_extension(
    state: State<'_, DesktopState>,
    extension_id: String,
    browser: String,
) -> Result<String, String> {
    let extension = built_extension_dirs(&state.root)
        .into_iter()
        .find(|entry| entry.id == extension_id && entry.browser == browser)
        .ok_or_else(|| {
            format!("No bundled {browser} extension named {extension_id} is available.")
        })?;
    let source = PathBuf::from(&extension.path);
    let export_root = desktop_export_root();
    fs::create_dir_all(&export_root).map_err(|error| error.to_string())?;
    let destination_name =
        filesystem_safe_name(&format!("{} ({})", extension.name, extension.browser));
    let destination = available_export_destination(&export_root, &destination_name);
    copy_directory(&source, &destination)?;
    Ok(destination.display().to_string())
}

#[cfg(target_os = "macos")]
fn launch_extension_in_browser(app_path: &str, output_dir: &str, flag: &str) -> Result<(), String> {
    use std::process::Command;

    let app_name = Path::new(app_path)
        .file_stem()
        .and_then(|stem| stem.to_str())
        .ok_or_else(|| format!("invalid app path: {app_path}"))?;
    let display = Command::new("open")
        .arg("-a")
        .arg(app_name)
        .arg("--args")
        .arg(format!("{flag}={output_dir}"))
        .spawn();
    match display {
        Ok(_) => Ok(()),
        Err(error) => Err(format!("failed to launch {app_name}: {error}")),
    }
}

#[cfg(target_os = "windows")]
fn launch_extension_in_browser(app_path: &str, output_dir: &str, flag: &str) -> Result<(), String> {
    use std::process::Command;

    Command::new(app_path)
        .arg(format!("{flag}={output_dir}"))
        .spawn()
        .map(|_| ())
        .map_err(|error| format!("failed to launch browser: {error}"))
}

#[cfg(not(any(target_os = "macos", target_os = "windows")))]
fn launch_extension_in_browser(app_path: &str, output_dir: &str, flag: &str) -> Result<(), String> {
    use std::process::Command;

    Command::new(app_path)
        .arg(format!("{flag}={output_dir}"))
        .spawn()
        .map(|_| ())
        .map_err(|error| format!("failed to launch browser: {error}"))
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    let mut builder = tauri::Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_opener::init())
        .manage(DesktopState::new());

    #[cfg(desktop)]
    {
        builder = builder
            .setup(|app| {
                let menu = MenuBuilder::new(app)
                    .text("open", "Open Xallet")
                    .text("status", "Runtime status")
                    .separator()
                    .quit_with_text("Quit Xallet")
                    .build()?;
                let mut tray = TrayIconBuilder::new()
                    .menu(&menu)
                    .tooltip("Xallet")
                    .show_menu_on_left_click(true);
                if let Some(icon) = app.default_window_icon().cloned() {
                    tray = tray.icon(icon);
                }
                tray.on_menu_event(|app, event| {
                    if matches!(event.id().as_ref(), "open" | "status") {
                        if let Some(window) = app.get_webview_window("main") {
                            let _ = window.show();
                            let _ = window.set_focus();
                        }
                    }
                })
                .build(app)?;
                Ok(())
            })
            .on_window_event(|window, event| {
                if window.label() == "main" {
                    if let WindowEvent::CloseRequested { api, .. } = event {
                        api.prevent_close();
                        let _ = window.hide();
                    }
                }
            });
    }

    builder
        .invoke_handler(tauri::generate_handler![
            get_services,
            get_gateway_status,
            uninstall_runtime_service,
            get_desktop_profile,
            get_node_identity,
            get_nodes,
            get_runtime_inventories,
            create_pairing_token,
            get_sync_events,
            run_target,
            stop_local,
            refresh_service,
            refresh_logs,
            nearby_qr_code,
            start_nearby_session,
            stop_nearby_session,
            get_nearby_snapshot,
            approve_nearby_peer,
            select_nearby_files,
            offer_nearby_volume_snapshot,
            import_nearby_volume_snapshot,
            submit_nearby_volume_snapshot_handoff_attestation,
            save_entity_recovery_file,
            open_nearby_inbox,
            get_browser_links,
            open_browser_path,
            launch_browser_extension,
            export_browser_extension
        ])
        .run(tauri::generate_context!())
        .expect("error while running Xallet desktop");
}

#[cfg(test)]
mod tests {
    use super::{is_uuid_like, local_snapshot_archive};
    use std::{
        fs,
        time::{SystemTime, UNIX_EPOCH},
    };

    #[test]
    fn resolves_only_regular_uuid_addressed_local_snapshot_archives() {
        let root = std::env::temp_dir().join(format!(
            "xallet-desktop-snapshot-test-{}",
            SystemTime::now()
                .duration_since(UNIX_EPOCH)
                .unwrap()
                .as_nanos()
        ));
        let snapshot_id = "550e8400-e29b-41d4-a716-446655440000";
        let archive = root
            .join(".xallet")
            .join("storage")
            .join("snapshots")
            .join(format!("{snapshot_id}.tar.gz"));
        fs::create_dir_all(archive.parent().unwrap()).unwrap();
        fs::write(&archive, b"snapshot").unwrap();

        assert!(is_uuid_like(snapshot_id));
        assert_eq!(local_snapshot_archive(&root, snapshot_id).unwrap(), archive);
        assert!(local_snapshot_archive(&root, "../../private-file").is_err());
        assert!(local_snapshot_archive(&root, "550e8400-e29b-41d4-a716-446655440001").is_err());

        fs::remove_dir_all(root).unwrap();
    }

    #[cfg(target_os = "macos")]
    #[test]
    fn launch_agent_plist_keeps_runtime_under_the_desktop_root() {
        let root = std::env::temp_dir().join("xallet-launch-agent-test");
        let binary = root.join("xalletd");
        fs::create_dir_all(&root).unwrap();
        fs::write(&binary, b"daemon").unwrap();

        let plist = super::launch_agent_plist(&root, &binary).unwrap();
        assert!(plist.contains("com.xallet.runtime"));
        assert!(plist.contains(&format!("<string>{}</string>", root.display())));
        assert!(plist.contains("<key>KeepAlive</key>"));
        assert!(plist.contains("<true/>"));

        fs::remove_dir_all(root).unwrap();
    }
}
