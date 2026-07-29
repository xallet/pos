import CryptoKit
import Darwin
import ExpoModulesCore
import Foundation
import Network
import Security

public final class XalletNearbyServerModule: Module {
  private var server: IOSNearbyServer?

  public func definition() -> ModuleDefinition {
    Name("XalletNearbyServer")

    Function("isSupported") {
      true
    }

    AsyncFunction("startSession") { (advertiserNodeID: String) throws -> [String: Any?] in
      if self.server?.isActive == true {
        throw NearbyError.message("A nearby session is already active")
      }
      let server = IOSNearbyServer(advertiserNodeID: advertiserNodeID)
      try server.start()
      self.server = server
      return server.publicSession()
    }

    AsyncFunction("stopSession") {
      self.server?.stop()
      self.server = nil
    }

    AsyncFunction("getSnapshot") { () -> [String: Any?] in
      self.server?.snapshot() ?? ["peers": [], "files": []]
    }

    AsyncFunction("approvePeer") { (peerID: String, approve: Bool) throws in
      guard let server = self.server else {
        throw NearbyError.message("No nearby session is active")
      }
      try server.approve(peerID: peerID, approve: approve)
    }

    AsyncFunction("offerFile") {
      (uri: String, name: String, size: Double, mimeType: String) throws in
      guard let server = self.server else {
        throw NearbyError.message("No nearby session is active")
      }
      try server.offer(uri: uri, name: name, size: Int64(size), mimeType: mimeType)
    }

    OnDestroy {
      self.server?.stop()
      self.server = nil
    }
  }
}

private enum NearbyError: Error {
  case message(String)
}

private struct NearbySession {
  let id: String
  let advertiserNodeID: String
  let secret: String
  let code: String
  let createdAt: Date
  var expiresAt: Date
  var connectedUntil: Date?
  var state = "open"
  var addresses: [String] = []
}

private struct NearbyPeer {
  let id: String
  let displayName: String
  let platform: String
  let publicKey: String
  let token: String
  let joinedAt: Date
  var state = "pending"
  var lastActive: Date
}

private struct NearbySharedFile {
  let id: String
  let ownerPeerID: String?
  let name: String
  let size: Int64
  let mimeType: String
  let sha256: String?
  let createdAt: Date
  let url: URL
}

private final class IOSNearbyServer {
  static let maxFileBytes: Int64 = 2 * 1024 * 1024 * 1024
  static let maxSessionBytes: Int64 = 10 * 1024 * 1024 * 1024
  static let maxTransfers = 4

  private let queue = DispatchQueue(label: "co.xallet.nearby.server")
  private let lock = NSLock()
  private var listener: NWListener?
  private var session: NearbySession
  private var peers: [String: NearbyPeer] = [:]
  private var files: [String: NearbySharedFile] = [:]
  private var bytesReceived: Int64 = 0
  private var transfers = 0
  private var expiryTimer: DispatchSourceTimer?

  var isActive: Bool {
    lock.withLock {
      listener != nil && session.state != "closed" && session.state != "expired"
    }
  }

  init(advertiserNodeID: String) {
    let id = randomValue(bytes: 9)
    self.session = NearbySession(
      id: id,
      advertiserNodeID: advertiserNodeID,
      secret: randomValue(bytes: 24),
      code: String(id.prefix(6)).uppercased(),
      createdAt: Date(),
      expiresAt: Date().addingTimeInterval(600)
    )
  }

