import Foundation

enum XalletKeyboardInbox {
  private static let inboxKey = "co.xallet.link.capability-inbox.v1"
  private static let keyboardProjectionKey = "co.xallet.keyboard-projection.v1"
  private static let maximumEvents = 500

  static func saveSelection(_ text: String) throws {
    try enqueue(
      kind: "keyboard.selection.saved",
      payload: [
        "action": "save-selection",
        "text": text,
      ]
    )
  }

  static func enqueueAppIntent(_ action: ProjectedKeyboardAction, selection: String?) throws {
    var payload: [String: Any] = [
      "extensionId": action.extensionId,
      "actionId": action.id,
      "intent": action.handler.intent ?? "",
    ]
    if let selection {
      payload["input"] = selection
    }
    try enqueue(kind: "keyboard.app-intent.requested", payload: payload)
  }

  static func projectedActions() -> [ProjectedKeyboardAction] {
    guard
      let defaults = try? sharedDefaults(),
      let json = defaults.string(forKey: keyboardProjectionKey),
      let data = json.data(using: .utf8),
      let projection = try? JSONDecoder().decode(KeyboardProjection.self, from: data),
      projection.version == 1
    else {
      return []
    }
    return projection.actions
  }

  private static func enqueue(kind: String, payload: [String: Any]) throws {
    let defaults = try sharedDefaults()
    var events = defaults.array(forKey: inboxKey) as? [[String: Any]] ?? []
    let eventID = UUID().uuidString
    let timestamp = ISO8601DateFormatter().string(from: Date())
    events.append([
      "protocolVersion": 1,
      "id": eventID,
      "idempotencyKey": "ios-keyboard-\(eventID)",
      "capability": "device.keyboard",
      "kind": kind,
      "source": "ios.keyboard-extension",
      "createdAt": timestamp,
      "receivedAt": timestamp,
      "payload": payload,
    ])
    defaults.set(Array(events.suffix(maximumEvents)), forKey: inboxKey)
    defaults.synchronize()
  }

  private static func sharedDefaults() throws -> UserDefaults {
    let appGroup = Bundle.main.object(forInfoDictionaryKey: "XalletAppGroupIdentifier") as? String
    guard let appGroup, let defaults = UserDefaults(suiteName: appGroup) else {
      throw KeyboardInboxError.fullAccessRequired
    }
    return defaults
  }
}

struct ProjectedKeyboardAction: Codable {
  let extensionId: String
  let id: String
  let label: String
  let input: String
  let output: String
  let handler: ProjectedKeyboardHandler
}

struct ProjectedKeyboardHandler: Codable {
  let type: String
  let transform: String?
  let template: String?
  let intent: String?
}

private struct KeyboardProjection: Codable {
  let version: Int
  let revision: Int
  let generatedAt: String
  let actions: [ProjectedKeyboardAction]
}

enum KeyboardInboxError: Error {
  case fullAccessRequired
}
