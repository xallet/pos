import CryptoKit
import Foundation
import Security

enum XalletBrowserPassportStore {
  private static let keychainService = "co.xallet.browser-passport.store"
  private static let keychainAccount = "aes-gcm.v1"
  private static let maximumRecords = 20_000
  private static let lock = NSLock()

  static func merge(_ imported: [[String: Any]]) throws -> [String: Any] {
    lock.lock()
    defer { lock.unlock() }

    var records = try readUnlocked()
    var byID: [String: [String: Any]] = [:]
    for record in records {
      guard let id = record["id"] as? String else { continue }
      byID[id] = record
    }
    for record in imported {
      guard let id = record["id"] as? String else { continue }
      byID[id] = record
    }
    records = Array(byID.values)
      .sorted { importedDate($0) > importedDate($1) }
    if records.count > maximumRecords {
      records = Array(records.prefix(maximumRecords))
    }
    try writeUnlocked(records)
    return snapshotUnlocked(records)
  }

  static func snapshot() throws -> [String: Any] {
    lock.lock()
    defer { lock.unlock() }
    return snapshotUnlocked(try readUnlocked())
  }

  static func list(kind: String?, limit: Int) throws -> [[String: Any]] {
    lock.lock()
    defer { lock.unlock() }
    let records = try readUnlocked()
      .filter { kind == nil || ($0["kind"] as? String) == kind }
      .sorted { importedDate($0) > importedDate($1) }
    return Array(records.prefix(max(1, min(limit, 250))))
  }

  static func stableID(kind: String, components: [String]) -> String {
    let value = ([kind] + components).joined(separator: "\n")
    return SHA256.hash(data: Data(value.utf8)).map { String(format: "%02x", $0) }.joined()
  }

  private static func snapshotUnlocked(_ records: [[String: Any]]) -> [String: Any] {
    var counts = ["bookmark": 0, "history": 0, "reading-list": 0, "extension": 0]
    var sources = Set<String>()
    var lastImportedAt: String?
    for record in records {
      if let kind = record["kind"] as? String {
        counts[kind, default: 0] += 1
      }
      if let source = record["sourceApplicationLocalizedName"] as? String, !source.isEmpty {
        sources.insert(source)
      }
      if let date = record["importedAt"] as? String,
         lastImportedAt == nil || date > lastImportedAt! {
        lastImportedAt = date
      }
    }
    return [
      "version": 1,
      "total": records.count,
      "counts": counts,
      "sources": sources.sorted(),
      "lastImportedAt": lastImportedAt as Any,
      "storage": "app-group-aes-gcm-keychain-device-only",
    ]
  }

  private static func importedDate(_ record: [String: Any]) -> String {
    record["importedAt"] as? String ?? ""
  }

  private static func readUnlocked() throws -> [[String: Any]] {
    let url = try storeURL()
    guard FileManager.default.fileExists(atPath: url.path) else { return [] }
    let combined = try Data(contentsOf: url)
    let sealed = try AES.GCM.SealedBox(combined: combined)
    let cleartext = try AES.GCM.open(sealed, using: try encryptionKey())
    guard let records = try JSONSerialization.jsonObject(with: cleartext) as? [[String: Any]] else {
      throw XalletBrowserPassportStoreError.invalidStore
    }
    return records
  }

  private static func writeUnlocked(_ records: [[String: Any]]) throws {
    let cleartext = try JSONSerialization.data(withJSONObject: records, options: [.sortedKeys])
    let sealed = try AES.GCM.seal(cleartext, using: try encryptionKey())
    guard let combined = sealed.combined else {
      throw XalletBrowserPassportStoreError.invalidStore
    }
    let url = try storeURL()
    try FileManager.default.createDirectory(
      at: url.deletingLastPathComponent(),
      withIntermediateDirectories: true
    )
    try combined.write(to: url, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
  }

  private static func storeURL() throws -> URL {
    let identifier = try XalletCapabilityInbox.appGroupIdentifier()
    guard let container = FileManager.default.containerURL(
      forSecurityApplicationGroupIdentifier: identifier
    ) else {
      throw XalletBrowserPassportStoreError.unavailableAppGroup(identifier)
    }
    return container
      .appendingPathComponent("BrowserPassport", isDirectory: true)
      .appendingPathComponent("passport-v1.sealed", isDirectory: false)
  }

  private static func encryptionKey() throws -> SymmetricKey {
    let query: [String: Any] = [
      kSecClass as String: kSecClassGenericPassword,
      kSecAttrService as String: keychainService,
      kSecAttrAccount as String: keychainAccount,
      kSecReturnData as String: true,
      kSecMatchLimit as String: kSecMatchLimitOne,
    ]
    var result: CFTypeRef?
    let status = SecItemCopyMatching(query as CFDictionary, &result)
    if status == errSecSuccess, let data = result as? Data {
      return SymmetricKey(data: data)
    }
    guard status == errSecItemNotFound else {
      throw XalletBrowserPassportStoreError.keychain(status)
    }

    let data = Data((0..<32).map { _ in UInt8.random(in: .min ... .max) })
    let attributes: [String: Any] = [
      kSecClass as String: kSecClassGenericPassword,
      kSecAttrService as String: keychainService,
      kSecAttrAccount as String: keychainAccount,
      kSecValueData as String: data,
      kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
    ]
    let addStatus = SecItemAdd(attributes as CFDictionary, nil)
    guard addStatus == errSecSuccess else {
      throw XalletBrowserPassportStoreError.keychain(addStatus)
    }
    return SymmetricKey(data: data)
  }
}

enum XalletBrowserPassportStoreError: Error, LocalizedError {
  case invalidStore
  case unavailableAppGroup(String)
  case keychain(OSStatus)

  var errorDescription: String? {
    switch self {
    case .invalidStore:
      return "The encrypted Browser Passport store is invalid."
    case .unavailableAppGroup(let identifier):
      return "The Xallet App Group \(identifier) is unavailable."
    case .keychain(let status):
      return "The Browser Passport Keychain operation failed: \(status)"
    }
  }
}