  func start() throws {
    let listener = try NWListener(using: .tcp, on: .any)
    let ready = DispatchSemaphore(value: 0)
    var startError: String?
    listener.newConnectionHandler = { [weak self] connection in
      guard let self else { return }
      NearbyConnectionHandler(server: self, connection: connection).start()
    }
    listener.stateUpdateHandler = { [weak self] state in
      guard let self else { return }
      if case .ready = state, let port = listener.port?.rawValue {
        self.lock.withLock {
          let addresses = localIPv4Addresses().map {
            "http://\($0):\(port)/nearby/\(self.session.id)/#\(self.session.secret)"
          }
          self.session.addresses = addresses.isEmpty
            ? ["http://127.0.0.1:\(port)/nearby/\(self.session.id)/#\(self.session.secret)"]
            : addresses
        }
        ready.signal()
      } else if case .failed(let error) = state {
        startError = error.localizedDescription
        ready.signal()
      }
    }
    listener.start(queue: queue)
    self.listener = listener

    let timer = DispatchSource.makeTimerSource(queue: queue)
    timer.schedule(deadline: .now() + 1, repeating: 1)
    timer.setEventHandler { [weak self] in self?.expireIfNeeded() }
    timer.resume()
    expiryTimer = timer
    if ready.wait(timeout: .now() + 3) == .timedOut {
      stop()
      throw NearbyError.message("Timed out starting the nearby listener")
    }
    if let startError {
      stop()
      throw NearbyError.message("Cannot start nearby listener: \(startError)")
    }
  }

  func stop(markClosed: Bool = true) {
    lock.withLock {
      if markClosed && session.state != "expired" {
        session.state = "closed"
      }
      listener?.cancel()
      listener = nil
      expiryTimer?.cancel()
      expiryTimer = nil
    }
  }

  func publicSession() -> [String: Any?] {
    lock.withLock { publicSessionUnlocked() }
  }

  func snapshot() -> [String: Any?] {
    lock.withLock {
      [
        "session": publicSessionUnlocked(),
        "peers": peers.values.sorted { $0.joinedAt < $1.joinedAt }.map(publicPeer),
        "files": files.values.sorted { $0.createdAt < $1.createdAt }.map(publicFile),
      ]
    }
  }

  func approve(peerID: String, approve: Bool) throws {
    try lock.withLock {
      guard var peer = peers[peerID] else {
        throw NearbyError.message("Nearby peer not found")
      }
      if approve && peer.state != "approved" && peers.values.contains(where: { $0.state == "approved" }) {
        throw NearbyError.message("This session already has an approved peer")
      }
      peer.state = approve ? "approved" : "rejected"
      peer.lastActive = Date()
      peers[peerID] = peer
      if approve {
        session.state = "connected"
        session.connectedUntil = Date().addingTimeInterval(3600)
      }
    }
  }

  func offer(uri: String, name rawName: String, size: Int64, mimeType: String) throws {
    guard size >= 0 && size <= Self.maxFileBytes else {
      throw NearbyError.message("File exceeds the nearby limit")
    }
    guard let source = URL(string: uri), source.isFileURL else {
      throw NearbyError.message("The selected file URL is invalid")
    }
    let name = safeName(rawName)
    guard !name.isEmpty else {
      throw NearbyError.message("The selected file has no valid name")
    }
    let directory = try clientDirectory(named: "Nearby Offered")
    let target = availableURL(in: directory, name: name)
    let scoped = source.startAccessingSecurityScopedResource()
    defer { if scoped { source.stopAccessingSecurityScopedResource() } }
    try FileManager.default.copyItem(at: source, to: target)
    let actualSize = try target.resourceValues(forKeys: [.fileSizeKey]).fileSize.map(Int64.init) ?? size
    let file = NearbySharedFile(
      id: randomValue(bytes: 9),
      ownerPeerID: nil,
      name: target.lastPathComponent,
      size: actualSize,
      mimeType: mimeType.isEmpty ? mimeFor(name) : mimeType,
      sha256: nil,
      createdAt: Date(),
      url: target
    )
    lock.withLock { files[file.id] = file }
  }

