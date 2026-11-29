# Milestone 7.5 — Code design

The code for each step of `docs/plans/m7_5-store-page-follow-ups.md`, written 2026-11-29 on Opus. Decisions: ADR 0034. Signatures are the target; a step may adjust a name if the code around it reads better, and says so in its PR.

## 1. The order moves on from awaiting_deposit (7.5.1, 7.5.2)

### `domain/workflow`

```go
// Next returns the status right after k in the workflow's list, and false
// when k is the last status or not in the workflow. Cancelled is never in
// the list, so it has no next.
func (w Workflow) Next(k StatusKey) (Status, bool)
```

`Next` reads the list order only. Whether the move is allowed stays with `CanMove` and the order's guards.

### `domain/order`

The move sits next to `Advance` in `transitions.go`, and reuses its guard check:

```go
// moveOnFromDeposit moves an order still in phase awaiting_deposit to the
// next status of its workflow, now that it may go ahead (the deposit is
// paid or the owner released it), as the system's move: a status history
// entry with no user (ADR 0034). It reports whether the order moved. It
// does nothing in any other phase, at the end of the list, or when a guard
// of a phase the move enters does not hold, so a payment or a release never
// fails because of it.
func (o *Order) moveOnFromDeposit(now time.Time) bool
```

- **Body:**
  - return false unless `o.Phase() == workflow.PhaseAwaitingDeposit`;
  - `next, ok := o.workflow.Next(o.status.Key)`;
  - `entered := o.workflow.PhasesEntered(o.status.Key, next.Key)`;
  - `o.checkGuards(o.status.Phase, entered, nil) != nil` means stay;
  - then set `o.status` and `addHistory(HistoryEntry{Kind: HistoryStatus, At: now, From: from, To: next})` with a zero `By`.
- **No `release` call:** both callers have already released the order. The `leavesAwaitingDeposit` branch of `Advance` is not needed here.
- **Callers:**
  - `RecordPayment`: after `confirmed` and the release, `o.moveOnFromDeposit(s.At)`. The signature `(depositConfirmed bool, err error)` stays; the app layer reads the move from the status.
  - `Release`: after `o.release(today)` and its history entry, `o.moveOnFromDeposit(now)`.
  - The release entry comes first in the history, so the admin reads "Ana liberou o pedido sem o sinal", then "O sistema moveu para Compras".
- **Doc comments:** `RecordPayment`, `Release` and `Advance` gain one sentence each that names the move and ADR 0034.

### `app/order` (`moves.go`)

- `pay` captures `from := o.Status().Key` before `RecordPayment`. When `o.Status().Key != from` it appends `order.Advanced{Order, From, To, Phase}` after `DepositConfirmed`.
- `Release` does the same after `Released`.
- No new port, no new event type. `cmd/worker` doesn't read events yet (M8); the outbox rows are the record.

### Contract (`docs/api/openapi.yaml`, descriptions only)

- `recordPayment`: "A payment that confirms the deposit on an order waiting for it also moves the order to the next status of its list (ADR 0034); the answer carries the new status."
- `releaseOrder`: the same sentence for the release.

### Tests

- **`order` domain:** one table over the four presets (from `workflow` test fixtures), each row naming the expected next key. Two sub-tests per row: pay the deposit, release.
- **Edge cases:**
  - a partial deposit;
  - a `draft` order with a deposit;
  - a voided-then-repaid deposit on an order already in sourcing;
  - a test-only workflow `draft → awaiting_deposit → ready → handed_over` with an item not arrived (stays, payment kept).
- **`app/order` service tests:** the event list per case, and an idempotent replay.
- **HTTP:** `TestOrderPayments_*` asserts the answer's `status.key`.
- **API e2e (`test/e2e/orders_test.go`):**
  - the deposit lands on `purchasing`;
  - the "advance without the deposit" check stays (before the deposit);
  - the hand move to `purchasing` after it goes.

