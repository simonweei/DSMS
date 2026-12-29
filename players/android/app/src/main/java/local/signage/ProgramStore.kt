package local.signage

import java.nio.file.Files
import java.nio.file.StandardCopyOption
import org.json.JSONObject
import org.json.JSONArray
import java.io.File
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URI
import java.security.MessageDigest
import java.time.Instant

internal data class ProgramItem(val digest: String, val mime: String, val size: Long, val durationSeconds: Int) {
    val video get() = mime == "video/mp4"

    companion object {
        fun parse(asset: JSONObject): ProgramItem {
            val item = ProgramItem(asset.getString("sha256"), asset.getString("mime"),
                asset.getLong("bytes"), asset.getInt("duration_seconds"))
            require(item.digest.matches(Regex("[0-9a-f]{64}")))
            require(item.mime in setOf("image/jpeg", "image/png", "video/mp4"))
            val limitMiB = if (item.video) 1024L else 32L
            require(item.size in 1..(limitMiB * 1024 * 1024))
            require(asset.getString("url") == "/api/v1/device/assets/" + item.digest)
            require(if (item.video) item.durationSeconds == 0 else item.durationSeconds in 1..3600)
            return item
        }
    }
}

internal data class Program(val revision: Long, val expires: Instant, val items: List<ProgramItem>, val loop: Boolean,
    val starts: Instant = Instant.MIN) {
    fun valid(now: Instant = Instant.now()) = !now.isBefore(starts) && now.isBefore(expires)
    fun next(index: Int): Int? = if (index + 1 < items.size) index + 1 else if (loop) 0 else null

    companion object {
        fun parse(json: JSONObject): Program {
            require(json.getInt("schema_version") == 2)
            val entries = json.getJSONArray("items")
            require(entries.length() in 1..50)
            val items = (0 until entries.length()).map { ProgramItem.parse(entries.getJSONObject(it)) }
            require(items.groupBy { it.digest }.values.all { repeated ->
                repeated.all { it.size == repeated.first().size && it.mime == repeated.first().mime }
            })
            return Program(json.getLong("revision"), Instant.parse(json.getString("valid_until")), items,
                json.getBoolean("loop")).also { require(it.revision > 0) }
        }
    }
}

internal data class SchedulePlan(val revision: Long, val programs: List<Program>) {
    fun current(now: Instant = Instant.now()) = programs.firstOrNull { it.valid(now) }
    fun futureItems(now: Instant = Instant.now()) = programs.filter { now.isBefore(it.expires) }
        .flatMap { it.items }.distinctBy { it.digest }

    companion object {
        fun parse(json: JSONObject): SchedulePlan {
            require(json.getInt("schema_version") == 2)
            val slots = json.optJSONArray("slots")
            if (slots == null) {
                val program = Program.parse(json)
                return SchedulePlan(program.revision, listOf(program))
            }
            require(slots.length() in 1..12)
            val programs = (0 until slots.length()).map {
                val slot = slots.getJSONObject(it)
                Program.parse(slot).copy(starts = Instant.parse(slot.getString("starts_at")))
            }
            require(programs.all { it.starts.isBefore(it.expires) })
            require(programs.zipWithNext().all { (left, right) ->
                !right.starts.isBefore(left.expires) && right.revision > left.revision
            })
            val revision = json.getLong("revision")
            require(revision == programs.last().revision)
            return SchedulePlan(revision, programs)
        }
    }
}

internal class ProgramStore(root: File, private val base: URI, private val token: String, deviceId: Long) {
    val scope = hash((base.toString() + "#device=" + deviceId).toByteArray())
    private val folder = File(root, scope).apply { mkdirs() }
    data class Transfer(val revision: Long = 0, val bytes: Long = 0, val total: Long = 0)
    var transfer = Transfer()
        private set
    private val pointer = File(folder, "manifest.json")
    data class Stop(val id: Long, val revisionFloor: Long)
    var stopped: Stop? = null
        private set
    var persistedStop = false
        private set
    fun media(item: ProgramItem) = File(folder, item.digest)

