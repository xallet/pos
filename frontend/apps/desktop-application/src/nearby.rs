use base64::{engine::general_purpose::URL_SAFE_NO_PAD, Engine as _};
use chrono::{DateTime, Duration as ChronoDuration, Utc};
use mdns_sd::{ServiceDaemon, ServiceEvent, ServiceInfo};
use serde::Serialize;
use serde_json::{json, Value};
use sha2::{Digest, Sha256};
use std::{
    collections::HashMap,
    fs::{self, File},
    io::{BufRead, BufReader, Read, Seek, SeekFrom, Write},
    net::{TcpListener, TcpStream, UdpSocket},
    path::{Path, PathBuf},
    sync::{
        atomic::{AtomicBool, Ordering},
        Arc, Mutex,
    },
    thread,
    time::Duration,
};

const MAX_FILE_BYTES: u64 = 2 * 1024 * 1024 * 1024;
const MAX_SESSION_BYTES: u64 = 10 * 1024 * 1024 * 1024;
const MAX_TRANSFERS: usize = 4;
const NEARBY_MDNS_SERVICE_TYPE: &str = "_xallet-nearby._tcp.local.";
const NEARBY_DISCOVERY_SCHEMA: &str = "xallet.nearby.discovery.v1";
const NEARBY_CANDIDATE_TTL_SECONDS: i64 = 90;

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct NearbyLimits {
    max_file_bytes: u64,
    max_session_bytes: u64,
    max_transfers: usize,
    max_approved_peers: usize,
}

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct NearbySession {
    pub id: String,
    advertiser_node_id: String,
    addresses: Vec<String>,
    state: String,
    discovery: String,
    capabilities: Vec<String>,
    limits: NearbyLimits,
    created_at: DateTime<Utc>,
    expires_at: DateTime<Utc>,
    #[serde(skip_serializing_if = "Option::is_none")]
    connected_until: Option<DateTime<Utc>>,
    code: String,
    #[serde(skip)]
    secret: String,
}

/// A discovery-only LAN advertisement. Its endpoint intentionally has no
/// session secret; joining still requires the out-of-band secret from the QR
/// code or nearby URL fragment.
#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct NearbyCandidate {
    pub id: String,
    advertiser_node_id: String,
    endpoint: String,
    code: String,
    capabilities: Vec<String>,
    state: String,
    observed_at: DateTime<Utc>,
}

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct NearbyPeer {
    pub id: String,
    display_name: String,
    platform: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    public_key: String,
    state: String,
    joined_at: DateTime<Utc>,
    last_active: DateTime<Utc>,
    #[serde(skip)]
    token: String,
}

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct NearbyFile {
    pub id: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    owner_peer_id: Option<String>,
    name: String,
    size: u64,
    mime_type: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    sha256: Option<String>,
    state: String,
    created_at: DateTime<Utc>,
    #[serde(skip)]
    path: PathBuf,
}

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct NearbySnapshot {
    #[serde(skip_serializing_if = "Option::is_none")]
    session: Option<NearbySession>,
    peers: Vec<NearbyPeer>,
    files: Vec<NearbyFile>,
    candidates: Vec<NearbyCandidate>,
}

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct NearbySnapshotArchive {
    pub size: u64,
    pub sha256: String,
}

struct NearbyState {
    session: Option<NearbySession>,
    peers: HashMap<String, NearbyPeer>,
    files: HashMap<String, NearbyFile>,
    session_bytes: u64,
    transfers: usize,
    candidates: HashMap<String, NearbyCandidate>,
}

pub struct NearbyService {
    inbox_root: PathBuf,
    state: Mutex<NearbyState>,
    active: AtomicBool,
    listener: Mutex<Option<TcpListener>>,
    mdns: Mutex<Option<ServiceDaemon>>,
}

impl NearbyService {
    pub fn new(inbox_root: PathBuf) -> Arc<Self> {
        Arc::new(Self {
            inbox_root,
            state: Mutex::new(NearbyState {
                session: None,
                peers: HashMap::new(),
                files: HashMap::new(),
                session_bytes: 0,
                transfers: 0,
                candidates: HashMap::new(),
            }),
            active: AtomicBool::new(false),
            listener: Mutex::new(None),
            mdns: Mutex::new(None),
        })
    }

