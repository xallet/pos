import Foundation

enum XalletExtensionInbox {
  private static let inboxKey = "co.xallet.link.capability-inbox.v1"
  private static let maximumEvents = 500

  static func enqueue(payload: [String: Any], idempotencyKey: String) throws {
    let appGroup = Bundle.main.object(forInfoDictionaryKey: "XalletAppGroupIdentifier") as? String
    guard let appGroup, let defaults = UserDefaults(suiteName: appGroup) else {
      throw InboxError.unavailableAppGroup
    }
    var events = defaults.array(forKey: inboxKey) as? [[String: Any]] ?? []
    if events.contains(where: { $0["idempotencyKey"] as? String == idempotencyKey }) {
      return
    }
    let timestamp = ISO8601DateFormatter().string(from: Date())
    events.append([
      "protocolVersion": 1,
      "id": UUID().uuidString,
      "idempotencyKey": idempotencyKey,
      "capability": "device.share",
      "kind": "share.received",
      "source": "ios.share-extension",
      "createdAt": timestamp,
      "receivedAt": timestamp,
      "payload": payload,
    ])
    defaults.set(Array(events.suffix(maximumEvents)), forKey: inboxKey)
    defaults.synchronize()
  }

  static func attachmentDirectory(eventID: String) throws -> URL {
    let appGroup = Bundle.main.object(forInfoDictionaryKey: "XalletAppGroupIdentifier") as? String
    guard let appGroup,
          let container = FileManager.default.containerURL(
            forSecurityApplicationGroupIdentifier: appGroup
          ) else {
      throw InboxError.unavailableAppGroup
    }
    let directory = container
      .appendingPathComponent("XalletCapabilityInbox", isDirectory: true)
      .appendingPathComponent(eventID, isDirectory: true)
    try FileManager.default.createDirectory(
      at: directory,
      withIntermediateDirectories: true
    )
    return directory
  }
}

private enum InboxError: Error {
  case unavailableAppGroup
}