    class CredentialRejected : IOException("Device credential rejected")

    fun forgetManifest() { pointer.delete() }

    fun restore(): SchedulePlan? = try {
        val raw = pointer.readText()
        if (readStop(raw) != null) {
            persistedStop = true
            null
        } else {
            val plan = SchedulePlan.parse(JSONObject(raw))
            plan.takeIf { it.futureItems().all { item -> verified(media(item), item) } }
        }
    } catch (_: Exception) { null }

    fun sync(current: SchedulePlan?, progress: () -> Unit, display: (Int) -> Unit): SchedulePlan? {
        val raw = fetchManifest(current?.revision, display) ?: return current.takeIf { stopped == null }
        if (raw.isEmpty()) return current.takeIf { stopped == null }
        if (applyStop(raw)) return null
        val candidate = SchedulePlan.parse(JSONObject(raw))
        if (candidate.revision <= maxOf(current?.revision ?: 0, stopped?.revisionFloor ?: 0)) {
            return current.takeIf { stopped == null }
        }
        val missing = candidate.futureItems().filterNot { verified(media(it), it) }
        val total = missing.sumOf { it.size }
        var completed = 0L
        var lastCheck = System.nanoTime()
        try {
            for (item in missing) {
                val alreadyDownloaded = completed
                download(item, media(item)) { bytes ->
                    transfer = Transfer(candidate.revision, alreadyDownloaded + bytes, total)
                    if (System.nanoTime() - lastCheck >= 5_000_000_000L) {
                        lastCheck = System.nanoTime()
                        if (!stillTarget(candidate, display)) throw TargetChanged()
                    }
                    progress()
                }
                completed += item.size
            }
        } catch (_: TargetChanged) {
            return current.takeIf { stopped == null }
        }
        if (!stillTarget(candidate, display)) return current.takeIf { stopped == null }
        writeManifest(raw)
        stopped = null
        persistedStop = false
        return candidate
    }

    private class TargetChanged : IOException()

    private fun stillTarget(candidate: SchedulePlan, display: (Int) -> Unit): Boolean {
        val replacement = fetchManifest(candidate.revision, display)
        if (replacement == null) return true
        applyStop(replacement)
        return false
    }

    private fun fetchManifest(revision: Long?, display: (Int) -> Unit): String? {
        val connection = connect("/api/v1/device/manifest?schedule=1")
        if (revision != null) connection.setRequestProperty("If-None-Match", "\"$revision\"")
        return try {
            val code = connection.responseCode
            if (code == 200 || code == 204 || code == 304) {
                val angle = (connection.getHeaderField("X-Display-Rotation") ?: "0").toIntOrNull()
                if (angle != null && angle in listOf(0, 90, 180, 270)) display(angle)
            }
            when (code) {
                204 -> ""
                304 -> null
                401 -> throw CredentialRejected()
                200 -> connection.inputStream.use { input ->
                    val buffer = ByteArray(262145)
                    var size = 0
                    while (size < buffer.size) {
                        val count = input.read(buffer, size, buffer.size - size)
                        if (count < 0) break
                        size += count
                    }
                    require(size < buffer.size)
                    buffer.decodeToString(0, size)
                }
                else -> throw IOException("Manifest HTTP ${connection.responseCode}")
            }
        } finally { connection.disconnect() }
    }

    private fun readStop(raw: String): Stop? {
        if (raw.isEmpty()) return null
        val json = JSONObject(raw)
        if (json.getInt("schema_version") != 2 || !json.optBoolean("stopped")) return null
        return Stop(json.getLong("stop_id"), json.getLong("revision_floor")).also {
            require(it.id > 0 && it.revisionFloor >= 0)
            stopped = it
        }
    }

    private fun applyStop(raw: String): Boolean {
        val previous = stopped
        val stop = readStop(raw) ?: return false
        if (previous != stop || !persistedStop) {
            persistedStop = false
            try {
                writeManifest(raw)
                persistedStop = true
            } catch (error: IOException) {
                pointer.delete()
                throw error
            }
        }
        transfer = Transfer()
        return true
    }

