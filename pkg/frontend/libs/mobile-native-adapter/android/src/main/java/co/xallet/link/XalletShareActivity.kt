package co.xallet.link

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.provider.OpenableColumns
import java.io.File
import java.time.Instant
import java.util.UUID

class XalletShareActivity : Activity() {
  override fun onCreate(savedInstanceState: Bundle?) {
    super.onCreate(savedInstanceState)
    capture(intent)
    packageManager.getLaunchIntentForPackage(packageName)?.also {
      it.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
      startActivity(it)
    }
    finish()
  }

  private fun capture(intent: Intent) {
    if (intent.action != Intent.ACTION_SEND && intent.action != Intent.ACTION_SEND_MULTIPLE) return

    val eventSeed = UUID.randomUUID().toString()
    val streams = sharedStreams(intent)
    val attachments = streams.mapIndexedNotNull { index, uri ->
      copyAttachment(uri, eventSeed, index)
    }
    val payload = linkedMapOf<String, Any?>(
      "mimeType" to (intent.type ?: "application/octet-stream"),
      "text" to intent.getStringExtra(Intent.EXTRA_TEXT),
      "subject" to intent.getStringExtra(Intent.EXTRA_SUBJECT),
      "attachments" to attachments,
    ).filterValues { it != null }

    XalletCapabilityInbox.enqueue(
      applicationContext,
      capability = "device.share",
      kind = "share.received",
      source = "android.intent",
      payload = payload,
      idempotencyKey = "android-share-$eventSeed",
      createdAt = Instant.now().toString(),
    )
  }

  private fun sharedStreams(intent: Intent): List<Uri> {
    val values = mutableListOf<Uri>()
    intent.clipData?.let { clip ->
      for (index in 0 until clip.itemCount) {
        clip.getItemAt(index).uri?.let(values::add)
      }
    }
    if (values.isNotEmpty()) return values.distinct()

    @Suppress("DEPRECATION")
    return when (intent.action) {
      Intent.ACTION_SEND_MULTIPLE ->
        intent.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM).orEmpty()
      else -> listOfNotNull(intent.getParcelableExtra(Intent.EXTRA_STREAM))
    }
  }

  private fun copyAttachment(uri: Uri, eventSeed: String, index: Int): Map<String, Any?>? {
    val displayName = queryDisplayName(uri) ?: "attachment-$index"
    val directory = File(filesDir, "xallet-capability-inbox/$eventSeed").apply { mkdirs() }
    val target = File(directory, "${index}-${displayName.replace(Regex("[^A-Za-z0-9._-]"), "_")}")
    return try {
      contentResolver.openInputStream(uri)?.use { input ->
        target.outputStream().use(input::copyTo)
      } ?: return null
      mapOf(
        "name" to displayName,
        "mimeType" to contentResolver.getType(uri),
        "path" to target.absolutePath,
        "size" to target.length(),
      )
    } catch (_: Exception) {
      null
    }
  }

  private fun queryDisplayName(uri: Uri): String? = runCatching {
    contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use {
      if (it.moveToFirst()) it.getString(0) else null
    }
  }.getOrNull()
}