  fileprivate func route(
    request: NearbyHTTPRequest,
    body: Data,
    connection: NWConnection
  ) {
    let prefix = lock.withLock { "/nearby/\(session.id)" }
    guard request.path.hasPrefix(prefix) else {
      sendText(connection, status: 404, value: "Not found")
      return
    }
    guard isActive else {
      sendText(connection, status: 410, value: "Nearby session unavailable")
      return
    }
    let remainder = String(request.path.dropFirst(prefix.count))
    if request.method == "GET" && (remainder.isEmpty || remainder == "/") {
      sendHTML(connection, value: nearbyPortal(prefix: prefix))
      return
    }
    if request.method == "POST" && remainder == "/join" {
      join(body: body, connection: connection)
      return
    }
    guard let peerID = authenticate(request) else {
      sendText(connection, status: 401, value: "Unauthorized")
      return
    }
    if request.method == "GET" && remainder == "/status" {
      let payload = lock.withLock {
        ["session": publicSessionUnlocked(), "peer": peers[peerID].map(publicPeer) as Any]
      }
      sendJSON(connection, status: 200, value: payload)
      return
    }
    let approved = lock.withLock { peers[peerID]?.state == "approved" }
    guard approved else {
      sendText(connection, status: 403, value: "Approval required")
      return
    }
    if request.method == "GET" && remainder == "/files" {
      let payload = lock.withLock { ["files": files.values.map(publicFile)] }
      sendJSON(connection, status: 200, value: payload)
      return
    }
    if request.method == "GET" && remainder.hasPrefix("/files/") {
      sendFile(id: String(remainder.dropFirst("/files/".count)), connection: connection)
      return
    }
    sendText(connection, status: 404, value: "Not found")
  }

  fileprivate func beginUpload(
    request: NearbyHTTPRequest,
    peerID: String
  ) throws -> NearbyUpload {
    guard let length = request.contentLength,
          let declared = Int64(request.headers["x-xallet-file-size"] ?? ""),
          length == declared else {
      throw NearbyError.message("Valid file size is required")
    }
    let name = safeName(percentDecode(request.headers["x-xallet-file-name"] ?? ""))
    guard !name.isEmpty else { throw NearbyError.message("File name is required") }
    try lock.withLock {
      if declared > Self.maxFileBytes || bytesReceived + declared > Self.maxSessionBytes {
        throw NearbyError.message("Transfer quota exceeded")
      }
      if transfers >= Self.maxTransfers {
        throw NearbyError.message("Too many active transfers")
      }
      transfers += 1
    }
    let directory = try clientDirectory(named: "Nearby Inbox/\(dayFormatter.string(from: Date()))")
    let target = availableURL(in: directory, name: name)
    let temporary = directory.appendingPathComponent(".\(UUID().uuidString).part")
    FileManager.default.createFile(atPath: temporary.path, contents: nil)
    return try NearbyUpload(
      server: self,
      peerID: peerID,
      name: name,
      mimeType: request.headers["content-type"] ?? mimeFor(name),
      expected: declared,
      temporary: temporary,
      target: target
    )
  }

  fileprivate func finishUpload(_ upload: NearbyUpload, sha256: String) throws -> [String: Any?] {
    try FileManager.default.moveItem(at: upload.temporary, to: upload.target)
    let file = NearbySharedFile(
      id: randomValue(bytes: 9),
      ownerPeerID: upload.peerID,
      name: upload.target.lastPathComponent,
      size: upload.expected,
      mimeType: upload.mimeType,
      sha256: sha256,
      createdAt: Date(),
      url: upload.target
    )
    return lock.withLock {
      transfers = max(0, transfers - 1)
      bytesReceived += upload.expected
      files[file.id] = file
      return publicFile(file)
    }
  }

  fileprivate func failUpload(_ upload: NearbyUpload) {
    try? FileManager.default.removeItem(at: upload.temporary)
    lock.withLock { transfers = max(0, transfers - 1) }
  }

