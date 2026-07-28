import UIKit

final class KeyboardViewController: UIInputViewController {
  private var uppercase = false
  private let statusButton = UIButton(type: .system)
  private var keyboardHeightConstraint: NSLayoutConstraint?

  override func viewDidLoad() {
    super.viewDidLoad()
    rebuildKeyboard()
  }

  override func viewWillAppear(_ animated: Bool) {
    super.viewWillAppear(animated)
    rebuildKeyboard()
  }

  private func rebuildKeyboard() {
    keyboardHeightConstraint?.isActive = false
    view.subviews.forEach { $0.removeFromSuperview() }
    view.backgroundColor = UIColor(red: 18 / 255, green: 28 / 255, blue: 40 / 255, alpha: 1)

    let keyboard = UIStackView()
    keyboard.axis = .vertical
    keyboard.distribution = .fillEqually
    keyboard.spacing = 4
    keyboard.translatesAutoresizingMaskIntoConstraints = false
    view.addSubview(keyboard)
    let projectedActions = XalletKeyboardInbox.projectedActions()
    let heightConstraint = view.heightAnchor.constraint(
      equalToConstant: projectedActions.isEmpty ? 260 : 306
    )
    keyboardHeightConstraint = heightConstraint
    NSLayoutConstraint.activate([
      keyboard.leadingAnchor.constraint(equalTo: view.leadingAnchor, constant: 4),
      keyboard.trailingAnchor.constraint(equalTo: view.trailingAnchor, constant: -4),
      keyboard.topAnchor.constraint(equalTo: view.topAnchor, constant: 6),
      keyboard.bottomAnchor.constraint(equalTo: view.bottomAnchor, constant: -6),
      heightConstraint,
    ])

    statusButton.removeTarget(nil, action: nil, for: .allEvents)
    statusButton.setTitle("Save selection", for: .normal)
    statusButton.addTarget(self, action: #selector(saveSelection), for: .touchUpInside)
    keyboard.addArrangedSubview(row([
      statusButton,
      actionKey("Next keyboard", action: #selector(nextKeyboard)),
    ]))
    if !projectedActions.isEmpty {
      keyboard.addArrangedSubview(extensionActionBar(projectedActions))
    }
    keyboard.addArrangedSubview(letterRow("qwertyuiop"))
    keyboard.addArrangedSubview(letterRow("asdfghjkl"))
    keyboard.addArrangedSubview(row(
      [actionKey("Shift", action: #selector(toggleShift))]
        + "zxcvbnm".map(letterKey)
        + [actionKey("⌫", action: #selector(deleteBackward))]
    ))
    keyboard.addArrangedSubview(row([
      textKey("Space", text: " "),
      actionKey("Return", action: #selector(insertReturn)),
    ]))
  }

  private func extensionActionBar(_ actions: [ProjectedKeyboardAction]) -> UIView {
    let scrollView = UIScrollView()
    scrollView.showsHorizontalScrollIndicator = false

    let actionStack = UIStackView()
    actionStack.axis = .horizontal
    actionStack.spacing = 4
    actionStack.translatesAutoresizingMaskIntoConstraints = false
    scrollView.addSubview(actionStack)

    for action in actions {
      let button = key(action.label)
      button.addAction(UIAction { [weak self] _ in
        self?.execute(action)
      }, for: .touchUpInside)
      actionStack.addArrangedSubview(button)
      button.widthAnchor.constraint(greaterThanOrEqualToConstant: 104).isActive = true
    }

    NSLayoutConstraint.activate([
      actionStack.leadingAnchor.constraint(equalTo: scrollView.contentLayoutGuide.leadingAnchor),
      actionStack.trailingAnchor.constraint(equalTo: scrollView.contentLayoutGuide.trailingAnchor),
      actionStack.topAnchor.constraint(equalTo: scrollView.contentLayoutGuide.topAnchor),
      actionStack.bottomAnchor.constraint(equalTo: scrollView.contentLayoutGuide.bottomAnchor),
      actionStack.heightAnchor.constraint(equalTo: scrollView.frameLayoutGuide.heightAnchor),
    ])
    return scrollView
  }

  private func execute(_ action: ProjectedKeyboardAction) {
    switch action.handler.type {
    case "transform":
      guard let selection = selectedText() else {
        showStatus("Select text first")
        return
      }
      let transformed: String
      switch action.handler.transform {
      case "uppercase":
        transformed = selection.uppercased()
      case "lowercase":
        transformed = selection.lowercased()
      case "titlecase":
        transformed = selection.capitalized
      default:
        showStatus("Update Xallet")
        return
      }
      textDocumentProxy.insertText(transformed)
    case "template":
      textDocumentProxy.insertText(action.handler.template ?? "")
    case "app-intent":
      let selection = selectedText()
      if action.input == "selection", selection == nil {
        showStatus("Select text first")
        return
      }
      do {
        try XalletKeyboardInbox.enqueueAppIntent(action, selection: selection)
        showStatus("Open Xallet")
      } catch {
        showStatus("Enable Full Access")
      }
    default:
      showStatus("Update Xallet")
    }
  }

  private func selectedText() -> String? {
    guard let rawSelection = textDocumentProxy.selectedText else {
      return nil
    }
    guard !rawSelection.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
      return nil
    }
    return rawSelection
  }

  private func letterRow(_ letters: String) -> UIStackView {
    row(letters.map(letterKey))
  }

  private func letterKey(_ character: Character) -> UIButton {
    let value = uppercase ? String(character).uppercased() : String(character)
    return textKey(value, text: value)
  }

  private func textKey(_ title: String, text: String) -> UIButton {
    let button = key(title)
    button.addAction(UIAction { [weak self] _ in
      self?.textDocumentProxy.insertText(text)
    }, for: .touchUpInside)
    return button
  }

  private func actionKey(_ title: String, action: Selector) -> UIButton {
    let button = key(title)
    button.addTarget(self, action: action, for: .touchUpInside)
    return button
  }

  private func key(_ title: String) -> UIButton {
    var configuration = UIButton.Configuration.filled()
    configuration.title = title
    configuration.baseBackgroundColor = UIColor(red: 36 / 255, green: 52 / 255, blue: 70 / 255, alpha: 1)
    configuration.baseForegroundColor = .white
    configuration.cornerStyle = .small
    return UIButton(configuration: configuration)
  }

  private func row(_ keys: [UIButton]) -> UIStackView {
    let row = UIStackView(arrangedSubviews: keys)
    row.axis = .horizontal
    row.distribution = .fillEqually
    row.spacing = 4
    return row
  }

  @objc private func saveSelection() {
    guard let selection = selectedText() else {
      showStatus("Select text first")
      return
    }
    do {
      try XalletKeyboardInbox.saveSelection(selection)
      showStatus("Saved to Xallet")
    } catch {
      showStatus("Enable Full Access")
    }
  }

  @objc private func nextKeyboard() {
    advanceToNextInputMode()
  }

  @objc private func toggleShift() {
    uppercase.toggle()
    rebuildKeyboard()
  }

  @objc private func deleteBackward() {
    textDocumentProxy.deleteBackward()
  }

  @objc private func insertReturn() {
    textDocumentProxy.insertText("\n")
  }

  private func showStatus(_ title: String) {
    statusButton.setTitle(title, for: .normal)
    DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { [weak self] in
      self?.statusButton.setTitle("Save selection", for: .normal)
    }
  }
}
