import ExpoModulesCore
import Foundation
import UIKit
@preconcurrency import WebKit

public final class XalletBrowserView: ExpoView, WKNavigationDelegate, WKUIDelegate {
  let onStateChange = EventDispatcher()

  private let webView: WKWebView
  private var lastRequestedURL: String?
  private var lastCommandID = -1
  private var progressObservation: NSKeyValueObservation?

  public required init(appContext: AppContext? = nil) {
    let configuration = WKWebViewConfiguration()
    configuration.websiteDataStore = .default()
    configuration.preferences.javaScriptCanOpenWindowsAutomatically = false
    webView = WKWebView(frame: .zero, configuration: configuration)
    super.init(appContext: appContext)

    clipsToBounds = true
    webView.navigationDelegate = self
    webView.uiDelegate = self
    webView.allowsBackForwardNavigationGestures = true
    webView.allowsLinkPreview = true
    addSubview(webView)

    progressObservation = webView.observe(\.estimatedProgress, options: [.new]) { [weak self] _, _ in
      DispatchQueue.main.async { self?.emitState() }
    }
  }

  deinit {
    progressObservation?.invalidate()
  }

  public override func layoutSubviews() {
    super.layoutSubviews()
    webView.frame = bounds
  }

  func load(_ value: String?) {
    guard let value, value != lastRequestedURL, let url = browserURL(value) else { return }
    lastRequestedURL = value
    webView.load(URLRequest(url: url))
  }

  func apply(command: [String: Any]?) {
    guard
      let command,
      let id = command["id"] as? Int,
      id != lastCommandID,
      let action = command["action"] as? String
    else { return }
    lastCommandID = id
    switch action {
    case "back" where webView.canGoBack:
      webView.goBack()
    case "forward" where webView.canGoForward:
      webView.goForward()
    case "reload":
      webView.reload()
    case "stop":
      webView.stopLoading()
    default:
      break
    }
  }

  public func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) {
    emitState()
  }

  public func webView(_ webView: WKWebView, didCommit navigation: WKNavigation!) {
    emitState()
  }

  public func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
    emitState()
    persistVisit()
  }

  public func webView(
    _ webView: WKWebView,
    didFail navigation: WKNavigation!,
    withError error: Error
  ) {
    emitState(error: error.localizedDescription)
  }

  public func webView(
    _ webView: WKWebView,
    didFailProvisionalNavigation navigation: WKNavigation!,
    withError error: Error
  ) {
    emitState(error: error.localizedDescription)
  }

  public func webView(
    _ webView: WKWebView,
    decidePolicyFor navigationAction: WKNavigationAction,
    decisionHandler: @escaping (WKNavigationActionPolicy) -> Void
  ) {
    guard let url = navigationAction.request.url else {
      decisionHandler(.cancel)
      return
    }
    let scheme = url.scheme?.lowercased()
    if scheme == "http" || scheme == "https" || scheme == "about" {
      decisionHandler(.allow)
      return
    }
    if navigationAction.navigationType == .linkActivated {
      UIApplication.shared.open(url)
    }
    decisionHandler(.cancel)
  }

  public func webView(
    _ webView: WKWebView,
    createWebViewWith configuration: WKWebViewConfiguration,
    for navigationAction: WKNavigationAction,
    windowFeatures: WKWindowFeatures
  ) -> WKWebView? {
    if navigationAction.targetFrame == nil, let url = navigationAction.request.url {
      webView.load(URLRequest(url: url))
    }
    return nil
  }

  private func emitState(error: String? = nil) {
    var payload: [String: Any] = [
      "url": webView.url?.absoluteString ?? "",
      "title": webView.title ?? "",
      "loading": webView.isLoading,
      "progress": webView.estimatedProgress,
      "canGoBack": webView.canGoBack,
      "canGoForward": webView.canGoForward,
    ]
    payload["error"] = error
    onStateChange(payload)
  }

  private func persistVisit() {
    guard let url = webView.url, ["http", "https"].contains(url.scheme?.lowercased() ?? "") else {
      return
    }
    let date = ISO8601DateFormatter().string(from: Date())
    let record: [String: Any] = [
      "version": 1,
      "id": XalletBrowserPassportStore.stableID(
        kind: "history",
        components: [url.absoluteString, date]
      ),
      "kind": "history",
      "importedAt": date,
      "sourceApplicationBundleIdentifier": Bundle.main.bundleIdentifier ?? "co.xallet.mobile",
      "sourceApplicationLocalizedName": Bundle.main.object(
        forInfoDictionaryKey: "CFBundleDisplayName"
      ) as? String ?? "Xallet",
      "data": [
        "url": url.absoluteString,
        "title": webView.title ?? "",
        "dateOfLastVisit": date,
        "loadedSuccessfully": true,
        "httpGet": true,
        "visitCount": 1,
      ],
    ]
    _ = try? XalletBrowserPassportStore.merge([record])
  }

  private func browserURL(_ value: String) -> URL? {
    guard let url = URL(string: value), let scheme = url.scheme?.lowercased() else { return nil }
    return ["http", "https", "about"].contains(scheme) ? url : nil
  }
}

enum XalletBrowserWorkspace {
  private static let pendingURLKey = "co.xallet.browser-workspace.pending-url"

  static func capture(_ url: URL) -> Bool {
    guard ["http", "https"].contains(url.scheme?.lowercased() ?? "") else { return false }
    UserDefaults.standard.set(url.absoluteString, forKey: pendingURLKey)
    NotificationCenter.default.post(
      name: .xalletBrowserOpenURL,
      object: nil,
      userInfo: ["url": url.absoluteString]
    )
    return true
  }

  static func takePendingURL() -> String? {
    let url = UserDefaults.standard.string(forKey: pendingURLKey)
    UserDefaults.standard.removeObject(forKey: pendingURLKey)
    return url
  }

  static func saveBookmark(url: String, title: String?) throws -> [String: Any] {
    guard let parsed = URL(string: url), ["http", "https"].contains(parsed.scheme?.lowercased() ?? "") else {
      throw XalletBrowserWorkspaceError.invalidURL
    }
    let date = ISO8601DateFormatter().string(from: Date())
    let bookmarkTitle = title.flatMap { $0.isEmpty ? nil : $0 }
      ?? parsed.host
      ?? parsed.absoluteString
    let record: [String: Any] = [
      "version": 1,
      "id": XalletBrowserPassportStore.stableID(kind: "bookmark", components: [parsed.absoluteString]),
      "kind": "bookmark",
      "importedAt": date,
      "sourceApplicationBundleIdentifier": Bundle.main.bundleIdentifier ?? "co.xallet.mobile",
      "sourceApplicationLocalizedName": Bundle.main.object(
        forInfoDictionaryKey: "CFBundleDisplayName"
      ) as? String ?? "Xallet",
      "data": [
        "isFolder": false,
        "identifier": XalletBrowserPassportStore.stableID(
          kind: "bookmark",
          components: [parsed.absoluteString]
        ),
        "title": bookmarkTitle,
        "url": parsed.absoluteString,
      ],
    ]
    return try XalletBrowserPassportStore.merge([record])
  }
}

extension Notification.Name {
  static let xalletBrowserOpenURL = Notification.Name("co.xallet.browser-workspace.open-url")
}

enum XalletBrowserWorkspaceError: Error, LocalizedError {
  case invalidURL

  var errorDescription: String? {
    "Enter a valid HTTP or HTTPS address."
  }
}
