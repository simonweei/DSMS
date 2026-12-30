package local.signage.legacy;

import android.app.Activity;
import android.app.AlertDialog;
import android.app.Instrumentation;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.os.Bundle;
import android.os.SystemClock;
import android.view.View;
import android.view.ViewGroup;
import android.widget.CheckBox;
import android.widget.EditText;

import java.lang.reflect.Field;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.atomic.AtomicReference;

/** Real pairing flow on a provisioned API 19 test device with an isolated server. */
public final class PairingTest extends Instrumentation {
    private Bundle arguments;

    @Override public void onCreate(Bundle arguments) {
        this.arguments = arguments;
        start();
    }

    @Override public void onStart() {
        Bundle result = new Bundle();
        try {
            runPairing();
            result.putString("stream", "\nPASS: pairing persisted, with boot startup enabled\n");
            finish(Activity.RESULT_OK, result);
        } catch (Exception failure) {
            result.putString("stream", "\nFAIL: " + failure.getMessage() + "\n");
            finish(Activity.RESULT_CANCELED, result);
        }
    }

    private void runPairing() throws Exception {
        Context target = getTargetContext();
        SharedPreferences prefs = target.getSharedPreferences("device", Context.MODE_PRIVATE);
        if (prefs.getLong("id", 0) > 0) throw new IllegalStateException("Use an unpaired test installation");
        String endpoint = arguments.getString("address");
        String code = arguments.getString("code");
        if (endpoint == null || code == null) throw new IllegalArgumentException("Missing isolated test connection details");
        Activity activity = startActivitySync(new Intent(target, MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
        Field field = MainActivity.class.getDeclaredField("settings");
        field.setAccessible(true);
        AtomicReference<Exception> failure = new AtomicReference<>();
        runOnMainSync(() -> {
            try {
                AlertDialog dialog = (AlertDialog) field.get(activity);
                View root = dialog.getWindow().getDecorView();
                List<EditText> edits = new ArrayList<>();
                List<CheckBox> switches = new ArrayList<>();
                collect(root, EditText.class, edits);
                collect(root, CheckBox.class, switches);
                if (edits.size() != 2 || switches.size() != 1) throw new IllegalStateException("Unexpected pairing dialog");
                edits.get(0).setText(endpoint);
                edits.get(1).setText(code);
                switches.get(0).setChecked(true);
                dialog.getButton(AlertDialog.BUTTON_POSITIVE).performClick();
            } catch (Exception error) {
                failure.set(error);
            }
        });
        if (failure.get() != null) throw failure.get();
        long deadline = SystemClock.elapsedRealtime() + 15000;
        while (SystemClock.elapsedRealtime() < deadline && prefs.getLong("id", 0) == 0) {
            SystemClock.sleep(250);
        }
        if (prefs.getLong("id", 0) == 0 || !prefs.getBoolean("boot", false)) {
            throw new IllegalStateException("Pairing was not committed by the player");
        }
    }

    private static <T extends View> void collect(View view, Class<T> type, List<T> output) {
        if (type.isInstance(view)) output.add(type.cast(view));
        if (view instanceof ViewGroup) {
            ViewGroup group = (ViewGroup) view;
            for (int i = 0; i < group.getChildCount(); i++) collect(group.getChildAt(i), type, output);
        }
    }
}
