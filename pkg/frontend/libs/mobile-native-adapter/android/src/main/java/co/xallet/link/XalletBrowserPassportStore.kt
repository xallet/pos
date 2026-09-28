package co.xallet.link

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import java.io.File
import java.security.KeyStore
import java.security.MessageDigest
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import org.json.JSONArray
import org.json.JSONObject

object XalletBrowserPassportStore {
  private const val KEYSTORE_ALIAS = "xallet_browser_passport_store_v1"
  private const val MAXIMUM_RECORDS = 20_000
  private const val GCM_IV_BYTES = 12

  @Synchronized
  fun merge(context: Context, imported: List<Map<String, Any?>>): Map<String, Any?> {
    val recordsById = linkedMapOf<String, Map<String, Any?>>()
    read(context).forEach { record ->
      (record["id"] as? String)?.let { recordsById[it] = record }
    }
    imported.forEach { record ->
      (record["id"] as? String)?.let { recordsById[it] = record }
    }
    val records = recordsById.values
      .sortedByDescending(::importedDate)
      .take(MAXIMUM_RECORDS)
    write(context, records)
    return snapshot(records)
  }

  @Synchronized
  fun snapshot(context: Context): Map<String, Any?> = snapshot(read(context))

  @Synchronized
  fun list(context: Context, kind: String?, limit: Int): List<Map<String, Any?>> = read(context)
    .asSequence()
    .filter { kind == null || it["kind"] == kind }
    .sortedByDescending(::importedDate)
    .take(limit.coerceIn(1, 250))
    .toList()

  fun stableId(kind: String, components: List<String>): String {
    val digest = MessageDigest.getInstance("SHA-256")
      .digest((listOf(kind) + components).joinToString("\n").toByteArray(Charsets.UTF_8))
    return digest.joinToString("") { "%02x".format(it) }
  }

  private fun snapshot(records: List<Map<String, Any?>>): Map<String, Any?> {
    val counts = mutableMapOf(
      "bookmark" to 0,
      "history" to 0,
      "reading-list" to 0,
      "extension" to 0,
    )
    val sources = sortedSetOf<String>()
    var lastImportedAt: String? = null
    records.forEach { record ->
      (record["kind"] as? String)?.let { kind -> counts[kind] = (counts[kind] ?: 0) + 1 }
      (record["sourceApplicationLocalizedName"] as? String)
        ?.takeIf(String::isNotBlank)
        ?.let(sources::add)
      (record["importedAt"] as? String)?.let { date ->
        if (lastImportedAt == null || date > lastImportedAt!!) lastImportedAt = date
      }
    }
    return mapOf(
      "version" to 1,
      "total" to records.size,
      "counts" to counts,
      "sources" to sources.toList(),
      "lastImportedAt" to lastImportedAt,
      "storage" to "no-backup-aes-gcm-android-keystore",
    )
  }

  private fun importedDate(record: Map<String, Any?>): String =
    record["importedAt"] as? String ?: ""

  private fun read(context: Context): List<Map<String, Any?>> {
    val file = storeFile(context)
    if (!file.exists()) return emptyList()
    val combined = AtomicFile(file).readFully()
    check(combined.size > GCM_IV_BYTES) { "The encrypted Browser Passport store is invalid" }
    val iv = combined.copyOfRange(0, GCM_IV_BYTES)
    val ciphertext = combined.copyOfRange(GCM_IV_BYTES, combined.size)
    val cipher = Cipher.getInstance("AES/GCM/NoPadding")
    cipher.init(Cipher.DECRYPT_MODE, encryptionKey(), GCMParameterSpec(128, iv))
    val records = JSONArray(String(cipher.doFinal(ciphertext), Charsets.UTF_8))
    return (0 until records.length()).map { index ->
      jsonObjectToMap(records.getJSONObject(index))
    }
  }

  private fun write(context: Context, records: List<Map<String, Any?>>) {
    val cleartext = jsonArray(records).toString().toByteArray(Charsets.UTF_8)
    val cipher = Cipher.getInstance("AES/GCM/NoPadding")
    cipher.init(Cipher.ENCRYPT_MODE, encryptionKey())
    val ciphertext = cipher.doFinal(cleartext)
    val combined = cipher.iv + ciphertext
    val atomicFile = AtomicFile(storeFile(context))
    val output = atomicFile.startWrite()
    try {
      output.write(combined)
      atomicFile.finishWrite(output)
    } catch (cause: Throwable) {
      atomicFile.failWrite(output)
      throw cause
    }
  }

  private fun storeFile(context: Context): File {
    val directory = File(context.noBackupFilesDir, "browser-passport")
    check(directory.exists() || directory.mkdirs()) { "Unable to create Browser Passport storage" }
    return File(directory, "passport-v1.sealed")
  }

  private fun encryptionKey(): SecretKey {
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

  private fun jsonArray(records: List<Map<String, Any?>>): JSONArray = JSONArray().apply {
    records.forEach { put(jsonObject(it)) }
  }

  private fun jsonObject(value: Map<String, Any?>): JSONObject = JSONObject().apply {
    value.forEach { (key, item) -> put(key, toJsonValue(item)) }
  }

  private fun toJsonValue(value: Any?): Any = when (value) {
    null -> JSONObject.NULL
    is Map<*, *> -> JSONObject().apply {
      value.forEach { (key, item) -> if (key is String) put(key, toJsonValue(item)) }
    }
    is Iterable<*> -> JSONArray().apply { value.forEach { put(toJsonValue(it)) } }
    else -> value
  }

  private fun jsonObjectToMap(value: JSONObject): Map<String, Any?> = buildMap {
    value.keys().forEach { key -> put(key, fromJsonValue(value.get(key))) }
  }

  private fun fromJsonValue(value: Any?): Any? = when (value) {
    JSONObject.NULL -> null
    is JSONObject -> jsonObjectToMap(value)
    is JSONArray -> (0 until value.length()).map { fromJsonValue(value.get(it)) }
    else -> value
  }
}
