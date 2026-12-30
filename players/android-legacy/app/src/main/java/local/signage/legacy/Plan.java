package local.signage.legacy;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.text.ParseException;
import java.text.SimpleDateFormat;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

final class Plan {
    private static final Pattern TIMESTAMP = Pattern.compile(
            "(\\d{4}-\\d\\d-\\d\\dT\\d\\d:\\d\\d:\\d\\d)(?:\\.(\\d{1,9}))?(Z|[+-]\\d\\d:\\d\\d)");
    final long revision;
    final long stopId;
    final List<Slot> slots = new ArrayList<>();

    Plan(JSONObject value) throws JSONException, ParseException {
        require(value.getInt("schema_version") == 2);
        boolean stopped = value.optBoolean("stopped");
        revision = value.getLong(stopped ? "revision_floor" : "revision");
        stopId = stopped ? value.getLong("stop_id") : 0;
        require(stopped ? stopId > 0 && revision >= 0 : revision > 0);
        if (stopped) return;
        JSONArray entries = value.optJSONArray("slots");
        if (entries == null) {
            slots.add(new Slot(value, false));
        } else {
            require(entries.length() >= 1 && entries.length() <= 12);
            Slot previous = null;
            for (int i = 0; i < entries.length(); i++) {
                Slot slot = new Slot(entries.getJSONObject(i), true);
                require(previous == null || slot.starts >= previous.ends && slot.revision > previous.revision);
                slots.add(slot);
                previous = slot;
            }
            require(revision == previous.revision);
        }
        allItems(Long.MIN_VALUE);
    }

    Slot current(long now) {
        for (Slot slot : slots) if (slot.starts <= now && now < slot.ends) return slot;
        return null;
    }

    Map<String, Item> allItems(long now) throws JSONException {
        Map<String, Item> items = new LinkedHashMap<>();
        for (Slot slot : slots) {
            if (slot.ends <= now) continue;
            for (Item item : slot.items) {
                Item previous = items.put(item.digest, item);
                require(previous == null || previous.bytes == item.bytes && previous.video == item.video);
            }
        }
        return items;
    }

    static final class Slot {
        final long revision, starts, ends;
        final boolean loop;
        final List<Item> items = new ArrayList<>();

        Slot(JSONObject value, boolean scheduled) throws JSONException, ParseException {
            require(value.getInt("schema_version") == 2);
            revision = value.getLong("revision");
            starts = scheduled ? time(value.getString("starts_at")) : Long.MIN_VALUE;
            ends = time(value.getString("valid_until"));
            loop = value.getBoolean("loop");
            JSONArray entries = value.getJSONArray("items");
            require(revision > 0 && starts < ends && entries.length() >= 1 && entries.length() <= 50);
            for (int i = 0; i < entries.length(); i++) items.add(new Item(entries.getJSONObject(i)));
        }
    }

    static final class Item {
        final String digest;
        final long bytes;
        final int duration;
        final boolean video;

        Item(JSONObject value) throws JSONException {
            digest = value.getString("sha256");
            bytes = value.getLong("bytes");
            duration = value.getInt("duration_seconds");
            String mime = value.getString("mime");
            video = mime.equals("video/mp4");
            require(video || mime.equals("image/jpeg") || mime.equals("image/png"));
            require(digest.matches("[a-f0-9]{64}") && value.getString("url").equals("/api/v1/device/assets/" + digest));
            require(bytes > 0 && bytes <= (video ? 1024L : 32L) * 1024 * 1024);
            require(video ? duration == 0 : duration >= 1 && duration <= 3600);
        }
    }

    private static void require(boolean valid) throws JSONException {
        if (!valid) throw new JSONException("Invalid device manifest");
    }

    private static long time(String raw) throws ParseException {
        Matcher match = TIMESTAMP.matcher(raw);
        if (!match.matches()) throw new ParseException("Invalid RFC3339 timestamp", 0);
        String fraction = match.group(2) == null ? "" : match.group(2);
        String zone = match.group(3).equals("Z") ? "+0000" : match.group(3).replace(":", "");
        SimpleDateFormat format = new SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss.SSSZ", Locale.US);
        format.setLenient(false);
        return format.parse(match.group(1) + "." + (fraction + "000").substring(0, 3) + zone).getTime();
    }
}
