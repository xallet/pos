package co.xallet.link

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import expo.modules.kotlin.AppContext
import expo.modules.kotlin.viewevent.EventDispatcher
import expo.modules.kotlin.views.ExpoView
import java.time.Instant
import java.util.concurrent.Executors

@SuppressLint("ViewConstructor", "SetJavaScriptEnabled")
class XalletBrowserView(context: Context, appContext: AppContext) : ExpoView(context, appContext) {
  val onStateChange by EventDispatcher<Bundle>()

  private val storageExecutor = Executors.newSingleThreadExecutor()
  private var lastRequestedUrl: String? = null
  private var lastCommandId = -1
  private var lastError: String? = null
  private val webView = WebView(context).apply {
    layoutParams = FrameLayout.LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT)
    settings.javaScriptEnabled = true
    settings.domStorageEnabled = true
    settings.allowFileAccess = false
    settings.allowContentAccess = false
    settings.javaScriptCanOpenWindowsAutomatically = false
    settings.setSupportMultipleWindows(false)
    settings.mediaPlaybackRequiresUserGesture = true
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) settings.safeBrowsingEnabled = true
    webViewClient = BrowserClient()
    webChromeClient = object : WebChromeClient() {
      override fun onProgressChanged(view: WebView?, newProgress: Int) = emitState()
      override fun onReceivedTitle(view: WebView?, title: String?) = emitState()
    }
  }

  init {
    addView(webView)
  }

  fun load(value: String?) {
    val target = value?.takeIf(::isBrowserUrl) ?: return
    if (target == lastRequestedUrl) return
    lastRequestedUrl = target
    webView.loadUrl(target)
  }

  fun apply(command: Map<String, Any?>?) {
    val id = (command?.get("id") as? Number)?.toInt() ?: return
    if (id == lastCommandId) return
    val action = command["action"] as? String ?: return
    lastCommandId = id
    when (action) {
      "back" -> if (webView.canGoBack()) webView.goBack()
      "forward" -> if (webView.canGoForward()) webView.goForward()
      "reload" -> webView.reload()
      "stop" -> webView.stopLoading()
    }
  }

  override fun onDetachedFromWindow() {
    webView.stopLoading()
    super.onDetachedFromWindow()
  }

  fun destroy() {
    webView.stopLoading()
    webView.webChromeClient = null
    webView.webViewClient = WebViewClient()
    webView.destroy()
    storageExecutor.shutdown()
  }

  private fun emitState(error: String? = lastError) {
    onStateChange(Bundle().apply {
      putString("url", webView.url.orEmpty())
      putString("title", webView.title.orEmpty())
      putBoolean("loading", webView.progress < 100)
      putDouble("progress", webView.progress.coerceIn(0, 100) / 100.0)
      putBoolean("canGoBack", webView.canGoBack())
      putBoolean("canGoForward", webView.canGoForward())
      if (error != null) putString("error", error)
    })
  }

  private fun persistVisit(view: WebView) {
    val url = view.url?.takeIf(::isHttpUrl) ?: return
    val title = view.title.orEmpty()
    val date = Instant.now().toString()
    val record = mapOf<String, Any?>(
      "version" to 1,
      "id" to XalletBrowserPassportStore.stableId("history", listOf(url, date)),
      "kind" to "history",
      "importedAt" to date,
      "sourceApplicationBundleIdentifier" to context.packageName,
      "sourceApplicationLocalizedName" to "Xallet",
      "data" to mapOf(
        "url" to url,
        "title" to title,
        "dateOfLastVisit" to date,
        "loadedSuccessfully" to true,
        "httpGet" to true,
        "visitCount" to 1,
      ),
    )
    storageExecutor.execute {
      runCatching { XalletBrowserPassportStore.merge(context.applicationContext, listOf(record)) }
    }
  }

  private fun openExternal(url: Uri): Boolean = runCatching {
    context.startActivity(Intent(Intent.ACTION_VIEW, url).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    true
  }.getOrDefault(false)

  private inner class BrowserClient : WebViewClient() {
    override fun onPageStarted(view: WebView, url: String?, favicon: Bitmap?) {
      lastError = null
      emitState()
    }

    override fun onPageFinished(view: WebView, url: String?) {
      lastError = null
      emitState()
      persistVisit(view)
    }

    override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
      if (request.isForMainFrame) {
        lastError = error.description.toString()
        emitState(lastError)
      }
    }

    override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
      val url = request.url
      return if (isHttpUrl(url.toString()) || url.scheme == "about") false else openExternal(url)
    }

  }

  companion object {
    private fun isHttpUrl(value: String): Boolean {
      val scheme = Uri.parse(value).scheme?.lowercase()
      return scheme == "http" || scheme == "https"
    }

    private fun isBrowserUrl(value: String): Boolean =
      isHttpUrl(value) || Uri.parse(value).scheme?.lowercase() == "about"
  }
}

object XalletBrowserWorkspace {
  private const val PREFERENCES = "xallet_browser_workspace"
  private const val PENDING_URL = "pending_url"

  fun capture(context: Context, intent: Intent?): String? {
    val url = intent?.dataString?.takeIf(::isHttpUrl) ?: return null
    check(context.getSharedPreferences(PREFERENCES, 0).edit().putString(PENDING_URL, url).commit()) {
      "Unable to persist the incoming browser URL"
    }
    return url
  }

  fun takePendingUrl(context: Context): String? {
    val preferences = context.getSharedPreferences(PREFERENCES, 0)
    val url = preferences.getString(PENDING_URL, null)
    if (url != null) check(preferences.edit().remove(PENDING_URL).commit()) {
      "Unable to clear the incoming browser URL"
    }
    return url
  }

  fun saveBookmark(context: Context, url: String, title: String?): Map<String, Any?> {
    require(isHttpUrl(url)) { "Enter a valid HTTP or HTTPS address" }
    val parsed = Uri.parse(url)
    val date = Instant.now().toString()
    val identifier = XalletBrowserPassportStore.stableId("bookmark", listOf(url))
    val record = mapOf<String, Any?>(
      "version" to 1,
      "id" to identifier,
      "kind" to "bookmark",
      "importedAt" to date,
      "sourceApplicationBundleIdentifier" to context.packageName,
      "sourceApplicationLocalizedName" to "Xallet",
      "data" to mapOf(
        "isFolder" to false,
        "identifier" to identifier,
        "title" to title?.takeIf(String::isNotBlank).orEmpty().ifEmpty { parsed.host ?: url },
        "url" to url,
      ),
    )
    return XalletBrowserPassportStore.merge(context, listOf(record))
  }

  private fun isHttpUrl(value: String): Boolean {
    val scheme = Uri.parse(value).scheme?.lowercase()
    return scheme == "http" || scheme == "https"
  }
}
