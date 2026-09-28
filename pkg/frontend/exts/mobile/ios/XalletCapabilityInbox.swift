import Foundation

public enum XalletCapabilityInbox {
  private static let inboxKey = "co.xallet.link.capability-inbox.v1"
  private static let mobileExtensionRegistryKey = "co.xallet.mobile-extension-registry.v1"
  private static let keyboardProjectionKey = "co.xallet.keyboard-projection.v1"
  private static let maximumEvents = 500
  private static let lock = NSLock()

  public static func enqueue(
    capability: String,
    kind: String,
    source: String,
    payload: [String: Any],
    idempotencyKey: String = UUID().uuidString,
    createdAt: String = ISO8601DateFormatter().string(from: Date())
  ) throws -> [String: Any] {
    lock.lock()
    defer { lock.unlock() }

    let defaults = try sharedDefaults()
    var events = read(defaults)
    if let existing = events.first(where: { $0["idempotencyKey"] as? String == idempotencyKey }) {
      return existing
    }

    let event: [String: Any] = [
      "protocolVersion": 1,
      "id": UUID().uuidString,
      "idempotencyKey": idempotencyKey,
      "capability": capability,
      "kind": kind,
      "source": source,
      "createdAt": createdAt,
      "receivedAt": ISO8601DateFormatter().string(from: Date()),
      "payload": payload,
    ]
    events.append(event)
    defaults.set(Array(events.suffix(maximumEvents)), forKey: inboxKey)
    defaults.synchronize()
    return event
  }

  public static func list(limit: Int = 500) throws -> [[String: Any]] {
    lock.lock()
    defer { lock.unlock() }
    return Array(read(try sharedDefaults()).suffix(max(1, min(limit, maximumEvents))).reversed())
  }

  public static func acknowledge(eventIDs: [String]) throws -> Int {
    guard !eventIDs.isEmpty else { return 0 }
    lock.lock()
    defer { lock.unlock() }

    let defaults = try sharedDefaults()
    let events = read(defaults)
    let ids = Set(eventIDs)
    let remaining = events.filter { event in
      guard let eventID = event["id"] as? String else { return true }
      return !ids.contains(eventID)
    }
    defaults.set(remaining, forKey: inboxKey)
    defaults.synchronize()
    for event in events where ids.contains(event["id"] as? String ?? "") {
      removeOwnedAttachments(event)
    }
    return events.count - remaining.count
  }

  public static func appGroupIdentifier() throws -> String {
    if let configured = Bundle.main.object(forInfoDictionaryKey: "XalletAppGroupIdentifier") as? String,
       !configured.isEmpty {
      return configured
    }
    guard let bundleIdentifier = Bundle.main.bundleIdentifier, !bundleIdentifier.isEmpty else {
      throw XalletCapabilityInboxError.missingAppGroup
    }
    return "group.\(bundleIdentifier)"
  }

  public static func mobileExtensionRegistry() throws -> String? {
    try sharedDefaults().string(forKey: mobileExtensionRegistryKey)
  }

  public static func keyboardProjection() throws -> String? {
    try sharedDefaults().string(forKey: keyboardProjectionKey)
  }

  public static func setMobileExtensionState(
    registryJSON: String,
    projectionJSON: String
  ) throws {
    try validateJSONObject(registryJSON, arrayKey: "extensions")
    try validateJSONObject(projectionJSON, arrayKey: "actions")
    let defaults = try sharedDefaults()
    defaults.set(registryJSON, forKey: mobileExtensionRegistryKey)
    defaults.set(projectionJSON, forKey: keyboardProjectionKey)
    defaults.synchronize()
  }

  private static func sharedDefaults() throws -> UserDefaults {
    let identifier = try appGroupIdentifier()
    guard let defaults = UserDefaults(suiteName: identifier) else {
      throw XalletCapabilityInboxError.unavailableAppGroup(identifier)
    }
    return defaults
  }

  private static func read(_ defaults: UserDefaults) -> [[String: Any]] {
    defaults.array(forKey: inboxKey) as? [[String: Any]] ?? []
  }

  private static func validateJSONObject(_ json: String, arrayKey: String) throws {
    guard
      let data = json.data(using: .utf8),
      let object = try JSONSerialization.jsonObject(with: data) as? [String: Any],
      object["version"] as? Int == 1,
      object[arrayKey] is [[String: Any]]
    else {
      throw XalletCapabilityInboxError.invalidMobileExtensionState
    }
  }

  private static func removeOwnedAttachments(_ event: [String: Any]) {
    guard
      let appGroup = try? appGroupIdentifier(),
      let container = FileManager.default.containerURL(
        forSecurityApplicationGroupIdentifier: appGroup
      ),
      let payload = event["payload"] as? [String: Any],
      let attachments = payload["attachments"] as? [[String: Any]]
    else { return }
    let root = container.appendingPathComponent("XalletCapabilityInbox").standardizedFileURL
    for attachment in attachments {
      guard let path = attachment["path"] as? String else { continue }
      let file = URL(fileURLWithPath: path).standardizedFileURL
      guard file.path.hasPrefix(root.path + "/") else { continue }
      try? FileManager.default.removeItem(at: file)
      let directory = file.deletingLastPathComponent()
      if directory != root,
         (try? FileManager.default.contentsOfDirectory(atPath: directory.path).isEmpty) == true {
        try? FileManager.default.removeItem(at: directory)
      }
    }
  }
}

public enum XalletCapabilityInboxError: Error, LocalizedError {
  case missingAppGroup
  case unavailableAppGroup(String)
  case invalidMobileExtensionState

  public var errorDescription: String? {
    switch self {
    case .missingAppGroup:
      return "The Xallet App Group identifier is not configured."
    case .unavailableAppGroup(let identifier):
      return "The Xallet App Group \(identifier) is unavailable."
    case .invalidMobileExtensionState:
      return "The Xallet mobile extension state is invalid."
    }
  }
}