## 2. Admin notices (7.5.3)

- **Notices** in `orderStore.ts`:
  - `pay` and `release` keep the status key before the call.
  - After success, if `currentOrder().status.key` differs, the notice is `` `Pagamento registrado. O pedido foi para ${label}.` `` (or `Pedido liberado. …`). `label` is the new status's staff label from the answer.
  - Without a move, the notices stay as they are.
- **History:** `historyText.ts` already says "O sistema" for an entry with no `by`; a unit test pins "O sistema moveu para Compras".
- **Playwright:**
  - `pedidos.spec.ts`, `phone-pedidos.spec.ts`: after "Registrar" on a Sinal, expect the status badge "Compras" and the notice, then go on from there.
  - `m7-store-flow.ts`: after the sinal is recorded in the admin, the tracking page's current step is the next status's client label ("Pedido confirmado" for `encomenda_montagem`), and "Aguardando o sinal…" is gone (already asserted).
  - `grep -rn "Mover para" web/e2e` finds every other spec that moved by hand after a sinal.

## 3. Store page follow-ups (7.5.4)

- **`SwapSheet.vue`:** the line becomes `Com esta troca o kit perde o desconto e passa a custar {{ formatMoney(alternative.kitPrice) }}.`. `words` is then unused there; drop the prop if nothing else reads it, and its callers with it.
- **`FitsStep.vue`:** a new prop `answered: boolean`, so `aria-pressed` on "Ver tudo" is `answered && selected === null`. `HomeView.vue` passes `page.fitsAnswered`, which the page store already keeps.
- **`settle()`** (`apps/store/src/testing/app.ts`):
  - Count MSW's requests in flight with `server.events.on('request:start')` and `on('response:mocked')` / `on('unhandledException')`, registered once where the test server is made.
  - `settle()` loops `await flushPromises()` and a zero-delay macrotask until the count is zero and a final flush changes nothing, with a 1 s deadline that fails the test with the pending URLs.
  - The helper's doc comment says why: MSW answers on a later macrotask than `flushPromises` reaches.

## 4. The photo rule (7.5.5)

```go
// StorePhotoByIP covers the store page's photo redirects only: a catalog
// spends one per photo on every visit, and mobile carriers put many phones
// behind one address (ADR 0034).
StorePhotoByIP = Rule{Name: "store-photo", Kind: KindIP, Limit: 3000, Window: 10 * time.Minute}
```

