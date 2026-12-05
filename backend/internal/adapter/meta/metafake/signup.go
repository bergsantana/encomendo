package metafake

import (
	"html/template"
	"net/http"
)

// featureCoexistence is Embedded Signup's featureType for the WhatsApp
// Business app onboarding.
const featureCoexistence = "whatsapp_business_app_onboarding"

// sdkScript is a minimal fake of Meta's JavaScript SDK for the dev admin:
// FB.init keeps the app id; FB.login opens the fake Embedded Signup page in
// a popup and answers its callback with the code the page sends back, or
// with no authResponse when the popup is closed or cancelled. The page also
// posts the WA_EMBEDDED_SIGNUP message to the opener, as Meta does from
// https://www.facebook.com; here it comes from the fake's own origin.
const sdkScript = `(function () {
  var script = document.currentScript;
  var base = script ? new URL(script.src).origin : '';
  var state = {};
  window.FB = {
    init: function (opts) { state.appId = (opts && opts.appId) || ''; state.version = (opts && opts.version) || ''; },
    login: function (cb, opts) {
      opts = opts || {};
      var extras = opts.extras || {};
      var q = new URLSearchParams({ app_id: state.appId || '', config_id: opts.config_id || '', feature: extras.featureType || '' });
      var popup = window.open(base + '/dev/whatsapp/signup?' + q.toString(), 'fake_meta_signup', 'width=520,height=640');
      var done = false;
      function finish(code) {
        if (done) { return; }
        done = true;
        window.removeEventListener('message', onMessage);
        cb(code ? { status: 'connected', authResponse: { code: code } } : { status: 'unknown', authResponse: null });
      }
      function onMessage(e) {
        if (e.origin !== base || !e.data || e.data.fakeFbLogin !== true) { return; }
        finish(e.data.code || '');
      }
      window.addEventListener('message', onMessage);
      var timer = setInterval(function () {
        if (!popup || popup.closed) { clearInterval(timer); setTimeout(function () { finish(''); }, 300); }
      }, 500);
    },
    getLoginStatus: function (cb) { cb({ status: 'unknown', authResponse: null }); }
  };
  if (typeof window.fbAsyncInit === 'function') { window.fbAsyncInit(); }
})();
`

// sdk is GET /sdk.js.
func (s *Server) sdk(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(sdkScript)) // the browser left; nothing to do
}

// signupPageTemplate is the fake Embedded Signup popup: one button per kind
// of account, and "Cancelar". The script posts to its opener with "*": a
// development page, whose code serves once.
var signupPageTemplate = template.Must(template.New("signup").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><title>WhatsApp (FAKE)</title>
<style>body{font-family:sans-serif;max-width:30rem;margin:2rem auto}button{display:block;width:100%;margin:.5rem 0;padding:.7rem;border:1px solid #25d366;border-radius:6px;background:#fff;cursor:pointer}button.ok{background:#25d366;color:#fff}</style>
</head><body>
<p><strong>FAKE META — desenvolvimento.</strong> Não é a Meta.</p>
<h1>Conectar o WhatsApp ao Encomendo</h1>
<p>App {{.App}}. Escolha a conta do WhatsApp que a loja conecta.</p>
<button class="ok" data-kind="cloud">Número novo (só API de Nuvem)</button>
{{if .Coexistence}}<button class="ok" data-kind="coexistence">Número do app WhatsApp Business (coexistência)</button>{{end}}
<button data-kind="no_billing">Conta sem forma de pagamento</button>
<button id="cancel">Cancelar</button>
<script>
(function () {
  function tell(message) { if (window.opener) { window.opener.postMessage(message, '*'); } }
  document.querySelectorAll('button[data-kind]').forEach(function (b) {
    b.addEventListener('click', function () {
      var kind = b.getAttribute('data-kind');
      fetch('/dev/whatsapp/signup', { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: 'kind=' + kind })
        .then(function (r) { return r.json(); })
        .then(function (s) {
          var event = kind === 'coexistence' ? 'FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING' : 'FINISH';
          tell(JSON.stringify({ type: 'WA_EMBEDDED_SIGNUP', event: event, data: { waba_id: s.wabaId, phone_number_id: s.phoneNumberId }, version: '3' }));
          tell({ fakeFbLogin: true, code: s.code });
          window.close();
        });
    });
  });
  document.getElementById('cancel').addEventListener('click', function () {
    tell(JSON.stringify({ type: 'WA_EMBEDDED_SIGNUP', event: 'CANCEL', data: { current_step: 'PHONE_NUMBER_SETUP' }, version: '3' }));
    tell({ fakeFbLogin: true });
    window.close();
  });
})();
</script>
</body></html>`))

// signupPage is GET /dev/whatsapp/signup: the app and the configuration
// are checked when the fake knows them, as Meta refuses an unknown one; the
// coexistence button shows only with its featureType.
func (s *Server) signupPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if (s.opts.AppID != "" && q.Get("app_id") != s.opts.AppID) ||
		(s.opts.WhatsAppConfigID != "" && q.Get("config_id") != s.opts.WhatsAppConfigID) {
		http.Error(w, "invalid app or Embedded Signup configuration", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	data := map[string]any{"App": q.Get("app_id"), "Coexistence": q.Get("feature") == featureCoexistence}
	_ = signupPageTemplate.Execute(w, data) // the browser left; nothing to do
}
