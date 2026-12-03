package br.com.encomendo.app;

import java.net.URI;
import java.net.URISyntaxException;
import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

/**
 * MelhorEnvioFlow follows the store's Melhor Envio connection in the WebView (A21 of
 * docs/plans/m11-code-design.md) and says when Melhor Envio's cookies must go. It guarantees that:
 * <ul>
 *   <li>the connection is under way from a Melhor Envio page {@link NavigationPolicy} kept in the
 *       WebView until any other page starts, so the login pages the authorize page leads to stay in
 *       the WebView and no Melhor Envio link from the admin does;</li>
 *   <li>when an admin page starts after a Melhor Envio page (the OAuth callback, Back, or any admin
 *       page), {@link #pageStarted} returns every Melhor Envio URL seen, and LockedWebViewClient
 *       expires those hosts' cookies: the owner's Melhor Envio login never outlives the connection in
 *       the shell's cookie jar. The first admin page of the process does the same, for a connection a
 *       killed app left behind.</li>
 * </ul>
 * Pure Java, so the JVM tests cover it; LockedWebViewClient applies the answers with CookieManager.
 */
final class MelhorEnvioFlow {

    // A connection is a handful of pages; past this, older paths are not remembered (the root and the
    // OAuth and login paths always are).
    private static final int MAX_SEEN = 32;

    private static final String EXPIRED = "=; Max-Age=0; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Secure; Path=";

    private final NavigationPolicy policy;
    private final Set<String> seen = new LinkedHashSet<>();
    private boolean connecting;
    private boolean cookiesLeft = true;

    MelhorEnvioFlow(NavigationPolicy policy) {
        this.policy = policy;
        rememberDefaults();
    }

    /** connecting is true while the WebView is inside the Melhor Envio connection. */
    boolean connecting() {
        return connecting;
    }

    /** entered records a navigation the policy kept in the WebView ({@code STAY_EXTERNAL}). */
    void entered(String url) {
        connecting = true;
        cookiesLeft = true;
        remember(url);
    }

    /**
     * pageStarted is told of every main-frame page the WebView starts, Back and Forward included. It
     * returns the Melhor Envio URLs whose cookies must be expired now, or an empty list.
     */
    List<String> pageStarted(String url) {
        if (policy.isMelhorEnvio(url)) {
            cookiesLeft = true;
            remember(url);
            return List.of();
        }
        connecting = false;
        if (!cookiesLeft || !policy.isAdmin(url)) {
            return List.of();
        }
        cookiesLeft = false;
        List<String> urls = new ArrayList<>(seen);
        seen.clear();
        rememberDefaults();
        return urls;
    }

    /**
     * expiring returns the Set-Cookie lines that expire every cookie in {@code cookieHeader}, which is
     * CookieManager.getCookie(url): names only, so each name is expired on the host alone and on its
     * Melhor Envio domains, at the root and at each prefix of the URL's path (a cookie is replaced only
     * with its own domain and path). A name the jar does not hold is not created: it arrives expired.
     */
    static List<String> expiring(String url, String cookieHeader) {
        URI uri = parse(url);
        if (uri == null || uri.getHost() == null || cookieHeader == null || cookieHeader.trim().isEmpty()) {
            return List.of();
        }
        String host = uri.getHost().toLowerCase(Locale.ROOT);
        List<String> domains = new ArrayList<>(List.of("", "; Domain=" + host));
        if (host.endsWith("." + NavigationPolicy.MELHOR_ENVIO_HOST)) {
            domains.add("; Domain=" + NavigationPolicy.MELHOR_ENVIO_HOST);
        }
        List<String> lines = new ArrayList<>();
        for (String name : names(cookieHeader)) {
            for (String path : paths(uri.getRawPath())) {
                for (String domain : domains) {
                    lines.add(name + EXPIRED + path + domain);
                }
            }
        }
        return lines;
    }

    private void rememberDefaults() {
        for (String host : policy.melhorEnvioHosts()) {
            seen.add("https://" + host + "/");
            seen.add("https://" + host + "/oauth/authorize");
            seen.add("https://" + host + "/login");
        }
    }

    // Kept without query or fragment: the cookies of a URL depend on its host and path only.
    private void remember(String url) {
        URI uri = parse(url);
        if (uri == null || uri.getHost() == null || seen.size() >= MAX_SEEN) {
            return;
        }
        String path = uri.getRawPath() == null || uri.getRawPath().isEmpty() ? "/" : uri.getRawPath();
        seen.add("https://" + uri.getHost().toLowerCase(Locale.ROOT) + path);
    }

    private static List<String> names(String cookieHeader) {
        Set<String> names = new LinkedHashSet<>();
        for (String pair : cookieHeader.split(";")) {
            int equals = pair.indexOf('=');
            String name = (equals < 0 ? "" : pair.substring(0, equals)).trim();
            // A cookie without a name cannot be addressed by a Set-Cookie line; Melhor Envio sets none.
            if (!name.isEmpty()) {
                names.add(name);
            }
        }
        return new ArrayList<>(names);
    }

    /** paths is "/" and every prefix of rawPath, with and without its trailing slash. */
    private static List<String> paths(String rawPath) {
        Set<String> paths = new LinkedHashSet<>();
        paths.add("/");
        if (rawPath == null) {
            return new ArrayList<>(paths);
        }
        StringBuilder prefix = new StringBuilder();
        for (String segment : rawPath.split("/")) {
            if (segment.isEmpty()) {
                continue;
            }
            prefix.append('/').append(segment);
            paths.add(prefix.toString());
            paths.add(prefix + "/");
        }
        return new ArrayList<>(paths);
    }

    private static URI parse(String url) {
        if (url == null) {
            return null;
        }
        try {
            return new URI(url);
        } catch (URISyntaxException e) {
            return null;
        }
    }
}
