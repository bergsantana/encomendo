# Milestone 7.5 — Store page follow-ups

Written 2026-11-29 on Opus, after milestone 7 closed (#127). Build each step with `/build-step 7.5.<n>`. Code design: `docs/plans/m7_5-code-design.md`. Decisions: ADR 0034.

Milestone 7 left three product questions, four follow-ups and two boxes that wait on the user (`docs/plans/m7-store-page.md`, Result). The user chose to settle them before milestone 8. Three more pieces come with them:

- the device walkthrough every milestone since 3.5 has deferred;
- the CI edits the `gh` token could not push (the deploy checks, the real-stack Playwright job from web milestone 2, the shell build from milestone 3.5);
- the follow-ups' tests.

## Blocked

Nothing. None of the open questions in `docs/architecture.md` section 12 applies. Plans and billing don't touch these steps.

**Waits on the user, by step:**
- 7.5.7 needs `gh auth refresh -s workflow` before it pushes, and the user merges its PR (workflow files are the user's, as in M3.5 Q4).
- 7.5.8 needs the user's phone paired over `adb`, and one tap per native camera or gallery chooser.

**Out of the plan:** the production wildcard certificate (the `encomendo_store_fn` role, `GOOGLE_CLIENT_ID`, `BASE_DOMAIN`, `CLOUDFLARE_API_TOKEN`, the DNS records) stays the user's; see "For the user".

## The user's answers (2026-11-29)

| # | Question | Answer |
| --- | --- | --- |
| Q1 | What should recording the sinal do to the status? | Move the order to the next status of its own list, as "O sistema moveu para …", for staff and store page orders alike, branching on the phase |
| Q2 | And the owner's "Liberar sem sinal"? | Moves it the same way |
| Q3 | The swap sheet's "a soma das {itens}"? | Reword with no article or niche word: "Com esta troca o kit perde o desconto e passa a custar R$ {soma}." |
| Q4 | Photos and the store page rate limit? | A rule of their own, per IP, about 3000 per 10 minutes; the page and catalog keep 600 |
| Q5 | Staff emails non-ASCII? | ASCII only, as client emails |
| Q6 | Is production live with real accounts? | Not yet, so `ParseEmail` itself becomes strict, with no lenient path for stored rows |
| Q7 | How does `feat/m7-deploy-ci` land? | The user grants the `workflow` scope; Claude rebuilds the branch on `main`, pushes and opens the PR; the user approves |
| Q8 | The Android shell walkthrough? | On a physical phone over `adb`; the user pairs it when the step comes |
| Q9 | How does the session run? | Like M7 (below) |

## Decisions in this plan

- **The walkthrough drives the shell's WebView with Playwright, not by hand.**
  - The debug shell turns on WebView debugging, so Playwright's Android support (`_android`, over `adb`) can attach to the shell's WebView and run the flows in it.
  - The native camera or gallery chooser is the only thing a person taps.
  - Screenshots are read in the session and summed up in the Result; they are not committed.
- **The three workflow edits ship in one PR**, because they need the same scope and the same approval:
  - deploy checks and the release images (`feat/m7-deploy-ci`);
  - the real-stack Playwright job (`e2e-stack`, from web milestone 2);
  - the Android shell build (milestone 3.5).
- **No migration.** History already takes a move with no user (`order_status_history.by_user` is nullable), and the email rule lives in the parser (ADR 0034).
- **The contract changes are descriptions only:**
  - `recordPayment` and `releaseOrder` say the answer's status may have moved;
  - the photo route names its own 429 rule.
  - No schema changes, so the generated web types stay as they are.

## Steps

| Step | Goal | Model | PR |
| --- | --- | --- | --- |
| 7.5.1 | `workflow.Next` and the order's move on from `awaiting_deposit` in `RecordPayment` and `Release` | opus | B |
| 7.5.2 | `app/order` publishes the move; contract text; the API e2e follows | sonnet | B |
| 7.5.3 | Admin notices for the move; Playwright Pedidos and store flow specs follow | sonnet | C |
| 7.5.4 | Store page: the swap sheet's sentence, "Ver tudo" before an answer, `settle()` | sonnet | D |
| 7.5.5 | The `store-photo` rate rule | sonnet | E |
| 7.5.6 | Every email the API takes is ASCII | opus | F |
| 7.5.7 | CI: deploy checks and release images, `e2e-stack`, the shell build | sonnet (opus review) | G |
| 7.5.8 | The Android shell walkthrough on a phone, milestones 3.5 to 7 | opus | H |
| 7.5.9 | Close: build plan, Result, memory | sonnet | H |

### 7.5.1 — The order moves on from awaiting_deposit (domain)

- **Goal:** a payment that confirms the deposit, or the owner's release, moves an order in phase `awaiting_deposit` to the next status of its workflow, recorded as the system's move. Ticks the first M7.5 box (with 7.5.2 and 7.5.3).
- **Model:** opus. The rule sits on the order aggregate that every flow crosses, with the phase guards.
- **Skill:** none.
- **Files:** `backend/internal/domain/workflow/` (`workflow.go`), `backend/internal/domain/order/` (`transitions.go`, `payment.go`), their tests. `docs/architecture.md` section 4.2 is updated in the plan PR.
- **Tests (domain, table-driven):**
  - for **every preset workflow**: a confirming payment moves to Compras / Aprovado / Na fila / Separando; a release does too;
  - the history ends with the payment (or release) entry, then a `status` entry with no user;
  - a partial deposit doesn't move;
  - a `draft` order is released by a deposit but not moved;
  - an order past `awaiting_deposit` isn't moved by a payment, including a deposit paid again after a void;
  - a guard that doesn't hold on the next phase leaves the status and keeps the payment (a test workflow whose next phase is `ready`, with an item not arrived);
  - `Workflow.Next`: middle, last and unknown keys.
- **Reviewers:** `go-reviewer`.
- **Depends on:** the plan PR (A).

### 7.5.2 — The use cases publish the move

- **Goal:** `RecordPayment` and `Release` publish `order.Advanced` when the status moved. The contract and the API e2e follow.
- **Model:** sonnet. ADR 0034 and the code design hold it.
- **Files:**
  - `backend/internal/app/order/moves.go` and its service tests;
  - `docs/api/openapi.yaml`: descriptions only (the main session owns it in this milestone);
  - `backend/test/e2e/orders_test.go`: the deposit now lands on `purchasing`, so the hand move after it goes, and the test asserts the status instead.
- **Tests:**
  - use case, with fakes: the events (`PaymentRecorded`, `DepositConfirmed`, `Advanced` with From and To, in that order); `Release` publishes `Released` then `Advanced`; an idempotent replay publishes nothing again;
  - HTTP: the answer of `POST …/payments` carries the new status, validated against `openapi.yaml`;
  - e2e: as above.
- **Reviewers:** `go-reviewer`.
- **Depends on:** 7.5.1.

### 7.5.3 — The admin says where the order went

- **Goal:**
  - "Pagamento registrado. O pedido foi para {status}." and "Pedido liberado. O pedido foi para {status}." when the status moved; the history shows "O sistema moveu para {status}";
  - the Playwright specs stop moving by hand what the sinal moved.
- **Model:** sonnet. The wording is in the design document (plan PR).
- **Files:**
  - `web/apps/admin/src/features/pedidos/` (`orderStore.ts`, its tests);
  - `web/e2e/` (`pedidos.spec.ts`, `phone-pedidos.spec.ts`, `m7-store-flow.ts` and any other spec that records a sinal and then presses "Mover para …").
- **Tests:**
  - web unit: both notices with and without a move, the status label read from the answer;
  - `historyText` for a `status` entry with no user;
  - real-stack Playwright at desktop and 390 × 844, run twice in a row.
- **Reviewers:** `web-reviewer`.
- **Depends on:** 7.5.2 merged (the real stack must serve the move).

### 7.5.4 — The store page's three follow-ups

- **Goal:**
  - the swap sheet reads "Com esta troca o kit perde o desconto e passa a custar R$ {soma}.";
  - "Ver tudo" is not pressed before the client answers the "Serve em" step;
  - the store app's `settle()` waits on promises, not a fixed 20 ms.
  Ticks the second M7.5 box.
- **Model:** sonnet.
- **Files:**
  - `web/packages/storefront/src/components/` (`SwapSheet.vue`, `FitsStep.vue`) and `components.test.ts`;
  - `web/apps/store/src/` (the page that renders `FitsStep`, `testing/app.ts`, `order.test.ts`).
- **Tests:**
  - web unit: the sentence with each template's words;
  - "Ver tudo" has `aria-pressed="false"` before an answer and `"true"` after it;
  - the store suite passes ten times in a row with `--sequence.shuffle`, so the new `settle()` is proved without the fixed wait.
- **Reviewers:** `web-reviewer`, `tenancy-security-reviewer` (store page; a quick pass: no new data reaches the client).
- **Depends on:** the plan PR. Runs in parallel with B.

### 7.5.5 — Photos get their own rate rule

- **Goal:** `store-photo`, per IP, 3000 per 10 minutes on `GET /api/v1/store/photos/{photoId}`; `store-page` no longer counts photos. Ticks the third M7.5 box.
- **Model:** sonnet.
- **Files:**
  - `backend/internal/adapter/http/ratelimit/` (`ratelimit.go`, `ratelimit_test.go`);
  - `backend/internal/adapter/http/router_store.go` (not `router.go`) and `store_routes_test.go`;
  - the rate tables in ADR 0021 and ADR 0033;
  - `docs/api/openapi.yaml`: the photo route's 429 description.
- **Tests:**
  - ratelimit: the rule's name, kind, limit and window in the rule list;
  - HTTP: photo requests spend the `store-photo` bucket and leave `store-page` untouched; the 3001st answers `429` with `Retry-After`.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer` (store page, rate limits).
- **Depends on:** the plan PR. Runs in parallel with B.

### 7.5.6 — Every email the API takes is ASCII

- **Goal:** `identity.ParseEmail` refuses a non-ASCII address; `ParseClientEmail` is folded into it and removed. Ticks the fourth M7.5 box.
- **Model:** opus. It is the identity key behind sign-in, invitations and the client accounts (auth).
- **Files:**
  - `backend/internal/domain/identity/` (`email.go`, `login_code.go`, tests);
  - every caller of `ParseClientEmail` (`app/identity`, `app/clientarea`, `adapter/auth`);
  - test fixtures that hold a non-ASCII staff email, if any;
  - ADR 0033's note on staff emails, pointing to ADR 0034.
- **Tests:**
  - domain, table-driven and fuzzed: ASCII accepted; "joão@…", the Kelvin sign and a non-ASCII domain refused;
  - use cases: sign-up, invitation create and accept, password reset request, staff sign-in, each refusing with the field error on `email`;
  - HTTP: `422` with `email` for sign-up and invitations, validated against the contract;
  - the existing client-email tests unchanged.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer` (auth).
- **Depends on:** the plan PR. Runs in parallel with B.

### 7.5.7 — CI: deploy checks, the real-stack suite, the shell build

- **Goal:** one PR that adds:
  - `deploy.yml` and the `release.yml` edits from `feat/m7-deploy-ci`, rebuilt on `main`;
  - the `e2e-stack` job in `web.yml`;
  - an Android shell build in CI.
  Ticks the fifth M7.5 box and M3.5's "CI builds the shell" half (the release APK half needs the user's keystore). It may tick M1's "All five workflows green on `main`" once a run is observed.
- **Model:** sonnet. Opus reviews `deploy.yml` and the `release.yml` edits (secrets, image build args).
- **Files:**
  - `.github/workflows/` (`deploy.yml`, `release.yml`, `web.yml`, and `android` as a job in `web.yml` or its own file, as the code design says);
  - `docs/build-plan.md`.
- **Tests:** the workflows run on the PR itself.
  - `e2e-stack` brings up `make stack-up` and runs every real-stack spec at desktop and phone size.
  - The shell job builds the debug APK and runs `test:guards`.
  - `deploy.yml`'s checks (`deploy/caddy/test/run.sh`, `deploy/web/test/run.sh`) pass.
- **Reviewers:** Opus review of the deploy edits; `web-reviewer` for the jobs that run web code.
- **Waits on the user:** the `workflow` scope before the push; the user merges.
- **Depends on:** C merged, so `e2e-stack` runs the updated specs.

### 7.5.8 — The Android shell walkthrough on a phone

- **Goal:** each milestone's shell half runs on a physical phone against the local real stack. Ticks the sixth M7.5 box and these partial boxes:
  - M3's "catalog item … appears on the other";
  - M3.5's "Done when";
  - M5's Compras and receiving at phone size;
  - M6's Estoque and Produção, and the mixed order;
  - M7's portal builder in the shell.
- **Model:** opus. It drives a real device and judges what it sees; no skill holds it.
- **Files:**
  - `web/e2e/shell/` (the walkthrough scripts, run on demand only, never in CI);
  - `web/apps/android/README.md` (anything the phone run teaches);
  - `docs/build-plan.md`.
- **Tests:** the walkthrough is the test (code design, section 6).
  - Each flow asserts on the WebView page as the phone specs do.
  - Screenshots are read in the session.
  - "A store page link opens outside the app" is checked from the foreground activity.
- **Reviewers:** `web-reviewer` on the scripts.
- **Waits on the user:** the pairing, and the chooser taps (one camera photo in Catálogo, one in Receber itens).
- **Depends on:** C, D merged (the walkthrough runs the final screens).

### 7.5.9 — Close

- **Goal:**
  - the build plan's summary and boxes;
  - this plan's Result;
  - ADR 0034 accepted;
  - the memory's resume point.
- **Model:** sonnet.
- **Files:** `docs/build-plan.md`, this file, `docs/adr/0034-…`.
- **Depends on:** every other step.

## How the session runs

Like milestone 7 (Q9): the whole milestone runs in **one session, without stopping to ask**, except where a step waits on the user (7.5.7, 7.5.8). If something comes up that ADR 0034 doesn't cover, the session takes the option that keeps the dependency rule, tenant isolation and testability, writes it as an amendment to ADR 0034, and carries on.

- **Models:**
  - the main session runs on Opus (`claude --model opus`) and builds 7.5.1, 7.5.6 and 7.5.8 itself;
  - it gives each sonnet step to a subagent with `model: sonnet` and `isolation: worktree`, with that step's section of this plan and the code design and the `/build-step` instructions;
  - it reviews what comes back and pushes the agent branches.
- **PRs:**
  - Each PR is green on its own: `make lint test`, plus `make test-integration` when adapters change.
  - Each runs the reviewers its steps list and ticks its boxes.
  - Claude merges once CI is green and the reviewers find nothing blocking, except G, which the user merges.

| PR | Steps | Branch | Runs on |
| --- | --- | --- | --- |
| A | the plan, ADR 0034, the wording | `docs/m7_5-plan` | Opus (this PR) |
| B | 7.5.1, 7.5.2 the order moves on | `feat/m7_5-deposit-moves` | 7.5.1 Opus, then 7.5.2 Sonnet |
| C | 7.5.3 admin notices and specs | `feat/m7_5-admin-moves` | Sonnet, after B |
| D | 7.5.4 store page follow-ups | `fix/m7_5-store-page` | Sonnet, in parallel with B |
| E | 7.5.5 photo rate rule | `feat/m7_5-photo-rate` | Sonnet, in parallel with B |
| F | 7.5.6 ASCII emails | `feat/m7_5-ascii-emails` | Opus, in parallel with B |
| G | 7.5.7 CI | `ci/m7_5-workflows` | Sonnet, after C; the user merges |
| H | 7.5.8, 7.5.9 walkthrough and close | `docs/m7_5-close` | Opus, then Sonnet |

## For the user

- **Before 7.5.7:** run `gh auth refresh -s workflow`.
- **For 7.5.8:**
  - turn on Wireless debugging on the phone;
  - pair it when the step asks. The step prints the `adb pair` command. From WSL, Windows' own `adb.exe` reaches the phone more reliably than WSL's under NAT networking.
- **Before the release that carries M7 (unchanged from M7's Result):**
  - create the `encomendo_store_fn` role in production;
  - set `GOOGLE_CLIENT_ID`, `BASE_DOMAIN` and `CLOUDFLARE_API_TOKEN`;
  - add the `*` and apex DNS records, DNS only.
- **Pending elsewhere:** the Dependabot PR on `security.yml` also needs the `workflow` scope or your merge.