  private func join(body: Data, connection: NWConnection) {
    guard body.count <= 65_536,
          let input = try? JSONSerialization.jsonObject(with: body) as? [String: Any],
          let supplied = input["secret"] as? String else {
      sendText(connection, status: 400, value: "Invalid join request")
      return
    }
    let valid = lock.withLock {
      constantTimeEqual(Data(supplied.utf8), Data(session.secret.utf8))
    }
    guard valid else {
      sendText(connection, status: 401, value: "Invalid session secret")
      return
    }
    let now = Date()
    let peer = NearbyPeer(
      id: randomValue(bytes: 9),
      displayName: String((input["displayName"] as? String ?? "Nearby device").prefix(100)),
      platform: String((input["platform"] as? String ?? "web").prefix(40)),
      publicKey: String((input["publicKey"] as? String ?? "").prefix(4096)),
      token: randomValue(bytes: 24),
      joinedAt: now,
      lastActive: now
    )
    lock.withLock { peers[peer.id] = peer }
    sendJSON(connection, status: 201, value: ["peer": publicPeer(peer), "token": peer.token])
  }

  private func authenticate(_ request: NearbyHTTPRequest) -> String? {
    guard let token = request.headers["authorization"]?.replacingOccurrences(
      of: "Bearer ",
      with: "",
      options: [.anchored]
    ) else { return nil }
    return lock.withLock {
      guard let match = peers.first(where: {
        constantTimeEqual(Data($0.value.token.utf8), Data(token.utf8))
      }) else { return nil }
      var peer = match.value
      peer.lastActive = Date()
      peers[match.key] = peer
      return match.key
    }
  }

  private func sendFile(id: String, connection: NWConnection) {
    guard let file = lock.withLock({ files[id] }) else {
      sendText(connection, status: 404, value: "File not found")
      return
    }
    guard let handle = try? FileHandle(forReadingFrom: file.url) else {
      sendText(connection, status: 500, value: "Cannot read file")
      return
    }
    let headers = [
      "Content-Type": file.mimeType,
      "Content-Disposition": "attachment; filename=\"\(file.name.replacingOccurrences(of: "\"", with: ""))\"",
      "Content-Length": String(file.size),
    ]
    connection.send(content: responseHeader(status: 200, headers: headers), completion: .contentProcessed {
      error in
      guard error == nil else { try? handle.close(); connection.cancel(); return }
      streamFile(handle: handle, connection: connection)
    })
  }

  private func expireIfNeeded() {
    let shouldStop = lock.withLock {
      let deadline = session.connectedUntil ?? session.expiresAt
      if Date() > deadline {
        session.state = "expired"
        return true
      }
      return false
    }
    if shouldStop { stop(markClosed: false) }
  }

  private func publicSessionUnlocked() -> [String: Any?] {
    [
      "id": session.id,
      "advertiserNodeId": session.advertiserNodeID,
      "addresses": session.addresses,
      "state": session.state,
      "capabilities": ["nearby.file.send", "nearby.file.receive"],
      "limits": [
        "maxFileBytes": Double(Self.maxFileBytes),
        "maxSessionBytes": Double(Self.maxSessionBytes),
        "maxTransfers": Self.maxTransfers,
        "maxApprovedPeers": 1,
      ],
      "createdAt": iso8601.string(from: session.createdAt),
      "expiresAt": iso8601.string(from: session.expiresAt),
      "connectedUntil": session.connectedUntil.map { iso8601.string(from: $0) },
      "code": session.code,
    ]
  }

  private func publicPeer(_ peer: NearbyPeer) -> [String: Any?] {
    [
      "id": peer.id,
      "displayName": peer.displayName,
      "platform": peer.platform,
      "publicKey": peer.publicKey,
      "state": peer.state,
      "joinedAt": iso8601.string(from: peer.joinedAt),
      "lastActive": iso8601.string(from: peer.lastActive),
    ]
  }

  private func publicFile(_ file: NearbySharedFile) -> [String: Any?] {
    [
      "id": file.id,
      "ownerPeerId": file.ownerPeerID,
      "name": file.name,
      "size": Double(file.size),
      "mimeType": file.mimeType,
      "sha256": file.sha256,
      "state": "ready",
      "createdAt": iso8601.string(from: file.createdAt),
    ]
  }
}

private final class NearbyConnectionHandler {
  private unowned let server: IOSNearbyServer
  private let connection: NWConnection
  private var buffer = Data()
  private var request: NearbyHTTPRequest?
  private var upload: NearbyUpload?
  private var body = Data()