    pub fn start(self: &Arc<Self>, advertiser_node_id: String) -> Result<NearbySession, String> {
        if self.active.swap(true, Ordering::SeqCst) {
            return Err("a nearby session is already active".into());
        }
        let listener = match TcpListener::bind("0.0.0.0:0") {
            Ok(listener) => listener,
            Err(error) => {
                self.active.store(false, Ordering::SeqCst);
                return Err(format!("listen for nearby sharing: {error}"));
            }
        };
        if let Err(error) = listener.set_nonblocking(true) {
            self.active.store(false, Ordering::SeqCst);
            return Err(format!("configure nearby listener: {error}"));
        }
        let port = match listener.local_addr() {
            Ok(address) => address.port(),
            Err(error) => {
                self.active.store(false, Ordering::SeqCst);
                return Err(error.to_string());
            }
        };
        let id = random_value(9);
        let secret = random_value(24);
        let address = local_ipv4().unwrap_or_else(|| "127.0.0.1".into());
        let now = Utc::now();
        let mut session = NearbySession {
            id: id.clone(),
            advertiser_node_id,
            addresses: vec![format!("http://{address}:{port}/nearby/{id}/#{secret}")],
            state: "open".into(),
            discovery: "manual".into(),
            capabilities: vec!["nearby.file.send".into(), "nearby.file.receive".into()],
            limits: NearbyLimits {
                max_file_bytes: MAX_FILE_BYTES,
                max_session_bytes: MAX_SESSION_BYTES,
                max_transfers: MAX_TRANSFERS,
                max_approved_peers: 1,
            },
            created_at: now,
            expires_at: now + ChronoDuration::minutes(10),
            connected_until: None,
            code: id.chars().take(6).collect::<String>().to_uppercase(),
            secret,
        };
        {
            let mut state = self.state.lock().map_err(|_| "nearby state lock failed")?;
            state.session = Some(session.clone());
            state.peers.clear();
            state.files.clear();
            state.session_bytes = 0;
            state.transfers = 0;
            state.candidates.clear();
        }
        *self
            .listener
            .lock()
            .map_err(|_| "nearby listener lock failed")? =
            Some(listener.try_clone().map_err(|error| error.to_string())?);

        if self.start_discovery(&session, port, &address) {
            session.discovery = "mdns".into();
            if let Ok(mut state) = self.state.lock() {
                state.session = Some(session.clone());
            }
        }

        let service = Arc::clone(self);
        let session_id = id.clone();
        if let Err(error) = thread::Builder::new()
            .name("xallet-nearby-accept".into())
            .spawn(move || service.accept_loop(listener, session_id))
        {
            let _ = self.stop();
            return Err(error.to_string());
        }
        let service = Arc::clone(self);
        if let Err(error) = thread::Builder::new()
            .name("xallet-nearby-expiry".into())
            .spawn(move || service.expiry_loop(id))
        {
            let _ = self.stop();
            return Err(error.to_string());
        }
        Ok(session)
    }

    pub fn stop(&self) -> Result<(), String> {
        self.active.store(false, Ordering::SeqCst);
        self.listener
            .lock()
            .map_err(|_| "nearby listener lock failed")?
            .take();
        if let Some(daemon) = self
            .mdns
            .lock()
            .map_err(|_| "nearby discovery lock failed")?
            .take()
        {
            let _ = daemon.shutdown();
        }
        let mut state = self.state.lock().map_err(|_| "nearby state lock failed")?;
        if let Some(session) = state.session.as_mut() {
            if session.state != "expired" {
                session.state = "closed".into();
            }
        }
        state.candidates.clear();
        Ok(())
    }

    pub fn snapshot(&self) -> Result<NearbySnapshot, String> {
        let state = self.state.lock().map_err(|_| "nearby state lock failed")?;
        let mut peers = state.peers.values().cloned().collect::<Vec<_>>();
        peers.sort_by_key(|peer| peer.joined_at);
        let mut files = state.files.values().cloned().collect::<Vec<_>>();
        files.sort_by_key(|file| file.created_at);
        let mut candidates = state.candidates.values().cloned().collect::<Vec<_>>();
        candidates.sort_by_key(|candidate| candidate.observed_at);
        Ok(NearbySnapshot {
            session: state.session.clone(),
            peers,
            files,
            candidates,
        })
    }

    pub fn approve(&self, peer_id: &str, approve: bool) -> Result<NearbyPeer, String> {
        let mut state = self.state.lock().map_err(|_| "nearby state lock failed")?;
        if approve
            && state
                .peers
                .values()
                .any(|peer| peer.id != peer_id && peer.state == "approved")
        {
            return Err("this session already has an approved peer".into());
        }
        let peer = state
            .peers
            .get_mut(peer_id)
            .ok_or_else(|| "nearby peer not found".to_string())?;
        peer.state = if approve { "approved" } else { "rejected" }.into();
        peer.last_active = Utc::now();
        let result = peer.clone();
        if approve {
            if let Some(session) = state.session.as_mut() {
                session.state = "connected".into();
                session.connected_until = Some(Utc::now() + ChronoDuration::hours(1));
            }
        }
        Ok(result)
    }

    pub fn offer_files(&self, paths: Vec<PathBuf>) -> Result<Vec<NearbyFile>, String> {
        if !self.active.load(Ordering::SeqCst) {
            return Err("nearby session is not active".into());
        }
        let mut offered = Vec::with_capacity(paths.len());
        let mut state = self.state.lock().map_err(|_| "nearby state lock failed")?;
        for path in paths {
            let metadata = fs::metadata(&path).map_err(|error| error.to_string())?;
            if !metadata.is_file() {
                return Err(format!("{} is not a regular file", path.display()));
            }
            if metadata.len() > MAX_FILE_BYTES {
                return Err(format!("{} exceeds the nearby file limit", path.display()));
            }
            let name = safe_name(
                path.file_name()
                    .and_then(|value| value.to_str())
                    .unwrap_or("nearby-file"),
            );
            let file = NearbyFile {
                id: random_value(9),
                owner_peer_id: None,
                name: name.clone(),
                size: metadata.len(),
                mime_type: mime_for(&name),
                sha256: None,
                state: "ready".into(),
                created_at: Utc::now(),
                path,
            };
            state.files.insert(file.id.clone(), file.clone());
            offered.push(file);
        }
        Ok(offered)
    }

    pub fn inbox_root(&self) -> &Path {
        &self.inbox_root
    }

