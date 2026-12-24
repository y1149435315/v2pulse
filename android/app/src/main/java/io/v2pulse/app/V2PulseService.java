package io.v2pulse.app;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.IBinder;
import android.os.PowerManager;

import java.io.File;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

public class V2PulseService extends Service {
    public static final String ACTION_START = "io.v2pulse.app.START";
    public static final String ACTION_STOP = "io.v2pulse.app.STOP";

    private static final String CHANNEL_ID = "v2pulse_service";
    private static final int NOTIF_ID = 1001;

    private static volatile Process daemonProcess;
    private PowerManager.WakeLock wakeLock;

    public static boolean isRunning() {
        Process p = daemonProcess;
        return p != null && p.isAlive();
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        String action = intent != null ? intent.getAction() : ACTION_START;
        if (ACTION_STOP.equals(action)) {
            stopDaemon();
            stopForeground(STOP_FOREGROUND_REMOVE);
            stopSelf();
            return START_NOT_STICKY;
        }

        ensureNotificationChannel();
        Notification notif = buildNotification();
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            startForeground(NOTIF_ID, notif, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
        } else {
            startForeground(NOTIF_ID, notif);
        }

        acquireWakeLock();
        startDaemonIfNeeded();
        return START_STICKY;
    }

    private synchronized void startDaemonIfNeeded() {
        if (daemonProcess != null && daemonProcess.isAlive()) {
            return;
        }
        try {
            String nativeDir = getApplicationInfo().nativeLibraryDir;
            File v2pulseBin = new File(nativeDir, "libv2pulse.so");
            File singboxBin = new File(nativeDir, "libsingbox.so");
            File dataDir = new File(getFilesDir(), "data");
            if (!dataDir.exists()) {
                dataDir.mkdirs();
            }
            File logFile = new File(getFilesDir(), "v2pulse.log");

            List<String> cmd = new ArrayList<>();
            cmd.add(v2pulseBin.getAbsolutePath());
            cmd.add("-data");
            cmd.add(dataDir.getAbsolutePath());
            cmd.add("-web");
            cmd.add("127.0.0.1:8787");
            cmd.add("-socks");
            cmd.add("127.0.0.1:18080");
            cmd.add("-http");
            cmd.add("127.0.0.1:18081");
            if (singboxBin.exists()) {
                cmd.add("-core");
                cmd.add(singboxBin.getAbsolutePath());
            }

            ProcessBuilder pb = new ProcessBuilder(cmd);
            pb.directory(dataDir);
            pb.redirectErrorStream(true);
            pb.redirectOutput(ProcessBuilder.Redirect.to(logFile));

            Map<String, String> env = pb.environment();
            env.put("HOME", dataDir.getAbsolutePath());
            env.put("TMPDIR", getCacheDir().getAbsolutePath());
            env.put("SSL_CERT_DIR", "/apex/com.android.conscrypt/cacerts:/system/etc/security/cacerts");

            daemonProcess = pb.start();
        } catch (Exception e) {
            e.printStackTrace();
        }
    }

    private synchronized void stopDaemon() {
        if (daemonProcess != null) {
            try {
                daemonProcess.destroy();
            } catch (Exception ignored) {
            }
            daemonProcess = null;
        }
        releaseWakeLock();
    }

    private void acquireWakeLock() {
        if (wakeLock == null) {
            PowerManager pm = (PowerManager) getSystemService(POWER_SERVICE);
            if (pm != null) {
                wakeLock = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "V2Pulse::DaemonLock");
                wakeLock.setReferenceCounted(false);
            }
        }
        if (wakeLock != null && !wakeLock.isHeld()) {
            try {
                wakeLock.acquire();
            } catch (Exception ignored) {
            }
        }
    }

    private void releaseWakeLock() {
        if (wakeLock != null && wakeLock.isHeld()) {
            try {
                wakeLock.release();
            } catch (Exception ignored) {
            }
        }
    }

    private void ensureNotificationChannel() {
        NotificationManager nm = getSystemService(NotificationManager.class);
        if (nm != null && nm.getNotificationChannel(CHANNEL_ID) == null) {
            NotificationChannel ch = new NotificationChannel(
                    CHANNEL_ID,
                    "V2Pulse 后台监控服务",
                    NotificationManager.IMPORTANCE_LOW
            );
            ch.setDescription("保持 V2Pulse 节点延迟与 ipx.al 质量监控网关在后台稳定运行");
            nm.createNotificationChannel(ch);
        }
    }

    private Notification buildNotification() {
        int piFlags = PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE;

        Intent openIntent = new Intent(this, MainActivity.class);
        openIntent.setFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        PendingIntent openPi = PendingIntent.getActivity(this, 0, openIntent, piFlags);

        Intent stopIntent = new Intent(this, V2PulseService.class);
        stopIntent.setAction(ACTION_STOP);
        PendingIntent stopPi = PendingIntent.getService(this, 1, stopIntent, piFlags);

        return new Notification.Builder(this, CHANNEL_ID)
                .setSmallIcon(R.drawable.ic_launcher_fg)
                .setContentTitle("V2Pulse 运行中")
                .setContentText("控制台 127.0.0.1:8787 · 网关 18080")
                .setOngoing(true)
                .setContentIntent(openPi)
                .addAction(new Notification.Action.Builder(null, "停止服务", stopPi).build())
                .build();
    }

    @Override
    public void onDestroy() {
        stopDaemon();
        super.onDestroy();
    }
}
