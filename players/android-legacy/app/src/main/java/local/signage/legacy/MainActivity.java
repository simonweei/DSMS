package local.signage.legacy;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.ActivityNotFoundException;
import android.content.ComponentName;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Canvas;
import android.graphics.Color;
import android.media.MediaPlayer;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.SystemClock;
import android.provider.Settings;
import android.text.InputType;
import android.util.DisplayMetrics;
import android.view.Gravity;
import android.view.KeyEvent;
import android.view.View;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;
import android.widget.VideoView;

import org.json.JSONObject;

import java.io.File;
import java.net.URI;
import java.util.UUID;
import java.util.concurrent.Executors;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ScheduledFuture;
import java.util.concurrent.TimeUnit;

public final class MainActivity extends Activity {
    private static final int MATCH = FrameLayout.LayoutParams.MATCH_PARENT;
    private final Handler ui = new Handler();
    private final ScheduledExecutorService worker = Executors.newSingleThreadScheduledExecutor();
    private SharedPreferences prefs;
    private Journal journal;
    private FrameLayout screen;
    private LinearLayout standby;
    private TextView message;
    private AlertDialog settings;
    private VideoView video;
    private View media;
    private DisplayMetrics display;
    private volatile PlayerStore session;
    private ScheduledFuture<?> polling;
    private Plan plan;
    private Plan.Slot slot;
    private int itemIndex;
    private int frame;
    private boolean resumed;
    private boolean settingsOpenedOnHold;
    private String instance;
    private volatile Status status = Status.idle(0);

