package runtime

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type NearbySessionState string
type NearbyPeerState string
type NearbyFileState string

const (
	NearbySessionOpen      NearbySessionState = "open"
	NearbySessionConnected NearbySessionState = "connected"
	NearbySessionClosed    NearbySessionState = "closed"
	NearbySessionExpired   NearbySessionState = "expired"
	NearbyPeerPending      NearbyPeerState    = "pending"
	NearbyPeerApproved     NearbyPeerState    = "approved"
	NearbyPeerRejected     NearbyPeerState    = "rejected"
	NearbyFileReady        NearbyFileState    = "ready"
	NearbyFileReceiving    NearbyFileState    = "receiving"
	NearbyFileFailed       NearbyFileState    = "failed"
)

type NearbyLimits struct {
	MaxFileBytes     int64 `json:"maxFileBytes"`
	MaxSessionBytes  int64 `json:"maxSessionBytes"`
	MaxTransfers     int   `json:"maxTransfers"`
	MaxApprovedPeers int   `json:"maxApprovedPeers"`
}

type NearbySession struct {
	ID               string             `json:"id"`
	AdvertiserNodeID string             `json:"advertiserNodeId"`
	Addresses        []string           `json:"addresses"`
	State            NearbySessionState `json:"state"`
	Capabilities     []string           `json:"capabilities"`
	Limits           NearbyLimits       `json:"limits"`
	CreatedAt        time.Time          `json:"createdAt"`
	ExpiresAt        time.Time          `json:"expiresAt"`
	ConnectedUntil   time.Time          `json:"connectedUntil,omitempty"`
	Code             string             `json:"code"`
	BootstrapSecret  string             `json:"bootstrapSecret,omitempty"`
}

type NearbyPeer struct {
	ID          string          `json:"id"`
	DisplayName string          `json:"displayName"`
	Platform    string          `json:"platform"`
	PublicKey   string          `json:"publicKey,omitempty"`
	State       NearbyPeerState `json:"state"`
	JoinedAt    time.Time       `json:"joinedAt"`
	LastActive  time.Time       `json:"lastActive"`
	Token       string          `json:"-"`
}

type NearbyFile struct {
	ID          string          `json:"id"`
	OwnerPeerID string          `json:"ownerPeerId,omitempty"`
	Name        string          `json:"name"`
	Size        int64           `json:"size"`
	MIMEType    string          `json:"mimeType"`
	SHA256      string          `json:"sha256,omitempty"`
	State       NearbyFileState `json:"state"`
	CreatedAt   time.Time       `json:"createdAt"`
	Path        string          `json:"-"`
	Offered     bool            `json:"-"`
}

type NearbySnapshot struct {
	Session NearbySession `json:"session"`
	Peers   []NearbyPeer  `json:"peers"`
	Files   []NearbyFile  `json:"files"`
}

type NearbyService struct {
	mu           sync.RWMutex
	nodeID       string
	inboxRoot    string
	now          func() time.Time
	session      *NearbySession
	peers        map[string]*NearbyPeer
	files        map[string]*NearbyFile
	listener     net.Listener
	port         int
	allowedHosts map[string]bool
	server       *http.Server
	sessionBytes int64
	transfers    int
}

func NewNearbyService(nodeID, inboxRoot string) *NearbyService {
	return &NearbyService{nodeID: nodeID, inboxRoot: inboxRoot, now: func() time.Time { return time.Now().UTC() }}
}

