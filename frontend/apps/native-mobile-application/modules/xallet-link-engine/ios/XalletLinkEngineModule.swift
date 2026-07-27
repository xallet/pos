import ExpoModulesCore

public final class XalletLinkEngineModule: Module {
  private static let protocolVersion = 1
  private static let nodeIDKey = "co.xallet.link.node-id"

  private var state = "stopped"
  private var lastError: String?

  public func definition() -> ModuleDefinition {
    Name("XalletLinkEngine")

    Function("isSupported") {
      true
    }

    AsyncFunction("start") {
      (protocolVersion: Int, requestedNodeID: String?, _: String?) throws -> [String: Any?] in
      guard protocolVersion == Self.protocolVersion else {
        throw LinkEngineException.unsupportedProtocol(protocolVersion)
      }

      self.state = "starting"
      let nodeID = self.resolveNodeID(requestedNodeID)
      self.state = "running"
      self.lastError = nil
      return self.snapshot(nodeID)
    }

    AsyncFunction("stop") { () -> [String: Any?] in
      self.state = "stopped"
      self.lastError = nil
      return self.snapshot(self.resolveNodeID(nil))
    }

    AsyncFunction("getSnapshot") { () -> [String: Any?] in
      self.snapshot(self.resolveNodeID(nil))
    }

    OnDestroy {
      self.state = "stopped"
    }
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

