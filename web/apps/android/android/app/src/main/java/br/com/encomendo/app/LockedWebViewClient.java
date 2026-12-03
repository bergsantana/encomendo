package br.com.encomendo.app;

import android.content.ActivityNotFoundException;
import android.content.Context;
import android.content.Intent;
import android.graphics.Bitmap;
import android.net.Uri;
import android.webkit.CookieManager;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebStorage;
import android.webkit.WebView;
import com.getcapacitor.Bridge;
import com.getcapacitor.BridgeWebViewClient;
import com.getcapacitor.Logger;
import java.io.ByteArrayInputStream;
import java.util.Collections;
import java.util.List;

/**
 * LockedWebViewClient keeps the WebView on the admin origin. Every navigation goes through
 * {@link NavigationPolicy}: the admin stays (and still passes Capacitor's own checks), WhatsApp, store
 * pages and other tapped links open in another app, and anything else is dropped. Every request goes
 * through it too, so frames of other sites and Capacitor's file routes never load. Capacitor's
 * default would let any {@code server.allowNavigation} host in and hand any scheme to
 * {@code ACTION_VIEW}.
 *
 * <p>Melhor Envio's connection pages (A21 of docs/plans/m11-code-design.md) are the one other main
 * frame that loads. They load here, without Capacitor's navigation logic: Melhor Envio is not in
 * {@code server.allowNavigation}, so it is not an allowed origin of the {@code androidBridge}
 * listener, and Capacitor's document-start script is bound to the admin origin alone; the page gets
 * no bridge. When the WebView is back on the admin, {@link MelhorEnvioFlow} has the Melhor Envio
 * cookies and web storage removed, so the owner's Melhor Envio login does not stay in the app.
 *
 * <p>It also keeps the offline page out of the back stack, so Back from it, or from the admin after
 * "Tentar de novo", leaves the app instead of returning to a failed page.
 */
final class LockedWebViewClient extends BridgeWebViewClient {

    private final Bridge bridge;
    private final NavigationPolicy policy;
    private final MelhorEnvioFlow melhorEnvio;
    private boolean clearHistoryOnNextAdminPage;

    LockedWebViewClient(Bridge bridge, NavigationPolicy policy) {
        super(bridge);
        this.bridge = bridge;
        this.policy = policy;
        this.melhorEnvio = new MelhorEnvioFlow(policy);
    }

    @Override
    public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
        Uri url = request.getUrl();
        boolean userInitiated = request.hasGesture() || request.isRedirect();
        switch (policy.decide(url.toString(), request.isForMainFrame(), userInitiated, melhorEnvio.connecting())) {
            case STAY:
                // Capacitor still refuses its internal proxy routes as documents.
                return super.shouldOverrideUrlLoading(view, request);
            case STAY_EXTERNAL:
                // Not super: Capacitor's launchIntent sends a host outside allowNavigation to the browser.
                // false lets the WebView load the Melhor Envio page itself.
                melhorEnvio.entered(url.toString());
                return false;
            case OPEN_OUTSIDE:
                openOutside(view.getContext(), url);
                return true;
            case RETRY:
                clearHistoryOnNextAdminPage = true;
                view.loadUrl(bridge.getAppUrl());
                return true;
            case BLOCK:
            default:
                Logger.warn("Navigation blocked: " + url.getScheme() + "://" + url.getHost());
                return true;
        }
    }

    @Override
    public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
        if (policy.refuseRequest(request.getUrl().toString(), request.isForMainFrame(), request.getRequestHeaders())) {
            Logger.warn("Request refused: " + request.getUrl().getScheme() + "://" + request.getUrl().getHost());
            return refused();
        }
        return super.shouldInterceptRequest(view, request);
    }

    @Override
    public void onPageStarted(WebView view, String url, Bitmap favicon) {
        super.onPageStarted(view, url, favicon);
        List<String> melhorEnvioUrls = melhorEnvio.pageStarted(url);
        if (!melhorEnvioUrls.isEmpty()) {
            forgetMelhorEnvio(melhorEnvioUrls);
        }
    }

    @Override
    public void onPageFinished(WebView view, String url) {
        super.onPageFinished(view, url);
        String errorUrl = bridge.getErrorUrl();
        boolean offlinePage = errorUrl != null && errorUrl.equals(url);
        boolean adminAfterRetry = clearHistoryOnNextAdminPage && policy.decide(url, true, false) == NavigationPolicy.Decision.STAY;
        if (offlinePage || adminAfterRetry) {
            clearHistoryOnNextAdminPage = false;
            view.clearHistory();
        }
    }

    /**
     * forgetMelhorEnvio expires every cookie the Melhor Envio pages left and drops their web storage.
     * CookieManager removes cookies only all at once, which would take the admin's session with them,
     * so each Melhor Envio cookie is overwritten as expired instead; nothing on another host is touched.
     */
    private void forgetMelhorEnvio(List<String> urls) {
        CookieManager cookies = CookieManager.getInstance();
        for (String url : urls) {
            for (String line : MelhorEnvioFlow.expiring(url, cookies.getCookie(url))) {
                cookies.setCookie(url, line);
            }
        }
        cookies.flush();
        for (String host : policy.melhorEnvioHosts()) {
            WebStorage.getInstance().deleteOrigin("https://" + host);
        }
    }

    private static WebResourceResponse refused() {
        return new WebResourceResponse(
            "text/plain",
            "utf-8",
            403,
            "Forbidden",
            Collections.emptyMap(),
            new ByteArrayInputStream(new byte[0])
        );
    }

    private static void openOutside(Context context, Uri url) {
        Intent intent = new Intent(Intent.ACTION_VIEW, url);
        // Only activities that declare themselves safe for links from the web may receive it.
        intent.addCategory(Intent.CATEGORY_BROWSABLE);
        try {
            context.startActivity(intent);
        } catch (ActivityNotFoundException e) {
            Logger.warn("No app opens " + url.getScheme() + " links");
        }
    }
}
