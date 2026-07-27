import UIKit

final class KeyboardViewController: UIInputViewController {
  private var uppercase = false
  private let statusButton = UIButton(type: .system)

  override func viewDidLoad() {
    super.viewDidLoad()
    rebuildKeyboard()
  }

  private func rebuildKeyboard() {
    view.subviews.forEach { $0.removeFromSuperview() }
    view.backgroundColor = UIColor(red: 18 / 255, green: 28 / 255, blue: 40 / 255, alpha: 1)

    let keyboard = UIStackView()
    keyboard.axis = .vertical
    keyboard.distribution = .fillEqually
    keyboard.spacing = 4
    keyboard.translatesAutoresizingMaskIntoConstraints = false
    view.addSubview(keyboard)
    NSLayoutConstraint.activate([
      keyboard.leadingAnchor.constraint(equalTo: view.leadingAnchor, constant: 4),
      keyboard.trailingAnchor.constraint(equalTo: view.trailingAnchor, constant: -4),
      keyboard.topAnchor.constraint(equalTo: view.topAnchor, constant: 6),
      keyboard.bottomAnchor.constraint(equalTo: view.bottomAnchor, constant: -6),
      view.heightAnchor.constraint(equalToConstant: 260),
    ])

    statusButton.setTitle("Save selection", for: .normal)
    statusButton.addTarget(self, action: #selector(saveSelection), for: .touchUpInside)
    keyboard.addArrangedSubview(row([
      statusButton,
      actionKey("Next keyboard", action: #selector(nextKeyboard)),
    ]))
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
    guard let selection = textDocumentProxy.selectedText, !selection.isEmpty else {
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
