package co.xallet.link

import android.graphics.Color
import android.inputmethodservice.InputMethodService
import android.os.Build
import android.view.Gravity
import android.view.View
import android.view.inputmethod.InputMethodManager
import android.widget.Button
import android.widget.LinearLayout
import android.widget.Toast
import java.time.Instant
import java.util.UUID

class XalletKeyboardService : InputMethodService() {
  private var uppercase = false

  override fun onCreateInputView(): View {
    val root = LinearLayout(this).apply {
      orientation = LinearLayout.VERTICAL
      setBackgroundColor(Color.rgb(18, 28, 40))
      setPadding(dp(4), dp(6), dp(4), dp(6))
    }
    root.addView(row(
      actionKey("Save selection") { saveSelection() },
      actionKey("Next keyboard") { nextKeyboard() },
    ))
    root.addView(letterRow("qwertyuiop"))
    root.addView(letterRow("asdfghjkl"))
    root.addView(row(
      actionKey("Shift") {
        uppercase = !uppercase
        setInputView(onCreateInputView())
      },
      *"zxcvbnm".map(::letterKey).toTypedArray(),
      actionKey("⌫") { currentInputConnection?.deleteSurroundingText(1, 0) },
    ))
    root.addView(row(
      actionKey("Space") { currentInputConnection?.commitText(" ", 1) },
      actionKey("Return") {
        if (!sendDefaultEditorAction(true)) currentInputConnection?.commitText("\n", 1)
      },
    ))
    return root
  }

  private fun saveSelection() {
    val selection = currentInputConnection
      ?.getSelectedText(0)
      ?.toString()
      ?.takeIf { it.isNotBlank() }
    if (selection == null) {
      Toast.makeText(this, "Select text first", Toast.LENGTH_SHORT).show()
      return
    }

    val seed = UUID.randomUUID().toString()
    XalletCapabilityInbox.enqueue(
      applicationContext,
      capability = "device.keyboard",
      kind = "keyboard.selection.saved",
      source = "android.ime",
      payload = mapOf(
        "action" to "save-selection",
        "text" to selection,
      ),
      idempotencyKey = "android-keyboard-$seed",
      createdAt = Instant.now().toString(),
    )
    Toast.makeText(this, "Saved to Xallet", Toast.LENGTH_SHORT).show()
  }

  private fun nextKeyboard() {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P && switchToNextInputMethod(false)) return
    (getSystemService(INPUT_METHOD_SERVICE) as InputMethodManager).showInputMethodPicker()
  }

  private fun letterRow(letters: String) =
    row(*letters.map(::letterKey).toTypedArray())

  private fun letterKey(character: Char) =
    key(if (uppercase) character.uppercase() else character.toString()) {
      currentInputConnection?.commitText(
        if (uppercase) character.uppercase() else character.toString(),
        1,
      )
    }

  private fun actionKey(label: String, action: () -> Unit) = key(label, 1.5f, action)

  private fun key(label: String, weight: Float = 1f, action: () -> Unit) =
    Button(this).apply {
      text = label
      textSize = 13f
      isAllCaps = false
      setTextColor(Color.WHITE)
      setPadding(0, 0, 0, 0)
      setOnClickListener { action() }
      layoutParams = LinearLayout.LayoutParams(0, dp(48), weight).apply {
        marginStart = dp(2)
        marginEnd = dp(2)
      }
    }

  private fun row(vararg keys: View) =
    LinearLayout(this).apply {
      gravity = Gravity.CENTER
      orientation = LinearLayout.HORIZONTAL
      keys.forEach(::addView)
    }

  private fun dp(value: Int) = (value * resources.displayMetrics.density).toInt()
}
