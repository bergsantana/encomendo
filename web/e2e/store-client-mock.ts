import type { Page, Route } from '@playwright/test'

// The client side of the store app for the specs that run against `vite
// preview` with no backend (store-tracking.mock.spec.ts and
// store-login.mock.spec.ts): the tracking read and claim, the sign-in routes
// and Minhas encomendas. Answers are written from docs/api/openapi.yaml, tags
// store, client-auth and me. Register it after `mockStore`: the later route
// wins. The refresh cookie is simulated by `signedIn`, which outlives a
// reload and a move between hosts, as the real cookie does. The real server
// is covered by the real-stack specs of step 7.20.

const money = (cents: number) => ({ cents, currency: 'BRL' })
const orderId = '0190f3c4-5e1a-7b2c-8d3e-0000000000aa'
const otherOrderId = '0190f3c4-5e1a-7b2c-8d3e-0000000000bb'

/** goodCode is the one code the mock accepts. */
export const goodCode = '123456'

const profile = { id: '0190f3c4-5e1a-7b2c-8d3e-0000000000a0', name: 'Ana Souza', emails: ['ana@example.com'], google: false, version: 1 }
const session = { accessToken: 'e2e-access', accessExpiresAt: '2030-01-01T00:00:00Z', account: profile }

function order(overrides: Record<string, unknown> = {}) {
  return {
    id: orderId,
    store: { name: 'Alta RPM', slug: 'altarpm' },
    number: 'P-0231',
    steps: [
      { label: 'Pedido recebido', state: 'done' },
      { label: 'Em produção', state: 'current' },
      { label: 'Pronto para retirar', state: 'upcoming' },
    ],
    cancelled: false,
    awaitingDeposit: false,
    deliveryDate: '2026-12-12',
    handover: 'pickup',
    pickupAddress: 'Rua das Flores, 10',
    items: [
      { name: 'Espelho retrovisor', quantity: 2, options: ['Cor: Vermelha'], state: 'in_production' },
      { name: 'Manopla', quantity: 1, options: [], state: 'waiting' },
    ],
    total: money(24000),
    paid: money(12000),
    balanceDue: money(12000),
    depositDue: money(0),
    linked: false,
    ...overrides,
  }
}

/** beforeSinal is an order that waits for the sinal: its step is the first one, and it has no date yet. */
function beforeSinal() {
  return order({
    id: otherOrderId,
    number: 'P-0300',
    steps: [
      { label: 'Aguardando pagamento', state: 'current' },
      { label: 'Pedido confirmado', state: 'upcoming' },
      { label: 'Pronto para retirar', state: 'upcoming' },
    ],
    awaitingDeposit: true,
    deliveryDate: undefined,
    paid: money(0),
    balanceDue: money(24000),
    depositDue: money(12000),
  })
}

/** afterSinal is the same order once the sinal is recorded: the server moved it to the next step and the date is confirmed. */
function afterSinal() {
  return order({
    id: otherOrderId,
    number: 'P-0300',
    steps: [
      { label: 'Aguardando pagamento', state: 'done' },
      { label: 'Pedido confirmado', state: 'current' },
      { label: 'Pronto para retirar', state: 'upcoming' },
    ],
    awaitingDeposit: false,
    paid: money(12000),
    balanceDue: money(12000),
    depositDue: money(0),
  })
}

const whatsappUrl = 'https://wa.me/5592991234567?text=Ol%C3%A1!%20Sobre%20o%20pedido%20P-0231'

export interface ClientMockOptions {
  /** signedIn starts the refresh cookie alive. */
  signedIn?: boolean
  /** claim is how the claim of an order answers. */
  claim?: 'claimed' | 'already_yours' | 'claimed_by_other'
  /** deleteFails makes "Excluir minha conta" answer 503. */
  deleteFails?: boolean
}

export interface ClientMock {
  signedIn: boolean
  /** codesAsked are the e-mails a code was asked for. */
  codesAsked: string[]
  /** claims are the tracking tokens claimed. */
  claims: string[]
  /** names are the names saved. */
  names: string[]
  /** googleLogins are the bodies sent to the Google sign-in. */
  googleLogins: Record<string, unknown>[]
  /** deletions counts the calls of "Excluir minha conta" that went through. */
  deletions: number
  /** sinalRecorded flips the order at /p/tok_sinal from waiting for the sinal to its next step, as the server does when the sinal is recorded. */
  sinalRecorded: boolean
}

function json(route: Route, body: unknown, status = 200): Promise<void> {
  return route.fulfill({ status, contentType: status >= 400 ? 'application/problem+json' : 'application/json', body: JSON.stringify(body) })
}