  init(server: IOSNearbyServer, connection: NWConnection) {
    self.server = server
    self.connection = connection
  }

  func start() {
    connection.stateUpdateHandler = { [weak self] state in
      if case .ready = state { self?.receive() }
    }
    connection.start(queue: DispatchQueue(label: "co.xallet.nearby.connection"))
  }

  private func receive() {
    connection.receive(minimumIncompleteLength: 1, maximumLength: 64 * 1024) {
      [weak self] data, _, complete, error in
      guard let self else { return }
      if let data, !data.isEmpty {
        do { try self.consume(data) } catch {
          if let upload = self.upload { self.server.failUpload(upload) }
          sendText(self.connection, status: 500, value: String(describing: error))
          return
        }
      }
      if error != nil || complete {
        if let upload = self.upload, upload.written != upload.expected {
          self.server.failUpload(upload)
        }
        self.connection.cancel()
        return
      }
      self.receive()
    }
  }

  private func consume(_ data: Data) throws {
    if request == nil {
      buffer.append(data)
      guard let marker = buffer.range(of: Data("\r\n\r\n".utf8)) else {
        if buffer.count > 64 * 1024 { throw NearbyError.message("HTTP headers are too large") }
        return
      }
      let header = buffer[..<marker.lowerBound]
      let remaining = buffer[marker.upperBound...]
      let parsed = try NearbyHTTPRequest.parse(Data(header))
      request = parsed
      buffer.removeAll()
      if parsed.method == "POST", parsed.path.hasSuffix("/files"),
         let peerID = authorizedPeerID(parsed) {
        let upload = try server.beginUpload(request: parsed, peerID: peerID)
        self.upload = upload
        if !remaining.isEmpty { try writeUpload(Data(remaining)) }
        return
      }
      body.append(remaining)
      if body.count >= Int(parsed.contentLength ?? 0) {
        server.route(request: parsed, body: body, connection: connection)
      }
      return
    }
    if upload != nil {
      try writeUpload(data)
    } else {
      body.append(data)
      if let request, body.count >= Int(request.contentLength ?? 0) {
        server.route(request: request, body: body, connection: connection)
      }
    }
  }

  private func authorizedPeerID(_ request: NearbyHTTPRequest) -> String? {
    let statusRequest = NearbyHTTPRequest(
      method: "GET",
      path: request.path.replacingOccurrences(of: "/files", with: "/status"),
      headers: request.headers
    )
    return server.peerID(for: statusRequest)
  }

  private func writeUpload(_ data: Data) throws {
    guard let upload else { return }
    let remaining = upload.expected - upload.written
    let chunk = data.prefix(Int(min(Int64(data.count), remaining)))
    try upload.handle.write(contentsOf: chunk)
    upload.hasher.update(data: chunk)
    upload.written += Int64(chunk.count)
    if upload.written == upload.expected {
      try upload.handle.synchronize()
      try upload.handle.close()
      let digest = upload.hasher.finalize().map { String(format: "%02x", $0) }.joined()
      let result = try server.finishUpload(upload, sha256: digest)
      sendJSON(connection, status: 201, value: result)
      self.upload = nil
    }
  }
}

private final class NearbyUpload {
  unowned let server: IOSNearbyServer
  let peerID: String
  let name: String
  let mimeType: String
  let expected: Int64
  let temporary: URL
  let target: URL
  let handle: FileHandle
  var hasher = SHA256()
  var written: Int64 = 0

  init(
    server: IOSNearbyServer,
    peerID: String,
    name: String,
    mimeType: String,
    expected: Int64,
    temporary: URL,
    target: URL
  ) throws {
    self.server = server
    self.peerID = peerID
    self.name = name
    self.mimeType = mimeType
    self.expected = expected
    self.temporary = temporary
    self.target = target
    self.handle = try FileHandle(forWritingTo: temporary)
  }
}

private struct NearbyHTTPRequest {
  let method: String
  let path: String
  let headers: [String: String]
  var contentLength: Int64? { headers["content-length"].flatMap(Int64.init) }

