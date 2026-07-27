package co.xallet.link

import android.content.Context
import org.json.JSONArray
import org.json.JSONObject
import java.time.Instant
import java.util.UUID

internal object XalletCapabilityInbox {
  private const val PREFERENCES = "xallet_link_engine"
  private const val INBOX = "capability_inbox_v1"
  private const val MAX_EVENTS = 500

  @Synchronized
  fun enqueue(
    context: Context,
    capability: String,
    kind: String,
    source: String,
    payload: Map<String, Any?>,
    idempotencyKey: String = UUID.randomUUID().toString(),
    createdAt: String = Instant.now().toString(),
  ): Map<String, Any?> {
    val events = read(context).toMutableList()
    events.firstOrNull { it["idempotencyKey"] == idempotencyKey }?.let { return it }

    val event = linkedMapOf<String, Any?>(
      "protocolVersion" to 1,
      "id" to UUID.randomUUID().toString(),
      "idempotencyKey" to idempotencyKey,
      "capability" to capability,
      "kind" to kind,
      "source" to source,
      "createdAt" to createdAt,
      "receivedAt" to Instant.now().toString(),
      "payload" to payload,
    )
    events.add(event)
    persist(context, events.takeLast(MAX_EVENTS))
    return event
  }

  @Synchronized
  fun list(context: Context, limit: Int): List<Map<String, Any?>> =
    read(context).takeLast(limit.coerceIn(1, MAX_EVENTS)).reversed()

  @Synchronized
  fun acknowledge(context: Context, eventIds: List<String>): Int {
    if (eventIds.isEmpty()) return 0
    val ids = eventIds.toSet()
    val events = read(context)
    val acknowledged = events.filter { it["id"] in ids }
    val remaining = events - acknowledged.toSet()
    persist(context, remaining)
    acknowledged.forEach { removeOwnedAttachments(context, it) }
    return events.size - remaining.size
  }

  private fun read(context: Context): List<Map<String, Any?>> {
    val raw = preferences(context).getString(INBOX, null) ?: return emptyList()
    val array = JSONArray(raw)
    return (0 until array.length()).map { jsonObjectToMap(array.getJSONObject(it)) }
  }

  private fun persist(context: Context, events: List<Map<String, Any?>>) {
    val array = JSONArray()
    events.forEach { array.put(JSONObject(it)) }
    check(preferences(context).edit().putString(INBOX, array.toString()).commit()) {
      "Unable to persist the Xallet capability inbox"
    }
  }

  private fun preferences(context: Context) =
    context.applicationContext.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE)

  private fun removeOwnedAttachments(context: Context, event: Map<String, Any?>) {
    val root = context.filesDir.resolve("xallet-capability-inbox").canonicalFile
    val payload = event["payload"] as? Map<*, *> ?: return
    val attachments = payload["attachments"] as? List<*> ?: return
    attachments.forEach { attachment ->
      val path = (attachment as? Map<*, *>)?.get("path") as? String ?: return@forEach
      runCatching {
        val file = java.io.File(path).canonicalFile
        if (file.path.startsWith("${root.path}${java.io.File.separator}")) {
          file.delete()
          file.parentFile?.takeIf { it != root && it.list().isNullOrEmpty() }?.delete()
        }
      }
    }
  }

  private fun jsonObjectToMap(value: JSONObject): Map<String, Any?> =
    value.keys().asSequence().associateWith { key -> jsonValue(value.get(key)) }

  private fun jsonValue(value: Any?): Any? = when (value) {
    JSONObject.NULL -> null
    is JSONObject -> jsonObjectToMap(value)
    is JSONArray -> (0 until value.length()).map { jsonValue(value.get(it)) }
    else -> value
  }
}
