package co.xallet.nearby

import android.content.Context
import android.net.Uri
import android.webkit.MimeTypeMap
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import org.json.JSONObject
import java.io.BufferedInputStream
import java.io.BufferedOutputStream
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.io.InputStream
import java.io.OutputStream
import java.net.Inet4Address
import java.net.NetworkInterface
import java.net.ServerSocket
import java.net.Socket
import java.net.URLDecoder
import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.time.Instant
import java.time.LocalDate
import java.util.Base64
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.concurrent.thread
import kotlin.math.max
import kotlin.math.min

class XalletNearbyServerModule : Module() {
  private var server: NearbyServer? = null

  override fun definition() = ModuleDefinition {
    Name("XalletNearbyServer")

    Function("isSupported") { true }

    AsyncFunction("startSession") { advertiserNodeId: String ->
      val context = appContext.reactContext ?: throw IllegalStateException("Android context is unavailable")
      synchronized(this@XalletNearbyServerModule) {
        if (server?.isActive() == true) throw IllegalStateException("A nearby session is already active")
        NearbyServer(context.applicationContext, advertiserNodeId).also { next ->
          next.start()
          server = next
        }.publicSession()
      }
    }

    AsyncFunction("stopSession") {
      synchronized(this@XalletNearbyServerModule) {
        server?.stop()
        server = null
      }
    }

    AsyncFunction("getSnapshot") {
      server?.snapshot() ?: mapOf("peers" to emptyList<Any>(), "files" to emptyList<Any>())
    }

    AsyncFunction("approvePeer") { peerId: String, approve: Boolean ->
      (server ?: throw IllegalStateException("No nearby session is active")).approve(peerId, approve)
    }

    AsyncFunction("offerFile") { uri: String, name: String, size: Double, mimeType: String ->
      (server ?: throw IllegalStateException("No nearby session is active")).offer(uri, name, size.toLong(), mimeType)
    }

    OnDestroy { server?.stop(); server = null }
  }
}

private data class Session(
  val id: String,
  val advertiserNodeId: String,
  val secret: String,
  val code: String,
  val createdAt: Instant,
  var expiresAt: Instant,
  var connectedUntil: Instant? = null,
  var state: String = "open",
  var addresses: List<String> = emptyList(),
)

private data class Peer(
  val id: String,
  val displayName: String,
  val platform: String,
  val publicKey: String,
  val token: String,
  val joinedAt: Instant,
  @Volatile var state: String = "pending",
  @Volatile var lastActive: Instant = joinedAt,
)

private data class SharedFile(
  val id: String,
  val ownerPeerId: String?,
  val name: String,
  val size: Long,
  val mimeType: String,
  val sha256: String?,
  val createdAt: Instant,
  val uri: Uri?,
  val path: File?,
)

private class NearbyServer(private val context: Context, advertiserNodeId: String) {
  companion object {
    const val MAX_FILE = 2L * 1024 * 1024 * 1024
    const val MAX_SESSION = 10L * 1024 * 1024 * 1024
    const val MAX_TRANSFERS = 4
  }

  private val active = AtomicBoolean(false)
  private val peers = ConcurrentHashMap<String, Peer>()
  private val files = ConcurrentHashMap<String, SharedFile>()
  private val workers = Executors.newFixedThreadPool(8)
  private val lock = Any()
  private var bytesReceived = 0L
  private var transfers = 0
  private var socket: ServerSocket? = null
  private val session = Session(randomValue(), advertiserNodeId, randomSecret(), randomValue().take(6).uppercase(), Instant.now(), Instant.now().plusSeconds(600))

  fun start() {
    val listener = ServerSocket(0)
    socket = listener
    val port = listener.localPort
    session.addresses = localAddresses().map { "http://$it:$port/nearby/${session.id}/#${session.secret}" }
    if (session.addresses.isEmpty()) session.addresses = listOf("http://127.0.0.1:$port/nearby/${session.id}/#${session.secret}")
    active.set(true)
    thread(name = "xallet-nearby-accept", isDaemon = true) {
      while (active.get()) {
        try { workers.execute { handle(listener.accept()) } } catch (_: Exception) { if (active.get()) stop() }
      }
    }
    thread(name = "xallet-nearby-expiry", isDaemon = true) {
      while (active.get()) {
        Thread.sleep(1000)
        val deadline = session.connectedUntil ?: session.expiresAt
        if (Instant.now().isAfter(deadline)) { session.state = "expired"; stop(false) }
      }
    }
  }

