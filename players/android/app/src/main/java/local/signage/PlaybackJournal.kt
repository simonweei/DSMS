package local.signage

import android.content.ContentValues
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper
import org.json.JSONArray
import org.json.JSONObject
import java.util.UUID

internal class PlaybackJournal(context: Context) : SQLiteOpenHelper(context, "playback-journal.db", null, 1) {
    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL("CREATE TABLE pending(seq INTEGER PRIMARY KEY, scope TEXT NOT NULL, id TEXT NOT NULL UNIQUE, payload TEXT NOT NULL)")
        db.execSQL("CREATE INDEX pending_scope ON pending(scope,seq)")
        db.execSQL("CREATE TABLE active(scope TEXT PRIMARY KEY, instance TEXT NOT NULL, revision INTEGER NOT NULL)")
    }

    override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) =
        error("Unsupported playback journal schema")

    @Synchronized
    fun start(scope: String, revision: Long) = transaction { db ->
        finish(db, scope, "interrupted", "new_playback")
        val instance = UUID.randomUUID().toString()
        append(db, scope, instance, revision, "started", "")
        db.insertOrThrow("active", null, ContentValues().apply {
            put("scope", scope)
            put("instance", instance)
            put("revision", revision)
        })
        Unit
    }

    @Synchronized
    fun finish(scope: String, kind: String, reason: String) =
        transaction { db -> finish(db, scope, kind, reason) }

    private fun finish(db: SQLiteDatabase, scope: String, kind: String, reason: String) {
        val active = db.rawQuery("SELECT instance,revision FROM active WHERE scope=?", arrayOf(scope)).use {
            if (it.moveToFirst()) it.getString(0) to it.getLong(1) else null
        } ?: return
        append(db, scope, active.first, active.second, kind, reason)
        db.delete("active", "scope=?", arrayOf(scope))
    }

    @Synchronized
    fun batch(scope: String): JSONArray {
        val events = JSONArray()
        readableDatabase.rawQuery("SELECT payload FROM pending WHERE scope=? ORDER BY seq LIMIT 50", arrayOf(scope)).use {
            while (it.moveToNext()) events.put(JSONObject(it.getString(0)))
        }
        return events
    }

    @Synchronized
    fun acknowledge(scope: String, ids: List<String>) = transaction { db ->
        for (id in ids) db.delete("pending", "scope=? AND id=?", arrayOf(scope, id))
    }

    private fun append(db: SQLiteDatabase, scope: String, instance: String, revision: Long, kind: String, reason: String) {
        val id = UUID.randomUUID().toString()
        val payload = JSONObject().put("id", id).put("instance", instance).put("revision", revision)
            .put("kind", kind).put("reason", reason).put("occurred_at", System.currentTimeMillis())
        db.insertOrThrow("pending", null, ContentValues().apply {
            put("scope", scope)
            put("id", id)
            put("payload", payload.toString())
        })
    }

    private fun <T> transaction(block: (SQLiteDatabase) -> T): T {
        val db = writableDatabase
        db.beginTransaction()
        try {
            return block(db).also { db.setTransactionSuccessful() }
        } finally { db.endTransaction() }
    }
}