    // Stages a received Nearby file at Xallet's fixed target snapshot location.
    // The caller provides the source handoff's expected digest and size, so a
    // random received file cannot become an XSI archive merely by knowing an ID.
    pub fn stage_received_snapshot(
        &self,
        file_id: &str,
        snapshot_id: &str,
        root: &Path,
        expected_size: u64,
        expected_sha256: &str,
    ) -> Result<NearbySnapshotArchive, String> {
        if !is_uuid_like(snapshot_id) {
            return Err("snapshot id is invalid".into());
        }
        if !is_sha256(expected_sha256) {
            return Err("snapshot handoff digest is invalid".into());
        }
        let file = self
            .state
            .lock()
            .map_err(|_| "nearby state lock failed")?
            .files
            .get(file_id)
            .cloned()
            .ok_or_else(|| "Nearby file not found".to_string())?;
        if file.owner_peer_id.is_none() {
            return Err("only a received Nearby file can stage a snapshot".into());
        }
        let (size, sha256) = nearby_file_digest(&file.path)?;
        if size != expected_size || !sha256.eq_ignore_ascii_case(expected_sha256) {
            return Err("received archive does not match the snapshot handoff digest".into());
        }
        let directory = root.join(".xallet").join("storage").join("snapshots");
        fs::create_dir_all(&directory).map_err(|error| error.to_string())?;
        let target = directory.join(format!("{snapshot_id}.tar.gz"));
        if target.exists() {
            let (existing_size, existing_sha256) = nearby_file_digest(&target)?;
            if existing_size == size && existing_sha256.eq_ignore_ascii_case(&sha256) {
                return Ok(NearbySnapshotArchive { size, sha256 });
            }
            return Err("target snapshot archive already exists with different content".into());
        }
        let temporary = directory.join(format!(".{snapshot_id}.{}.part", random_value(8)));
        fs::copy(&file.path, &temporary).map_err(|error| error.to_string())?;
        let staged = nearby_file_digest(&temporary)?;
        if staged.0 != size || !staged.1.eq_ignore_ascii_case(&sha256) {
            let _ = fs::remove_file(&temporary);
            return Err("staged snapshot archive integrity check failed".into());
        }
        fs::rename(&temporary, &target).map_err(|error| error.to_string())?;
        Ok(NearbySnapshotArchive { size, sha256 })
    }

    fn accept_loop(self: Arc<Self>, listener: TcpListener, session_id: String) {
        while self.session_active(&session_id) {
            match listener.accept() {
                Ok((stream, _)) => {
                    let service = Arc::clone(&self);
                    let expected = session_id.clone();
                    let _ = thread::Builder::new()
                        .name("xallet-nearby-request".into())
                        .spawn(move || {
                            let _ = service.handle_connection(stream, &expected);
                        });
                }
                Err(error) if error.kind() == std::io::ErrorKind::WouldBlock => {
                    thread::sleep(Duration::from_millis(40));
                }
                Err(_) => break,
            }
        }
    }

    /// mDNS is merely an opt-in LAN discovery hint. Failure to use multicast
    /// must never prevent the explicit QR/URL sharing flow from working.
    fn start_discovery(
        self: &Arc<Self>,
        session: &NearbySession,
        port: u16,
        address: &str,
    ) -> bool {
        // `127.0.0.1` is the explicit QR/manual fallback when a Computer has
        // no LAN address. Advertising it in mDNS would create a candidate on
        // every other Computer that can only reach itself.
        if address == "127.0.0.1" {
            return false;
        }
        let Ok(daemon) = ServiceDaemon::new() else {
            return false;
        };
        let Ok(events) = daemon.browse(NEARBY_MDNS_SERVICE_TYPE) else {
            let _ = daemon.shutdown();
            return false;
        };
        let mut properties = HashMap::new();
        properties.insert("schema".into(), NEARBY_DISCOVERY_SCHEMA.into());
        properties.insert("session".into(), session.id.clone());
        properties.insert("node".into(), session.advertiser_node_id.clone());
        properties.insert("code".into(), session.code.clone());
        properties.insert("capabilities".into(), session.capabilities.join(","));
        // The secret deliberately stays in the share URL fragment, which is
        // never sent to a server and never appears in mDNS TXT records.
        let service_name = format!("Xallet {}", session.code);
        let host_name = format!("xallet-nearby-{}.local.", session.id);
        let info = match ServiceInfo::new(
            NEARBY_MDNS_SERVICE_TYPE,
            &service_name,
            &host_name,
            address,
            port,
            properties,
        ) {
            Ok(info) => info,
            Err(_) => {
                let _ = daemon.shutdown();
                return false;
            }
        };
        if daemon.register(info).is_err() {
            let _ = daemon.shutdown();
            return false;
        }
        if let Ok(mut slot) = self.mdns.lock() {
            *slot = Some(daemon);
        } else {
            return false;
        }
        let service = Arc::clone(self);
        let own_session_id = session.id.clone();
        let _ = thread::Builder::new()
            .name("xallet-nearby-discovery".into())
            .spawn(move || service.discovery_loop(own_session_id, events));
        true
    }

    fn discovery_loop(&self, own_session_id: String, events: mdns_sd::Receiver<ServiceEvent>) {
        while self.session_active(&own_session_id) {
            match events.recv_timeout(Duration::from_secs(1)) {
                Ok(ServiceEvent::ServiceResolved(info)) => {
                    if let Some(candidate) = nearby_candidate_from_service(&info, &own_session_id) {
                        if let Ok(mut state) = self.state.lock() {
                            state.candidates.insert(candidate.id.clone(), candidate);
                        }
                    }
                }
                Ok(ServiceEvent::ServiceRemoved(_, fullname)) => {
                    if let Ok(mut state) = self.state.lock() {
                        state.candidates.remove(&fullname);
                    }
                }
                Ok(_) | Err(_) => {}
            }
            self.prune_discovery_candidates();
        }
    }

    fn prune_discovery_candidates(&self) {
        let cutoff = Utc::now() - ChronoDuration::seconds(NEARBY_CANDIDATE_TTL_SECONDS);
        if let Ok(mut state) = self.state.lock() {
            state
                .candidates
                .retain(|_, candidate| candidate.observed_at >= cutoff);
        }
    }

