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
  @Volatile private var sequence = 0

  override fun definition() = ModuleDefinition {
    Name("XalletLinkEngine")

    Events("onLinkEvent")

    Function("isSupported") { true }

    AsyncFunction("start") { protocolVersion: Int, requestedNodeId: String?, _: String? ->
      state = "starting"
      try {
        require(protocolVersion == PROTOCOL_VERSION) {
          "Unsupported Xallet link protocol version: $protocolVersion"
        }
        val nodeId = resolveNodeId(requestedNodeId)
        state = "running"
        lastError = null
        val snapshot = snapshot(nodeId)
        emit("engine.started", snapshot)
        snapshot
      } catch (cause: Exception) {
        state = "failed"
        lastError = cause.message ?: "The Android link engine failed to start"
        if (appContext.reactContext != null) {
          val nodeId = resolveNodeId(requestedNodeId)
          emit("engine.failed", snapshot(nodeId))
        }
        throw cause
      }
    }

    AsyncFunction("stop") {
      state = "stopped"
      lastError = null
      val snapshot = snapshot(resolveNodeId(null))
      emit("engine.stopped", snapshot)
      snapshot
    }

    AsyncFunction("getSnapshot") {
      snapshot(resolveNodeId(null))
    }

    OnDestroy {
      state = "stopped"
    }

    OnActivityEntersForeground {
      emitLifecycle("app.foregrounded")
    }

    OnActivityEntersBackground {
      emitLifecycle("app.backgrounded")
    }
  }

  private fun emitLifecycle(kind: String) {
    if (state != "running") return
    emit(kind, snapshot(resolveNodeId(null)))
  }

  @Synchronized
  private fun emit(kind: String, snapshot: Map<String, Any?>) {
    sequence += 1
    sendEvent("onLinkEvent", mapOf(
      "sequence" to sequence,
      "kind" to kind,
      "snapshot" to snapshot,
    ))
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