- `router_store.go` line 55: the photo route takes `ratelimit.StorePhotoByIP`. The `StorePageByIP` comment drops "photos" (it never named them; ADR 0033's table did).
- `ratelimit_test.go`'s rule list gains `"store-photo ip 3000 10m0s"`.
- `store_routes_test.go`: with a counting fake limiter, a photo request spends `store-photo` and not `store-page`, and the reverse for `/catalog`.
- **Docs:** ADR 0021's table gets a `store-photo` row, and ADR 0033's `store-page` row loses "photos". `openapi.yaml`: the photo route's 429 description names the rule.

## 5. ASCII emails (7.5.6)

```go
// ParseEmail parses an email address: trimmed, at most 254 bytes, one "@"
// with a dot in the domain, and ASCII only. Unicode case folding maps some
// non-ASCII letters onto ASCII ones (the Kelvin sign onto "k"), so a
// look-alike address would share Email.Key, a sign-in code and an identity
// with the real one (ADR 0033, ADR 0034). A bad address is a field error on
// "email": "Confira o e-mail.".
func ParseEmail(s string) (Email, error)
```

- **The check moves** from `ParseClientEmail` into `ParseEmail`, after the shape check. Keep the shape check's existing length and format rules.
- **`ParseClientEmail` is deleted;** each caller uses `ParseEmail`. A grep at the end must find no `ParseClientEmail`.
- **Field errors:** if `ParseEmail`'s shape errors use a different message today, keep theirs, and use "Confira o e-mail." for the non-ASCII case only.
- **Callers that rehydrate** (`adapter/postgres/models/identity.go`, the fakes) now refuse a stored non-ASCII row. Production holds none (Q6), so that is a bug signal, not a migration.
- **The integration suite** seeds no such row; a grep over `test/` and `internal/testkit` for non-ASCII bytes in email literals proves it.
- **Fuzz:** `FuzzParseEmail` asserts that an accepted address is all ASCII and that `Key()` of an accepted address is its ASCII lower-casing.

## 6. CI (7.5.7)

- **The deploy edits:**
  - A new branch `ci/m7_5-workflows` from `main` takes only the workflow files from the old branch: `git checkout feat/m7-deploy-ci -- .github/workflows/deploy.yml .github/workflows/release.yml`.
  - The rest of that branch landed in #126, changed by its security review. So each path, image name and build argument is checked against `deploy/` on `main`.
  - The old local branch is deleted after the PR merges.
- **`e2e-stack`** in `web.yml`, on pull requests and pushes to `main`:
  - `COMPOSE_PROJECT_NAME=e2e make stack-up`, waiting for `/readyz`;
  - `pnpm e2e --grep-invert @mock` (or the real-stack project, whichever the Playwright config already names), with `E2E_BASE_URL` and `E2E_MAILPIT_URL`;
  - the report uploaded on failure; `make stack-down` always.
  - The job clears `g:rl:*` in the stack's Redis before the run, as the local runbook does.
  - #45's description holds the first draft; the specs it lists have grown since.
- **The shell build:** a job `android-shell` in `web.yml`:
  - `pnpm --filter @encomendo/android test:guards`;
  - `scripts/android-shell-docker.sh assembleDebug` (the same image as local), with the APK uploaded as an artifact.
  - Release signing stays out of CI: the keystore is the user's (M3.5 Q2).
- **Checks:** `actionlint` locally on every changed workflow file. Pinned action SHAs, as the other workflows pin them.

## 7. The walkthrough (7.5.8)

- **Stack:** `make stack-up` with `COMPOSE_PROJECT_NAME` set (web 58080, Silo 59000, Mailpit 58025).
- **Phone:**
  - `adb reverse tcp:8080 tcp:58080`;
  - `adb reverse` for Silo's port as signed URLs name it (read from one signed URL first; the shell README says 9000);
  - install the debug APK (`pnpm --filter @encomendo/android build:debug`).
- **Driver:** `web/e2e/shell/walkthrough.ts`, run with `node`, not in the Playwright test runner's CI projects.
  - `const [device] = await _android.devices()`, launch `br.com.encomendo.app`, `const page = await (await device.webView({ pkg: 'br.com.encomendo.app' })).page()`.
  - The script then reuses the helpers of the phone specs (`support.ts`, `m6-support.ts`, `m7-support.ts`) against `page`.
- **Flows:** one function per milestone, each saving screenshots with `device.screenshot()`:
  - **M3 / M3.5:** sign in; Catálogo, create an item with a photo through the chooser (the user taps the camera); check it in the desktop browser; create one on the desktop and see it in the shell.
  - **M4:** Novo pedido, the date; Registrar sinal (now moves to Compras); Hoje.
  - **M5:** Compras, Marcar como enviada ao fornecedor, Receber itens with a camera photo (the user taps).
  - **M6:** Estoque Entrada, the Produção board's move; the mixed order through Montagem.
  - **M7:** Página da loja, the live preview; a store page link opens outside the app. Assert with `adb shell dumpsys activity activities | grep mResumedActivity` that the browser, not the shell, is in front.
- **Each flow stops** at the first failure with the screenshot path. A failure is fixed in its own PR (a bug fix starts with a failing test at the level that can reproduce it), then the flow runs again.
- **Recording:** the Result of the plan lists each flow, its outcome and the phone's model and Android version.