  fun isActive() = active.get()

  fun stop(markClosed: Boolean = true) {
    if (markClosed && session.state != "expired") session.state = "closed"
    active.set(false)
    try { socket?.close() } catch (_: Exception) {}
    workers.shutdownNow()
  }

  fun publicSession(): Map<String, Any?> = mapOf(
    "id" to session.id, "advertiserNodeId" to session.advertiserNodeId, "addresses" to session.addresses,
    "state" to session.state, "capabilities" to listOf("nearby.file.send", "nearby.file.receive"),
    "limits" to mapOf("maxFileBytes" to MAX_FILE.toDouble(), "maxSessionBytes" to MAX_SESSION.toDouble(), "maxTransfers" to MAX_TRANSFERS, "maxApprovedPeers" to 1),
    "createdAt" to session.createdAt.toString(), "expiresAt" to session.expiresAt.toString(),
    "connectedUntil" to session.connectedUntil?.toString(), "code" to session.code,
  )

  fun snapshot(): Map<String, Any?> = mapOf("session" to publicSession(), "peers" to peers.values.sortedBy { it.joinedAt }.map(::publicPeer), "files" to files.values.sortedBy { it.createdAt }.map(::publicFile))

  fun approve(peerId: String, approve: Boolean) {
    val peer = peers[peerId] ?: throw IllegalArgumentException("Nearby peer not found")
    synchronized(lock) {
      if (approve && peer.state != "approved" && peers.values.any { it.state == "approved" }) throw IllegalStateException("This session already has an approved peer")
      peer.state = if (approve) "approved" else "rejected"
      peer.lastActive = Instant.now()
      if (approve) { session.state = "connected"; session.connectedUntil = Instant.now().plusSeconds(3600) }
    }
  }

  fun offer(uriValue: String, rawName: String, size: Long, mimeType: String) {
    if (!active.get()) throw IllegalStateException("No nearby session is active")
    if (size < 0 || size > MAX_FILE) throw IllegalArgumentException("File exceeds the nearby limit")
    val uri = Uri.parse(uriValue)
    openUri(uri).use { }
    val file = SharedFile(randomValue(), null, safeName(rawName), size, mimeType.ifBlank { mimeFor(rawName) }, null, Instant.now(), uri, null)
    files[file.id] = file
  }

  private fun handle(client: Socket) {
    client.use { connection ->
      connection.soTimeout = 900_000
      val input = BufferedInputStream(connection.getInputStream())
      val output = BufferedOutputStream(connection.getOutputStream())
      try {
        val request = readRequest(input) ?: return
        route(request, input, output)
      } catch (_: Exception) {
        try { text(output, 500, "Internal nearby error") } catch (_: Exception) {}
      } finally { try { output.flush() } catch (_: Exception) {} }
    }
  }

  private fun route(request: Request, input: InputStream, output: OutputStream) {
    val prefix = "/nearby/${session.id}"
    if (!request.path.startsWith(prefix)) return text(output, 404, "Not found")
    if (!active.get() || session.state == "closed" || session.state == "expired") return text(output, 410, "Nearby session unavailable")
    val origin = request.headers["origin"]
    if (origin != null && origin != "http://${request.headers["host"]}") return text(output, 403, "Invalid origin")
    val remainder = request.path.removePrefix(prefix).ifEmpty { "/" }
    if (request.method == "GET" && remainder == "/") return html(output, PORTAL.replace("__BASE__", prefix))
    if (request.method == "POST" && remainder == "/join") return join(request, input, output)
    val peer = authenticate(request) ?: return text(output, 401, "Unauthorized")
    if (request.method == "GET" && remainder == "/status") return json(output, 200, JSONObject(mapOf("session" to JSONObject(publicSession()), "peer" to JSONObject(publicPeer(peer)))).toString())
    if (peer.state != "approved") return text(output, 403, "Approval required")
    if (request.method == "GET" && remainder == "/files") return json(output, 200, JSONObject(mapOf("files" to files.values.map { JSONObject(publicFile(it)) })).toString())
    if (request.method == "POST" && remainder == "/files") return receive(request, input, output, peer)
    if (request.method == "GET" && remainder.startsWith("/files/")) return sendFile(request, output, remainder.removePrefix("/files/"))
    text(output, 404, "Not found")
  }

