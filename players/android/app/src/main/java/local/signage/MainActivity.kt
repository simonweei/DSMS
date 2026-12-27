package local.signage

import android.app.Activity
import android.app.AlertDialog
import android.graphics.Color
import android.graphics.Canvas
import android.net.Uri
import android.os.Bundle
import android.os.Build
import android.os.SystemClock
import org.json.JSONObject
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.view.WindowManager
import android.widget.Button
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.ui.PlayerView
import java.net.URI
import java.net.HttpURLConnection
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit

class MainActivity : Activity() {
    private val worker = Executors.newSingleThreadScheduledExecutor()
    private var polling: ScheduledFuture<*>? = null
    @Volatile private var generation = 0
    private var playing: Program? = null
    private var itemIndex = 0
    private var frameSequence = 0L
    private var finishedRevision: Long? = null
    private var foreground = false
    private data class PlaybackStatus(
        val revision: Long, val state: String, val firstFrameAt: Long = 0, val digest: String = ""
    )
    private val journal by lazy { PlaybackJournal(applicationContext) }
    private var activeStore: ProgramStore? = null
    @Volatile private var historyIssue = ""
    @Volatile private var playback = PlaybackStatus(0, "idle")
    private var rejectedRevision: Long? = null
    private lateinit var view: PlayerView
    private lateinit var image: ImageView
    private lateinit var fallback: TextView
    private lateinit var status: TextView
    private lateinit var player: ExoPlayer
    private lateinit var displayFrame: FrameLayout
    private var displayRotation = 0
    private val prefs by lazy { getSharedPreferences("device", MODE_PRIVATE) }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        displayRotation = prefs.getInt("rotation", 0)
        val viewport = object : FrameLayout(this) {
            override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
                val width = View.MeasureSpec.getSize(widthMeasureSpec)
                val height = View.MeasureSpec.getSize(heightMeasureSpec)
                val quarterTurn = displayRotation == 90 || displayRotation == 270
                displayFrame.layoutParams.width = if (quarterTurn) height else width
                displayFrame.layoutParams.height = if (quarterTurn) width else height
                super.onMeasure(widthMeasureSpec, heightMeasureSpec)
            }
        }.apply { setBackgroundColor(Color.BLACK) }
        val frame = FrameLayout(this)
        displayFrame = frame
        frame.rotation = displayRotation.toFloat()
        image = object : ImageView(this) {
            override fun onDraw(canvas: Canvas) {
                super.onDraw(canvas)
                if (drawable != null) confirmDisplay(true)
            }
        }.apply { scaleType = ImageView.ScaleType.FIT_CENTER }
        player = ExoPlayer.Builder(this).build().apply {
            repeatMode = Player.REPEAT_MODE_OFF
            volume = 0f
            addListener(object : Player.Listener {
                override fun onRenderedFirstFrame() = confirmDisplay(false)

                override fun onPlaybackStateChanged(state: Int) {
                    val program = playing ?: return
                    if (state == Player.STATE_ENDED && program.items[itemIndex].video &&
                        playback.state == "displaying") advance("media_end")
                }
                override fun onPlayerError(error: PlaybackException) {
                    rejectedRevision = playing?.revision
                    showFallback("播放失败", rejectedRevision)
                }
            })
        }
        // TextureView follows the rotation of the playback layout.
        view = (layoutInflater.inflate(R.layout.signage_video, frame, false) as PlayerView).apply {
            player = this@MainActivity.player
            useController = false
        }
        fallback = TextView(this).apply {
            gravity = Gravity.CENTER
            setTextColor(Color.WHITE)
            textSize = 24f
        }
        status = TextView(this).apply {
            setPadding(16, 12, 16, 12)
            setBackgroundColor(0xBB111111.toInt())
            setTextColor(Color.WHITE)
        }
        val settings = Button(this).apply {
            text = "设置"
            setOnClickListener { editConnection() }
        }
        frame.addView(view, FrameLayout.LayoutParams(-1, -1))
        frame.addView(image, FrameLayout.LayoutParams(-1, -1))
        frame.addView(fallback, FrameLayout.LayoutParams(-1, -1))
        frame.addView(status, FrameLayout.LayoutParams(-2, -2, Gravity.BOTTOM or Gravity.START))
        frame.addView(settings, FrameLayout.LayoutParams(-2, -2, Gravity.BOTTOM or Gravity.END))
        viewport.addView(frame, FrameLayout.LayoutParams(-1, -1, Gravity.CENTER))
        setContentView(viewport)
        showFallback("等待节目")
        frame.post(object : Runnable {
            override fun run() {
                if (isDestroyed) return
                if (playing?.valid() == false) showFallback("节目已到期")
                frame.postDelayed(this, 500)
            }
        })
        val url = prefs.getString("url", "").orEmpty()
        val token = prefs.getString("token", "").orEmpty()
        val deviceId = prefs.getLong("deviceId", 0)
        if (url.isBlank() || token.isBlank() || deviceId < 1) {
            if (deviceId < 1) prefs.edit().remove("token").apply()
            editConnection()
        } else start(URI(url), token, deviceId)
    }

    private fun editConnection() {
        val fields = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(32, 0, 32, 0) }
        val url = EditText(this).apply {
            hint = "http://10.0.2.2:8080"
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI
            setText(prefs.getString("url", ""))
        }
        val token = EditText(this).apply {
            hint = "一次性配对码"
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
        }
        fields.addView(url)
        fields.addView(token)
        val dialog = AlertDialog.Builder(this).setTitle("连接标牌服务").setView(fields)
            .setNegativeButton("取消", null).setPositiveButton("连接", null).create()
        dialog.setOnShowListener {
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
                val address = runCatching { URI(url.text.toString().trim()) }.getOrNull()
                val credential = token.text.toString().trim()
                if (address == null || address.scheme !in setOf("http", "https") ||
                    address.host == null || address.userInfo != null || address.query != null ||
                    address.fragment != null || address.path !in setOf("", "/")) {
                    url.error = "请输入服务地址与端口"
                    return@setOnClickListener
                }
                if (!credential.matches(Regex("[0-9a-fA-F]{16}"))) {
                    token.error = "请输入 16 位一次性配对码"
                    return@setOnClickListener
                }
                val button = dialog.getButton(AlertDialog.BUTTON_POSITIVE)
                button.isEnabled = false
                worker.execute {
                    val result = runCatching { pair(address, credential) }
                    runOnUiThread {
                        if (isDestroyed || !dialog.isShowing) return@runOnUiThread
                        button.isEnabled = true
                        result.onSuccess { (id, key) ->
                            saveConnection(address, key, id)
                            dialog.dismiss()
                        }.onFailure { token.error = "配对失败，请检查地址和配对码" }
                    }
                }
            }
        }
        dialog.show()
    }

    private fun pair(address: URI, code: String): Pair<Long, String> {
        val connection = address.resolve("/api/v1/device/pair").toURL().openConnection() as HttpURLConnection
        try {
            connection.requestMethod = "POST"
            connection.connectTimeout = 4000
            connection.readTimeout = 5000
            connection.instanceFollowRedirects = false
            connection.doOutput = true
            connection.setRequestProperty("Content-Type", "application/json")
            connection.outputStream.use {
                it.write(JSONObject().put("code", code).put("platform", "android").toString().toByteArray())
            }
            check(connection.responseCode == 200)
            val result = connection.inputStream.bufferedReader().use { JSONObject(it.readText()) }
            return result.getLong("device_id") to result.getString("token")
        } finally { connection.disconnect() }
    }

    private fun saveConnection(address: URI, credential: String, id: Long) {
        applyDisplayRotation(0)
        prefs.edit().putString("url", address.toString()).putString("token", credential)
            .putLong("deviceId", id).apply()
        start(address, credential, id)
    }

    private fun applyDisplayRotation(angle: Int) {
        if (displayRotation == angle) return
        displayRotation = angle
        displayFrame.rotation = angle.toFloat()
        displayFrame.requestLayout()
        prefs.edit().putInt("rotation", angle).apply()
    }

    private fun start(address: URI, token: String, deviceId: Long) {
        polling?.cancel(true)
        val session = ++generation
        rejectedRevision = null
        finishedRevision = null
        showFallback("正在连接")
        val store = ProgramStore(filesDir, address, token, deviceId)
        activeStore = store
        endHistory("interrupted", "player_restart")
        val metrics = resources.displayMetrics
        val width = metrics.widthPixels
        val height = metrics.heightPixels
        val appVersion = packageManager.getPackageInfo(packageName, 0).versionName.orEmpty()
        var cached: Program? = null
        var loaded = false
        polling = worker.scheduleWithFixedDelay({
            if (!loaded) {
                cached = store.restore()
                val restored = cached
                runOnUiThread {
                    if (generation == session && restored?.valid() == true) render(store, restored)
                }
                loaded = true
            }
            var failure = ""
            fun sendStatus() {
                if (generation != session) return
                val snapshot = playback
                val local = cached?.takeIf { it.valid() }
                val progress = store.transfer
                val details = JSONObject()
                    .put("app_version", appVersion.take(64))
                    .put("os_version", Build.VERSION.RELEASE.take(64))
                    .put("model", ("${Build.MANUFACTURER} ${Build.MODEL}").take(160))
                    .put("width", width).put("height", height)
                    .put("free_bytes", filesDir.usableSpace.coerceAtLeast(0))
                    .put("uptime_seconds", SystemClock.elapsedRealtime() / 1000)
                    .put("download_revision", progress.revision)
                    .put("download_bytes", progress.bytes).put("total_bytes", progress.total)
                    .put("verified_revision", local?.revision ?: 0)
                    .put("cache_expires_at", local?.expires?.toEpochMilli() ?: 0)
                    .put("first_frame_at", snapshot.firstFrameAt)
                    .put("playing_digest", snapshot.digest)
                    .put("failure", failure.ifEmpty { if (snapshot.state == "failed") "render_failed" else historyIssue })
                runCatching { store.report(snapshot.revision, snapshot.state, details) }
            }
            val state = try {
                cached = store.sync(cached, ::sendStatus) { angle ->
                    runOnUiThread {
                        if (generation == session) applyDisplayRotation(angle)
                    }
                }
                "已同步"
            } catch (_: ProgramStore.CredentialRejected) {
                store.forgetManifest()
                cached = null
                runOnUiThread {
                    if (generation == session) {
                        polling?.cancel(false)
                        prefs.edit().remove("token").remove("deviceId").apply()
                        applyDisplayRotation(0)
                        showFallback("凭据已失效，请重新配对")
                        status.text = "设备未连接"
                    }
                }
                return@scheduleWithFixedDelay
            } catch (_: Exception) {
                failure = if (store.transfer.revision > (cached?.revision ?: 0)) "download_failed" else "sync_failed"
                "连接异常，使用有效缓存"
            }
            sendStatus()
            if (generation == session) runCatching {
                val batch = journal.batch(store.scope)
                if (batch.length() > 0) {
                    val ack = store.upload(batch)
                    journal.acknowledge(store.scope, ack.accepted + ack.rejected)
                    if (ack.rejected.isNotEmpty()) historyIssue = "history_rejected"
                }
            }
            val program = cached
            runOnUiThread {
                if (generation != session) return@runOnUiThread
                if (program?.valid() == true) render(store, program)
                else if (playing != null) showFallback("节目已到期")
                status.text = if (playing == null) state else "$state · 版本 ${playing?.revision} · ${itemIndex + 1}/${playing?.items?.size}"
            }
        }, 0, 5, TimeUnit.SECONDS)
    }

    private fun render(store: ProgramStore, program: Program) {
        if (!foreground || playing?.revision == program.revision || rejectedRevision == program.revision ||
            finishedRevision == program.revision || !program.valid()) return
        endHistory("interrupted", "version_changed")
        showItem(store, program, 0)
    }

    private fun showItem(store: ProgramStore, program: Program, index: Int) {
        frameSequence++
        itemIndex = index
        val item = program.items[index]
        val uri = Uri.fromFile(store.media(item))
        playing = program
        playback = PlaybackStatus(program.revision, "rendering")
        fallback.visibility = View.GONE
        if (!item.video) {
            player.stop()
            view.visibility = View.GONE
            image.setImageURI(null)
            image.setImageURI(uri)
            if (image.drawable == null) {
                rejectedRevision = program.revision
                showFallback("图片解码失败", rejectedRevision)
                return
            }
            image.visibility = View.VISIBLE
        } else {
            image.visibility = View.GONE
            image.setImageDrawable(null)
            view.visibility = View.VISIBLE
            player.setMediaItem(MediaItem.fromUri(uri))
            player.prepare()
            player.play()
        }
    }

    private fun advance(reason: String) {
        val program = playing ?: return
        val store = activeStore ?: return
        if (!foreground || !program.valid()) {
            showFallback("节目已到期")
            return
        }
        endHistory("completed", reason)
        val next = program.next(itemIndex)
        if (next == null) {
            finishedRevision = program.revision
            playing = null
            showFallback("节目已播完")
        } else {
            showItem(store, program, next)
        }
    }

    private fun confirmDisplay(imageFrame: Boolean) {
        val program = playing ?: return
        val item = program.items[itemIndex]
        if (!foreground || !program.valid() || item.video == imageFrame || playback.state != "rendering") return
        playback = PlaybackStatus(program.revision, "displaying", System.currentTimeMillis(), item.digest)
        val store = activeStore ?: return
        runCatching { journal.start(store.scope, program.revision) }
            .onFailure { historyIssue = "history_storage_failed" }
        if (imageFrame && item.durationSeconds > 0) {
            val sequence = frameSequence
            image.postDelayed({
                if (sequence == frameSequence && playback.state == "displaying") advance("image_duration")
            }, item.durationSeconds * 1000L)
        }
    }

    private fun endHistory(kind: String, reason: String) {
        val store = activeStore ?: return
        runCatching { journal.finish(store.scope, kind, reason) }
            .onFailure { historyIssue = "history_storage_failed" }
    }

    private fun showFallback(message: String, failedRevision: Long? = null) {
        frameSequence++
        if (playing != null) endHistory("interrupted", if (failedRevision != null) "render_failed"
            else if (playing?.valid() == false) "expired" else "player_reset")
        playback = if (failedRevision == null) PlaybackStatus(0, "idle")
            else PlaybackStatus(failedRevision, "failed")
        playing = null
        player.stop()
        image.setImageDrawable(null)
        image.visibility = View.GONE
        view.visibility = View.GONE
        fallback.text = message
        fallback.visibility = View.VISIBLE
    }

    override fun onStart() {
        super.onStart()
        foreground = true
    }

    override fun onStop() {
        foreground = false
        if (playing != null) {
            endHistory("interrupted", "player_closed")
            showFallback("等待节目")
        }
        super.onStop()
    }

    override fun onDestroy() {
        generation++
        if (playing != null) endHistory("interrupted", "player_closed")
        worker.shutdownNow()
        player.release()
        super.onDestroy()
    }
}
