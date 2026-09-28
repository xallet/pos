import CryptoKit
import ExpoModulesCore
import Security
import UIKit

public final class XalletLinkEngineModule: Module {
  private static let protocolVersion = 1
  private static let keychainService = "co.xallet.link.identity"
  private static let keychainAccount = "ed25519.v1"
  private static let legacyNodeIDKey = "co.xallet.link.node-id"
  private static let pairingKey = "co.xallet.link.pairing.v1"

  private var state = "stopped"
  private var lastError: String?
  private var sequence = 0
  private var cachedIdentity: StoredLinkIdentity?
  private var browserPassportObserver: NSObjectProtocol?
  private var browserOpenURLObserver: NSObjectProtocol?

  public func definition() -> ModuleDefinition {
    Name("XalletLinkEngine")

    Events("onLinkEvent", "onCapabilityEvent", "onBrowserOpenURL")

    View(XalletBrowserView.self) {
      Events("onStateChange")

      Prop("url") { (view: XalletBrowserView, url: String?) in
        view.load(url)
      }

      Prop("navigationCommand") { (view: XalletBrowserView, command: [String: Any]?) in
        view.apply(command: command)
      }
    }

    OnCreate {
      self.browserPassportObserver = NotificationCenter.default.addObserver(
        forName: .xalletBrowserPassportCapabilityEvent,
        object: nil,
        queue: .main
      ) { [weak self] notification in
        self?.sendEvent(
          "onCapabilityEvent",
          Self.stringKeyedPayload(notification.userInfo)
        )
      }
      self.browserOpenURLObserver = NotificationCenter.default.addObserver(
        forName: .xalletBrowserOpenURL,
        object: nil,
        queue: .main
      ) { [weak self] notification in
        self?.sendEvent(
          "onBrowserOpenURL",
          Self.stringKeyedPayload(notification.userInfo)
        )
      }
    }

    Function("isSupported") {
      true
    }

    AsyncFunction("start") {
      (protocolVersion: Int, requestedNodeID: String?, _: String?) throws -> [String: Any?] in
      let identity = try self.requireIdentity(requestedNodeID)
      guard protocolVersion == Self.protocolVersion else {
        self.state = "failed"
        self.lastError = "Unsupported Xallet link protocol version: \(protocolVersion)"
        self.emit("engine.failed", snapshot: self.snapshot(identity.nodeID))
        throw LinkEngineException.unsupportedProtocol(protocolVersion)
      }

      self.state = "starting"
      self.state = "running"
      self.lastError = nil
      let snapshot = self.snapshot(identity.nodeID)
      self.emit("engine.started", snapshot: snapshot)
      try self.emitCapabilityInbox()
      return snapshot
    }

    AsyncFunction("stop") { () throws -> [String: Any?] in
      let identity = try self.requireIdentity(nil)
      self.state = "stopped"
      self.lastError = nil
      let snapshot = self.snapshot(identity.nodeID)
      self.emit("engine.stopped", snapshot: snapshot)
      return snapshot
    }

    AsyncFunction("getSnapshot") { () throws -> [String: Any?] in
      let identity = try self.requireIdentity(nil)
      return self.snapshot(identity.nodeID)
    }

    AsyncFunction("getIdentity") { () throws -> [String: Any] in
      try self.identityView(self.requireIdentity(nil))
    }

    AsyncFunction("signPairingClaim") {
      (token: String, nodeJSON: String) throws -> String in
      guard let nodeData = nodeJSON.data(using: .utf8),
            let node = try JSONSerialization.jsonObject(with: nodeData) as? [String: Any],
            let nodeID = node["nodeId"] as? String,
            let entityID = node["entityId"] as? String,
            let nodeKind = node["nodeKind"] as? String ?? "",
            let peerRole = node["peerRole"] as? String,
            let parentNodeID = node["parentNodeId"] as? String ?? "",
            let placement = node["placement"] as? String,
            let platform = node["platform"] as? String,
            let publicKey = node["publicKey"] as? String else {
        throw LinkEngineException.invalidPairingNode
      }
      let identity = try self.requireIdentity(nil)
      let view = try self.identityView(identity)
      guard nodeID == identity.nodeID, publicKey == view["publicKey"] as? String else {
        throw LinkEngineException.identityMismatch
      }
      guard nodeKind.isEmpty, peerRole == "link", parentNodeID.isEmpty,
            placement == "device", platform == "ios" else {
        throw LinkEngineException.invalidPairingNode
      }

      let payload = self.pairingSigningPayload(
        token: token,
        nodeID: nodeID,
        entityID: entityID,
        nodeKind: nodeKind,
        peerRole: peerRole,
        parentNodeID: parentNodeID,
        placement: placement,
        platform: platform,
        publicKey: publicKey,
      )
      let privateKey = try self.privateKey(identity)
      let signature = try privateKey.signature(for: Data(payload.utf8))
      return self.base64URL(signature)
    }

    AsyncFunction("savePairing") {
      (hostURL: String, entityID: String, syncCursor: String?, pairedAt: String) throws -> [String: Any?] in
      let identity = try self.requireIdentity(nil)
      let publicKey = try self.privateKey(identity).publicKey.rawRepresentation
      let pairing = StoredLinkPairing(
        hostURL: hostURL,
        nodeID: identity.nodeID,
        entityID: entityID,
        publicKey: self.base64URL(publicKey),
        pairedAt: pairedAt,
        syncCursor: syncCursor
      )
      let data = try JSONEncoder().encode(pairing)
      UserDefaults.standard.set(data, forKey: Self.pairingKey)
      return self.pairingView(pairing)
    }

    AsyncFunction("getPairing") { () throws -> [String: Any?]? in
      guard let data = UserDefaults.standard.data(forKey: Self.pairingKey) else {
        return nil
      }
      return self.pairingView(try JSONDecoder().decode(StoredLinkPairing.self, from: data))
    }

    AsyncFunction("clearPairing") {
      UserDefaults.standard.removeObject(forKey: Self.pairingKey)
    }

    AsyncFunction("getCapabilityInbox") { (limit: Int) throws -> [[String: Any]] in
      try XalletCapabilityInbox.list(limit: limit)
    }

    AsyncFunction("acknowledgeCapabilityEvents") { (eventIDs: [String]) throws -> Int in
      try XalletCapabilityInbox.acknowledge(eventIDs: eventIDs)
    }

    AsyncFunction("openKeyboardSettings") { () -> Bool in
      guard let url = URL(string: UIApplication.openSettingsURLString) else {
        return false
      }
      DispatchQueue.main.async {
        UIApplication.shared.open(url)
      }
      return true
    }

    AsyncFunction("getMobileExtensionRegistry") { () throws -> String? in
      try XalletCapabilityInbox.mobileExtensionRegistry()
    }

    AsyncFunction("getKeyboardProjection") { () throws -> String? in
      try XalletCapabilityInbox.keyboardProjection()
    }

    AsyncFunction("setMobileExtensionState") {
      (registryJSON: String, projectionJSON: String) throws in
      try XalletCapabilityInbox.setMobileExtensionState(
        registryJSON: registryJSON,
        projectionJSON: projectionJSON
      )
    }

    Function("getBrowserPassportStatus") {
      XalletBrowserPassport.shared.status()
    }

    AsyncFunction("requestBrowserPassportImport") { (promise: Promise) in
      Task { @MainActor in
        do {
          promise.resolve(try await XalletBrowserPassport.shared.requestImport())
        } catch {
          promise.reject(error)
        }
      }
    }

    AsyncFunction("getBrowserPassportSnapshot") { () throws -> [String: Any] in
      try XalletBrowserPassportStore.snapshot()
    }

    AsyncFunction("listBrowserPassportRecords") {
      (kind: String?, limit: Int) throws -> [[String: Any]] in
      try XalletBrowserPassportStore.list(kind: kind, limit: limit)
    }

    Function("takePendingBrowserURL") {
      XalletBrowserWorkspace.takePendingURL()
    }

    AsyncFunction("saveBrowserBookmark") {
      (url: String, title: String?) throws -> [String: Any] in
      try XalletBrowserWorkspace.saveBookmark(url: url, title: title)
    }

    OnDestroy {
      self.state = "stopped"
      self.cachedIdentity = nil
      if let observer = self.browserPassportObserver {
        NotificationCenter.default.removeObserver(observer)
        self.browserPassportObserver = nil
      }
      if let observer = self.browserOpenURLObserver {
        NotificationCenter.default.removeObserver(observer)
        self.browserOpenURLObserver = nil
      }
    }

    OnAppEntersForeground {
      self.emitLifecycle("app.foregrounded")
      try? self.emitCapabilityInbox()
    }

    OnAppEntersBackground {
      self.emitLifecycle("app.backgrounded")
    }
  }

