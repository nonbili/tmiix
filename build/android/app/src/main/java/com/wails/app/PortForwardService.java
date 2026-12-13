package com.wails.app;

import android.app.Activity;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.util.Log;

import androidx.annotation.Nullable;
import androidx.core.app.NotificationCompat;
import androidx.core.app.ServiceCompat;
import androidx.core.content.ContextCompat;

import java.lang.ref.WeakReference;
import java.nio.charset.StandardCharsets;

/**
 * Keeps the process running while port forwards are on, so that another app,
 * such as an RDP client, can use them while Tmiix is in the background.
 * port_forward.go calls update through forward_service_android.go.
 */
public class PortForwardService extends Service {
    private static final String TAG = "PortForwardService";
    private static final String CHANNEL_ID = "port_forwards";
    private static final int NOTIFICATION_ID = 0x7046; // "pF"
    static final int NOTIFICATION_PERMISSION_REQUEST = 1004;
    private static final String POST_NOTIFICATIONS = "android.permission.POST_NOTIFICATIONS";

    private static final Handler mainHandler = new Handler(Looper.getMainLooper());
    private static volatile Context appContext;
    private static volatile WeakReference<Activity> activity = new WeakReference<>(null);
    // Main thread only. The latest state that Go reported.
    private static int latestCount;
    private static String latestText = "";
    // Main thread only. starting is set from startForegroundService until
    // onStartCommand, and instance while the service runs in the foreground.
    private static boolean starting;
    private static PortForwardService instance;

    private static native void nativeAttach();

    /** Call after WailsBridge has loaded the native library. */
    static void attach(Activity current) {
        appContext = current.getApplicationContext();
        activity = new WeakReference<>(current);
        nativeAttach();
    }

    static void detach(Activity current) {
        if (activity.get() == current) activity = new WeakReference<>(null);
    }

    // Called from Go, on any thread, once a forward has started.
    static void requestNotificationPermission() {
        if (Build.VERSION.SDK_INT < 33) return;
        mainHandler.post(() -> {
            Activity current = activity.get();
            if (current == null || current.isFinishing()
                    || current.checkSelfPermission(POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) {
                return;
            }
            // After the user has denied it twice, Android answers without asking.
            current.requestPermissions(new String[]{POST_NOTIFICATIONS}, NOTIFICATION_PERMISSION_REQUEST);
        });
    }

    /** MainActivity passes on the answer. A running service shows its notification now. */
    static void onPermissionResult(int[] grantResults) {
        if (grantResults.length == 0 || grantResults[0] != PackageManager.PERMISSION_GRANTED) return;
        Context context = appContext;
        if (instance != null && context != null && latestCount > 0) {
            notificationManager(context).notify(NOTIFICATION_ID, notification(context, latestCount, latestText));
        }
    }

    // Called from Go, on any thread.
    static void update(final int count, byte[] textBytes) {
        final String text = new String(textBytes, StandardCharsets.UTF_8).trim();
        mainHandler.post(() -> {
            Context context = appContext;
            if (context == null) return;
            latestCount = count;
            latestText = text;
            try {
                if (instance != null) {
                    if (count > 0) {
                        notificationManager(context).notify(NOTIFICATION_ID, notification(context, count, text));
                    } else {
                        instance.finish();
                    }
                } else if (count > 0 && !starting) {
                    // Forwards start from the UI, so the app is in front and may
                    // start a foreground service.
                    ContextCompat.startForegroundService(context, new Intent(context, PortForwardService.class));
                    starting = true;
                }
                // While starting, onStartCommand reads the latest state: a service
                // started this way must call startForeground before it may stop.
            } catch (Exception e) {
                Log.e(TAG, "update failed", e);
            }
        });
    }

    private static NotificationManager notificationManager(Context context) {
        return (NotificationManager) context.getSystemService(NOTIFICATION_SERVICE);
    }

    private static Notification notification(Context context, int count, String text) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            notificationManager(context).createNotificationChannel(new NotificationChannel(
                    CHANNEL_ID, "Port forwards", NotificationManager.IMPORTANCE_LOW));
        }
        PendingIntent open = null;
        Intent launch = context.getPackageManager().getLaunchIntentForPackage(context.getPackageName());
        if (launch != null) {
            open = PendingIntent.getActivity(context, 0, launch, PendingIntent.FLAG_IMMUTABLE);
        }
        String title = count == 1 ? "Forwarding 1 port" : "Forwarding " + count + " ports";
        String first = text.contains("\n") ? text.substring(0, text.indexOf('\n')) : text;
        return new NotificationCompat.Builder(context, CHANNEL_ID)
                .setSmallIcon(android.R.drawable.ic_menu_share)
                .setContentTitle(title)
                .setContentText(first)
                .setStyle(new NotificationCompat.BigTextStyle().bigText(text))
                .setOngoing(true)
                .setOnlyAlertOnce(true)
                .setContentIntent(open)
                .build();
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        starting = false;
        Notification n = notification(this, Math.max(latestCount, 1), latestText);
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(NOTIFICATION_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE);
        } else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            startForeground(NOTIFICATION_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
        } else {
            startForeground(NOTIFICATION_ID, n);
        }
        instance = this;
        // The forwards may have stopped while the service was starting.
        if (latestCount <= 0) finish();
        // The forwards live in this process. If it was killed they are gone, so
        // there is nothing to restart for.
        return START_NOT_STICKY;
    }

    private void finish() {
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE);
        stopSelf();
        if (instance == this) instance = null;
    }

    @Override
    public void onDestroy() {
        if (instance == this) instance = null;
        super.onDestroy();
    }

    @Nullable
    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }
}