    private final Runnable clock = new Runnable() {
        @Override public void run() {
            selectSlot();
            ui.postDelayed(this, 500);
        }
    };

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        display = getResources().getDisplayMetrics();
        prefs = getSharedPreferences("device", MODE_PRIVATE);
        journal = new Journal(getApplicationContext());
        screen = new FrameLayout(this);
        screen.setBackgroundColor(Color.BLACK);
        standby = new LinearLayout(this);
        standby.setOrientation(LinearLayout.VERTICAL);
        standby.setGravity(Gravity.CENTER);
        message = new TextView(this);
        message.setGravity(Gravity.CENTER);
        message.setTextSize(24);
        message.setTextColor(Color.WHITE);
        standby.addView(message);
        Button setup = new Button(this);
        setup.setText("设置");
        setup.setOnClickListener(view -> showSettings());
        standby.addView(setup);
        screen.addView(standby, new FrameLayout.LayoutParams(MATCH, MATCH));
        setContentView(screen);
        showStandby("等待配对");
        long id = prefs.getLong("id", 0);
        String token = prefs.getString("token", "");
        if (id > 0 && !token.isEmpty()) {
            try { start(Transport.address(prefs.getString("address", "")), id, token); }
            catch (IllegalArgumentException ignored) { showStandby("服务地址无效，请打开设置重新配对"); }
        } else {
            showSettings();
        }
    }

    @Override protected void onResume() {
        super.onResume();
        resumed = true;
        ui.post(clock);
    }

    @Override protected void onPause() {
        resumed = false;
        ui.removeCallbacks(clock);
        clearMedia("interrupted", "player_background");
        slot = null;
        status = Status.idle(0);
        super.onPause();
    }

    @Override protected void onDestroy() {
        ui.removeCallbacksAndMessages(null);
        session = null;
        if (polling != null) polling.cancel(true);
        worker.shutdown();
        super.onDestroy();
    }

    @Override public boolean dispatchKeyEvent(KeyEvent event) {
        int key = event.getKeyCode();
        if (key == KeyEvent.KEYCODE_MENU && event.getAction() == KeyEvent.ACTION_UP) {
            showSettings();
            return true;
        }
        if (media != null && (key == KeyEvent.KEYCODE_DPAD_CENTER || key == KeyEvent.KEYCODE_ENTER)) {
            if (event.getAction() == KeyEvent.ACTION_DOWN && event.getRepeatCount() > 0 && !settingsOpenedOnHold) {
                settingsOpenedOnHold = true;
                showSettings();
            }
            if (event.getAction() == KeyEvent.ACTION_UP) settingsOpenedOnHold = false;
            return true;
        }
        return super.dispatchKeyEvent(event);
    }

    private void showSettings() {
        if (settings != null && settings.isShowing()) return;
        LinearLayout fields = new LinearLayout(this);
        fields.setOrientation(LinearLayout.VERTICAL);
        int padding = (int) (20 * display.density);
        fields.setPadding(padding, padding, padding, padding);
        EditText address = new EditText(this);
        address.setSingleLine();
        address.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        address.setHint(BuildConfig.DEBUG ? "标牌服务地址（HTTPS 或测试 HTTP）" : "标牌服务地址（HTTPS）");
        address.setText(prefs.getString("address", ""));
        fields.addView(address);
        EditText code = new EditText(this);
        code.setSingleLine();
        code.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD);
        code.setHint("16 位一次性配对码");
        fields.addView(code);
        CheckBox boot = new CheckBox(this);
        boot.setText("开机后自动进入播放器");
        boot.setChecked(prefs.getBoolean("boot", false));
        fields.addView(boot);
        boolean paired = session != null;
        if (paired) {
            Button home = new Button(this);
            home.setText(homeEnabled() ? "停用标牌桌面入口" : "使用标牌作为默认桌面");
            home.setOnClickListener(view -> configureHome());
            fields.addView(home);
        }
        ScrollView scroll = new ScrollView(this);
        scroll.addView(fields);
        AlertDialog dialog = new AlertDialog.Builder(this).setTitle("连接标牌服务").setView(scroll)
                .setPositiveButton("配对", null).setNegativeButton("取消", null)
                .setNeutralButton(paired ? "保存自启设置" : null, (value, button) ->
                        prefs.edit().putBoolean("boot", boot.isChecked()).commit()).create();
        settings = dialog;
        dialog.getWindow().setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_STATE_ALWAYS_HIDDEN);
        dialog.show();
        Button connect = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
        connect.setOnClickListener(view -> {
            URI target;
            try { target = Transport.address(address.getText().toString()); }
            catch (IllegalArgumentException failure) { address.setError("请输入完整的终端服务地址"); return; }
            String pairing = code.getText().toString().trim();
            if (!pairing.matches("[0-9A-Fa-f]{16}")) { code.setError("配对码格式错误"); return; }
            boolean autoStart = boot.isChecked();
            connect.setEnabled(false);
            dialog.setCancelable(false);
            dialog.getButton(AlertDialog.BUTTON_NEGATIVE).setEnabled(false);
            if (paired) dialog.getButton(AlertDialog.BUTTON_NEUTRAL).setEnabled(false);
            worker.execute(() -> {
                try {
                    JSONObject binding = new Transport(target, "").post("/api/v1/device/pair",
                            new JSONObject().put("code", pairing).put("platform", "android").toString(), 200);
                    long id = binding.getLong("device_id");
                    String token = binding.getString("token");
                    if (id < 1 || token.isEmpty()) throw new IllegalArgumentException("Invalid pairing reply");
                    boolean saved = prefs.edit().putString("address", target.toString()).putString("token", token)
                            .putLong("id", id).putBoolean("boot", autoStart).commit();
                    ui.post(() -> {
                        if (isDestroyed()) return;
                        if (saved) { dialog.dismiss(); start(target, id, token); }
                        else pairFailed(dialog, code, "无法保存配对，请检查本机存储");
                    });
                } catch (Exception failure) {
                    ui.post(() -> {
                        if (!isDestroyed()) pairFailed(dialog, code, "配对失败，请检查地址、网络和配对码");
                    });
                }
            });
        });
    }

    private ComponentName homeComponent() {
        return new ComponentName(this, getPackageName() + ".SignageHome");
    }

    private boolean homeEnabled() {
        return getPackageManager().getComponentEnabledSetting(homeComponent()) == PackageManager.COMPONENT_ENABLED_STATE_ENABLED;
    }

    private void configureHome() {
        boolean enable = !homeEnabled();
        getPackageManager().setComponentEnabledSetting(homeComponent(),
                enable ? PackageManager.COMPONENT_ENABLED_STATE_ENABLED : PackageManager.COMPONENT_ENABLED_STATE_DEFAULT,
                PackageManager.DONT_KILL_APP);
        settings.dismiss();
        Intent home = new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        if (enable) {
            try {
                startActivity(new Intent(Settings.ACTION_HOME_SETTINGS));
                return;
            } catch (ActivityNotFoundException ignored) {
                Toast.makeText(this, "请在桌面选择中选 Signage Player 兼容版，并设为始终", Toast.LENGTH_LONG).show();
            }
        }
        startActivity(home);
    }

    private void pairFailed(AlertDialog dialog, EditText code, String error) {
        code.setError(error);
        code.requestFocus();
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).setEnabled(true);
        dialog.getButton(AlertDialog.BUTTON_NEGATIVE).setEnabled(true);
        dialog.getButton(AlertDialog.BUTTON_NEUTRAL).setEnabled(true);
        dialog.setCancelable(true);
    }

    private void start(URI address, long id, String token) {
        if (polling != null) polling.cancel(false);
        clearMedia("interrupted", "player_reconfigured");
        plan = null;
        slot = null;
        status = Status.idle(0);
        PlayerStore store = new PlayerStore(getFilesDir(), address, id, token);
        session = store;
        showStandby("等待节目");
        worker.execute(() -> {
            if (session != store) return;
            try { store.restore(); }
            catch (Exception failure) { update(store, "缓存不可用，正在重试"); }
            try { journal.recover(store.directory.getName()); }
            catch (RuntimeException ignored) {}
            update(store, "等待节目");
        });
        polling = worker.scheduleWithFixedDelay(() -> synchronize(store), 0, 4, TimeUnit.SECONDS);
    }

    private void synchronize(PlayerStore store) {
        if (session != store) return;
        try {
            store.sync();
            update(store, "等待节目");
            report(store, "");
            journal.flush(store.directory.getName(), store.transport);
        } catch (Transport.Revoked revoked) {
            if (session != store) return;
            store.invalidate();
            ui.post(() -> {
                if (session != store) return;
                prefs.edit().remove("id").remove("token").apply();
                session = null;
                if (polling != null) polling.cancel(false);
                plan = null;
                slot = null;
                clearMedia("interrupted", "credential_revoked");
                status = Status.idle(0);
                showStandby("凭据已失效，请重新配对");
            });
        } catch (Exception failure) {
            update(store, "连接或缓存异常，正在重试");
            if (session == store) {
                try { report(store, "sync_failed"); }
                catch (Exception ignored) {}
            }
        }
    }

    private void update(PlayerStore store, String idleMessage) {
        Plan next = store.plan;
        ui.post(() -> {
            if (session != store) return;
            plan = next;
            selectSlot();
            if (plan == null && slot == null) showStandby(idleMessage);
        });
    }

    private void report(PlayerStore store, String failure) throws Exception {
        if (session != store) return;
        Status displayStatus = status;
        Plan currentPlan = store.plan;
        Plan.Slot cached = currentPlan == null ? null : currentPlan.current(System.currentTimeMillis());
        long stop = currentPlan == null ? 0 : currentPlan.stopId;
        JSONObject details = new JSONObject().put("app_version", BuildConfig.VERSION_NAME)
                .put("os_version", Build.VERSION.RELEASE)
                .put("model", Build.MANUFACTURER + " " + Build.MODEL)
                .put("width", display.widthPixels).put("height", display.heightPixels)
                .put("free_bytes", Math.max(0, getFilesDir().getUsableSpace()))
                .put("uptime_seconds", SystemClock.elapsedRealtime() / 1000)
                .put("cached_plan_revision", currentPlan == null || stop != 0 ? 0 : currentPlan.revision)
                .put("verified_revision", cached == null ? 0 : cached.revision)
                .put("cache_expires_at", cached == null ? 0 : cached.ends)
                .put("first_frame_at", displayStatus.at).put("playing_digest", displayStatus.digest)
                .put("stop_id", displayStatus.stopId == stop ? stop : 0)
                .put("failure", displayStatus.name.equals("failed") ? "render_failed" : failure);
        store.transport.post("/api/v1/device/status", new JSONObject().put("revision", displayStatus.revision)
                .put("state", displayStatus.name).put("details", details).toString(), 204);
    }

    private void selectSlot() {
        if (!resumed) return;
        if (plan != null && plan.stopId != 0) {
            if (status.stopId != plan.stopId) {
                clearMedia("interrupted", "device_stopped");
                slot = null;
                status = Status.idle(plan.stopId);
                showStandby("终端已停播");
            }
            return;
        }
        Plan.Slot next = plan == null ? null : plan.current(System.currentTimeMillis());
        if (slot == next) {
            if (slot == null && status.stopId != 0) {
                status = Status.idle(0);
                showStandby("当前时段无节目");
            }
            return;
        }
        clearMedia("interrupted", slot != null && slot.ends <= System.currentTimeMillis() ? "expired" : "schedule_changed");
        slot = next;
        if (slot == null) {
            status = Status.idle(0);
            showStandby("当前时段无节目");
        } else {
            itemIndex = 0;
            render();
        }
    }

    private void render() {
        PlayerStore store = session;
        Plan.Slot current = slot;
        if (store == null || current == null) return;
        Plan.Item item = current.items.get(itemIndex);
        int sequence = ++frame;
        status = new Status(current.revision, "rendering", 0, "", 0);
        File file = store.media(item);
        if (item.video) {
            VideoView view = new VideoView(this);
            addMedia(view);
            video = view;
            view.setOnInfoListener((player, what, extra) -> {
                if (what == MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START) firstFrame(sequence, current, item);
                return false;
            });
            view.setOnCompletionListener(player -> {
                if (sequence == frame) advance("media_end");
            });
            view.setOnErrorListener((player, what, extra) -> {
                if (sequence == frame) failed(current);
                return true;
            });
            view.setVideoPath(file.getAbsolutePath());
            view.start();
            ui.postDelayed(() -> {
                if (sequence == frame && status.at == 0) failed(current);
            }, 12000);
        } else {
            Bitmap bitmap;
            try { bitmap = loadImage(file); }
            catch (RuntimeException | OutOfMemoryError failure) { bitmap = null; }
            if (bitmap == null) { failed(current); return; }
            ImageView image = new ImageView(this) {
                @Override protected void onDraw(Canvas canvas) {
                    super.onDraw(canvas);
                    if (sequence == frame && status.at == 0) {
                        firstFrame(sequence, current, item);
                        ui.postDelayed(() -> {
                            if (sequence == frame) advance("duration");
                        }, item.duration * 1000L);
                    }
                }
            };
            image.setScaleType(ImageView.ScaleType.FIT_CENTER);
            image.setImageBitmap(bitmap);
            addMedia(image);
        }
    }

    private Bitmap loadImage(File file) {
        BitmapFactory.Options options = new BitmapFactory.Options();
        options.inJustDecodeBounds = true;
        BitmapFactory.decodeFile(file.getAbsolutePath(), options);
        options.inSampleSize = 1;
        while (Math.max(options.outWidth, options.outHeight) / options.inSampleSize > 2048) options.inSampleSize *= 2;
        options.inJustDecodeBounds = false;
        return BitmapFactory.decodeFile(file.getAbsolutePath(), options);
    }

    private void addMedia(View view) {
        standby.setVisibility(View.GONE);
        media = view;
        screen.addView(view, new FrameLayout.LayoutParams(MATCH, MATCH, Gravity.CENTER));
        view.setOnLongClickListener(v -> { showSettings(); return true; });
        view.requestFocus();
    }

    private void firstFrame(int sequence, Plan.Slot current, Plan.Item item) {
        if (sequence != frame || status.at != 0 || !resumed) return;
        long now = System.currentTimeMillis();
        if (now < current.starts || now >= current.ends) return;
        instance = UUID.randomUUID().toString();
        status = new Status(current.revision, "displaying", now, item.digest, 0);
        event(instance, current.revision, "started", now, "first_frame");
    }

    private void advance(String reason) {
        Plan.Slot current = slot;
        if (current == null) return;
        long now = System.currentTimeMillis();
        if (now < current.starts || now >= current.ends) { selectSlot(); return; }
        clearMedia("completed", reason);
        if (++itemIndex < current.items.size()) {
            render();
        } else if (current.loop) {
            itemIndex = 0;
            render();
        } else {
            status = Status.idle(0);
            showStandby("节目已播完");
        }
    }

    private void failed(Plan.Slot current) {
        clearMedia("interrupted", "render_failed");
        status = new Status(current.revision, "failed", 0, "", 0);
        showStandby("素材播放失败");
    }

    private void clearMedia(String kind, String reason) {
        frame++;
        if (instance != null) {
            event(instance, status.revision, kind, System.currentTimeMillis(), reason);
            instance = null;
        }
        if (video != null) {
            video.stopPlayback();
            video = null;
        }
        if (media != null) {
            screen.removeView(media);
            media = null;
        }
        settingsOpenedOnHold = false;
    }

    private void event(String key, long revision, String kind, long at, String reason) {
        PlayerStore store = session;
        if (store != null) worker.execute(() -> {
            try { journal.event(store.directory.getName(), key, revision, kind, at, reason); }
            catch (RuntimeException ignored) {}
        });
    }

    private void showStandby(String text) {
        message.setText(text);
        standby.setVisibility(View.VISIBLE);
    }

    private static final class Status {
        final long revision, at, stopId;
        final String name, digest;

        Status(long revision, String name, long at, String digest, long stopId) {
            this.revision = revision;
            this.name = name;
            this.at = at;
            this.digest = digest;
            this.stopId = stopId;
        }

        static Status idle(long stopId) { return new Status(0, "idle", 0, "", stopId); }
    }
}
