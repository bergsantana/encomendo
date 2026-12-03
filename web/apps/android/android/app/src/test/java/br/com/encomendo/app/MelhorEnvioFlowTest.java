package br.com.encomendo.app;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import java.util.List;
import org.junit.Test;

public class MelhorEnvioFlowTest {

    private static final String ADMIN = "https://admin.encomendo.com.br";
    private static final String AUTHORIZE = "https://melhorenvio.com.br/oauth/authorize?client_id=1&state=abc";
    private static final String CALLBACK = ADMIN + "/api/v1/shipping/melhor-envio/callback?code=x&state=abc";

    private final NavigationPolicy release = new NavigationPolicy(ADMIN, "https://localhost", false);
    private final NavigationPolicy debug = new NavigationPolicy("http://admin.localhost:8080", "https://localhost", true);

    /** started is a flow whose first admin page (the launch's leftover check) has already passed. */
    private MelhorEnvioFlow started(NavigationPolicy policy, String adminUrl) {
        MelhorEnvioFlow flow = new MelhorEnvioFlow(policy);
        flow.pageStarted(adminUrl + "/hoje");
        return flow;
    }

    @Test
    public void theConnectionRunsFromTheAuthorizePageUntilAnotherPageStarts() {
        MelhorEnvioFlow flow = started(release, ADMIN);
        assertFalse(flow.connecting());

        flow.entered(AUTHORIZE);
        flow.pageStarted(AUTHORIZE);
        assertTrue(flow.connecting());
        flow.pageStarted("https://melhorenvio.com.br/login");
        assertTrue(flow.connecting());

        flow.pageStarted(CALLBACK);
        assertFalse(flow.connecting());
    }

    @Test
    public void theOfflinePageEndsTheConnectionToo() {
        MelhorEnvioFlow flow = started(release, ADMIN);
        flow.entered(AUTHORIZE);

        assertEquals(List.of(), flow.pageStarted("https://localhost/index.html"));
        assertFalse(flow.connecting());
    }

    @Test
    public void backOnTheAdminTheMelhorEnvioPagesSeenAreForgotten() {
        MelhorEnvioFlow flow = started(release, ADMIN);
        flow.entered(AUTHORIZE);
        flow.pageStarted(AUTHORIZE);
        flow.pageStarted("https://melhorenvio.com.br/login?redirect=/oauth/authorize");
        flow.pageStarted("https://melhorenvio.com.br/2fa/verificar");

        List<String> urls = flow.pageStarted(CALLBACK);

        // Without query: the cookies of a URL depend on its host and path only.
        assertEquals(
            List.of(
                "https://melhorenvio.com.br/",
                "https://melhorenvio.com.br/oauth/authorize",
                "https://melhorenvio.com.br/login",
                "https://melhorenvio.com.br/2fa/verificar"
            ),
            urls
        );
        // Only once: the next admin page has nothing left to forget.
        assertEquals(List.of(), flow.pageStarted(ADMIN + "/configuracoes/envio"));
    }

    @Test
    public void backFromMelhorEnvioWithoutTheCallbackStillForgets() {
        MelhorEnvioFlow flow = started(release, ADMIN);
        // Forward (or Back) into a Melhor Envio page of the history: no navigation decision was made.
        flow.pageStarted("https://melhorenvio.com.br/login");

        assertFalse(flow.pageStarted(ADMIN + "/configuracoes/envio").isEmpty());
    }

    @Test
    public void theFirstAdminPageOfALaunchForgetsWhatAKilledAppLeft() {
        MelhorEnvioFlow flow = new MelhorEnvioFlow(debug);

        List<String> urls = flow.pageStarted("http://admin.localhost:8080/");

        assertTrue(urls.contains("https://melhorenvio.com.br/oauth/authorize"));
        assertTrue(urls.contains("https://sandbox.melhorenvio.com.br/login"));
        assertTrue(urls.contains("https://sandbox.melhorenvio.com.br/"));
    }

    @Test
    public void adminPagesWithoutMelhorEnvioForgetNothing() {
        MelhorEnvioFlow flow = started(release, ADMIN);

        assertEquals(List.of(), flow.pageStarted(ADMIN + "/pedidos"));
        assertEquals(List.of(), flow.pageStarted("https://localhost/index.html"));
    }

    @Test
    public void everyCookieIsExpiredOnItsHostItsDomainAndEachPath() {
        List<String> lines = MelhorEnvioFlow.expiring(
            "https://sandbox.melhorenvio.com.br/oauth/authorize",
            "SSO-IDENTIFIER=a1; XSRF-TOKEN=b2; __Secure-AUTH-WEB=c3=="
        );

        String expired = "=; Max-Age=0; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Secure; Path=";
        // 3 names x 5 paths (/, /oauth, /oauth/, /oauth/authorize, /oauth/authorize/) x 3 domains.
        assertEquals(45, lines.size());
        assertTrue(lines.contains("SSO-IDENTIFIER" + expired + "/"));
        assertTrue(lines.contains("XSRF-TOKEN" + expired + "/; Domain=sandbox.melhorenvio.com.br"));
        assertTrue(lines.contains("__Secure-AUTH-WEB" + expired + "/oauth; Domain=melhorenvio.com.br"));
        assertTrue(lines.contains("SSO-IDENTIFIER" + expired + "/oauth/authorize"));
        // Never a value, and never a domain wider than Melhor Envio's own.
        assertTrue(lines.stream().allMatch((line) -> line.contains("=; Max-Age=0;")));
        assertTrue(lines.stream().noneMatch((line) -> line.contains("Domain=com.br")));
    }

    @Test
    public void theProductionHostHasNoParentDomainToClear() {
        List<String> lines = MelhorEnvioFlow.expiring("https://melhorenvio.com.br/", "a=1");

        assertEquals(
            List.of(
                "a=; Max-Age=0; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Secure; Path=/",
                "a=; Max-Age=0; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Secure; Path=/; Domain=melhorenvio.com.br"
            ),
            lines
        );
    }

    @Test
    public void anEmptyJarOrABrokenUrlExpiresNothing() {
        assertEquals(List.of(), MelhorEnvioFlow.expiring("https://melhorenvio.com.br/", null));
        assertEquals(List.of(), MelhorEnvioFlow.expiring("https://melhorenvio.com.br/", " "));
        assertEquals(List.of(), MelhorEnvioFlow.expiring("not a url", "a=1"));
        // A pair without a name cannot be addressed; repeated names are expired once.
        assertEquals(2, MelhorEnvioFlow.expiring("https://melhorenvio.com.br/", "a=1; =x; novalue; a=2").size());
    }
}