    private fun writeManifest(raw: String) {
        val pending = File.createTempFile("manifest-", ".part", folder)
        try {
            pending.outputStream().use { output ->
                output.write(raw.toByteArray())
                output.fd.sync()
            }
            Files.move(pending.toPath(), pointer.toPath(),
                StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING)
        } finally {
            pending.delete()
        }
    }

    fun report(revision: Long, state: String, details: JSONObject) {
        val connection = connect("/api/v1/device/status")
        try {
            connection.requestMethod = "POST"
            connection.doOutput = true
            connection.setRequestProperty("Content-Type", "application/json")
            val payload = JSONObject().put("revision", revision).put("state", state).put("details", details)
            connection.outputStream.use { it.write(payload.toString().toByteArray()) }
            check(connection.responseCode == 204) { "Status HTTP ${connection.responseCode}" }
        } finally {
            connection.disconnect()
        }
    }

    data class Acknowledgement(val accepted: List<String>, val rejected: List<String>)

    fun upload(events: JSONArray): Acknowledgement {
        val connection = connect("/api/v1/device/events")
        try {
            connection.requestMethod = "POST"
            connection.doOutput = true
            connection.setRequestProperty("Content-Type", "application/json")
            connection.outputStream.use { it.write(events.toString().toByteArray()) }
            check(connection.responseCode == 200) { "Events HTTP ${connection.responseCode}" }
            val reply = connection.inputStream.bufferedReader().use { JSONObject(it.readText()) }

            val sent = (0 until events.length()).map { events.getJSONObject(it).getString("id") }.toSet()
            fun ids(key: String): List<String> {
                val values = reply.getJSONArray(key)
                return (0 until values.length()).map(values::getString).filter(sent::contains)
            }
            return Acknowledgement(ids("accepted"), ids("rejected"))
        } finally { connection.disconnect() }
    }

    private fun download(item: ProgramItem, target: File, progress: (Long) -> Unit) {
        progress(0)
        val temporary = File.createTempFile("download-", ".part", folder)
        val connection = connect("/api/v1/device/assets/" + item.digest)
        try {
            if (connection.responseCode == 401) throw CredentialRejected()
            check(connection.responseCode == 200) { "Download HTTP ${connection.responseCode}" }
            connection.inputStream.use { input ->
                temporary.outputStream().use { output ->
                    val buffer = ByteArray(64 * 1024)
                    var total = 0L
                    var lastReport = System.nanoTime()
                    while (true) {
                        val count = input.read(buffer)
                        if (count < 0) break
                        total += count
                        check(total <= item.size) { "Asset exceeds declared size" }
                        output.write(buffer, 0, count)
                        if (System.nanoTime() - lastReport >= 5_000_000_000L) {
                            progress(total)
                            lastReport = System.nanoTime()
                        }
                    }
                    output.fd.sync()
                }
            }
            check(verified(temporary, item)) { "Asset hash or length mismatch" }
            Files.move(temporary.toPath(), target.toPath(), StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING)
            progress(item.size)
        } finally {
            connection.disconnect()
            temporary.delete()
        }
    }

    private fun connect(path: String): HttpURLConnection =
        (base.resolve(path).toURL().openConnection() as HttpURLConnection).apply {
            connectTimeout = 3500
            readTimeout = 5000
            instanceFollowRedirects = false
            setRequestProperty("Authorization", "Bearer " + token)
        }

    private fun verified(file: File, item: ProgramItem): Boolean {
        if (!file.isFile || file.length() != item.size) return false
        val digest = MessageDigest.getInstance("SHA-256")
        file.inputStream().use { input ->
            val buffer = ByteArray(64 * 1024)
            while (true) {
                val count = input.read(buffer)
                if (count < 0) break
                digest.update(buffer, 0, count)
            }
        }
        return hex(digest.digest()) == item.digest
    }

    private fun hash(bytes: ByteArray) = hex(MessageDigest.getInstance("SHA-256").digest(bytes))
    private fun hex(bytes: ByteArray) = bytes.joinToString("") { "%02x".format(it) }
}
