package co.xallet.link

import android.app.role.RoleManager
import android.content.Intent
import android.os.Build
import android.provider.Settings
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import expo.modules.kotlin.functions.Queues
import java.security.KeyStore
import java.security.SecureRandom
import java.time.Instant
import java.util.UUID
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import org.json.JSONObject
import org.bouncycastle.crypto.params.Ed25519PrivateKeyParameters
import org.bouncycastle.crypto.signers.Ed25519Signer

class XalletLinkEngineModule : Module() {
  companion object {
    private const val PROTOCOL_VERSION = 1
    private const val PREFERENCES = "xallet_link_engine"
    private const val NODE_ID = "node_id"
    private const val CREATED_AT = "identity_created_at"
    private const val PRIVATE_KEY_CIPHERTEXT = "identity_private_key_ciphertext"
    private const val PRIVATE_KEY_IV = "identity_private_key_iv"
    private const val KEYSTORE_ALIAS = "xallet_link_identity_wrap_v1"
    private const val PAIRING_HOST_URL = "pairing_host_url"
    private const val PAIRING_ENTITY_ID = "pairing_entity_id"
    private const val PAIRING_SYNC_CURSOR = "pairing_sync_cursor"
    private const val PAIRING_PAIRED_AT = "pairing_paired_at"
    private const val MOBILE_EXTENSION_REGISTRY = "mobile_extension_registry_v1"
    private const val KEYBOARD_PROJECTION = "keyboard_projection_v1"
  }

  @Volatile private var state = "stopped"
  @Volatile private var lastError: String? = null
  @Volatile private var sequence = 0
  @Volatile private var lastBrowserIntentToken: Int? = null