  static func parse(_ data: Data) throws -> NearbyHTTPRequest {
    guard let text = String(data: data, encoding: .utf8) else {
      throw NearbyError.message("Invalid HTTP headers")
    }
    let lines = text.components(separatedBy: "\r\n")
    let first = lines.first?.split(separator: " ") ?? []
    guard first.count >= 2 else { throw NearbyError.message("Invalid HTTP request") }
    var headers: [String: String] = [:]
    for line in lines.dropFirst() {
      guard let separator = line.firstIndex(of: ":") else { continue }
      headers[String(line[..<separator]).lowercased()] =
        String(line[line.index(after: separator)...]).trimmingCharacters(in: .whitespaces)
    }
    return NearbyHTTPRequest(
      method: String(first[0]).uppercased(),
      path: String(first[1]).components(separatedBy: "?")[0],
      headers: headers
    )
  }
}

private extension IOSNearbyServer {
  func peerID(for request: NearbyHTTPRequest) -> String? {
    authenticate(request)
  }
}

private let iso8601 = ISO8601DateFormatter()
private let dayFormatter: DateFormatter = {
  let value = DateFormatter()
  value.dateFormat = "yyyy-MM-dd"
  value.locale = Locale(identifier: "en_US_POSIX")
  return value
}()

private func randomValue(bytes: Int) -> String {
  var values = [UInt8](repeating: 0, count: bytes)
  _ = SecRandomCopyBytes(kSecRandomDefault, values.count, &values)
  return Data(values).base64EncodedString()
    .replacingOccurrences(of: "+", with: "-")
    .replacingOccurrences(of: "/", with: "_")
    .replacingOccurrences(of: "=", with: "")
}

private func constantTimeEqual(_ left: Data, _ right: Data) -> Bool {
  guard left.count == right.count else { return false }
  return zip(left, right).reduce(UInt8(0)) { $0 | ($1.0 ^ $1.1) } == 0
}

private func localIPv4Addresses() -> [String] {
  var pointer: UnsafeMutablePointer<ifaddrs>?
  guard getifaddrs(&pointer) == 0, let first = pointer else { return [] }
  defer { freeifaddrs(pointer) }
  var values: [String] = []
  var current: UnsafeMutablePointer<ifaddrs>? = first
  while let interface = current?.pointee {
    defer { current = interface.ifa_next }
    guard let socketAddress = interface.ifa_addr,
          socketAddress.pointee.sa_family == UInt8(AF_INET) else { continue }
    var address = socketAddress.pointee
    var host = [CChar](repeating: 0, count: Int(NI_MAXHOST))
    if getnameinfo(
      &address,
      socklen_t(interface.ifa_addr.pointee.sa_len),
      &host,
      socklen_t(host.count),
      nil,
      0,
      NI_NUMERICHOST
    ) == 0 {
      let value = String(cString: host)
      if !value.hasPrefix("127.") && !values.contains(value) { values.append(value) }
    }
  }
  return values
}

private func clientDirectory(named name: String) throws -> URL {
  let root = try FileManager.default.url(
    for: .documentDirectory,
    in: .userDomainMask,
    appropriateFor: nil,
    create: true
  )
  let directory = root.appendingPathComponent(name, isDirectory: true)
  try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
  return directory
}

private func safeName(_ value: String) -> String {
  let base = value
    .replacingOccurrences(of: "\\", with: "/")
    .split(separator: "/")
    .last
    .map(String.init) ?? "nearby-file"
  let scalars = Array(base.unicodeScalars.filter { $0.value >= 32 && $0.value != 127 }.prefix(240))
  return String(String.UnicodeScalarView(scalars))
    .trimmingCharacters(in: .whitespacesAndNewlines)
}

private func percentDecode(_ value: String) -> String {
  value.removingPercentEncoding ?? value
}

