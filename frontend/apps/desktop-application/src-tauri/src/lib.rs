use base64::{engine::general_purpose::STANDARD as BASE64, Engine as _};
use chrono::Utc;
use image::{DynamicImage, ImageFormat, Luma};
use qrcode::QrCode;
use reqwest::blocking::Client;
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use std::{
    collections::HashMap,
    env, fs,
    io::Cursor,
    path::{Path, PathBuf},
    process::{Child, Command, Stdio},
    sync::Mutex,
    time::Duration,
};
use tauri::State;

const GATEWAY_URL: &str = "http://127.0.0.1:8090";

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

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
struct RegistryHealth {
    #[serde(default)]
    url: String,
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
    compose_file: String,
    #[serde(default)]
    services: Vec<String>,
    #[serde(default)]
    profiles: Vec<String>,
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
    #[serde(skip)]
    source: String,
}

struct DesktopState {
    root: PathBuf,
    catalog: Mutex<Vec<ServiceConfig>>,
    services: Mutex<HashMap<String, DesktopService>>,
    daemon: Mutex<Option<Child>>,
}

impl DesktopState {
    fn new() -> Self {
        let root = find_workspace_root().unwrap_or_else(|| PathBuf::from("."));
        let catalog = load_registry(&root).unwrap_or_default();
        let services = catalog
            .iter()
            .map(|config| {
                (
                    config.id.clone(),
                    initial_service(config, "loaded from registry"),
                )
            })
            .collect();
        let daemon = start_daemon_if_needed(&root);
        Self {
            root,
            catalog: Mutex::new(catalog),
            services: Mutex::new(services),
            daemon: Mutex::new(daemon),
        }
    }
}

impl Drop for DesktopState {
    fn drop(&mut self) {
        if let Ok(child) = self.daemon.get_mut() {
            if let Some(child) = child.as_mut() {
                let _ = child.kill();
                let _ = child.wait();
            }
        }
    }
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
        "compose" | "process" | "deploy-command" | "cloudflare-worker" | "vercel"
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
    if target.driver == "compose" {
        return format!("docker {}", compose_args(target, "up", &["-d"]).join(" "));
    }
    format!("{} {}", target.binary, target.args.join(" "))
        .trim()
        .to_string()
}

fn compose_args(target: &TargetConfig, action: &str, extra: &[&str]) -> Vec<String> {
    let mut args = vec!["compose".into()];
    for profile in &target.profiles {
        args.extend(["--profile".into(), profile.clone()]);
    }
    args.extend([
        "-f".into(),
        if target.compose_file.is_empty() {
            "docker-compose.yml".into()
        } else {
            target.compose_file.clone()
        },
        action.into(),
    ]);
    args.extend(extra.iter().map(|value| (*value).into()));
    args.extend(target.services.clone());
    args
}

fn load_registry(root: &Path) -> Result<Vec<ServiceConfig>, String> {
    let registry = root.join("registry/services");
    let mut paths = fs::read_dir(&registry)
        .map_err(|error| format!("read {}: {error}", registry.display()))?
        .filter_map(Result::ok)
        .map(|entry| entry.path())
        .filter(|path| {
            path.file_name()
                .and_then(|name| name.to_str())
                .is_some_and(|name| name.ends_with(".xallet.json"))
        })
        .collect::<Vec<_>>();
    paths.sort();

    paths
        .into_iter()
        .map(|path| {
            let payload =
                fs::read(&path).map_err(|error| format!("read {}: {error}", path.display()))?;
            let mut config: ServiceConfig = serde_json::from_slice(&payload)
                .map_err(|error| format!("parse {}: {error}", path.display()))?;
            if config.id.is_empty() || config.name.is_empty() || config.runners.is_empty() {
                return Err(format!(
                    "{}: service requires id, name, and at least one runner",
                    path.display()
                ));
            }
            config.source = path
                .strip_prefix(root)
                .unwrap_or(&path)
                .to_string_lossy()
                .replace('\\', "/");
            Ok(config)
        })
        .collect()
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
            if ancestor.join("registry/services").is_dir() {
                return Some(ancestor.to_path_buf());
            }
        }
    }
    None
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

fn gateway_available() -> bool {
    gateway_client()
        .and_then(|client| {
            client
                .get(format!("{GATEWAY_URL}/api/identity"))
                .send()
                .map_err(|error| error.to_string())
        })
        .is_ok_and(|response| response.status().is_success())
}