  private fun join(request: Request, input: InputStream, output: OutputStream) {
    val length = request.contentLength().coerceAtMost(65_536)
    if (length < 0) return text(output, 411, "Content-Length required")
    val body = JSONObject(String(readExactly(input, length.toInt()), StandardCharsets.UTF_8))
    val supplied = body.optString("secret").toByteArray()
    if (!MessageDigest.isEqual(supplied, session.secret.toByteArray())) return text(output, 401, "Invalid session secret")
    val peer = Peer(randomValue(), body.optString("displayName", "Nearby device").take(100), body.optString("platform", "web").take(40), body.optString("publicKey", "").take(4096), randomSecret(), Instant.now())
    peers[peer.id] = peer
    json(output, 201, JSONObject(mapOf("peer" to JSONObject(publicPeer(peer)), "token" to peer.token)).toString())
  }

  private fun receive(request: Request, input: InputStream, output: OutputStream, peer: Peer) {
    val length = request.contentLength()
    val declared = request.headers["x-xallet-file-size"]?.toLongOrNull()
    if (length < 0 || declared == null || declared != length) return text(output, 400, "Valid file size is required")
    synchronized(lock) {
      if (declared > MAX_FILE || bytesReceived + declared > MAX_SESSION) return text(output, 413, "Transfer quota exceeded")
      if (transfers >= MAX_TRANSFERS) return text(output, 429, "Too many active transfers")
      transfers += 1
    }
    try {
      val name = safeName(URLDecoder.decode(request.headers["x-xallet-file-name"] ?: "", "UTF-8"))
      if (name.isBlank()) return text(output, 400, "File name is required")
      val directory = File(context.filesDir, "Nearby Inbox/${LocalDate.now()}").apply { mkdirs() }
      val target = availableFile(directory, name)
      val temporary = File(directory, ".${UUID.randomUUID()}.part")
      val digest = MessageDigest.getInstance("SHA-256")
      FileOutputStream(temporary).use { fileOutput ->
        val buffer = ByteArray(64 * 1024); var remaining = declared
        while (remaining > 0) { val count = input.read(buffer, 0, min(buffer.size.toLong(), remaining).toInt()); if (count < 0) throw IllegalStateException("Incomplete upload"); fileOutput.write(buffer, 0, count); digest.update(buffer, 0, count); remaining -= count }
      }
      if (!temporary.renameTo(target)) { temporary.delete(); return text(output, 500, "Cannot finish transfer") }
      val file = SharedFile(randomValue(), peer.id, target.name, declared, request.headers["content-type"] ?: mimeFor(name), digest.digest().joinToString("") { "%02x".format(it) }, Instant.now(), null, target)
      files[file.id] = file
      synchronized(lock) { bytesReceived += declared }
      json(output, 201, JSONObject(publicFile(file)).toString())
    } finally { synchronized(lock) { transfers = max(0, transfers - 1) } }
  }

  private fun sendFile(request: Request, output: OutputStream, fileId: String) {
    val file = files[fileId] ?: return text(output, 404, "File not found")
    val range = parseRange(request.headers["range"], file.size)
    val start = range?.first ?: 0L; val end = range?.second ?: (file.size - 1); val length = max(0, end - start + 1)
    val headers = linkedMapOf("Content-Type" to file.mimeType, "Content-Disposition" to "attachment; filename=\"${file.name.replace("\"", "")}\"", "Accept-Ranges" to "bytes", "Content-Length" to length.toString())
    if (range != null) headers["Content-Range"] = "bytes $start-$end/${file.size}"
    writeHeaders(output, if (range == null) 200 else 206, headers)
    open(file).use { stream -> skipFully(stream, start); copyLimit(stream, output, length) }
  }

  private fun open(file: SharedFile): InputStream = file.path?.let(::FileInputStream) ?: openUri(file.uri!!)
  private fun openUri(uri: Uri): InputStream = if (uri.scheme == "file") FileInputStream(File(uri.path ?: throw IllegalArgumentException("Invalid file URI"))) else context.contentResolver.openInputStream(uri) ?: throw IllegalArgumentException("Cannot read selected file")
  private fun authenticate(request: Request): Peer? { val token = request.headers["authorization"]?.removePrefix("Bearer ") ?: return null; return peers.values.firstOrNull { MessageDigest.isEqual(token.toByteArray(), it.token.toByteArray()) }?.also { it.lastActive = Instant.now() } }
  private fun publicPeer(peer: Peer) = mapOf("id" to peer.id, "displayName" to peer.displayName, "platform" to peer.platform, "publicKey" to peer.publicKey, "state" to peer.state, "joinedAt" to peer.joinedAt.toString(), "lastActive" to peer.lastActive.toString())
  private fun publicFile(file: SharedFile) = mapOf("id" to file.id, "ownerPeerId" to file.ownerPeerId, "name" to file.name, "size" to file.size.toDouble(), "mimeType" to file.mimeType, "sha256" to file.sha256, "state" to "ready", "createdAt" to file.createdAt.toString())
}

