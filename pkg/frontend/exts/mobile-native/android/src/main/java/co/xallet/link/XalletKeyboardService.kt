package co.xallet.link

import android.graphics.Color
import android.content.Context
import android.content.Intent
import android.inputmethodservice.InputMethodService
import android.os.Build
import android.view.inputmethod.EditorInfo
import android.view.Gravity
import android.view.View
import android.view.inputmethod.InputMethodManager
import android.widget.Button
import android.widget.HorizontalScrollView
import android.widget.LinearLayout
import android.widget.Toast
import java.time.Instant
import java.util.Locale
import java.util.UUID
import org.json.JSONObject

class XalletKeyboardService : InputMethodService() {
  companion object {
    private const val PREFERENCES = "xallet_link_engine"
    private const val KEYBOARD_PROJECTION = "keyboard_projection_v1"
  }

  private var uppercase = false

  override fun onStartInputView(info: EditorInfo?, restarting: Boolean) {
    super.onStartInputView(info, restarting)
    setInputView(onCreateInputView())
  }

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
    projectedActions().takeIf { it.isNotEmpty() }?.let { actions ->
      root.addView(actionBar(actions))
    }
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

  private fun actionBar(actions: List<ProjectedKeyboardAction>) =
    HorizontalScrollView(this).apply {
      isHorizontalScrollBarEnabled = false
      addView(
        LinearLayout(this@XalletKeyboardService).apply {
          orientation = LinearLayout.HORIZONTAL
          setPadding(dp(2), 0, dp(2), 0)
          actions.forEach { action ->
            addView(actionKey(action.label) { execute(action) }.apply {
              layoutParams = LinearLayout.LayoutParams(dp(116), dp(44)).apply {
                marginStart = dp(2)
                marginEnd = dp(2)
              }
            })
          }
        },
      )
    }

  private fun execute(action: ProjectedKeyboardAction) {
    when (action.handlerType) {
      "transform" -> {
        val selection = selectedText() ?: return showSelectionRequired()
        val transformed = when (action.transform) {
          "uppercase" -> selection.uppercase(Locale.getDefault())
          "lowercase" -> selection.lowercase(Locale.getDefault())
          "titlecase" -> selection.lowercase(Locale.getDefault())
            .split(" ")
            .joinToString(" ") { word ->
              word.replaceFirstChar { character ->
                if (character.isLowerCase()) character.titlecase(Locale.getDefault())
                else character.toString()
              }
            }
          else -> return showUnsupported()
        }
        currentInputConnection?.commitText(transformed, 1)
      }
      "template" -> currentInputConnection?.commitText(action.template ?: "", 1)
      "app-intent" -> handoff(action)
      else -> showUnsupported()
    }
  }

  private fun handoff(action: ProjectedKeyboardAction) {
    val selection = selectedText()
    if (action.input == "selection" && selection == null) {
      showSelectionRequired()
      return
    }
    val eventId = UUID.randomUUID().toString()
    XalletCapabilityInbox.enqueue(
      applicationContext,
      capability = "device.keyboard",
      kind = "keyboard.app-intent.requested",
      source = "android.ime",
      payload = mapOf(
        "extensionId" to action.extensionId,
        "actionId" to action.id,
        "intent" to action.intent,
        "input" to selection,
      ),
      idempotencyKey = "android-keyboard-intent-$eventId",
    )
    val launchIntent = packageManager.getLaunchIntentForPackage(packageName)
      ?.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
    if (launchIntent != null) {
      startActivity(launchIntent)
    } else {
      Toast.makeText(this, "Open Xallet to continue", Toast.LENGTH_SHORT).show()
    }
  }

  private fun saveSelection() {
    val selection = selectedText()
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

  private fun selectedText() = currentInputConnection
    ?.getSelectedText(0)
    ?.toString()
    ?.takeIf { it.isNotBlank() }

  private fun showSelectionRequired() {
    Toast.makeText(this, "Select text first", Toast.LENGTH_SHORT).show()
  }

  private fun showUnsupported() {
    Toast.makeText(this, "This action needs a newer Xallet build", Toast.LENGTH_SHORT).show()
  }

  private fun projectedActions(): List<ProjectedKeyboardAction> {
    val raw = applicationContext
      .getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE)
      .getString(KEYBOARD_PROJECTION, null)
      ?: return emptyList()
    return runCatching {
      val actions = JSONObject(raw).getJSONArray("actions")
      (0 until actions.length()).mapNotNull { index ->
        val action = actions.optJSONObject(index) ?: return@mapNotNull null
        val handler = action.optJSONObject("handler") ?: return@mapNotNull null
        ProjectedKeyboardAction(
          extensionId = action.getString("extensionId"),
          id = action.getString("id"),
          label = action.getString("label"),
          input = action.getString("input"),
          output = action.getString("output"),
          handlerType = handler.getString("type"),
          transform = handler.optString("transform").takeIf { it.isNotEmpty() },
          template = handler.optString("template").takeIf { it.isNotEmpty() },
          intent = handler.optString("intent").takeIf { it.isNotEmpty() },
        )
      }
    }.getOrDefault(emptyList())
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

private data class ProjectedKeyboardAction(
  val extensionId: String,
  val id: String,
  val label: String,
  val input: String,
  val output: String,
  val handlerType: String,
  val transform: String?,
  val template: String?,
  val intent: String?,
)