private func availableURL(in directory: URL, name: String) -> URL {
  let source = URL(fileURLWithPath: name)
  let stem = source.deletingPathExtension().lastPathComponent
  let extensionValue = source.pathExtension
  for index in 0...Int.max {
    let candidateName = index == 0
      ? name
      : "\(stem) (\(index))\(extensionValue.isEmpty ? "" : ".\(extensionValue)")"
    let candidate = directory.appendingPathComponent(candidateName)
    if !FileManager.default.fileExists(atPath: candidate.path) { return candidate }
  }
  fatalError("unreachable")
}

private func mimeFor(_ name: String) -> String {
  switch URL(fileURLWithPath: name).pathExtension.lowercased() {
  case "jpg", "jpeg": return "image/jpeg"
  case "png": return "image/png"
  case "gif": return "image/gif"
  case "pdf": return "application/pdf"
  case "json": return "application/json"
  case "txt", "md": return "text/plain"
  case "mp4": return "video/mp4"
  case "mp3": return "audio/mpeg"
  default: return "application/octet-stream"
  }
}

private func responseHeader(status: Int, headers: [String: String]) -> Data {
  let reasons = [
    200: "OK", 201: "Created", 400: "Bad Request", 401: "Unauthorized",
    403: "Forbidden", 404: "Not Found", 410: "Gone", 413: "Payload Too Large",
    429: "Too Many Requests", 500: "Internal Server Error",
  ]
  var text = "HTTP/1.1 \(status) \(reasons[status] ?? "OK")\r\n"
  text += "Connection: close\r\nX-Content-Type-Options: nosniff\r\nReferrer-Policy: no-referrer\r\n"
  for (name, value) in headers { text += "\(name): \(value)\r\n" }
  text += "\r\n"
  return Data(text.utf8)
}

private func sendJSON(_ connection: NWConnection, status: Int, value: Any) {
  guard JSONSerialization.isValidJSONObject(value),
        let body = try? JSONSerialization.data(withJSONObject: value) else {
    sendText(connection, status: 500, value: "Cannot encode response")
    return
  }
  sendBody(connection, status: status, contentType: "application/json", body: body)
}

private func sendText(_ connection: NWConnection, status: Int, value: String) {
  sendBody(connection, status: status, contentType: "text/plain; charset=utf-8", body: Data(value.utf8))
}

private func sendHTML(_ connection: NWConnection, value: String) {
  sendBody(connection, status: 200, contentType: "text/html; charset=utf-8", body: Data(value.utf8))
}

private func sendBody(_ connection: NWConnection, status: Int, contentType: String, body: Data) {
  var payload = responseHeader(
    status: status,
    headers: ["Content-Type": contentType, "Content-Length": String(body.count)]
  )
  payload.append(body)
  connection.send(content: payload, isComplete: true, completion: .contentProcessed { _ in
    connection.cancel()
  })
}

private func streamFile(handle: FileHandle, connection: NWConnection) {
  do {
    let data = try handle.read(upToCount: 64 * 1024) ?? Data()
    if data.isEmpty {
      try handle.close()
      connection.send(content: nil, isComplete: true, completion: .contentProcessed { _ in
        connection.cancel()
      })
      return
    }
    connection.send(content: data, completion: .contentProcessed { error in
      if error == nil {
        streamFile(handle: handle, connection: connection)
      } else {
        try? handle.close()
        connection.cancel()
      }
    })
  } catch {
    try? handle.close()
    connection.cancel()
  }
}

private func nearbyPortal(prefix: String) -> String {
  #"""
  <!doctype html>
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
    <section><h2 id="title">Connecting…</h2><p id="message" class="muted">Waiting for the phone.</p><p id="error" class="error"></p></section>
    <section id="actions" hidden><h2>Send a file</h2><input id="pick" type="file"><button id="send">Send to phone</button><p id="progress"></p></section>
    <section id="available" hidden><h2>Available files</h2><div id="files"></div></section>
    <script>
      const base='\#(prefix)',key='xallet-nearby:'+base;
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
          document.querySelector('#message').textContent=state==='pending'?'Approve this browser on the phone.':'Direct local connection to Xallet Mobile.';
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
  </html>
  """#
}