    fn expiry_loop(&self, session_id: String) {
        while self.session_active(&session_id) {
            thread::sleep(Duration::from_secs(1));
            let expired = {
                let mut state = match self.state.lock() {
                    Ok(value) => value,
                    Err(_) => return,
                };
                let Some(session) = state.session.as_mut() else {
                    return;
                };
                let deadline = session.connected_until.unwrap_or(session.expires_at);
                if Utc::now() > deadline {
                    session.state = "expired".into();
                    true
                } else {
                    false
                }
            };
            if expired {
                let _ = self.stop();
                return;
            }
        }
    }

    fn session_active(&self, session_id: &str) -> bool {
        if !self.active.load(Ordering::SeqCst) {
            return false;
        }
        self.state
            .lock()
            .ok()
            .and_then(|state| {
                state
                    .session
                    .as_ref()
                    .map(|session| session.id == session_id)
            })
            .unwrap_or(false)
    }

    fn handle_connection(&self, stream: TcpStream, expected_session: &str) -> Result<(), String> {
        stream
            .set_read_timeout(Some(Duration::from_secs(900)))
            .map_err(|error| error.to_string())?;
        stream
            .set_write_timeout(Some(Duration::from_secs(900)))
            .map_err(|error| error.to_string())?;
        let writer = stream.try_clone().map_err(|error| error.to_string())?;
        let mut reader = BufReader::new(stream);
        let request = HttpRequest::read(&mut reader)?;
        let mut writer = writer;
        let prefix = format!("/nearby/{expected_session}");
        if !request.path.starts_with(&prefix) {
            return write_text(&mut writer, 404, "Not found");
        }
        if !self.session_active(expected_session) {
            return write_text(&mut writer, 410, "Nearby session unavailable");
        }
        let remainder = request.path.strip_prefix(&prefix).unwrap_or("/");
        if request.method == "GET" && (remainder.is_empty() || remainder == "/") {
            return write_html(&mut writer, nearby_portal(&prefix));
        }
        if request.method == "POST" && remainder == "/join" {
            return self.handle_join(&request, &mut reader, &mut writer);
        }
        let Some(peer_id) = self.authenticate(&request) else {
            return write_text(&mut writer, 401, "Unauthorized");
        };
        if request.method == "GET" && remainder == "/status" {
            let state = self.state.lock().map_err(|_| "nearby state lock failed")?;
            return write_json(
                &mut writer,
                200,
                &json!({"session": state.session, "peer": state.peers.get(&peer_id)}),
            );
        }
        let approved = self
            .state
            .lock()
            .ok()
            .and_then(|state| {
                state
                    .peers
                    .get(&peer_id)
                    .map(|peer| peer.state == "approved")
            })
            .unwrap_or(false);
        if !approved {
            return write_text(&mut writer, 403, "Approval required");
        }
        if request.method == "GET" && remainder == "/files" {
            let state = self.state.lock().map_err(|_| "nearby state lock failed")?;
            let files = state.files.values().cloned().collect::<Vec<_>>();
            return write_json(&mut writer, 200, &json!({"files": files}));
        }
        if request.method == "POST" && remainder == "/files" {
            return self.receive_file(&request, &mut reader, &mut writer, &peer_id);
        }
        if request.method == "GET" && remainder.starts_with("/files/") {
            return self.send_file(&mut writer, &remainder["/files/".len()..]);
        }
        write_text(&mut writer, 404, "Not found")
    }

    fn handle_join(
        &self,
        request: &HttpRequest,
        reader: &mut impl Read,
        writer: &mut impl Write,
    ) -> Result<(), String> {
        let length = request.content_length()?.min(65_536);
        let mut body = vec![0; length as usize];
        reader
            .read_exact(&mut body)
            .map_err(|error| error.to_string())?;
        let input: Value = serde_json::from_slice(&body).map_err(|error| error.to_string())?;
        let supplied = input["secret"].as_str().unwrap_or_default();
        let mut state = self.state.lock().map_err(|_| "nearby state lock failed")?;
        let secret = state
            .session
            .as_ref()
            .map(|session| session.secret.as_str())
            .unwrap_or_default();
        if !constant_time_equal(supplied.as_bytes(), secret.as_bytes()) {
            return write_text(writer, 401, "Invalid session secret");
        }
        let now = Utc::now();
        let peer = NearbyPeer {
            id: random_value(9),
            display_name: input["displayName"]
                .as_str()
                .unwrap_or("Nearby device")
                .chars()
                .take(100)
                .collect(),
            platform: input["platform"]
                .as_str()
                .unwrap_or("web")
                .chars()
                .take(40)
                .collect(),
            public_key: input["publicKey"]
                .as_str()
                .unwrap_or_default()
                .chars()
                .take(4096)
                .collect(),
            state: "pending".into(),
            joined_at: now,
            last_active: now,
            token: random_value(24),
        };
        state.peers.insert(peer.id.clone(), peer.clone());
        write_json(writer, 201, &json!({"peer": peer, "token": peer.token}))
    }

    fn authenticate(&self, request: &HttpRequest) -> Option<String> {
        let token = request
            .headers
            .get("authorization")?
            .strip_prefix("Bearer ")?;
        let mut state = self.state.lock().ok()?;
        let peer = state
            .peers
            .values_mut()
            .find(|peer| constant_time_equal(peer.token.as_bytes(), token.as_bytes()))?;
        peer.last_active = Utc::now();
        Some(peer.id.clone())
    }