private data class Request(val method: String, val path: String, val headers: Map<String, String>) { fun contentLength() = headers["content-length"]?.toLongOrNull() ?: -1L }

private fun readRequest(input: InputStream): Request? {
  val first = readLine(input) ?: return null; val parts = first.split(" "); if (parts.size < 2) return null
  val headers = mutableMapOf<String, String>(); while (true) { val line = readLine(input) ?: break; if (line.isEmpty()) break; val split = line.indexOf(':'); if (split > 0) headers[line.substring(0, split).lowercase()] = line.substring(split + 1).trim() }
  return Request(parts[0].uppercase(), parts[1].substringBefore('?'), headers)
}
private fun readLine(input: InputStream): String? { val bytes = ArrayList<Byte>(); while (bytes.size < 16_384) { val value = input.read(); if (value < 0) return if (bytes.isEmpty()) null else String(bytes.toByteArray()); if (value == 10) break; if (value != 13) bytes.add(value.toByte()) }; return String(bytes.toByteArray(), StandardCharsets.UTF_8) }
private fun readExactly(input: InputStream, length: Int): ByteArray { val bytes = ByteArray(length); var offset = 0; while (offset < length) { val count = input.read(bytes, offset, length - offset); if (count < 0) throw IllegalStateException("Incomplete request"); offset += count }; return bytes }
private fun writeHeaders(output: OutputStream, status: Int, headers: Map<String, String>) { val reason = mapOf(200 to "OK", 201 to "Created", 206 to "Partial Content", 400 to "Bad Request", 401 to "Unauthorized", 403 to "Forbidden", 404 to "Not Found", 410 to "Gone", 411 to "Length Required", 413 to "Payload Too Large", 429 to "Too Many Requests", 500 to "Internal Server Error")[status] ?: "OK"; output.write("HTTP/1.1 $status $reason\r\nConnection: close\r\nX-Content-Type-Options: nosniff\r\nReferrer-Policy: no-referrer\r\n".toByteArray()); headers.forEach { (key, value) -> output.write("$key: $value\r\n".toByteArray()) }; output.write("\r\n".toByteArray()) }
private fun body(output: OutputStream, status: Int, value: ByteArray, type: String) { writeHeaders(output, status, mapOf("Content-Type" to type, "Content-Length" to value.size.toString(), "Content-Security-Policy" to "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")); output.write(value) }
private fun text(output: OutputStream, status: Int, value: String) = body(output, status, value.toByteArray(), "text/plain; charset=utf-8")
private fun json(output: OutputStream, status: Int, value: String) = body(output, status, value.toByteArray(), "application/json")
private fun html(output: OutputStream, value: String) = body(output, 200, value.toByteArray(), "text/html; charset=utf-8")
private fun randomValue() = UUID.randomUUID().toString().replace("-", "").take(12)
private fun randomSecret(): String { val bytes = ByteArray(32); java.security.SecureRandom().nextBytes(bytes); return Base64.getUrlEncoder().withoutPadding().encodeToString(bytes) }
private fun localAddresses(): List<String> = NetworkInterface.getNetworkInterfaces().toList().flatMap { it.inetAddresses.toList() }.filterIsInstance<Inet4Address>().filter { !it.isLoopbackAddress && it.isSiteLocalAddress }.map { it.hostAddress ?: "" }.filter { it.isNotBlank() }.distinct()
private fun safeName(value: String) = value.substringAfterLast('/').substringAfterLast('\\').filter { it.code >= 32 && it.code != 127 }.take(240).trim()
private fun mimeFor(name: String) = MimeTypeMap.getSingleton().getMimeTypeFromExtension(name.substringAfterLast('.', "")) ?: "application/octet-stream"
private fun availableFile(directory: File, name: String): File { val dot = name.lastIndexOf('.'); val stem = if (dot > 0) name.substring(0, dot) else name; val extension = if (dot > 0) name.substring(dot) else ""; var index = 0; while (true) { val candidate = File(directory, if (index == 0) name else "$stem ($index)$extension"); if (!candidate.exists()) return candidate; index++ } }
private fun parseRange(raw: String?, size: Long): Pair<Long, Long>? { if (raw == null || !raw.startsWith("bytes=") || size <= 0) return null; val parts = raw.removePrefix("bytes=").substringBefore(',').split('-'); val start = parts.getOrNull(0)?.toLongOrNull() ?: return null; val end = min(parts.getOrNull(1)?.toLongOrNull() ?: size - 1, size - 1); return if (start in 0..end) start to end else null }
private fun skipFully(input: InputStream, count: Long) { var left = count; while (left > 0) { val skipped = input.skip(left); if (skipped <= 0) { if (input.read() < 0) break; left-- } else left -= skipped } }
private fun copyLimit(input: InputStream, output: OutputStream, length: Long) { val buffer = ByteArray(64 * 1024); var left = length; while (left > 0) { val count = input.read(buffer, 0, min(buffer.size.toLong(), left).toInt()); if (count < 0) break; output.write(buffer, 0, count); left -= count } }

