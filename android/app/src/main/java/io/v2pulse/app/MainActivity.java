package io.v2pulse.app;

import android.Manifest;
import android.annotation.SuppressLint;
import android.app.Activity;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.View;
import android.webkit.JavascriptInterface;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.TextView;
import android.widget.Toast;

import java.net.HttpURLConnection;
import java.net.URL;

public class MainActivity extends Activity {
    private static final String CONSOLE_URL = "http://127.0.0.1:8787";
    private WebView webView;
    private LinearLayout loadingView;
    private TextView loadingText;
    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private volatile boolean destroyed = false;

    @SuppressLint("SetJavaScriptEnabled")
    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);

        if (Build.VERSION.SDK_INT >= 33) {
            if (checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 101);
            }
        }

        // Start foreground service immediately on launch
        Intent svc = new Intent(this, V2PulseService.class);
        svc.setAction(V2PulseService.ACTION_START);
        startForegroundService(svc);

        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(Color.parseColor("#0f1216"));

        webView = new WebView(this);
        webView.setVisibility(View.INVISIBLE);
        WebSettings settings = webView.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setDatabaseEnabled(true);
        settings.setCacheMode(WebSettings.LOAD_NO_CACHE);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_ALWAYS_ALLOW);

        webView.addJavascriptInterface(new AndroidBridge(), "V2PulseAndroid");
        webView.setWebChromeClient(new WebChromeClient());
        webView.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                Uri uri = request.getUrl();
                String scheme = uri.getScheme() != null ? uri.getScheme().toLowerCase() : "";
                String host = uri.getHost() != null ? uri.getHost().toLowerCase() : "";
                if (("http".equals(scheme) || "https".equals(scheme))
                        && ("127.0.0.1".equals(host) || "localhost".equals(host))) {
                    return false;
                }
                // Launch Clash / sing-box / external links via Android Intent
                try {
                    Intent ext = new Intent(Intent.ACTION_VIEW, uri);
                    startActivity(ext);
                } catch (Exception e) {
                    Toast.makeText(MainActivity.this, "未找到可打开该链接的应用: " + scheme, Toast.LENGTH_SHORT).show();
                }
                return true;
            }
        });

        loadingView = new LinearLayout(this);
        loadingView.setOrientation(LinearLayout.VERTICAL);
        loadingView.setGravity(Gravity.CENTER);
        loadingView.setBackgroundColor(Color.parseColor("#0f1216"));

        ProgressBar pb = new ProgressBar(this);
        loadingText = new TextView(this);
        loadingText.setText("正在启动 V2Pulse 内核与控制台…");
        loadingText.setTextColor(Color.parseColor("#e5e7eb"));
        loadingText.setTextSize(15f);
        loadingText.setPadding(0, 28, 0, 0);

        loadingView.addView(pb);
        loadingView.addView(loadingText);

        root.addView(webView, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        root.addView(loadingView, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        setContentView(root);

        waitForServerAndLoad();
    }

    private void waitForServerAndLoad() {
        new Thread(() -> {
            boolean ready = false;
            for (int i = 0; i < 40 && !destroyed; i++) {
                try {
                    HttpURLConnection conn = (HttpURLConnection) new URL(CONSOLE_URL + "/api/snapshot").openConnection();
                    conn.setConnectTimeout(300);
                    conn.setReadTimeout(300);
                    int code = conn.getResponseCode();
                    conn.disconnect();
                    if (code == 200) {
                        ready = true;
                        break;
                    }
                } catch (Exception ignored) {
                }
                try {
                    Thread.sleep(200);
                } catch (InterruptedException ignored) {
                    break;
                }
            }
            final boolean ok = ready;
            mainHandler.post(() -> {
                if (destroyed) return;
                if (ok) {
                    webView.loadUrl(CONSOLE_URL);
                    webView.setVisibility(View.VISIBLE);
                    loadingView.setVisibility(View.GONE);
                } else {
                    loadingText.setText("启动超时，请点击重试或检查系统权限");
                }
            });
        }).start();
    }

    @Override
    public void onBackPressed() {
        if (webView != null && webView.canGoBack()) {
            webView.goBack();
        } else {
            // Keep running in background instead of exiting
            moveTaskToBack(true);
        }
    }

    @Override
    protected void onDestroy() {
        destroyed = true;
        if (webView != null) {
            webView.destroy();
        }
        super.onDestroy();
    }

    private class AndroidBridge {
        @JavascriptInterface
        public void copy(String text) {
            mainHandler.post(() -> {
                ClipboardManager cm = (ClipboardManager) getSystemService(Context.CLIPBOARD_SERVICE);
                if (cm != null) {
                    cm.setPrimaryClip(ClipData.newPlainText("V2Pulse", text));
                }
            });
        }
    }
}
