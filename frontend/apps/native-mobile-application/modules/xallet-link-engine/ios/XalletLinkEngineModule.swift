import ExpoModulesCore

public final class XalletLinkEngineModule: Module {
  private static let protocolVersion = 1
  private static let nodeIDKey = "co.xallet.link.node-id"

  private var state = "stopped"
  private var lastError: String?
  private var sequence = 0

  public func definition() -> ModuleDefinition {
    Name("XalletLinkEngine")

    Events("onLinkEvent")

    Function("isSupported") {
      true
    }

    AsyncFunction("start") {
      (protocolVersion: Int, requestedNodeID: String?, _: String?) throws -> [String: Any?] in
      guard protocolVersion == Self.protocolVersion else {
        self.state = "failed"
        self.lastError = "Unsupported Xallet link protocol version: \(protocolVersion)"
        self.emit("engine.failed", snapshot: self.snapshot(self.resolveNodeID(requestedNodeID)))
        throw LinkEngineException.unsupportedProtocol(protocolVersion)
      }

      self.state = "starting"
      let nodeID = self.resolveNodeID(requestedNodeID)
      self.state = "running"
      self.lastError = nil
      let snapshot = self.snapshot(nodeID)
      self.emit("engine.started", snapshot: snapshot)
      return snapshot
    }

    AsyncFunction("stop") { () -> [String: Any?] in
      self.state = "stopped"
      self.lastError = nil
      let snapshot = self.snapshot(self.resolveNodeID(nil))
      self.emit("engine.stopped", snapshot: snapshot)
      return snapshot
    }

    AsyncFunction("getSnapshot") { () -> [String: Any?] in
      self.snapshot(self.resolveNodeID(nil))
    }

    OnDestroy {
      self.state = "stopped"
    }

    OnAppEntersForeground {
      self.emitLifecycle("app.foregrounded")
    }

    OnAppEntersBackground {
      self.emitLifecycle("app.backgrounded")
    }
  }

  private func emitLifecycle(_ kind: String) {
    guard state == "running" else {
      return
    }
    emit(kind, snapshot: snapshot(resolveNodeID(nil)))
  }

  private func emit(_ kind: String, snapshot: [String: Any?]) {
    sequence += 1
    sendEvent("onLinkEvent", [
      "sequence": sequence,
      "kind": kind,
      "snapshot": snapshot,
    ])
  }

  private func resolveNodeID(_ requestedNodeID: String?) -> String {
    let defaults = UserDefaults.standard
    if let existing = defaults.string(forKey: Self.nodeIDKey), !existing.isEmpty {
      return existing
    }

    let requested = requestedNodeID?.trimmingCharacters(in: .whitespacesAndNewlines)
    let nodeID = requested.flatMap { $0.isEmpty ? nil : $0 }
      ?? "ios-\(UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased().prefix(12))"
    defaults.set(nodeID, forKey: Self.nodeIDKey)
    return nodeID
  }

  private func snapshot(_ nodeID: String) -> [String: Any?] {
    [
      "protocolVersion": Self.protocolVersion,
      "nodeId": nodeID,
      "role": "link",
      "platform": "ios",
      "state": state,
      "capabilities": ["link.lifecycle"],
      "updatedAt": ISO8601DateFormatter().string(from: Date()),
      "lastError": lastError,
    ]
  }
}

private enum LinkEngineException: Error, LocalizedError {
  case unsupportedProtocol(Int)

  var errorDescription: String? {
    switch self {
    case .unsupportedProtocol(let version):
      return "Unsupported Xallet link protocol version: \(version)"
    }
  }
}
