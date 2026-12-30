package local.signage.legacy;

import android.util.AtomicFile;

import org.json.JSONObject;

import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.Map;

final class PlayerStore {
    private static final int MAX_MANIFEST = 256 * 1024;
    final File directory;
    final Transport transport;
    private final AtomicFile manifest;
    private long rejectedFloor = -1;
    Plan plan;

    PlayerStore(File root, URI address, long deviceId, String token) {
        String scope = hex(sha256().digest((address + "#" + deviceId).getBytes(StandardCharsets.UTF_8)));
        directory = new File(root, scope);
        directory.mkdirs();
        manifest = new AtomicFile(new File(directory, "manifest.json"));
        transport = new Transport(address, token);
    }

    File media(Plan.Item item) { return new File(directory, item.digest); }

    void restore() throws Exception {
        File[] files = directory.listFiles();
        if (files != null) for (File file : files) if (file.getName().endsWith(".part")) file.delete();
        if (!manifest.getBaseFile().exists() && !new File(directory, "manifest.json.bak").exists()) return;
        try (InputStream input = manifest.openRead()) {
            Plan cached = new Plan(new JSONObject(Transport.read(input, MAX_MANIFEST)));
            for (Plan.Item item : cached.allItems(System.currentTimeMillis()).values()) {
                if (!verified(item)) throw new IOException("Invalid cached asset");
            }
            plan = cached;
        }
    }

    void sync() throws Exception {
        String update = fetch(plan == null || plan.stopId != 0 ? 0 : plan.revision);
        if (update == null) return;
        Plan next = new Plan(new JSONObject(update));
        if (applyStop(next, update)) return;
        if (next.revision <= Math.max(rejectedFloor, plan == null ? 0 : plan.revision)) return;
        Map<String, Plan.Item> needed = next.allItems(System.currentTimeMillis());
        for (Plan.Item item : needed.values()) {
            if (!verified(item) && !download(item, next.revision)) return;
        }
        if (replaced(next.revision)) return;
        save(update);
        plan = next;
        prune(needed);
    }

    private boolean applyStop(Plan next, String raw) throws IOException {
        if (next.stopId == 0) return false;
        if (plan != null && plan.stopId != 0 && plan.stopId == next.stopId) return true;
        try {
            save(raw);
            plan = next;
        } catch (IOException failure) {
            rejectedFloor = Math.max(rejectedFloor, next.revision);
            invalidate();
            throw failure;
        }
        return true;
    }

    void invalidate() {
        plan = null;
        manifest.delete();
    }

    private boolean replaced(long revision) throws Exception {
        String update = fetch(revision);
        if (update == null) return false;
        applyStop(new Plan(new JSONObject(update)), update);
        return true;
    }

    private String fetch(long revision) throws Exception {
        HttpURLConnection connection = transport.open("/api/v1/device/manifest?schedule=1");
        if (revision > 0) connection.setRequestProperty("If-None-Match", "\"" + revision + "\"");
        try {
            int code = connection.getResponseCode();
            if (code == 204 || code == 304) return null;
            if (code == 401) throw new Transport.Revoked();
            if (code != 200) throw new IOException("Manifest HTTP " + code);
            try (InputStream input = connection.getInputStream()) { return Transport.read(input, MAX_MANIFEST); }
        } finally {
            connection.disconnect();
        }
    }

    private boolean download(Plan.Item item, long revision) throws Exception {
        HttpURLConnection connection = transport.open("/api/v1/device/assets/" + item.digest);
        File pending = File.createTempFile("media-", ".part", directory);
        MessageDigest digest = sha256();
        long size = 0;
        long checkedAt = android.os.SystemClock.elapsedRealtime();
        try {
            int status = connection.getResponseCode();
            if (status == 401) throw new Transport.Revoked();
            if (status != 200) throw new IOException("Asset HTTP " + status);
            try (InputStream in = connection.getInputStream(); FileOutputStream out = new FileOutputStream(pending)) {
                byte[] buffer = new byte[65536];
                for (int count; (count = in.read(buffer)) != -1; ) {
                    size += count;
                    if (size > item.bytes) throw new IOException("Oversized asset");
                    digest.update(buffer, 0, count);
                    out.write(buffer, 0, count);
                    long now = android.os.SystemClock.elapsedRealtime();
                    if (now - checkedAt >= 5000) {
                        if (replaced(revision)) return false;
                        checkedAt = now;
                    }
                }
                out.getFD().sync();
            }
            if (size != item.bytes || !hex(digest.digest()).equals(item.digest) || !pending.renameTo(media(item))) {
                throw new IOException("Could not verify and commit asset");
            }
            return true;
        } finally {
            connection.disconnect();
            pending.delete();
        }
    }

    private void save(String raw) throws IOException {
        FileOutputStream out = manifest.startWrite();
        try {
            out.write(raw.getBytes(StandardCharsets.UTF_8));
            out.getFD().sync();
            manifest.finishWrite(out);
        } catch (IOException failure) {
            manifest.failWrite(out);
            throw failure;
        }
    }

    private boolean verified(Plan.Item item) throws IOException {
        File file = media(item);
        if (!file.isFile() || file.length() != item.bytes) return false;
        MessageDigest digest = sha256();
        try (FileInputStream stream = new FileInputStream(file)) {
            byte[] buffer = new byte[65536];
            for (int count; (count = stream.read(buffer)) != -1; ) digest.update(buffer, 0, count);
        }
        return hex(digest.digest()).equals(item.digest);
    }

    private void prune(Map<String, Plan.Item> keep) {
        File[] files = directory.listFiles();
        if (files != null) for (File file : files) {
            String name = file.getName();
            if (name.matches("[0-9a-f]{64}") && !keep.containsKey(name)) file.delete();
        }
    }

    private static MessageDigest sha256() {
        try { return MessageDigest.getInstance("SHA-256"); }
        catch (NoSuchAlgorithmException impossible) { throw new AssertionError(impossible); }
    }

    private static String hex(byte[] bytes) {
        StringBuilder result = new StringBuilder(bytes.length * 2);
        for (byte value : bytes) {
            result.append(Character.forDigit((value & 255) >> 4, 16));
            result.append(Character.forDigit(value & 15, 16));
        }
        return result.toString();
    }
}