  private static func stringKeyedPayload(_ userInfo: [AnyHashable: Any]?) -> [String: Any?] {
    (userInfo ?? [:]).reduce(into: [String: Any?]()) { payload, entry in
      guard let key = entry.key as? String else { return }
      payload[key] = entry.value
    }
  }

  private func requireIdentity(_ requestedNodeID: String?) throws -> StoredLinkIdentity {
    if let identity = cachedIdentity {
      return identity
    }
    if let identity = try loadIdentity() {
      cachedIdentity = identity
      return identity
    }

    let requested = requestedNodeID?.trimmingCharacters(in: .whitespacesAndNewlines)
    let legacy = UserDefaults.standard.string(forKey: Self.legacyNodeIDKey)
    let nodeID = requested.flatMap { $0.isEmpty ? nil : $0 }
      ?? legacy.flatMap { $0.isEmpty ? nil : $0 }
      ?? "ios-\(UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased().prefix(12))"
    let identity = StoredLinkIdentity(
      version: 1,
      nodeID: nodeID,
      createdAt: ISO8601DateFormatter().string(from: Date()),
      privateKey: Curve25519.Signing.PrivateKey().rawRepresentation.base64EncodedString()
    )
    try saveIdentity(identity)
    UserDefaults.standard.set(nodeID, forKey: Self.legacyNodeIDKey)
    cachedIdentity = identity
    return identity
  }

