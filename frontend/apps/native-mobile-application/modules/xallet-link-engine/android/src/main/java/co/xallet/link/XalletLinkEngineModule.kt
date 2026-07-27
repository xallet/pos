package co.xallet.link

import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import java.time.Instant
import java.util.UUID

class XalletLinkEngineModule : Module() {
  companion object {
    private const val PROTOCOL_VERSION = 1
    private const val PREFERENCES = "xallet_link_engine"
    private const val NODE_ID = "node_id"
  }

  @Volatile private var state = "stopped"
  @Volatile private var lastError: String? = null

  override fun definition() = ModuleDefinition {
    Name("XalletLinkEngine")

    Function("isSupported") { true }

    AsyncFunction("start") { protocolVersion: Int, requestedNodeId: String?, _: String? ->
      require(protocolVersion == PROTOCOL_VERSION) {
        "Unsupported Xallet link protocol version: $protocolVersion"
      }
      state = "starting"
      try {
        val nodeId = resolveNodeId(requestedNodeId)
        state = "running"
        lastError = null
        snapshot(nodeId)
      } catch (cause: Exception) {
        state = "failed"
        lastError = cause.message ?: "The Android link engine failed to start"
        throw cause
      }
    }

    AsyncFunction("stop") {
      state = "stopped"
      lastError = null
      snapshot(resolveNodeId(null))
    }

    AsyncFunction("getSnapshot") {
      snapshot(resolveNodeId(null))
    }

    OnDestroy {
      state = "stopped"
    }
  }

  private fun resolveNodeId(requestedNodeId: String?): String {
    val context = appContext.reactContext
      ?: throw IllegalStateException("Android context is unavailable")
    val preferences = context.getSharedPreferences(PREFERENCES, 0)
    val existing = preferences.getString(NODE_ID, null)
    if (!existing.isNullOrBlank()) return existing

    val next = requestedNodeId
      ?.trim()
      ?.takeIf { it.isNotEmpty() }
      ?: "android-${UUID.randomUUID().toString().replace("-", "").take(12)}"
    preferences.edit().putString(NODE_ID, next).apply()
    return next
  }

  private fun snapshot(nodeId: String): Map<String, Any?> = mapOf(
    "protocolVersion" to PROTOCOL_VERSION,
    "nodeId" to nodeId,
    "role" to "link",
    "platform" to "android",
    "state" to state,
    "capabilities" to listOf("link.lifecycle"),
    "updatedAt" to Instant.now().toString(),
    "lastError" to lastError,
  )
}