function problem(route: Route, status: number, code: string, extra: Record<string, unknown> = {}): Promise<void> {
  return json(route, { type: 'about:blank', title: 'Problema', status, code, ...extra }, status)
}

/** fakeIdentityScript plays Google Identity Services: its button hands the page an ID token when pressed. */
const fakeIdentityScript = `
window.google = { accounts: { id: {
  initialize(config) { window.__gsiCallback = config.callback },
  renderButton(parent) {
    const pressed = document.createElement('button')
    pressed.type = 'button'
    pressed.textContent = 'Continuar com o Google'
    pressed.style.minHeight = '44px'
    pressed.addEventListener('click', () => window.__gsiCallback({ credential: 'e2e-id-token' }))
    parent.append(pressed)
  },
} } }
`

/** mockClient answers the tracking, sign-in and Minhas encomendas calls. */
export async function mockClient(page: Page, options: ClientMockOptions = {}): Promise<ClientMock> {
  const seen: ClientMock = { signedIn: options.signedIn === true, codesAsked: [], claims: [], names: [], googleLogins: [], deletions: 0, sinalRecorded: false }
  const claim = options.claim ?? 'claimed'

  await page.route('https://accounts.google.com/gsi/client', (route) => route.fulfill({ contentType: 'text/javascript', body: fakeIdentityScript }))
  await page.route('**/auth/client/refresh', (route) => (seen.signedIn ? json(route, session) : problem(route, 401, 'unauthenticated')))
  await page.route('**/auth/client/email-code', async (route) => {
    seen.codesAsked.push((route.request().postDataJSON() as { email: string }).email)
    await route.fulfill({ status: 202 })
  })
  await page.route('**/auth/client/email-code/verify', (route) => {
    const body = route.request().postDataJSON() as { code: string }
    if (body.code !== goodCode) return problem(route, 400, 'invalid_code', { attemptsLeft: 4 })
    seen.signedIn = true
    return json(route, session)
  })
  await page.route('**/auth/client/google/nonce', (route) => json(route, { nonce: 'e2e-nonce' }))
  await page.route('**/auth/client/google', (route) => {
    seen.googleLogins.push(route.request().postDataJSON() as Record<string, unknown>)
    seen.signedIn = true
    return json(route, session)
  })
  await page.route('**/auth/client/logout', async (route) => {
    seen.signedIn = false
    await route.fulfill({ status: 204 })
  })

  await page.route('**/api/v1/store/track/*', (route) => {
    const url = route.request().url()
    if (url.endsWith('/tok_abc123')) return json(route, { order: order(), whatsappUrl })
    if (url.endsWith('/tok_sinal')) return json(route, { order: seen.sinalRecorded ? afterSinal() : beforeSinal(), whatsappUrl })
    return problem(route, 404, 'tracking_not_found')
  })
  await page.route('**/api/v1/store/track/*/claim', (route) => {
    if (!seen.signedIn) return problem(route, 401, 'unauthenticated')
    if (claim === 'claimed_by_other') return problem(route, 409, 'claimed_by_other')
    seen.claims.push(route.request().url().split('/track/')[1]?.split('/')[0] ?? '')
    return json(route, { result: claim })
  })

  await page.route('**/api/v1/me', async (route) => {
    if (!seen.signedIn) return problem(route, 401, 'unauthenticated')
    if (route.request().method() === 'DELETE') {
      if (options.deleteFails) return problem(route, 503, 'unavailable')
      seen.deletions += 1
      seen.signedIn = false
      return route.fulfill({ status: 204 })
    }
    if (route.request().method() === 'PUT') {
      const body = route.request().postDataJSON() as { name: string }
      seen.names.push(body.name)
      return json(route, { ...profile, name: body.name, version: 2 })
    }
    return json(route, profile)
  })
  await page.route('**/api/v1/me/orders**', (route) => {
    if (!seen.signedIn) return problem(route, 401, 'unauthenticated')
    const url = new URL(route.request().url())
    if (url.pathname.endsWith('/orders')) {
      return json(route, {
        items: [
          { id: orderId, store: { name: 'Alta RPM', slug: 'altarpm' }, number: 'P-0231', step: 'Em produção', cancelled: false, awaitingDeposit: false, deliveryDate: '2026-12-12', balanceDue: money(12000) },
          {
            id: otherOrderId,
            store: { name: 'Solar Norte', slug: 'solarnorte' },
            number: 'P-0007',
            step: 'Aguardando pagamento',
            cancelled: false,
            awaitingDeposit: true,
            balanceDue: money(90000),
          },
        ],
      })
    }
    return json(route, { order: order({ id: url.pathname.split('/').pop() }), whatsappUrl })
  })
  return seen
}