private const val PORTAL = """<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Xallet Nearby</title><style>body{font-family:system-ui;background:#081018;color:#eef2ff;margin:auto;max-width:680px;padding:28px}section{background:#101d2a;border:1px solid #294156;border-radius:18px;padding:20px;margin:14px 0}button,a{background:#70e1b2;color:#07120e;border:0;border-radius:10px;padding:11px 14px;font-weight:800;text-decoration:none}input{margin:12px 0}.file{display:flex;justify-content:space-between;align-items:center;padding:12px 0;border-top:1px solid #294156}.muted{color:#aab8c7}.error{color:#ff9ba5}</style></head><body><h1>Xallet Nearby</h1><section><h2 id="title">Connecting…</h2><p id="message" class="muted">Waiting for the phone.</p><p id="error" class="error"></p></section><section id="actions" hidden><h2>Send a file</h2><input id="pick" type="file"><button id="send">Send to phone</button><p id="progress"></p></section><section id="available" hidden><h2>Available files</h2><div id="files"></div></section><script>const base='__BASE__',key='xallet-mobile:'+base;let token=sessionStorage.getItem(key)||'';const error=document.querySelector('#error');async function join(){if(!token){const secret=location.hash.slice(1);if(!secret)throw Error('Missing QR session secret');history.replaceState(null,'',location.pathname);const r=await fetch(base+'/join',{method:'POST',headers:{'content-type':'application/json'},body:JSON.stringify({secret,displayName:navigator.platform||'Desktop browser',platform:'web'})});if(!r.ok)throw Error(await r.text());const j=await r.json();token=j.token;sessionStorage.setItem(key,token)}poll()}function auth(){return{authorization:'Bearer '+token}}async function poll(){try{const r=await fetch(base+'/status',{headers:auth()});if(!r.ok)throw Error(await r.text());const j=await r.json();document.querySelector('#title').textContent=j.peer.state==='approved'?'Connected':j.peer.state==='rejected'?'Rejected':'Waiting for approval';document.querySelector('#message').textContent=j.peer.state==='pending'?'Approve this browser on the phone.':'Direct local connection to Xallet Mobile.';if(j.peer.state==='approved'){actions.hidden=false;available.hidden=false;list()}if(j.peer.state!=='rejected')setTimeout(poll,2000)}catch(e){error.textContent=e.message}}async function list(){const r=await fetch(base+'/files',{headers:auth()});if(!r.ok)return;const j=await r.json();files.innerHTML='';for(const f of j.files){const row=document.createElement('div');row.className='file';const n=document.createElement('span');n.textContent=f.name;const a=document.createElement('a');a.textContent='Download';a.onclick=async()=>{const r=await fetch(base+'/files/'+f.id,{headers:auth()}),b=await r.blob(),u=URL.createObjectURL(b),d=document.createElement('a');d.href=u;d.download=f.name;d.click();URL.revokeObjectURL(u)};row.append(n,a);files.append(row)}}send.onclick=async()=>{const f=pick.files[0];if(!f)return;progress.textContent='Sending…';const r=await fetch(base+'/files',{method:'POST',headers:{...auth(),'content-type':f.type||'application/octet-stream','x-xallet-file-name':encodeURIComponent(f.name),'x-xallet-file-size':String(f.size)},body:f});progress.textContent=r.ok?'Sent successfully':await r.text();list()};join().catch(e=>error.textContent=e.message)</script></body></html>"""