  private func loadIdentity() throws -> StoredLinkIdentity? {
    let query: [String: Any] = [
      kSecClass as String: kSecClassGenericPassword,
      kSecAttrService as String: Self.keychainService,
      kSecAttrAccount as String: Self.keychainAccount,
      kSecReturnData as String: true,
      kSecMatchLimit as String: kSecMatchLimitOne,
    ]
    var result: CFTypeRef?
    let status = SecItemCopyMatching(query as CFDictionary, &result)
    if status == errSecItemNotFound {
      return nil
    }
    guard status == errSecSuccess, let data = result as? Data else {
      throw LinkEngineException.keychain(status)
    }
    return try JSONDecoder().decode(StoredLinkIdentity.self, from: data)
  }

  private func saveIdentity(_ identity: StoredLinkIdentity) throws {
    let data = try JSONEncoder().encode(identity)
    let query: [String: Any] = [
      kSecClass as String: kSecClassGenericPassword,
      kSecAttrService as String: Self.keychainService,
      kSecAttrAccount as String: Self.keychainAccount,
    ]
    let attributes: [String: Any] = [
      kSecValueData as String: data,
      kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
    ]
    let status = SecItemAdd(query.merging(attributes) { _, new in new } as CFDictionary, nil)
    if status == errSecDuplicateItem {
      let updateStatus = SecItemUpdate(query as CFDictionary, attributes as CFDictionary)
      guard updateStatus == errSecSuccess else {
        throw LinkEngineException.keychain(updateStatus)
      }
    } else if status != errSecSuccess {
      throw LinkEngineException.keychain(status)
    }
  }

  private func privateKey(_ identity: StoredLinkIdentity) throws -> Curve25519.Signing.PrivateKey {
    guard let data = Data(base64Encoded: identity.privateKey) else {
      throw LinkEngineException.invalidStoredIdentity
    }
    return try Curve25519.Signing.PrivateKey(rawRepresentation: data)
  }