func (s *NearbyService) Start() (NearbySession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != nil && s.session.State != NearbySessionClosed && s.session.State != NearbySessionExpired {
		return publicNearbySession(*s.session), errors.New("nearby session is already active")
	}
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		return NearbySession{}, fmt.Errorf("listen for nearby sharing: %w", err)
	}
	secret, err := randomNearbyValue(24)
	if err != nil {
		listener.Close()
		return NearbySession{}, err
	}
	id, err := randomNearbyValue(9)
	if err != nil {
		listener.Close()
		return NearbySession{}, err
	}
	now := s.now()
	port := listener.Addr().(*net.TCPAddr).Port
	addresses := nearbyAddresses(id, secret, port)
	if len(addresses) == 0 {
		addresses = []string{fmt.Sprintf("http://127.0.0.1:%d/nearby/%s/#%s", port, id, secret)}
	}
	session := &NearbySession{
		ID: id, AdvertiserNodeID: s.nodeID, Addresses: addresses, State: NearbySessionOpen,
		Capabilities: []string{"nearby.file.send", "nearby.file.receive"},
		Limits:       NearbyLimits{MaxFileBytes: 2 << 30, MaxSessionBytes: 10 << 30, MaxTransfers: 4, MaxApprovedPeers: 1},
		CreatedAt:    now, ExpiresAt: now.Add(10 * time.Minute), Code: strings.ToUpper(id[:6]), BootstrapSecret: secret,
	}
	s.session, s.peers, s.files, s.listener, s.port, s.sessionBytes, s.transfers = session, map[string]*NearbyPeer{}, map[string]*NearbyFile{}, listener, port, 0, 0
	server := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Minute, WriteTimeout: 15 * time.Minute, IdleTimeout: 30 * time.Second}
	s.server = server
	s.allowedHosts = map[string]bool{fmt.Sprintf("127.0.0.1:%d", port): true, fmt.Sprintf("localhost:%d", port): true}
	for _, address := range addresses {
		if parsed, parseErr := url.Parse(address); parseErr == nil {
			s.allowedHosts[parsed.Host] = true
		}
	}
	go func() { _ = server.Serve(listener) }()
	go s.watchExpiry(id)
	return publicNearbySession(*session), nil
}

func (s *NearbyService) Close() error {
	s.mu.Lock()
	if s.session == nil {
		s.mu.Unlock()
		return nil
	}
	s.session.State = NearbySessionClosed
	server := s.server
	for _, file := range s.files {
		if file.State != NearbyFileReady && !file.Offered {
			_ = os.Remove(file.Path)
		}
	}
	s.server, s.listener = nil, nil
	s.mu.Unlock()
	if server != nil {
		return server.Close()
	}
	return nil
}

func (s *NearbyService) Snapshot() NearbySnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked()
	var out NearbySnapshot
	if s.session != nil {
		out.Session = publicNearbySession(*s.session)
	}
	for _, peer := range s.peers {
		copy := *peer
		copy.Token = ""
		out.Peers = append(out.Peers, copy)
	}
	for _, file := range s.files {
		out.Files = append(out.Files, publicNearbyFile(*file))
	}
	return out
}

func (s *NearbyService) ApprovePeer(peerID string, approve bool) (NearbyPeer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked()
	peer, ok := s.peers[peerID]
	if !ok {
		return NearbyPeer{}, errors.New("nearby peer not found")
	}
	if s.session == nil || s.session.State == NearbySessionExpired || s.session.State == NearbySessionClosed {
		return NearbyPeer{}, errors.New("nearby session is not active")
	}
	if approve {
		approved := 0
		for _, candidate := range s.peers {
			if candidate.State == NearbyPeerApproved {
				approved++
			}
		}
		if peer.State != NearbyPeerApproved && approved >= s.session.Limits.MaxApprovedPeers {
			return NearbyPeer{}, errors.New("nearby session already has an approved peer")
		}
		peer.State = NearbyPeerApproved
		s.session.State = NearbySessionConnected
		s.session.ConnectedUntil = s.now().Add(60 * time.Minute)
	} else {
		peer.State = NearbyPeerRejected
	}
	peer.LastActive = s.now()
	copy := *peer
	copy.Token = ""
	return copy, nil
}

func (s *NearbyService) OfferFiles(paths []string) ([]NearbyFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked()
	if s.session == nil || (s.session.State != NearbySessionOpen && s.session.State != NearbySessionConnected) {
		return nil, errors.New("nearby session is not active")
	}
	out := make([]NearbyFile, 0, len(paths))
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", path)
		}
		if info.Size() > s.session.Limits.MaxFileBytes {
			return nil, fmt.Errorf("%s exceeds the nearby file limit", info.Name())
		}
		id, err := randomNearbyValue(9)
		if err != nil {
			return nil, err
		}
		file := &NearbyFile{ID: id, Name: info.Name(), Size: info.Size(), MIMEType: nearbyMIME(info.Name()), State: NearbyFileReady, CreatedAt: s.now(), Path: path, Offered: true}
		s.files[id] = file
		out = append(out, publicNearbyFile(*file))
	}
	return out, nil
}