    fn receive_file(
        &self,
        request: &HttpRequest,
        reader: &mut impl Read,
        writer: &mut impl Write,
        peer_id: &str,
    ) -> Result<(), String> {
        let length = request.content_length()?;
        let declared = request
            .headers
            .get("x-xallet-file-size")
            .and_then(|value| value.parse::<u64>().ok())
            .ok_or_else(|| "valid file size is required".to_string())?;
        if length != declared {
            return write_text(writer, 400, "Valid file size is required");
        }
        {
            let mut state = self.state.lock().map_err(|_| "nearby state lock failed")?;
            if declared > MAX_FILE_BYTES || state.session_bytes + declared > MAX_SESSION_BYTES {
                return write_text(writer, 413, "Transfer quota exceeded");
            }
            if state.transfers >= MAX_TRANSFERS {
                return write_text(writer, 429, "Too many active transfers");
            }
            state.transfers += 1;
        }
        let result = self.receive_file_inner(request, reader, peer_id, declared);
        if let Ok(mut state) = self.state.lock() {
            state.transfers = state.transfers.saturating_sub(1);
        }
        match result {
            Ok(file) => write_json(writer, 201, &file),
            Err(error) => write_text(writer, 500, &error),
        }
    }

    fn receive_file_inner(
        &self,
        request: &HttpRequest,
        reader: &mut impl Read,
        peer_id: &str,
        length: u64,
    ) -> Result<NearbyFile, String> {
        let name = safe_name(&percent_decode(
            request
                .headers
                .get("x-xallet-file-name")
                .map(String::as_str)
                .unwrap_or_default(),
        ));
        if name.is_empty() {
            return Err("file name is required".into());
        }
        let directory = self
            .inbox_root
            .join("Nearby Inbox")
            .join(Utc::now().format("%Y-%m-%d").to_string());
        fs::create_dir_all(&directory).map_err(|error| error.to_string())?;
        let target = available_path(&directory, &name);
        let temporary = directory.join(format!(".{}.part", random_value(12)));
        let mut output = File::create(&temporary).map_err(|error| error.to_string())?;
        let mut hasher = Sha256::new();
        let mut remaining = length;
        let mut buffer = [0u8; 64 * 1024];
        while remaining > 0 {
            let limit = buffer.len().min(remaining as usize);
            let count = reader
                .read(&mut buffer[..limit])
                .map_err(|error| error.to_string())?;
            if count == 0 {
                let _ = fs::remove_file(&temporary);
                return Err("incomplete upload".into());
            }
            output
                .write_all(&buffer[..count])
                .map_err(|error| error.to_string())?;
            hasher.update(&buffer[..count]);
            remaining -= count as u64;
        }
        output.sync_all().map_err(|error| error.to_string())?;
        fs::rename(&temporary, &target).map_err(|error| error.to_string())?;
        let file = NearbyFile {
            id: random_value(9),
            owner_peer_id: Some(peer_id.into()),
            name: target
                .file_name()
                .and_then(|value| value.to_str())
                .unwrap_or(&name)
                .into(),
            size: length,
            mime_type: request
                .headers
                .get("content-type")
                .cloned()
                .unwrap_or_else(|| mime_for(&name)),
            sha256: Some(format!("{:x}", hasher.finalize())),
            state: "ready".into(),
            created_at: Utc::now(),
            path: target,
        };
        let mut state = self.state.lock().map_err(|_| "nearby state lock failed")?;
        state.session_bytes += length;
        state.files.insert(file.id.clone(), file.clone());
        Ok(file)
    }

    fn send_file(&self, writer: &mut impl Write, file_id: &str) -> Result<(), String> {
        let file = self
            .state
            .lock()
            .map_err(|_| "nearby state lock failed")?
            .files
            .get(file_id)
            .cloned()
            .ok_or_else(|| "file not found".to_string())?;
        let mut source = File::open(&file.path).map_err(|error| error.to_string())?;
        source
            .seek(SeekFrom::Start(0))
            .map_err(|error| error.to_string())?;
        write!(
            writer,
            "HTTP/1.1 200 OK\r\nContent-Type: {}\r\nContent-Disposition: attachment; filename=\"{}\"\r\nContent-Length: {}\r\nX-Content-Type-Options: nosniff\r\nConnection: close\r\n\r\n",
            file.mime_type,
            file.name.replace('"', ""),
            file.size
        )
        .map_err(|error| error.to_string())?;
        std::io::copy(&mut source, writer).map_err(|error| error.to_string())?;
        Ok(())
    }
}

struct HttpRequest {
    method: String,
    path: String,
    headers: HashMap<String, String>,
}

impl HttpRequest {
    fn read(reader: &mut impl BufRead) -> Result<Self, String> {
        let mut line = String::new();
        reader
            .read_line(&mut line)
            .map_err(|error| error.to_string())?;
        let first = line
            .split_whitespace()
            .map(str::to_string)
            .collect::<Vec<_>>();
        if first.len() < 2 {
            return Err("invalid HTTP request".into());
        }
        let mut headers = HashMap::new();
        loop {
            line.clear();
            reader
                .read_line(&mut line)
                .map_err(|error| error.to_string())?;
            if line == "\r\n" || line == "\n" || line.is_empty() {
                break;
            }
            if let Some((name, value)) = line.split_once(':') {
                headers.insert(name.trim().to_lowercase(), value.trim().into());
            }
            if headers.len() > 100 {
                return Err("too many HTTP headers".into());
            }
        }
        Ok(Self {
            method: first[0].to_uppercase(),
            path: first[1].split('?').next().unwrap_or("/").into(),
            headers,
        })
    }

    fn content_length(&self) -> Result<u64, String> {
        self.headers
            .get("content-length")
            .ok_or_else(|| "Content-Length is required".to_string())?
            .parse()
            .map_err(|_| "invalid Content-Length".to_string())
    }
}