  private func identityView(_ identity: StoredLinkIdentity) throws -> [String: Any] {
    [
      "nodeId": identity.nodeID,
      "publicKey": base64URL(try privateKey(identity).publicKey.rawRepresentation),
      "createdAt": identity.createdAt,
      "algorithm": "Ed25519",
      "storage": "keychain",
    ]
  }

  private func pairingView(_ pairing: StoredLinkPairing) -> [String: Any?] {
    [
      "hostUrl": pairing.hostURL,
      "nodeId": pairing.nodeID,
      "entityId": pairing.entityID,
      "publicKey": pairing.publicKey,
      "pairedAt": pairing.pairedAt,
      "syncCursor": pairing.syncCursor,
    ]
  }

  private func pairingSigningPayload(
    token: String,
    nodeID: String,
    entityID: String,
    nodeKind: String,
    peerRole: String,
    parentNodeID: String,
    placement: String,
    platform: String,
    publicKey: String,
  ) -> String {
    let base = [
      "xallet-pairing-v2",
      token,
      nodeID,
      entityID,
      nodeKind,
      peerRole,
      parentNodeID,
      placement,
      platform,
      publicKey,
    ].joined(separator: "\n")
    return base
  }

  private func base64URL(_ data: Data) -> String {
    data.base64EncodedString()
      .replacingOccurrences(of: "+", with: "-")
      .replacingOccurrences(of: "/", with: "_")
      .replacingOccurrences(of: "=", with: "")
  }

  private func emitLifecycle(_ kind: String) {
    guard state == "running", let identity = cachedIdentity else {
      return
    }
    emit(kind, snapshot: snapshot(identity.nodeID))
  }

  private func emitCapabilityInbox() throws {
    for event in try XalletCapabilityInbox.list() {
      sendEvent("onCapabilityEvent", event)
    }
  }

  private func emit(_ kind: String, snapshot: [String: Any?]) {
    sequence += 1
    sendEvent("onLinkEvent", [
      "sequence": sequence,
      "kind": kind,
      "snapshot": snapshot,
    ])
  }

  private func snapshot(_ nodeID: String) -> [String: Any?] {
    var capabilities = [
      "link.lifecycle",
      "link.identity",
      "link.pairing",
      "link.sync",
      "link.inbox",
      "device.share",
      "device.keyboard",
      "device.browser-workspace",
    ]
    if XalletBrowserPassport.shared.status()["supported"] as? Bool == true {
      capabilities.append("device.browser-passport")
    }
    return [
      "protocolVersion": Self.protocolVersion,
      "nodeId": nodeID,
      "peerRole": "link",
      "platform": "ios",
      "state": state,
      "capabilities": capabilities,
      "updatedAt": ISO8601DateFormatter().string(from: Date()),
      "lastError": lastError,
    ]
  }
}

private struct StoredLinkIdentity: Codable {
  let version: Int
  let nodeID: String
  let createdAt: String
  let privateKey: String
}

private struct StoredLinkPairing: Codable {
  let hostURL: String
  let nodeID: String
  let entityID: String
  let publicKey: String
  let pairedAt: String
  let syncCursor: String?
}

private enum LinkEngineException: Error, LocalizedError {
  case unsupportedProtocol(Int)
  case keychain(OSStatus)
  case invalidStoredIdentity
  case identityMismatch
  case invalidPairingNode

  var errorDescription: String? {
    switch self {
    case .unsupportedProtocol(let version):
      return "Unsupported Xallet link protocol version: \(version)"
    case .keychain(let status):
      return "Xallet identity Keychain operation failed: \(status)"
    case .invalidStoredIdentity:
      return "The stored Xallet link identity is invalid."
    case .identityMismatch:
      return "The pairing claim does not match this device identity."
    case .invalidPairingNode:
      return "The mobile link engine can only sign iOS device link-node claims."
    }
  }
}