fn start_daemon_if_needed(root: &Path) -> Option<Child> {
    if gateway_available() {
        return None;
    }

    let mut command = if let Ok(binary) = env::var("XALLET_DAEMON") {
        Command::new(binary)
    } else {
        let sibling = env::current_exe()
            .ok()
            .and_then(|path| path.parent().map(|parent| parent.join("xalletd")));
        if let Some(binary) = sibling.filter(|path| path.is_file()) {
            Command::new(binary)
        } else if root.join("backend/xalletd").is_dir() {
            let mut command = Command::new("go");
            command.args(["run", "./xalletd"]);
            command.current_dir(root.join("backend"));
            command
        } else {
            return None;
        }
    };
    let child = command
        .env("XALLET_ROOT", root)
        .env("XALLET_BIND", "127.0.0.1:8090")
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .ok()?;
    for _ in 0..50 {
        if gateway_available() {
            break;
        }
        std::thread::sleep(Duration::from_millis(100));
    }
    Some(child)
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
    if target.driver == "compose" {
        return execute(
            root,
            "",
            "docker",
            &compose_args(target, "up", &["-d"]),
            &HashMap::new(),
            false,
        );
    }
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

fn refresh_one(state: &DesktopState, config: &ServiceConfig) -> Result<DesktopService, String> {
    if let Some(local) = config.runners.get("local") {
        if local.driver == "compose" {
            let result = execute(
                &state.root,
                "",
                "docker",
                &compose_args(local, "ps", &["--status", "running", "--services"]),
                &HashMap::new(),
                false,
            );
            return match result {
                Ok(output)
                    if local
                        .services
                        .iter()
                        .any(|name| output.lines().any(|line| line.trim() == name)) =>
                {
                    update_service(state, config, "running", "local container running", None)
                }
                Ok(_) => update_service(
                    state,
                    config,
                    "stopped",
                    "local container not running",
                    None,
                ),
                Err(error) => update_service(state, config, "failed", &error, Some(&error)),
            };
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
    let catalog = load_registry(&state.root)?;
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
    } else if state.daemon.lock().is_ok_and(|daemon| daemon.is_some()) {
        format!("xalletd is starting on {GATEWAY_URL}")
    } else {
        format!("gateway unavailable on {GATEWAY_URL}")
    }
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
fn create_pairing_token(entity_id: String, role: String) -> Result<Value, String> {
    if entity_id.trim().is_empty() {
        return Err("entity id is required".into());
    }
    let roles: Vec<_> = role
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
            "allowedRoles": roles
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
    if target.driver != "compose" {
        return Err(format!(
            "{} has no local compose runner to stop",
            config.name
        ));
    }
    match execute(
        &state.root,
        "",
        "docker",
        &compose_args(&target, "stop", &[]),
        &HashMap::new(),
        false,
    ) {
        Ok(output) => update_service(
            &state,
            &config,
            "stopped",
            "local service stopped",
            Some(&output),
        ),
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
    if target.driver != "compose" {
        return update_service(&state, &config, "stopped", "no local compose logs", None);
    }
    match execute(
        &state.root,
        "",
        "docker",
        &compose_args(target, "logs", &["--tail", "80"]),
        &HashMap::new(),
        false,
    ) {
        Ok(output) => {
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
            service.logs = output
                .lines()
                .map(str::trim)
                .filter(|line| !line.is_empty())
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

fn nearby_migration_error() -> String {
    "Nearby sharing is temporarily unavailable while it moves behind the xalletd API.".into()
}

#[tauri::command]
fn start_nearby_session() -> Result<Value, String> {
    Err(nearby_migration_error())
}

#[tauri::command]
fn stop_nearby_session() -> Result<(), String> {
    Err(nearby_migration_error())
}

#[tauri::command]
fn get_nearby_snapshot() -> Result<Value, String> {
    Ok(json!({ "peers": [], "files": [] }))
}

#[tauri::command]
fn approve_nearby_peer(_peer_id: String, _approve: bool) -> Result<Value, String> {
    Err(nearby_migration_error())
}

#[tauri::command]
fn select_nearby_files() -> Result<Value, String> {
    Err(nearby_migration_error())
}

#[tauri::command]
fn open_nearby_inbox() -> Result<(), String> {
    Err(nearby_migration_error())
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_opener::init())
        .manage(DesktopState::new())
        .invoke_handler(tauri::generate_handler![
            get_services,
            get_gateway_status,
            get_node_identity,
            get_nodes,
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
            open_nearby_inbox
        ])
        .run(tauri::generate_context!())
        .expect("error while running Xallet desktop");
}
