package local.signage.legacy;

import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.database.sqlite.SQLiteDatabase;
import android.database.sqlite.SQLiteOpenHelper;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.UUID;

final class Journal extends SQLiteOpenHelper {
    Journal(Context context) { super(context, "playback.sqlite", null, 1); }

    @Override public void onCreate(SQLiteDatabase db) {
        db.execSQL("CREATE TABLE events (seq INTEGER PRIMARY KEY, scope TEXT NOT NULL, id TEXT NOT NULL,"
                + " instance TEXT NOT NULL, revision INTEGER NOT NULL, kind TEXT NOT NULL,"
                + " occurred_at INTEGER NOT NULL, reason TEXT NOT NULL)");
        db.execSQL("CREATE INDEX events_scope ON events(scope, seq)");
        db.execSQL("CREATE TABLE active (scope TEXT PRIMARY KEY, instance TEXT NOT NULL, revision INTEGER NOT NULL)");
    }

    @Override public void onUpgrade(SQLiteDatabase db, int oldVersion, int newVersion) {}

    void event(String scope, String instance, long revision, String kind, long at, String reason) {
        SQLiteDatabase db = getWritableDatabase();
        db.beginTransaction();
        try {
            append(db, scope, instance, revision, kind, at, reason);
            if (kind.equals("started")) {
                ContentValues active = new ContentValues();
                active.put("scope", scope);
                active.put("instance", instance);
                active.put("revision", revision);
                db.insertWithOnConflict("active", null, active, SQLiteDatabase.CONFLICT_REPLACE);
            } else {
                db.delete("active", "scope=? AND instance=?", new String[]{scope, instance});
            }
            db.setTransactionSuccessful();
        } finally { db.endTransaction(); }
    }

    void recover(String scope) {
        try (Cursor cursor = getReadableDatabase().rawQuery("SELECT instance,revision FROM active WHERE scope=?",
                new String[]{scope})) {
            if (cursor.moveToFirst()) event(scope, cursor.getString(0), cursor.getLong(1),
                    "interrupted", System.currentTimeMillis(), "player_restart");
        }
    }

    private void append(SQLiteDatabase db, String scope, String instance, long revision, String kind, long at, String reason) {
        ContentValues values = new ContentValues();
        values.put("scope", scope);
        values.put("id", UUID.randomUUID().toString());
        values.put("instance", instance);
        values.put("revision", revision);
        values.put("kind", kind);
        values.put("occurred_at", at);
        values.put("reason", reason);
        db.insertOrThrow("events", null, values);
        db.execSQL("DELETE FROM events WHERE seq IN (SELECT seq FROM events WHERE scope=?"
                + " ORDER BY seq DESC LIMIT -1 OFFSET 2000)", new Object[]{scope});
    }

    void flush(String scope, Transport transport) throws Exception {
        JSONArray batch = new JSONArray();
        try (Cursor cursor = getReadableDatabase().rawQuery(
                "SELECT id,instance,revision,kind,occurred_at,reason FROM events WHERE scope=? ORDER BY seq LIMIT 50",
                new String[]{scope})) {
            while (cursor.moveToNext()) {
                batch.put(new JSONObject().put("id", cursor.getString(0)).put("instance", cursor.getString(1))
                        .put("revision", cursor.getLong(2)).put("kind", cursor.getString(3))
                        .put("occurred_at", cursor.getLong(4)).put("reason", cursor.getString(5)));
            }
        }
        if (batch.length() == 0) return;
        JSONObject ack = transport.post("/api/v1/device/events", batch.toString(), 200);
        SQLiteDatabase db = getWritableDatabase();
        db.beginTransaction();
        try {
            erase(db, scope, ack.getJSONArray("accepted"));
            erase(db, scope, ack.getJSONArray("rejected"));
            db.setTransactionSuccessful();
        } finally { db.endTransaction(); }
    }

    private void erase(SQLiteDatabase db, String scope, JSONArray ids) throws Exception {
        for (int i = 0; i < ids.length(); i++) {
            db.delete("events", "scope=? AND id=?", new String[]{scope, ids.getString(i)});
        }
    }
}
