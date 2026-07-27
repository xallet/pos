import Foundation

enum XalletKeyboardInbox {
  private static let inboxKey = "co.xallet.link.capability-inbox.v1"
  private static let maximumEvents = 500

  static func saveSelection(_ text: String) throws {
    let appGroup = Bundle.main.object(forInfoDictionaryKey: "XalletAppGroupIdentifier") as? String
    guard let appGroup, let defaults = UserDefaults(suiteName: appGroup) else {
      throw KeyboardInboxError.fullAccessRequired
    }
    var events = defaults.array(forKey: inboxKey) as? [[String: Any]] ?? []
    let eventID = UUID().uuidString
    let timestamp = ISO8601DateFormatter().string(from: Date())
    events.append([
      "protocolVersion": 1,
      "id": eventID,
      "idempotencyKey": "ios-keyboard-\(eventID)",
      "capability": "device.keyboard",
      "kind": "keyboard.selection.saved",
      "source": "ios.keyboard-extension",
      "createdAt": timestamp,
      "receivedAt": timestamp,
      "payload": [
        "action": "save-selection",
        "text": text,
      ],
    ])
    defaults.set(Array(events.suffix(maximumEvents)), forKey: inboxKey)
    defaults.synchronize()
  }
}

enum KeyboardInboxError: Error {
  case fullAccessRequired
}