func (s *NearbyService) Handler() http.Handler { return http.HandlerFunc(s.serveHTTP) }

func (s *NearbyService) serveHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'")
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 2 || parts[0] != "nearby" {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	s.expireLocked()
	session := s.session
	if session == nil || parts[1] != session.ID || session.State == NearbySessionClosed || session.State == NearbySessionExpired {
		s.mu.Unlock()
		http.Error(w, "nearby session unavailable", http.StatusGone)
		return
	}
	if !s.validHostLocked(r.Host) {
		s.mu.Unlock()
		http.Error(w, "invalid host", http.StatusForbidden)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		s.mu.Unlock()
		http.Error(w, "invalid origin", http.StatusForbidden)
		return
	}
	s.mu.Unlock()
	if len(parts) == 2 && r.Method == http.MethodGet {
		http.Redirect(w, r, r.URL.Path+"/", http.StatusTemporaryRedirect)
		return
	}
	if len(parts) == 2 || (len(parts) == 3 && parts[2] == "") {
		s.servePortal(w, r)
		return
	}
	if len(parts) == 3 && parts[2] == "join" {
		s.handleJoin(w, r)
		return
	}
	peer, ok := s.authorizedPeer(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if len(parts) == 3 && parts[2] == "status" {
		s.handleStatus(w, peer)
		return
	}
	if peer.State != NearbyPeerApproved {
		http.Error(w, "approval required", http.StatusForbidden)
		return
	}
	if len(parts) == 3 && parts[2] == "files" {
		s.handleFiles(w, r, peer)
		return
	}
	if len(parts) == 4 && parts[2] == "files" {
		s.handleFile(w, r, peer, parts[3])
		return
	}
	http.NotFound(w, r)
}

func (s *NearbyService) handleJoin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var input struct{ Secret, DisplayName, Platform, PublicKey string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input); err != nil {
		http.Error(w, "invalid join request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if subtle.ConstantTimeCompare([]byte(input.Secret), []byte(s.session.BootstrapSecret)) != 1 {
		http.Error(w, "invalid session secret", http.StatusUnauthorized)
		return
	}
	id, _ := randomNearbyValue(9)
	token, _ := randomNearbyValue(32)
	now := s.now()
	peer := &NearbyPeer{ID: id, DisplayName: strings.TrimSpace(input.DisplayName), Platform: strings.TrimSpace(input.Platform), PublicKey: input.PublicKey, State: NearbyPeerPending, JoinedAt: now, LastActive: now, Token: token}
	if peer.DisplayName == "" {
		peer.DisplayName = "Nearby browser"
	}
	if peer.Platform == "" {
		peer.Platform = "web"
	}
	s.peers[id] = peer
	writeNearbyJSON(w, map[string]any{"peer": peer, "token": token}, http.StatusCreated)
}

func (s *NearbyService) servePortal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, nearbyPortalHTML)
}

const nearbyPortalHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Xallet Nearby</title><style>
:root{font-family:Inter,ui-sans-serif,system-ui,sans-serif;color:#eef2ff;background:#081018;color-scheme:dark}*{box-sizing:border-box}body{margin:0;min-height:100vh;background:radial-gradient(circle at top,#17304a,#081018 55%)}main{width:min(680px,100%);margin:auto;padding:28px 18px 60px}.brand{display:flex;align-items:center;gap:12px;margin-bottom:28px}.mark{display:grid;place-items:center;width:42px;height:42px;border-radius:13px;background:#70e1b2;color:#06110d;font-weight:900;font-size:22px}h1{font-size:24px;margin:0}p{color:#aab8c7;line-height:1.5}.card{background:rgba(16,29,42,.9);border:1px solid #294156;border-radius:18px;padding:20px;margin:14px 0;box-shadow:0 16px 50px #0005}.status{display:inline-flex;padding:6px 10px;border-radius:999px;background:#263d50;color:#bcd1e2;font-size:13px}.status.approved{background:#153f33;color:#8af0c3}.status.rejected{background:#4b2026;color:#ffadb5}button,.button{appearance:none;border:0;border-radius:11px;background:#70e1b2;color:#07120e;font-weight:800;padding:12px 16px;cursor:pointer;text-decoration:none;display:inline-block}button.secondary{background:#263d50;color:#eef2ff}button:disabled{opacity:.45;cursor:not-allowed}input[type=file]{width:100%;padding:12px;border:1px dashed #45627a;border-radius:12px;margin:8px 0 14px}.files{display:grid;gap:10px}.file{display:flex;align-items:center;justify-content:space-between;gap:12px;padding:12px;background:#0c1823;border-radius:12px}.file strong{display:block;word-break:break-all}.file small{color:#8fa2b3}.hidden{display:none}.error{color:#ff9ba5}.progress{height:7px;background:#24384a;border-radius:9px;overflow:hidden;margin-top:10px}.progress span{display:block;height:100%;background:#70e1b2;width:0}</style></head>
<body><main><div class="brand"><div class="mark">X</div><div><h1>Xallet Nearby</h1><p style="margin:2px 0">Private, local file sharing</p></div></div>
<section class="card"><span id="state" class="status">Connecting</span><h2 id="title">Joining nearby session…</h2><p id="message">Keep this page open while Xallet asks the host for approval.</p><p id="error" class="error"></p></section>
<section id="transfer" class="card hidden"><h2>Send a file</h2><input id="picker" type="file"><button id="upload">Send to Xallet</button><div class="progress"><span id="bar"></span></div><p id="uploadState"></p></section>
<section id="available" class="card hidden"><h2>Available files</h2><div id="files" class="files"><p>No files shared yet.</p></div></section>
</main><script>
const base=location.pathname.replace(/\/$/,'');const tokenKey='xallet-nearby-token:'+base;let token=sessionStorage.getItem(tokenKey)||'';let peer=null;
const state=document.querySelector('#state'),title=document.querySelector('#title'),message=document.querySelector('#message'),error=document.querySelector('#error');
function auth(){return {'Authorization':'Bearer '+token}}function fail(e){error.textContent=e.message||String(e);state.textContent='Error';state.className='status rejected'}
async function identity(){let key='';try{const pair=await crypto.subtle.generateKey({name:'ECDSA',namedCurve:'P-256'},true,['sign','verify']);const raw=await crypto.subtle.exportKey('spki',pair.publicKey);key=btoa(String.fromCharCode(...new Uint8Array(raw)))}catch{}return {displayName:navigator.userAgentData?.platform||navigator.platform||'Nearby browser',platform:navigator.userAgentData?.mobile?'mobile-web':'web',publicKey:key}}
async function join(){if(token)return poll();const secret=location.hash.slice(1);if(!secret)throw new Error('This connection link is missing its session secret. Scan the QR code again.');history.replaceState(null,'',location.pathname);const body={secret,...await identity()};const res=await fetch(base+'/join',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)});if(!res.ok)throw new Error(await res.text());const data=await res.json();token=data.token;peer=data.peer;sessionStorage.setItem(tokenKey,token);poll()}
async function poll(){try{const res=await fetch(base+'/status',{headers:auth()});if(!res.ok)throw new Error(await res.text());const data=await res.json();peer=data.peer;state.textContent=peer.state;state.className='status '+peer.state;if(peer.state==='approved'){title.textContent='Connected';message.textContent='You can send and receive files on this local connection.';document.querySelector('#transfer').classList.remove('hidden');document.querySelector('#available').classList.remove('hidden');await listFiles()}else if(peer.state==='rejected'){title.textContent='Connection declined';message.textContent='The host did not approve this session.';return}else{title.textContent='Waiting for approval';message.textContent='Approve this device in Xallet Desktop.'}setTimeout(poll,2000)}catch(e){fail(e)}}
async function listFiles(){const res=await fetch(base+'/files',{headers:auth()});if(!res.ok)return;const data=await res.json(),box=document.querySelector('#files');box.innerHTML='';if(!data.files.length){box.innerHTML='<p>No files shared yet.</p>';return}for(const f of data.files){const row=document.createElement('div');row.className='file';const meta=document.createElement('div');const strong=document.createElement('strong');strong.textContent=f.name;const small=document.createElement('small');small.textContent=(f.size/1048576).toFixed(2)+' MB';meta.append(strong,small);const a=document.createElement('a');a.className='button';a.textContent='Download';a.href=base+'/files/'+encodeURIComponent(f.id);a.onclick=async ev=>{ev.preventDefault();const got=await fetch(a.href,{headers:auth()});if(!got.ok)return fail(new Error(await got.text()));const blob=await got.blob(),url=URL.createObjectURL(blob),download=document.createElement('a');download.href=url;download.download=f.name;download.click();setTimeout(()=>URL.revokeObjectURL(url),1000)};row.append(meta,a);box.append(row)}}
document.querySelector('#upload').onclick=()=>{const file=document.querySelector('#picker').files[0];if(!file)return;const xhr=new XMLHttpRequest();xhr.open('POST',base+'/files');xhr.setRequestHeader('Authorization','Bearer '+token);xhr.setRequestHeader('X-Xallet-File-Name',encodeURIComponent(file.name));xhr.setRequestHeader('X-Xallet-File-Size',String(file.size));xhr.upload.onprogress=e=>{if(e.lengthComputable)document.querySelector('#bar').style.width=(e.loaded/e.total*100)+'%'};xhr.onload=()=>{document.querySelector('#uploadState').textContent=xhr.status<300?'File sent successfully.':xhr.responseText;listFiles()};xhr.onerror=()=>fail(new Error('Upload interrupted'));xhr.send(file)};
join().catch(fail);
</script></body></html>`

func (s *NearbyService) authorizedPeer(r *http.Request) (*NearbyPeer, bool) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, peer := range s.peers {
		if subtle.ConstantTimeCompare([]byte(token), []byte(peer.Token)) == 1 {
			peer.LastActive = s.now()
			copy := *peer
			return &copy, true
		}
	}
	return nil, false
}

func (s *NearbyService) handleStatus(w http.ResponseWriter, peer *NearbyPeer) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	writeNearbyJSON(w, map[string]any{"session": publicNearbySession(*s.session), "peer": peer}, http.StatusOK)
}

func (s *NearbyService) handleFiles(w http.ResponseWriter, r *http.Request, peer *NearbyPeer) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		files := make([]NearbyFile, 0, len(s.files))
		for _, f := range s.files {
			if f.State == NearbyFileReady {
				files = append(files, publicNearbyFile(*f))
			}
		}
		s.mu.RUnlock()
		writeNearbyJSON(w, map[string]any{"files": files}, http.StatusOK)
	case http.MethodPost:
		s.receiveFile(w, r, peer)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *NearbyService) receiveFile(w http.ResponseWriter, r *http.Request, peer *NearbyPeer) {
	name := sanitizeNearbyName(r.Header.Get("X-Xallet-File-Name"))
	if name == "" {
		http.Error(w, "file name is required", http.StatusBadRequest)
		return
	}
	size, err := strconv.ParseInt(r.Header.Get("X-Xallet-File-Size"), 10, 64)
	if err != nil || size < 0 {
		http.Error(w, "valid file size is required", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	if size > s.session.Limits.MaxFileBytes || s.sessionBytes+size > s.session.Limits.MaxSessionBytes {
		s.mu.Unlock()
		http.Error(w, "transfer quota exceeded", http.StatusRequestEntityTooLarge)
		return
	}
	if s.transfers >= s.session.Limits.MaxTransfers {
		s.mu.Unlock()
		http.Error(w, "too many active transfers", http.StatusTooManyRequests)
		return
	}
	s.transfers++
	sessionID := s.session.ID
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.transfers--; s.mu.Unlock() }()
	dir := filepath.Join(s.inboxRoot, "Nearby Inbox", s.now().Format("2006-01-02"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		http.Error(w, "cannot create nearby inbox", 500)
		return
	}
	tmp, err := os.CreateTemp(dir, ".nearby-*.part")
	if err != nil {
		http.Error(w, "cannot create transfer", 500)
		return
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(r.Body, size+1))
	closeErr := tmp.Close()
	if copyErr != nil || closeErr != nil || written != size {
		http.Error(w, "incomplete transfer", http.StatusBadRequest)
		return
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	expected := strings.ToLower(r.Header.Get("X-Xallet-File-SHA256"))
	if expected != "" && subtle.ConstantTimeCompare([]byte(expected), []byte(digest)) != 1 {
		http.Error(w, "checksum mismatch", http.StatusBadRequest)
		return
	}
	finalPath := collisionSafePath(dir, name)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		http.Error(w, "cannot finish transfer", 500)
		return
	}
	id, _ := randomNearbyValue(9)
	file := &NearbyFile{ID: id, OwnerPeerID: peer.ID, Name: filepath.Base(finalPath), Size: size, MIMEType: nearbyMIME(name), SHA256: digest, State: NearbyFileReady, CreatedAt: s.now(), Path: finalPath}
	s.mu.Lock()
	if s.session == nil || s.session.ID != sessionID {
		s.mu.Unlock()
		_ = os.Remove(finalPath)
		http.Error(w, "session ended", http.StatusGone)
		return
	}
	s.files[id] = file
	s.sessionBytes += size
	s.mu.Unlock()
	writeNearbyJSON(w, publicNearbyFile(*file), http.StatusCreated)
}

func (s *NearbyService) handleFile(w http.ResponseWriter, r *http.Request, peer *NearbyPeer, id string) {
	s.mu.RLock()
	file, ok := s.files[id]
	if ok {
		copy := *file
		file = &copy
	}
	s.mu.RUnlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodDelete {
		if file.OwnerPeerID == peer.ID {
			s.mu.Lock()
			delete(s.files, id)
			s.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	handle, err := os.Open(file.Path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer handle.Close()
	info, err := handle.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", file.Name))
	w.Header().Set("Content-Type", file.MIMEType)
	http.ServeContent(w, r, file.Name, info.ModTime(), handle)
}

func (s *NearbyService) expireLocked() {
	if s.session == nil {
		return
	}
	deadline := s.session.ExpiresAt
	if !s.session.ConnectedUntil.IsZero() {
		deadline = s.session.ConnectedUntil
	}
	if s.now().After(deadline) && s.session.State != NearbySessionClosed {
		s.session.State = NearbySessionExpired
	}
}

func (s *NearbyService) watchExpiry(sessionID string) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for range ticker.C {
		s.mu.Lock()
		if s.session == nil || s.session.ID != sessionID || s.session.State == NearbySessionClosed {
			s.mu.Unlock()
			return
		}
		s.expireLocked()
		if s.session.State != NearbySessionExpired {
			s.mu.Unlock()
			continue
		}
		server := s.server
		s.server, s.listener = nil, nil
		for _, file := range s.files {
			if file.State != NearbyFileReady && !file.Offered {
				_ = os.Remove(file.Path)
			}
		}
		s.mu.Unlock()
		if server != nil {
			_ = server.Close()
		}
		return
	}
}
func (s *NearbyService) validHostLocked(host string) bool {
	return s.allowedHosts[host]
}
func publicNearbySession(v NearbySession) NearbySession {
	v.BootstrapSecret = ""
	v.Addresses = append([]string(nil), v.Addresses...)
	v.Capabilities = append([]string(nil), v.Capabilities...)
	return v
}
func publicNearbyFile(v NearbyFile) NearbyFile { v.Path = ""; v.Offered = false; return v }
func writeNearbyJSON(w http.ResponseWriter, value any, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func randomNearbyValue(bytes int) (string, error) {
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func nearbyMIME(name string) string {
	if value := mime.TypeByExtension(filepath.Ext(name)); value != "" {
		return value
	}
	return "application/octet-stream"
}
func sanitizeNearbyName(name string) string {
	if decoded, err := url.QueryUnescape(name); err == nil {
		name = decoded
	}
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = filepath.Base(name)
	if name == "." || name == ".." || name == "" {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, name)
}
func collisionSafePath(dir, name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	ext := filepath.Ext(name)
	path := filepath.Join(dir, name)
	for i := 1; ; i++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return path
		}
		path = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
	}
}
func nearbyAddresses(id, secret string, port int) []string {
	seen := map[string]bool{}
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		ip, _, err := net.ParseCIDR(addr.String())
		if err != nil || ip == nil || ip.IsLoopback() || ip.To4() == nil || !ip.IsPrivate() {
			continue
		}
		value := fmt.Sprintf("http://%s:%d/nearby/%s/#%s", ip.String(), port, id, secret)
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
