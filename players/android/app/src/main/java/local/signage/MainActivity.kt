package local.signage

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.ComponentName
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Color
import android.graphics.Canvas
import android.net.Uri
import android.os.Bundle
import android.os.Build
import android.os.SystemClock
import android.provider.Settings
import org.json.JSONObject
import android.view.Gravity
import android.view.View
import android.view.WindowInsets
import android.view.WindowManager
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.Toast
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
        val revision: Long, val state: String, val firstFrameAt: Long = 0, val digest: String = "", val stopId: Long = 0
    )
    private val journal by lazy { PlaybackJournal(applicationContext) }
    private var activeStore: ProgramStore? = null
    private var readyPlan: SchedulePlan? = null
    @Volatile private var historyIssue = ""
    @Volatile private var playback = PlaybackStatus(0, "idle")
    private var rejectedRevision: Long? = null
    private lateinit var view: PlayerView
    private lateinit var image: ImageView
    private lateinit var controls: PlayerControls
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
        controls = PlayerControls(this) { editConnection() }
        if (Build.VERSION.SDK_INT >= 35) {
            // Only inset controls. The video and image still occupy the entire display.
            controls.setOnApplyWindowInsetsListener { overlay, insets ->
                val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
                with(bars) {
                    when (displayRotation) {
                        90 -> overlay.setPadding(top, right, bottom, left)
                        180 -> overlay.setPadding(right, bottom, left, top)
                        270 -> overlay.setPadding(bottom, left, top, right)
                        else -> overlay.setPadding(left, top, right, bottom)
                    }
                }
                insets
            }
        }
        frame.addView(view, FrameLayout.LayoutParams(-1, -1))
        frame.addView(image, FrameLayout.LayoutParams(-1, -1))
        frame.addView(controls, FrameLayout.LayoutParams(-1, -1))
        viewport.addView(frame, FrameLayout.LayoutParams(-1, -1, Gravity.CENTER))
        setContentView(viewport)
        frame.post(object : Runnable {
            override fun run() {
                if (isDestroyed) return
                val store = activeStore
                val next = readyPlan?.current()
                if (store != null && next != null) render(store, next)
                else if (playing != null) showFallback("当前时段无节目")
                frame.postDelayed(this, 500)
            }
        })
        val url = prefs.getString("url", "").orEmpty()
        val token = prefs.getString("token", "").orEmpty()
        val deviceId = prefs.getLong("deviceId", 0)
        if (url.isBlank() || token.isBlank() || deviceId < 1) {
            if (deviceId < 1) prefs.edit().remove("token").apply()
            showFallback("等待配对", help = "打开设置，输入服务地址和一次性配对码")
            controls.status.text = "设备未连接"
            editConnection()
        } else start(URI(url), token, deviceId)
    }

    private fun editConnection() {
        val configureHome = if (prefs.getLong("deviceId", 0) > 0) ::openHomeSettings else null
        val dialog = PairingDialog(this, prefs.getString("url", "").orEmpty(), configureHome)
        with(dialog) {
            connect.setOnClickListener {
                val address = runCatching { URI(url.text.toString().trim()) }.getOrNull()
                val credential = code.text.toString().trim()
                if (address == null || address.scheme !in setOf("http", "https") ||
                    address.host == null || address.userInfo != null || address.query != null ||
                    address.fragment != null || address.path !in setOf("", "/")) {
                    url.requestFocus()
                    url.error = "请输入完整的服务地址与端口"
                    return@setOnClickListener
                }
                if (!credential.matches(Regex("[0-9a-fA-F]{16}"))) {
                    code.requestFocus()
                    code.error = "请输入 16 位一次性配对码"
                    return@setOnClickListener
                }
                connect.isEnabled = false
                connect.text = "连接中…"
                worker.execute {
                    val result = runCatching { pair(address, credential) }
                    runOnUiThread {
                        if (isDestroyed || !dialog.isShowing) return@runOnUiThread
                        connect.isEnabled = true
                        connect.text = "连接"
                        result.onSuccess { (id, key) ->
                            saveConnection(address, key, id)
                            dialog.dismiss()
                        }.onFailure {
                            code.requestFocus()
                            code.error = "配对失败，请检查地址和配对码"
                        }
                    }
                }
            }
        }
        dialog.show()
    }

    private fun openHomeSettings() {
        val home = ComponentName(this, "$packageName.SignageHome")
        packageManager.setComponentEnabledSetting(home, PackageManager.COMPONENT_ENABLED_STATE_ENABLED,
            PackageManager.DONT_KILL_APP)
        try {
            startActivity(Intent(Settings.ACTION_HOME_SETTINGS))
        } catch (_: ActivityNotFoundException) {
            Toast.makeText(this, "请在系统设置中选择默认主屏幕应用", Toast.LENGTH_LONG).show()
        }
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
        controls.requestApplyInsets()
        prefs.edit().putInt("rotation", angle).apply()
    }

    private fun start(address: URI, token: String, deviceId: Long) {
        polling?.cancel(true)
        val session = ++generation
        rejectedRevision = null
        finishedRevision = null
        controls.status.text = "正在连接"
        showFallback("等待节目")
        val store = ProgramStore(filesDir, address, token, deviceId)
        activeStore = store
        readyPlan = null
        endHistory("interrupted", "player_restart")
        val metrics = resources.displayMetrics
        val width = metrics.widthPixels
        val height = metrics.heightPixels
        val appVersion = packageManager.getPackageInfo(packageName, 0).versionName.orEmpty()
        var cached: SchedulePlan? = null
        var loaded = false
        polling = worker.scheduleWithFixedDelay({
            if (!loaded) {
                cached = store.restore()
                val restored = cached
                runOnUiThread {
                    if (generation == session) {
                        readyPlan = restored
                        restored?.current()?.let { render(store, it) }
                        if (store.stopped != null) showFallback("终端已停播", help = "等待管理员恢复播放")
                    }
                }
                loaded = true
            }
            var failure = ""
            fun sendStatus() {
                if (generation != session) return
                val snapshot = playback
                val local = cached?.current()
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
                    .put("cached_plan_revision", cached?.revision ?: 0)
                    .put("cache_expires_at", local?.expires?.toEpochMilli() ?: 0)
                    .put("first_frame_at", snapshot.firstFrameAt)
                    .put("playing_digest", snapshot.digest)
                    .put("stop_id", snapshot.stopId)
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
                        readyPlan = null
                        polling?.cancel(false)
                        prefs.edit().remove("token").remove("deviceId").apply()
                        applyDisplayRotation(0)
                        showFallback("凭据已失效", help = "请打开设置，使用新的配对码重新连接")
                        controls.status.text = "设备未连接"
                    }
                }
                return@scheduleWithFixedDelay
            } catch (_: Exception) {
                failure = if (store.transfer.revision > (cached?.revision ?: 0)) "download_failed" else "sync_failed"
                if (cached != null) "连接异常，使用有效缓存" else "连接异常，正在重试"
            }
            val stop = store.stopped
            if (stop != null) {
                cached = null
                val confirmed = if (store.persistedStop) stop.id else 0
                runOnUiThread {
                    if (generation == session) {
                        readyPlan = null
                        if (playback.stopId != confirmed || confirmed == 0L) {
                            showFallback("终端已停播", help = "等待管理员恢复播放", stop = confirmed, reason = "device_stopped")
                        }
                        controls.status.text = if (confirmed > 0) "终端已停播" else "停播状态无法保存"
                    }
                }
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
            val plan = cached
            runOnUiThread {
                if (generation != session || stop != null) return@runOnUiThread
                readyPlan = plan
                val program = plan?.current()
                if (program != null) render(store, program)
                else if (playing != null) showFallback("当前时段无节目")
                controls.status.text = state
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
        controls.showMedia()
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

    private fun showFallback(message: String, failedRevision: Long? = null, help: String = "新节目下发后将自动播放",
                             stop: Long = 0, reason: String = "player_reset") {
        frameSequence++
        if (playing != null) endHistory("interrupted", if (failedRevision != null) "render_failed"
            else if (playing?.valid() == false) "expired" else reason)
        playing = null
        player.stop()
        image.setImageDrawable(null)
        image.visibility = View.GONE
        view.visibility = View.GONE
        controls.showMessage(message, if (failedRevision == null) help else "请在管理端检查素材并重新发布节目")
        playback = if (failedRevision == null) PlaybackStatus(0, "idle", stopId = stop)
            else PlaybackStatus(failedRevision, "failed")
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