  override fun definition() = ModuleDefinition {
    Name("XalletLinkEngine")

    Events("onLinkEvent", "onCapabilityEvent", "onBrowserOpenURL")

    View(XalletBrowserView::class) {
      Events("onStateChange")

      Prop("url") { view: XalletBrowserView, url: String? ->
        view.load(url)
      }

      Prop("navigationCommand") { view: XalletBrowserView, command: Map<String, Any?>? ->
        view.apply(command)
      }

      OnViewDestroys { view ->
        view.destroy()
      }
    }

    Function("isSupported") { true }

    AsyncFunction("start") { protocolVersion: Int, requestedNodeId: String?, _: String? ->
      state = "starting"
      try {
        require(protocolVersion == PROTOCOL_VERSION) {
          "Unsupported Xallet link protocol version: $protocolVersion"
        }
        val identity = identity(requestedNodeId)
        state = "running"
        lastError = null
        val snapshot = snapshot(identity["nodeId"] as String)
        emit("engine.started", snapshot)
        emitCapabilityInbox()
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

    AsyncFunction("getIdentity") {
      identity(null)
    }

    AsyncFunction("signPairingClaim") { token: String, nodeJson: String ->
      val node = JSONObject(nodeJson)
      val nodeId = node.optString("nodeId")
      val entityId = node.optString("entityId")
      val nodeKind = node.optString("nodeKind")
      val peerRole = node.optString("peerRole")
      val parentNodeId = node.optString("parentNodeId")
      val placement = node.optString("placement")
      val platform = node.optString("platform")
      val publicKey = node.optString("publicKey")
      require(nodeId.isNotBlank() && entityId.isNotBlank() && publicKey.isNotBlank()) {
        "The pairing node requires nodeId, entityId, and publicKey"
      }
      val identity = identity(null)
      require(nodeId == identity["nodeId"] && publicKey == identity["publicKey"]) {
        "The pairing claim does not match this device identity"
      }
      require(nodeKind.isEmpty() && peerRole == "link" && parentNodeId.isEmpty() && placement == "device" && platform == "android") {
        "The mobile link engine can only sign Android device link-node claims"
      }
      val payload = pairingSigningPayload(
        token,
        nodeId,
        entityId,
        nodeKind,
        peerRole,
        parentNodeId,
        placement,
        platform,
        publicKey,
      )
      sign(payload)
    }

    AsyncFunction("savePairing") {
      hostUrl: String, entityId: String, syncCursor: String?, pairedAt: String ->
      val identity = identity(null)
      val preferences = preferences()
      val editor = preferences.edit()
        .putString(PAIRING_HOST_URL, hostUrl)
        .putString(PAIRING_ENTITY_ID, entityId)
        .putString(PAIRING_PAIRED_AT, pairedAt)
      if (syncCursor == null) {
        editor.remove(PAIRING_SYNC_CURSOR)
      } else {
        editor.putString(PAIRING_SYNC_CURSOR, syncCursor)
      }
      check(editor.commit()) { "Unable to persist Xallet pairing metadata" }
      pairingView(
        hostUrl,
        identity["nodeId"] as String,
        entityId,
        identity["publicKey"] as String,
        pairedAt,
        syncCursor,
      )
    }

    AsyncFunction("getPairing") {
      val preferences = preferences()
      val hostUrl = preferences.getString(PAIRING_HOST_URL, null)
        ?: return@AsyncFunction null
      val entityId = preferences.getString(PAIRING_ENTITY_ID, null)
        ?: return@AsyncFunction null
      val pairedAt = preferences.getString(PAIRING_PAIRED_AT, null)
        ?: return@AsyncFunction null
      val identity = identity(null)
      pairingView(
        hostUrl,
        identity["nodeId"] as String,
        entityId,
        identity["publicKey"] as String,
        pairedAt,
        preferences.getString(PAIRING_SYNC_CURSOR, null),
      )
    }

    AsyncFunction("clearPairing") {
      check(
        preferences().edit()
          .remove(PAIRING_HOST_URL)
          .remove(PAIRING_ENTITY_ID)
          .remove(PAIRING_SYNC_CURSOR)
          .remove(PAIRING_PAIRED_AT)
          .commit(),
      ) { "Unable to clear Xallet pairing metadata" }
    }

    AsyncFunction("getCapabilityInbox") { limit: Int ->
      XalletCapabilityInbox.list(requireContext(), limit)
    }

    AsyncFunction("acknowledgeCapabilityEvents") { eventIds: List<String> ->
      XalletCapabilityInbox.acknowledge(requireContext(), eventIds)
    }

    AsyncFunction("openKeyboardSettings") {
      requireContext().startActivity(
        Intent(Settings.ACTION_INPUT_METHOD_SETTINGS)
          .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
      )
      true
    }

    AsyncFunction("getMobileExtensionRegistry") {
      preferences().getString(MOBILE_EXTENSION_REGISTRY, null)
    }

    AsyncFunction("getKeyboardProjection") {
      preferences().getString(KEYBOARD_PROJECTION, null)
    }

    AsyncFunction("setMobileExtensionState") { registryJson: String, projectionJson: String ->
      val registry = JSONObject(registryJson)
      val projection = JSONObject(projectionJson)
      require(registry.optInt("version") == 1 && registry.optJSONArray("extensions") != null) {
        "Invalid Xallet mobile extension registry"
      }
      require(projection.optInt("version") == 1 && projection.optJSONArray("actions") != null) {
        "Invalid Xallet keyboard projection"
      }
      check(
        preferences().edit()
          .putString(MOBILE_EXTENSION_REGISTRY, registry.toString())
          .putString(KEYBOARD_PROJECTION, projection.toString())
          .commit(),
      ) { "Unable to persist the Xallet mobile extension state" }
    }

    Function("getBrowserPassportStatus") {
      mapOf(
        "supported" to false,
        "frameworkAvailable" to false,
        "platform" to "android",
        "minimumVersion" to "10",
        "reason" to "Xallet-owned history and bookmarks are active. Cross-browser file import is not enabled yet.",
      )
    }

    AsyncFunction("getBrowserPassportSnapshot") {
      XalletBrowserPassportStore.snapshot(requireContext())
    }

    AsyncFunction("listBrowserPassportRecords") { kind: String?, limit: Int ->
      XalletBrowserPassportStore.list(requireContext(), kind, limit)
    }

    Function("takePendingBrowserURL") {
      XalletBrowserWorkspace.takePendingUrl(requireContext())
    }

    AsyncFunction("saveBrowserBookmark") { url: String, title: String? ->
      XalletBrowserWorkspace.saveBookmark(requireContext(), url, title)
    }

    Function("getDefaultBrowserStatus") {
      defaultBrowserStatus()
    }

    AsyncFunction("requestDefaultBrowserRole") {
      val activity = appContext.currentActivity
        ?: throw IllegalStateException("The Android activity is unavailable")
      if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
        val roleManager = activity.getSystemService(RoleManager::class.java)
        check(roleManager.isRoleAvailable(RoleManager.ROLE_BROWSER)) {
          "The browser role is unavailable on this device"
        }
        if (roleManager.isRoleHeld(RoleManager.ROLE_BROWSER)) {
          return@AsyncFunction mapOf("state" to "already-default")
        }
        activity.startActivity(roleManager.createRequestRoleIntent(RoleManager.ROLE_BROWSER))
      } else {
        activity.startActivity(Intent(Settings.ACTION_MANAGE_DEFAULT_APPS_SETTINGS))
      }
      mapOf("state" to "system-prompt-opened")
    }.runOnQueue(Queues.MAIN)

    OnDestroy {
      state = "stopped"
    }

    OnActivityEntersForeground {
      captureBrowserIntent(appContext.currentActivity?.intent)
      emitLifecycle("app.foregrounded")
      emitCapabilityInbox()
    }

    OnActivityEntersBackground {
      emitLifecycle("app.backgrounded")
    }

    OnNewIntent { intent ->
      captureBrowserIntent(intent)
    }
  }

  @Synchronized
  private fun identity(requestedNodeId: String?): Map<String, Any> {
    val seed = loadOrCreateSeed()
    return try {
      val privateKey = Ed25519PrivateKeyParameters(seed, 0)
      mapOf(
        "nodeId" to resolveNodeId(requestedNodeId),
        "publicKey" to base64Url(privateKey.generatePublicKey().encoded),
        "createdAt" to resolveCreatedAt(),
        "algorithm" to "Ed25519",
        "storage" to "android-keystore",
      )
    } finally {
      seed.fill(0)
    }
  }

  @Synchronized
  private fun sign(payload: String): String {
    val seed = loadOrCreateSeed()
    return try {
      val signer = Ed25519Signer()
      signer.init(true, Ed25519PrivateKeyParameters(seed, 0))
      val bytes = payload.toByteArray(Charsets.UTF_8)
      signer.update(bytes, 0, bytes.size)
      base64Url(signer.generateSignature())
    } finally {
      seed.fill(0)
    }
  }

  private fun loadOrCreateSeed(): ByteArray {
    val preferences = preferences()
    val ciphertextValue = preferences.getString(PRIVATE_KEY_CIPHERTEXT, null)
    val ivValue = preferences.getString(PRIVATE_KEY_IV, null)
    if (ciphertextValue != null || ivValue != null) {
      check(ciphertextValue != null && ivValue != null) {
        "The stored Xallet identity is incomplete"
      }
      val cipher = Cipher.getInstance("AES/GCM/NoPadding")
      cipher.init(
        Cipher.DECRYPT_MODE,
        wrappingKey(),
        GCMParameterSpec(128, Base64.decode(ivValue, Base64.NO_WRAP)),
      )
      val seed = cipher.doFinal(Base64.decode(ciphertextValue, Base64.NO_WRAP))
      check(seed.size == 32) { "The stored Xallet identity is invalid" }
      return seed
    }

    val seed = ByteArray(32)
    SecureRandom().nextBytes(seed)
    val cipher = Cipher.getInstance("AES/GCM/NoPadding")
    cipher.init(Cipher.ENCRYPT_MODE, wrappingKey())
    val ciphertext = cipher.doFinal(seed)
    val stored = preferences.edit()
      .putString(PRIVATE_KEY_CIPHERTEXT, Base64.encodeToString(ciphertext, Base64.NO_WRAP))
      .putString(PRIVATE_KEY_IV, Base64.encodeToString(cipher.iv, Base64.NO_WRAP))
      .commit()
    if (!stored) {
      seed.fill(0)
      error("Unable to persist the Xallet link identity")
    }
    return seed
  }

  private fun wrappingKey(): SecretKey {
    val keyStore = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
    (keyStore.getKey(KEYSTORE_ALIAS, null) as? SecretKey)?.let { return it }

    val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
    generator.init(
      KeyGenParameterSpec.Builder(
        KEYSTORE_ALIAS,
        KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
      )
        .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
        .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
        .setRandomizedEncryptionRequired(true)
        .build(),
    )
    return generator.generateKey()
  }

  private fun resolveNodeId(requestedNodeId: String?): String {
    val preferences = preferences()
    val existing = preferences.getString(NODE_ID, null)
    if (!existing.isNullOrBlank()) return existing

    val next = requestedNodeId
      ?.trim()
      ?.takeIf { it.isNotEmpty() }
      ?: "android-${UUID.randomUUID().toString().replace("-", "").take(12)}"
    check(preferences.edit().putString(NODE_ID, next).commit()) {
      "Unable to persist the Xallet node id"
    }
    return next
  }

  private fun resolveCreatedAt(): String {
    val preferences = preferences()
    val existing = preferences.getString(CREATED_AT, null)
    if (!existing.isNullOrBlank()) return existing
    val createdAt = Instant.now().toString()
    check(preferences.edit().putString(CREATED_AT, createdAt).commit()) {
      "Unable to persist the Xallet identity creation time"
    }
    return createdAt
  }

  private fun preferences() = (
    appContext.reactContext
      ?: throw IllegalStateException("Android context is unavailable")
    ).getSharedPreferences(PREFERENCES, 0)

  private fun pairingSigningPayload(
    token: String,
    nodeId: String,
    entityId: String,
    nodeKind: String,
    peerRole: String,
    parentNodeId: String,
    placement: String,
    platform: String,
    publicKey: String,
  ): String {
    val base = listOf(
      "xallet-pairing-v2",
      token,
      nodeId,
      entityId,
      nodeKind,
      peerRole,
      parentNodeId,
      placement,
      platform,
      publicKey,
    ).joinToString("\n")
    return base
  }

  private fun pairingView(
    hostUrl: String,
    nodeId: String,
    entityId: String,
    publicKey: String,
    pairedAt: String,
    syncCursor: String?,
  ): Map<String, Any?> = mapOf(
    "hostUrl" to hostUrl,
    "nodeId" to nodeId,
    "entityId" to entityId,
    "publicKey" to publicKey,
    "pairedAt" to pairedAt,
    "syncCursor" to syncCursor,
  )

  private fun base64Url(value: ByteArray): String =
    Base64.encodeToString(value, Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING)

  private fun emitLifecycle(kind: String) {
    if (state != "running") return
    emit(kind, snapshot(resolveNodeId(null)))
  }

  private fun emitCapabilityInbox() {
    if (appContext.reactContext == null) return
    XalletCapabilityInbox.list(requireContext(), 500).forEach {
      sendEvent("onCapabilityEvent", it)
    }
  }

  private fun requireContext() = appContext.reactContext
    ?: throw IllegalStateException("Android context is unavailable")

  private fun captureBrowserIntent(intent: Intent?) {
    intent ?: return
    val token = System.identityHashCode(intent)
    if (token == lastBrowserIntentToken) return
    val url = XalletBrowserWorkspace.capture(requireContext(), intent) ?: return
    lastBrowserIntentToken = token
    sendEvent("onBrowserOpenURL", mapOf("url" to url))
  }

  private fun defaultBrowserStatus(): Map<String, Any> {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
      return mapOf(
        "available" to true,
        "isDefault" to false,
        "platform" to "android",
      )
    }
    val roleManager = requireContext().getSystemService(RoleManager::class.java)
    return mapOf(
      "available" to roleManager.isRoleAvailable(RoleManager.ROLE_BROWSER),
      "isDefault" to roleManager.isRoleHeld(RoleManager.ROLE_BROWSER),
      "platform" to "android",
    )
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

  private fun snapshot(nodeId: String): Map<String, Any?> = mapOf(
    "protocolVersion" to PROTOCOL_VERSION,
    "nodeId" to nodeId,
    "peerRole" to "link",
    "platform" to "android",
    "state" to state,
    "capabilities" to listOf(
      "link.lifecycle",
      "link.identity",
      "link.pairing",
      "link.sync",
      "link.inbox",
      "device.share",
      "device.keyboard",
      "device.browser-workspace",
    ),
    "updatedAt" to Instant.now().toString(),
    "lastError" to lastError,
  )
}