fn random_value(bytes: usize) -> String {
    let values = (0..bytes).map(|_| rand::random::<u8>()).collect::<Vec<_>>();
    URL_SAFE_NO_PAD.encode(values)
}

fn nearby_file_digest(path: &Path) -> Result<(u64, String), String> {
    let mut source = File::open(path).map_err(|error| error.to_string())?;
    let mut hasher = Sha256::new();
    let mut size = 0_u64;
    let mut buffer = [0_u8; 64 * 1024];
    loop {
        let count = source
            .read(&mut buffer)
            .map_err(|error| error.to_string())?;
        if count == 0 {
            break;
        }
        hasher.update(&buffer[..count]);
        size += count as u64;
    }
    Ok((size, format!("{:x}", hasher.finalize())))
}

fn local_ipv4() -> Option<String> {
    let socket = UdpSocket::bind("0.0.0.0:0").ok()?;
    socket.connect("192.0.2.1:80").ok()?;
    let address = socket.local_addr().ok()?.ip();
    if address.is_ipv4() && !address.is_loopback() {
        Some(address.to_string())
    } else {
        None
    }
}

fn nearby_candidate_from_service(
    info: &ServiceInfo,
    own_session_id: &str,
) -> Option<NearbyCandidate> {
    if info.get_property_val_str("schema")? != NEARBY_DISCOVERY_SCHEMA {
        return None;
    }
    let session_id = info.get_property_val_str("session")?;
    if session_id == own_session_id || !is_nearby_discovery_value(session_id, 64) {
        return None;
    }
    let node_id = info.get_property_val_str("node")?;
    if !is_nearby_discovery_value(node_id, 128) {
        return None;
    }
    let code = info.get_property_val_str("code")?;
    if !is_nearby_discovery_value(code, 16) {
        return None;
    }
    // Nearby's current wire URL is IPv4-only. Do not offer a loopback,
    // multicast, or unspecified address as a LAN candidate; those records
    // cannot be used by another Computer and would make discovery lie.
    let address = info.get_addresses_v4().into_iter().find(|address| {
        !address.is_loopback() && !address.is_multicast() && !address.is_unspecified()
    })?;
    let host = address.to_string();
    let capabilities = info
        .get_property_val_str("capabilities")
        .unwrap_or_default()
        .split(',')
        .filter(|value| matches!(*value, "nearby.file.send" | "nearby.file.receive"))
        .map(str::to_string)
        .collect::<Vec<_>>();
    Some(NearbyCandidate {
        id: info.get_fullname().to_string(),
        advertiser_node_id: node_id.to_string(),
        endpoint: format!("http://{host}:{}/nearby/{session_id}/", info.get_port()),
        code: code.to_string(),
        capabilities,
        state: "candidate".into(),
        observed_at: Utc::now(),
    })
}

fn is_nearby_discovery_value(value: &str, maximum_length: usize) -> bool {
    !value.is_empty()
        && value.len() <= maximum_length
        && value
            .bytes()
            .all(|byte| byte.is_ascii_alphanumeric() || byte == b'-' || byte == b'_')
}

fn safe_name(value: &str) -> String {
    let normalized = value.replace('\\', "/");
    let base = normalized.rsplit('/').next().unwrap_or("nearby-file");
    let cleaned = base
        .chars()
        .map(|character| {
            if character.is_control() {
                '_'
            } else {
                character
            }
        })
        .collect::<String>();
    Path::new(cleaned.trim())
        .file_name()
        .and_then(|name| name.to_str())
        .unwrap_or("nearby-file")
        .to_string()
}

fn percent_decode(value: &str) -> String {
    let bytes = value.as_bytes();
    let mut output = Vec::with_capacity(bytes.len());
    let mut index = 0;
    while index < bytes.len() {
        if bytes[index] == b'%' && index + 2 < bytes.len() {
            if let (Some(high), Some(low)) = (hex(bytes[index + 1]), hex(bytes[index + 2])) {
                output.push(high * 16 + low);
                index += 3;
                continue;
            }
        }
        output.push(bytes[index]);
        index += 1;
    }
    String::from_utf8_lossy(&output).into_owned()
}

