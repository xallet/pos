import UIKit
import UniformTypeIdentifiers

final class ShareViewController: UIViewController {
  private let statusLabel = UILabel()

  override func viewDidLoad() {
    super.viewDidLoad()
    view.backgroundColor = .systemBackground
    statusLabel.font = .preferredFont(forTextStyle: .headline)
    statusLabel.text = "Saving to Xallet…"
    statusLabel.textAlignment = .center
    statusLabel.translatesAutoresizingMaskIntoConstraints = false
    view.addSubview(statusLabel)
    NSLayoutConstraint.activate([
      statusLabel.leadingAnchor.constraint(equalTo: view.leadingAnchor, constant: 24),
      statusLabel.trailingAnchor.constraint(equalTo: view.trailingAnchor, constant: -24),
      statusLabel.centerYAnchor.constraint(equalTo: view.centerYAnchor),
    ])
    capture()
  }

  private func capture() {
    let eventID = UUID().uuidString
    let providers = extensionContext?.inputItems
      .compactMap { $0 as? NSExtensionItem }
      .flatMap { $0.attachments ?? [] } ?? []
    let group = DispatchGroup()
    let lock = NSLock()
    var texts: [String] = []
    var urls: [String] = []
    var attachments: [[String: Any]] = []

    for (index, provider) in providers.enumerated() {
      if provider.hasItemConformingToTypeIdentifier(UTType.plainText.identifier) {
        group.enter()
        provider.loadItem(forTypeIdentifier: UTType.plainText.identifier) { item, _ in
          defer { group.leave() }
          let text = item as? String ?? (item as? NSAttributedString)?.string
          if let text {
            lock.lock(); texts.append(text); lock.unlock()
          }
        }
      } else if provider.hasItemConformingToTypeIdentifier(UTType.url.identifier) {
        group.enter()
        provider.loadItem(forTypeIdentifier: UTType.url.identifier) { item, _ in
          defer { group.leave() }
          if let url = item as? URL {
            lock.lock(); urls.append(url.absoluteString); lock.unlock()
          }
        }
      } else if let typeIdentifier = provider.registeredTypeIdentifiers.first {
        group.enter()
        provider.loadFileRepresentation(forTypeIdentifier: typeIdentifier) { source, _ in
          defer { group.leave() }
          guard let source,
                let directory = try? XalletExtensionInbox.attachmentDirectory(eventID: eventID)
          else { return }
          let preferredName = provider.suggestedName ?? source.lastPathComponent
          let safeName = preferredName.replacingOccurrences(
            of: "[^A-Za-z0-9._-]",
            with: "_",
            options: .regularExpression
          )
          let target = directory.appendingPathComponent("\(index)-\(safeName)")
          do {
            if FileManager.default.fileExists(atPath: target.path) {
              try FileManager.default.removeItem(at: target)
            }
            try FileManager.default.copyItem(at: source, to: target)
            let size = (try? target.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
            lock.lock()
            attachments.append([
              "name": preferredName,
              "mimeType": UTType(typeIdentifier)?.preferredMIMEType ?? "application/octet-stream",
              "path": target.path,
              "size": size,
            ])
            lock.unlock()
          } catch {}
        }
      }
    }

    group.notify(queue: .main) {
      var payload: [String: Any] = ["attachments": attachments]
      if !texts.isEmpty { payload["text"] = texts.joined(separator: "\n") }
      if !urls.isEmpty { payload["urls"] = urls }
      do {
        try XalletExtensionInbox.enqueue(
          payload: payload,
          idempotencyKey: "ios-share-\(eventID)"
        )
        self.statusLabel.text = "Saved to Xallet"
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.45) {
          self.extensionContext?.completeRequest(returningItems: nil)
        }
      } catch {
        self.statusLabel.text = "Could not save this item"
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.2) {
          self.extensionContext?.cancelRequest(withError: error)
        }
      }
    }
  }
}
