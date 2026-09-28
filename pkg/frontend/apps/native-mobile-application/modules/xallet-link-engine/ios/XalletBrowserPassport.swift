import ExpoModulesCore
import Foundation
import UIKit

#if canImport(BrowserKit)
import BrowserKit
#endif

final class XalletBrowserPassport {
  static let shared = XalletBrowserPassport()

  private init() {}

  func status() -> [String: Any] {
    #if canImport(BrowserKit)
    if #available(iOS 18.4, *) {
      let enabled = Bundle.main.object(
        forInfoDictionaryKey: "XalletBrowserPassportEnabled"
      ) as? Bool == true
      let reason: Any = enabled
        ? NSNull()
        : "BrowserKit is available, but Xallet must first ship the required browser experience and receive Apple's managed default-browser entitlement."
      return [
        "supported": enabled,
        "frameworkAvailable": true,
        "platform": "ios",
        "minimumVersion": "18.4",
        "reason": reason,
      ]
    }
    #endif
    return [
      "supported": false,
      "frameworkAvailable": false,
      "platform": "ios",
      "minimumVersion": "18.4",
      "reason": "Browser Passport requires iOS 18.4 or later and an SDK that includes BrowserKit.",
    ]
  }

  @MainActor
  func requestImport() async throws -> [String: Any] {
    guard status()["supported"] as? Bool == true else {
      throw XalletBrowserPassportError.unsupported
    }
    #if canImport(BrowserKit)
    if #available(iOS 18.4, *) {
      let manager = BEBrowserDataImportManager(scene: activeScene())
      let options = try await manager.requestImport(
        for: BEImportMetadata(supportForImportFromFiles: false)
      )
      if options.importFromFiles {
        return ["state": "file-import-selected"]
      }
      return ["state": "awaiting-system-transfer"]
    }
    #endif
    throw XalletBrowserPassportError.unsupported
  }

  func handle(_ userActivity: NSUserActivity) -> Bool {
    guard status()["supported"] as? Bool == true else { return false }
    #if canImport(BrowserKit)
    if #available(iOS 18.4, *),
       userActivity.activityType == BEBrowserDataImportManager.userActivityType,
       let token = userActivity.userInfo?[BEBrowserDataImportManager.importTokenUserInfoKey] as? UUID {
      Task { @MainActor in
        await receiveImport(token: token)
      }
      return true
    }
    #endif
    return false
  }

  #if canImport(BrowserKit)
  @available(iOS 18.4, *)
  @MainActor
  private func receiveImport(token: UUID) async {
    do {
      let manager = BEBrowserDataImportManager(scene: activeScene())
      let importedAt = ISO8601DateFormatter().string(from: Date())
      var records: [[String: Any]] = []
      for try await item in manager.importBrowserData(token: token) {
        if let record = normalize(item, importedAt: importedAt) {
          records.append(record)
        }
      }
      let snapshot = try XalletBrowserPassportStore.merge(records)
      let event = try XalletCapabilityInbox.enqueue(
        capability: "device.browser-passport",
        kind: "browser-passport.import.completed",
        source: "ios.browserkit",
        payload: [
          "importedCount": records.count,
          "passport": snapshot,
        ],
        idempotencyKey: "browser-passport-import-\(token.uuidString.lowercased())",
        createdAt: importedAt
      )
      NotificationCenter.default.post(
        name: .xalletBrowserPassportCapabilityEvent,
        object: nil,
        userInfo: event
      )
    } catch {
      let event = try? XalletCapabilityInbox.enqueue(
        capability: "device.browser-passport",
        kind: "browser-passport.import.failed",
        source: "ios.browserkit",
        payload: ["message": error.localizedDescription],
        idempotencyKey: "browser-passport-import-failed-\(token.uuidString.lowercased())"
      )
      if let event {
        NotificationCenter.default.post(
          name: .xalletBrowserPassportCapabilityEvent,
          object: nil,
          userInfo: event
        )
      }
    }
  }

  @available(iOS 18.4, *)
  private func normalize(_ item: BEBrowserData, importedAt: String) -> [String: Any]? {
    var source: [String: Any] = [:]
    source["sourceApplicationBundleIdentifier"] = item.sourceApplicationBundleIdentifier
    source["sourceApplicationLocalizedName"] = item.sourceApplicationLocalizedName

    if let bookmark = item as? BEBrowserDataBookmark {
      var data: [String: Any] = [
        "isFolder": bookmark.isFolder,
        "identifier": bookmark.identifier,
      ]
      data["title"] = bookmark.title
      data["url"] = bookmark.url?.absoluteString
      data["parentIdentifier"] = bookmark.parentIdentifier
      return record(
        kind: "bookmark",
        stableComponents: [bookmark.identifier],
        data: data,
        source: source,
        importedAt: importedAt
      )
    }
    if let visit = item as? BEBrowserDataHistoryVisit {
      var data: [String: Any] = [
        "url": visit.url.absoluteString,
        "dateOfLastVisit": iso(visit.dateOfLastVisit),
        "loadedSuccessfully": visit.loadedSuccessfully,
        "httpGet": visit.httpGet,
        "visitCount": visit.visitCount,
      ]
      data["title"] = visit.title
      data["redirectSourceURL"] = visit.redirectSourceURL?.absoluteString
      data["redirectSourceDateOfVisit"] = visit.redirectSourceDateOfVisit.map(iso)
      data["redirectDestinationURL"] = visit.redirectDestinationURL?.absoluteString
      data["redirectDestinationDateOfVisit"] = visit.redirectDestinationDateOfVisit.map(iso)
      return record(
        kind: "history",
        stableComponents: [visit.url.absoluteString, iso(visit.dateOfLastVisit)],
        data: data,
        source: source,
        importedAt: importedAt
      )
    }
    if let reading = item as? BEBrowserDataReadingListItem {
      var data: [String: Any] = [
        "url": reading.url.absoluteString,
      ]
      data["title"] = reading.title
      data["dateOfLastVisit"] = reading.dateOfLastVisit.map(iso)
      return record(
        kind: "reading-list",
        stableComponents: [reading.url.absoluteString],
        data: data,
        source: source,
        importedAt: importedAt
      )
    }
    if let browserExtension = item as? BEBrowserDataExtension {
      let data: [String: Any] = [
        "displayName": browserExtension.displayName,
        "developerName": browserExtension.developerName,
        "identifier": browserExtension.identifier,
        "storeIdentifier": browserExtension.storeIdentifier,
      ]
      return record(
        kind: "extension",
        stableComponents: [browserExtension.identifier],
        data: data,
        source: source,
        importedAt: importedAt
      )
    }
    return nil
  }
  #endif

  private func record(
    kind: String,
    stableComponents: [String],
    data: [String: Any],
    source: [String: Any],
    importedAt: String
  ) -> [String: Any] {
    var result: [String: Any] = [
      "version": 1,
      "id": XalletBrowserPassportStore.stableID(kind: kind, components: stableComponents),
      "kind": kind,
      "importedAt": importedAt,
      "data": data.compactMapValues { value -> Any? in
        if value is NSNull { return nil }
        return value
      },
    ]
    for (key, value) in source where !(value is NSNull) {
      result[key] = value
    }
    return result
  }

  private func iso(_ date: Date) -> String {
    ISO8601DateFormatter().string(from: date)
  }

  @MainActor
  private func activeScene() -> UIWindowScene? {
    UIApplication.shared.connectedScenes
      .compactMap { $0 as? UIWindowScene }
      .first { $0.activationState == .foregroundActive }
      ?? UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
  }
}

public final class XalletBrowserPassportAppDelegateSubscriber: ExpoAppDelegateSubscriber {
  public func application(
    _ application: UIApplication,
    continue userActivity: NSUserActivity,
    restorationHandler: @escaping ([any UIUserActivityRestoring]?) -> Void
  ) -> Bool {
    if XalletBrowserPassport.shared.handle(userActivity) {
      return true
    }
    if userActivity.activityType == NSUserActivityTypeBrowsingWeb,
       let url = userActivity.webpageURL {
      return XalletBrowserWorkspace.capture(url)
    }
    return false
  }

  public func application(
    _ application: UIApplication,
    open url: URL,
    options: [UIApplication.OpenURLOptionsKey: Any] = [:]
  ) -> Bool {
    XalletBrowserWorkspace.capture(url)
  }
}

extension Notification.Name {
  static let xalletBrowserPassportCapabilityEvent = Notification.Name(
    "co.xallet.browser-passport.capability-event"
  )
}

enum XalletBrowserPassportError: Error, LocalizedError {
  case unsupported

  var errorDescription: String? {
    "Browser Passport requires iOS 18.4 or later and a build that includes BrowserKit."
  }
}