fn hex(value: u8) -> Option<u8> {
    match value {
        b'0'..=b'9' => Some(value - b'0'),
        b'a'..=b'f' => Some(value - b'a' + 10),
        b'A'..=b'F' => Some(value - b'A' + 10),
        _ => None,
    }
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

fn is_sha256(value: &str) -> bool {
    value.len() == 64 && value.bytes().all(|byte| byte.is_ascii_hexdigit())
}

fn constant_time_equal(left: &[u8], right: &[u8]) -> bool {
    if left.len() != right.len() {
        return false;
    }
    left.iter()
        .zip(right)
        .fold(0u8, |difference, (a, b)| difference | (a ^ b))
        == 0
}

fn available_path(directory: &Path, name: &str) -> PathBuf {
    let path = Path::new(name);
    let stem = path
        .file_stem()
        .and_then(|value| value.to_str())
        .unwrap_or("nearby");
    let extension = path.extension().and_then(|value| value.to_str());
    for suffix in 0.. {
        let candidate_name = match (suffix, extension) {
            (0, Some(extension)) => format!("{stem}.{extension}"),
            (0, None) => stem.into(),
            (_, Some(extension)) => format!("{stem} ({suffix}).{extension}"),
            (_, None) => format!("{stem} ({suffix})"),
        };
        let candidate = directory.join(candidate_name);
        if !candidate.exists() {
            return candidate;
        }
    }
    unreachable!()
}

fn mime_for(name: &str) -> String {
    match Path::new(name)
        .extension()
        .and_then(|value| value.to_str())
        .unwrap_or_default()
        .to_lowercase()
        .as_str()
    {
        "jpg" | "jpeg" => "image/jpeg",
        "png" => "image/png",
        "gif" => "image/gif",
        "webp" => "image/webp",
        "pdf" => "application/pdf",
        "json" => "application/json",
        "txt" | "md" => "text/plain",
        "mp4" => "video/mp4",
        "mp3" => "audio/mpeg",
        _ => "application/octet-stream",
    }
    .into()
}

fn write_json(writer: &mut impl Write, status: u16, value: &impl Serialize) -> Result<(), String> {
    let body = serde_json::to_vec(value).map_err(|error| error.to_string())?;
    write_response(writer, status, "application/json", &body)
}

fn write_text(writer: &mut impl Write, status: u16, value: &str) -> Result<(), String> {
    write_response(
        writer,
        status,
        "text/plain; charset=utf-8",
        value.as_bytes(),
    )
}

fn write_html(writer: &mut impl Write, value: String) -> Result<(), String> {
    write_response(writer, 200, "text/html; charset=utf-8", value.as_bytes())
}

fn write_response(
    writer: &mut impl Write,
    status: u16,
    content_type: &str,
    body: &[u8],
) -> Result<(), String> {
    let reason = match status {
        200 => "OK",
        201 => "Created",
        400 => "Bad Request",
        401 => "Unauthorized",
        403 => "Forbidden",
        404 => "Not Found",
        410 => "Gone",
        413 => "Payload Too Large",
        429 => "Too Many Requests",
        _ => "Internal Server Error",
    };
    write!(
        writer,
        "HTTP/1.1 {status} {reason}\r\nContent-Type: {content_type}\r\nContent-Length: {}\r\nX-Content-Type-Options: nosniff\r\nReferrer-Policy: no-referrer\r\nConnection: close\r\n\r\n",
        body.len()
    )
    .map_err(|error| error.to_string())?;
    writer.write_all(body).map_err(|error| error.to_string())
}

fn nearby_portal(prefix: &str) -> String {
    r#"<!doctype html>
<html>
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>Xallet Nearby</title>
  <style>
    body{font-family:system-ui;background:#081018;color:#eef2ff;margin:auto;max-width:680px;padding:28px}
    section{background:#101d2a;border:1px solid #294156;border-radius:18px;padding:20px;margin:14px 0}
    button,a{background:#70e1b2;color:#07120e;border:0;border-radius:10px;padding:11px 14px;font-weight:800;text-decoration:none}
    input{margin:12px 0}.file{display:flex;justify-content:space-between;align-items:center;padding:12px 0;border-top:1px solid #294156}
    .muted{color:#aab8c7}.error{color:#ff9ba5}
  </style>
</head>
<body>
  <h1>Xallet Nearby</h1>
  <section><h2 id="title">Connecting…</h2><p id="message" class="muted">Waiting for the host.</p><p id="error" class="error"></p></section>
  <section id="actions" hidden><h2>Send a file</h2><input id="pick" type="file"><button id="send">Send to Xallet</button><p id="progress"></p></section>
  <section id="available" hidden><h2>Available files</h2><div id="files"></div></section>
  <script>
    const base='__BASE__',key='xallet-nearby:'+base;
    let token=sessionStorage.getItem(key)||'';
    const error=document.querySelector('#error'),actions=document.querySelector('#actions'),available=document.querySelector('#available');
    async function join(){
      if(!token){
        const secret=location.hash.slice(1);
        if(!secret)throw Error('Missing QR session secret');
        history.replaceState(null,'',location.pathname);
        const response=await fetch(base+'/join',{method:'POST',headers:{'content-type':'application/json'},body:JSON.stringify({secret,displayName:navigator.platform||'Nearby browser',platform:'web'})});
        if(!response.ok)throw Error(await response.text());
        const joined=await response.json();token=joined.token;sessionStorage.setItem(key,token);
      }
      poll();
    }
    function auth(){return{authorization:'Bearer '+token}}
    async function poll(){
      try{
        const response=await fetch(base+'/status',{headers:auth()});
        if(!response.ok)throw Error(await response.text());
        const status=await response.json(),state=status.peer.state;
        document.querySelector('#title').textContent=state==='approved'?'Connected':state==='rejected'?'Rejected':'Waiting for approval';
        document.querySelector('#message').textContent=state==='pending'?'Approve this browser in Xallet.':'Direct local connection to Xallet.';
        if(state==='approved'){actions.hidden=false;available.hidden=false;listFiles()}
        if(state!=='rejected')setTimeout(poll,2000);
      }catch(cause){error.textContent=cause.message}
    }
    async function listFiles(){
      const response=await fetch(base+'/files',{headers:auth()});if(!response.ok)return;
      const payload=await response.json(),container=document.querySelector('#files');container.innerHTML='';
      for(const file of payload.files){
        const row=document.createElement('div'),name=document.createElement('span'),download=document.createElement('a');
        row.className='file';name.textContent=file.name;download.textContent='Download';
        download.onclick=async()=>{const response=await fetch(base+'/files/'+file.id,{headers:auth()}),blob=await response.blob(),url=URL.createObjectURL(blob),link=document.createElement('a');link.href=url;link.download=file.name;link.click();URL.revokeObjectURL(url)};
        row.append(name,download);container.append(row);
      }
    }
    document.querySelector('#send').onclick=async()=>{
      const file=document.querySelector('#pick').files[0];if(!file)return;
      const progress=document.querySelector('#progress');progress.textContent='Sending…';
      const response=await fetch(base+'/files',{method:'POST',headers:{...auth(),'content-type':file.type||'application/octet-stream','x-xallet-file-name':encodeURIComponent(file.name),'x-xallet-file-size':String(file.size)},body:file});
      progress.textContent=response.ok?'Sent successfully':await response.text();listFiles();
    };
    join().catch(cause=>error.textContent=cause.message);
  </script>
</body>
</html>"#
        .replace("__BASE__", prefix)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn request(authority: &str, value: &str) -> String {
        let mut stream = TcpStream::connect(authority).expect("connect to nearby server");
        stream
            .write_all(value.as_bytes())
            .expect("write nearby request");
        let mut response = String::new();
        stream
            .read_to_string(&mut response)
            .expect("read nearby response");
        response
    }

    #[test]
    fn safe_names_cannot_escape_inbox() {
        assert_eq!(safe_name("../../private.txt"), "private.txt");
        assert_eq!(safe_name("folder\\photo.png"), "photo.png");
    }

    #[test]
    fn percent_decodes_mobile_file_headers() {
        assert_eq!(percent_decode("hello%20world.txt"), "hello world.txt");
    }

    #[test]
    fn constant_time_comparison_checks_length_and_content() {
        assert!(constant_time_equal(b"secret", b"secret"));
        assert!(!constant_time_equal(b"secret", b"other!"));
        assert!(!constant_time_equal(b"secret", b"secret-long"));
    }

    #[test]
    fn mdns_candidate_excludes_the_session_secret() {
        let properties = [
            ("schema", NEARBY_DISCOVERY_SCHEMA),
            ("session", "session-1"),
            ("node", "node-1"),
            ("code", "ABC123"),
            ("capabilities", "nearby.file.send,nearby.file.receive"),
        ];
        let info = ServiceInfo::new(
            NEARBY_MDNS_SERVICE_TYPE,
            "Xallet ABC123",
            "xallet-nearby-session-1.local.",
            "192.0.2.25",
            49200,
            &properties[..],
        )
        .expect("discovery service");
        let candidate =
            nearby_candidate_from_service(&info, "other-session").expect("discovery candidate");
        assert_eq!(candidate.advertiser_node_id, "node-1");
        assert_eq!(
            candidate.endpoint,
            "http://192.0.2.25:49200/nearby/session-1/"
        );
        assert!(!candidate.endpoint.contains('#'));
        assert_eq!(candidate.capabilities.len(), 2);
        assert!(nearby_candidate_from_service(&info, "session-1").is_none());

        let loopback = ServiceInfo::new(
            NEARBY_MDNS_SERVICE_TYPE,
            "Xallet loopback",
            "xallet-nearby-loopback.local.",
            "127.0.0.1",
            49200,
            &properties[..],
        )
        .expect("loopback discovery service");
        assert!(nearby_candidate_from_service(&loopback, "other-session").is_none());
    }

    #[test]
    fn session_joins_approves_and_streams_an_upload() {
        let root = std::env::temp_dir().join(format!("xallet-nearby-test-{}", random_value(8)));
        let service = NearbyService::new(root.clone());
        let session = service
            .start("desktop-test-node".into())
            .expect("start session");
        let authority = session.addresses[0]
            .strip_prefix("http://")
            .and_then(|value| value.split('/').next())
            .expect("nearby authority");
        let join_body = format!(
            r#"{{"secret":"{}","displayName":"Test browser","platform":"test"}}"#,
            session.secret
        );
        let join = request(
            authority,
            &format!(
                "POST /nearby/{}/join HTTP/1.1\r\nHost: {authority}\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{join_body}",
                session.id,
                join_body.len()
            ),
        );
        assert!(join.starts_with("HTTP/1.1 201 Created"));

        let pending = service.snapshot().expect("snapshot").peers[0].clone();
        service.approve(&pending.id, true).expect("approve peer");
        let upload = request(
            authority,
            &format!(
                "POST /nearby/{}/files HTTP/1.1\r\nHost: {authority}\r\nAuthorization: Bearer {}\r\nContent-Type: text/plain\r\nContent-Length: 5\r\nX-Xallet-File-Name: hello.txt\r\nX-Xallet-File-Size: 5\r\nConnection: close\r\n\r\nhello",
                session.id, pending.token
            ),
        );
        assert!(upload.starts_with("HTTP/1.1 201 Created"));
        let snapshot = service.snapshot().expect("snapshot after upload");
        assert_eq!(snapshot.files.len(), 1);
        assert_eq!(
            fs::read_to_string(&snapshot.files[0].path).expect("read upload"),
            "hello"
        );
        let (size, digest) = nearby_file_digest(&snapshot.files[0].path).expect("digest upload");
        let snapshot_id = "550e8400-e29b-41d4-a716-446655440000";
        assert!(service
            .stage_received_snapshot(
                &snapshot.files[0].id,
                snapshot_id,
                &root.join("wrong-target"),
                size,
                &"0".repeat(64),
            )
            .is_err());
        assert!(service
            .stage_received_snapshot(
                &snapshot.files[0].id,
                "../../outside",
                &root.join("target"),
                size,
                &digest,
            )
            .is_err());
        let staged = service
            .stage_received_snapshot(
                &snapshot.files[0].id,
                snapshot_id,
                &root.join("target"),
                size,
                &digest,
            )
            .expect("stage verified snapshot");
        assert_eq!(staged.size, 5);
        assert_eq!(staged.sha256, digest);
        assert_eq!(
            fs::read_to_string(
                root.join("target/.xallet/storage/snapshots")
                    .join(format!("{snapshot_id}.tar.gz")),
            )
            .expect("read staged archive"),
            "hello"
        );
        service.stop().expect("stop session");
        fs::remove_dir_all(root).expect("remove test inbox");
    }
}
