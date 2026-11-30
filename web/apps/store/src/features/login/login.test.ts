import { enableAutoUnmount } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { leave } from '../../navigation'
import { button, field, link, openStore, placedOrderKept, problem, say, serveSession, serveStore, settle, signOutEverywhere } from '../../testing/app'
import { clientSessionOf, placedOrder, storeTracking } from '../../testing/fixtures'
import { writeClaimIntent } from '../tracking/claimIntent'
import { resendAfterSeconds } from './store'

const config = vi.hoisted(() => ({ googleClientId: '' }))
vi.mock('../../config', async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  get googleClientId() {
    return config.googleClientId
  },
}))
vi.mock('../../navigation', () => ({ leave: vi.fn() }))

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
  signOutEverywhere()
  config.googleClientId = ''
  Reflect.deleteProperty(window, 'google')
  document.head.querySelectorAll('script, meta[name="referrer"]').forEach((node) => node.remove())
  vi.useRealTimers()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.mocked(leave).mockClear()
})

interface Posted {
  url: string
  body: Record<string, unknown>
  authorization: string | null
}

/** serveAuth answers the sign-in routes and records what each one received. */
function serveAuth(options: { verify?: () => Response; request?: () => Response } = {}): { posts: Posted[] } {
  const posts: Posted[] = []
  const record = async (request: Request): Promise<void> => {
    posts.push({ url: new URL(request.url).pathname, body: (await request.clone().json()) as Record<string, unknown>, authorization: request.headers.get('Authorization') })
  }
  server.use(
    http.post('*/auth/client/email-code', async ({ request }) => {
      await record(request)
      return options.request?.() ?? new HttpResponse(null, { status: 202 })
    }),
    http.post('*/auth/client/email-code/verify', async ({ request }) => {
      await record(request)
      return options.verify?.() ?? HttpResponse.json(clientSessionOf())
    }),
    http.get('*/api/v1/me/orders', ({ request }) => {
      posts.push({ url: '/api/v1/me/orders', body: {}, authorization: request.headers.get('Authorization') })
      return HttpResponse.json({ items: [] })
    }),
  )
  return { posts }
}

/** enterEmail types the address and asks for the code. */
async function enterEmail(wrapper: Parameters<typeof field>[0], email: string): Promise<void> {
  await field(wrapper, 'E-mail').setValue(email)
  await button(wrapper, 'Receber código').trigger('click')
  await settle()
}

/** enterCode types the code and presses Entrar. */
async function enterCode(wrapper: Parameters<typeof field>[0], code: string): Promise<void> {
  await field(wrapper, 'Código').setValue(code)
  await button(wrapper, 'Entrar').trigger('click')
  await settle()
}

describe('Entrar with an e-mail code', () => {
  it('has its live region in the page from the start, empty until there is something to say', async () => {
    serveStore(server)
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar')
    await settle()

    expect(wrapper.get('[role=status]').text()).toBe('')
  })

  it('asks for the e-mail, sends the code and shows the code step with the wait to resend', async () => {
    const { posts } = serveAuth()
    serveStore(server)
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar')
    await settle()

    expect(wrapper.get('h2').text()).toBe('Entrar')
    expect(wrapper.text()).toContain('Para ver todos os seus pedidos, de todas as lojas Encomendo.')
    await enterEmail(wrapper, ' ana@example.com ')

    expect(posts).toEqual([{ url: '/auth/client/email-code', body: { email: 'ana@example.com' }, authorization: null }])
    expect(wrapper.text()).toContain('Enviamos um código de 6 dígitos para ana@example.com. Ele vale por 10 minutos.')
    expect(button(wrapper, 'Reenviar em 60 s').attributes('disabled')).toBeDefined()
    expect(button(wrapper, 'Usar outro e-mail').exists()).toBe(true)
  })

  it.each([
    ['', 'Informe seu e-mail.'],
    ['ana', 'Confira o e-mail.'],
    ['ana@', 'Confira o e-mail.'],
    ['ana@example', 'Confira o e-mail.'],
    ['ana maria@example.com', 'Confira o e-mail.'],
    // Client e-mails are ASCII only: a look-alike letter must never reach the server.
    ['ana@exämple.com', 'Confira o e-mail.'],
    ['\u212A@example.com', 'Confira o e-mail.'],
  ])('refuses the e-mail %j before asking the server: %s', async (typed, message) => {
    const { posts } = serveAuth()
    serveStore(server)
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar')
    await settle()

    await enterEmail(wrapper, typed)

    expect(wrapper.text()).toContain(message)
    expect(posts).toHaveLength(0)
  })

  it('counts down to "Reenviar código", sends again, and starts the wait over', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const { posts } = serveAuth()
    serveStore(server)
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar')
    await settle()
    await enterEmail(wrapper, 'ana@example.com')

    await vi.advanceTimersByTimeAsync(1000)
    expect(button(wrapper, 'Reenviar em 59 s').exists()).toBe(true)
    await vi.advanceTimersByTimeAsync((resendAfterSeconds - 1) * 1000)
    await button(wrapper, 'Reenviar código').trigger('click')
    await settle()

    expect(posts.filter((post) => post.url === '/auth/client/email-code')).toHaveLength(2)
    expect(button(wrapper, 'Reenviar em 60 s').exists()).toBe(true)
  })

  it('asks for six digits before sending the code', async () => {
    const { posts } = serveAuth()
    serveStore(server)
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar')
    await settle()
    await enterEmail(wrapper, 'ana@example.com')

    await enterCode(wrapper, '12345')

    expect(wrapper.text()).toContain('Informe o código de 6 dígitos.')
    expect(posts.filter((post) => post.url.endsWith('/verify'))).toHaveLength(0)
  })

  it.each([
    [3, 'Código incorreto. Você tem mais 3 tentativas.'],
    [1, 'Código incorreto. Você tem mais 1 tentativa.'],
  ])('says how many tries are left (%i)', async (attemptsLeft, message) => {
    serveAuth({ verify: () => problem(400, 'invalid_code', { attemptsLeft }) })
    serveStore(server)
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar')
    await settle()
    await enterEmail(wrapper, 'ana@example.com')

    await enterCode(wrapper, '123456')

    expect(wrapper.text()).toContain(message)
    expect(button(wrapper, 'Entrar').exists()).toBe(true)
  })

  it.each([
    ['code_expired', 'Código vencido. Peça um novo.'],
    ['code_attempts', 'Muitas tentativas com este código. Peça um novo.'],
  ])('words %s', async (code, message) => {
    serveAuth({ verify: () => problem(400, code) })
    serveStore(server)
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar')
    await settle()
    await enterEmail(wrapper, 'ana@example.com')

    await enterCode(wrapper, '123456')

    expect(wrapper.text()).toContain(message)
  })

  it('words a rate limit with the wait the server asked for', async () => {
    serveAuth({ request: () => problem(429, 'rate_limited', {}, { 'Retry-After': '120' }) })
    serveStore(server)
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar')
    await settle()

    await enterEmail(wrapper, 'ana@example.com')

    expect(wrapper.text()).toContain('Muitas tentativas. Tente de novo em 2 minutos.')
    expect(field(wrapper, 'E-mail').element).toBeTruthy()
  })

  it('moves the keyboard to the field that was refused, and back to the e-mail with "Usar outro e-mail"', async () => {
    serveAuth({ verify: () => problem(400, 'invalid_code', { attemptsLeft: 2 }) })
    serveStore(server)
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar')
    await settle()

    await enterEmail(wrapper, 'ana')
    expect(document.activeElement).toBe(field(wrapper, 'E-mail').element)
    await enterEmail(wrapper, 'ana@example.com')
    await enterCode(wrapper, '123456')
    expect(document.activeElement).toBe(field(wrapper, 'Código').element)
    await button(wrapper, 'Usar outro e-mail').trigger('click')
    await settle()
    expect(document.activeElement).toBe(field(wrapper, 'E-mail').element)
  })

  it.each(['code_expired', 'code_attempts'])('lets the client ask for a new code at once when the code is dead (%s)', async (code) => {
    const { posts } = serveAuth({ verify: () => problem(400, code) })
    serveStore(server)
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar')
    await settle()
    await enterEmail(wrapper, 'ana@example.com')
    expect(button(wrapper, 'Reenviar em 60 s').attributes('disabled')).toBeDefined()

    await enterCode(wrapper, '123456')
    expect(button(wrapper, 'Reenviar código').attributes('disabled')).toBeUndefined()
    await button(wrapper, 'Reenviar código').trigger('click')
    await settle()

    expect(posts.filter((post) => post.url === '/auth/client/email-code')).toHaveLength(2)
  })

  it('goes back to the e-mail with "Usar outro e-mail"', async () => {
    serveAuth()
    serveStore(server)
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar')
    await settle()
    await enterEmail(wrapper, 'ana@example.com')

    await button(wrapper, 'Usar outro e-mail').trigger('click')

    expect(field(wrapper, 'E-mail').element).toBeTruthy()
    expect(wrapper.text()).not.toContain('Enviamos um código')
  })

  it('signs in, keeps the session for the next calls and goes to Minhas encomendas when nothing asked to go elsewhere', async () => {
    const { posts } = serveAuth()
    serveStore(server)
    serveSession(server, null)
    const { wrapper, router } = await openStore('/entrar')
    await settle()
    await enterEmail(wrapper, 'ana@example.com')

    await enterCode(wrapper, '123 456')

    expect(posts.find((post) => post.url.endsWith('/verify'))?.body).toEqual({ email: 'ana@example.com', code: '123456' })
    expect(router.currentRoute.value.path).toBe('/minhas-encomendas')
    expect(posts.find((post) => post.url === '/api/v1/me/orders')?.authorization).toBe('Bearer access-1')
    expect(wrapper.text()).toContain('Você ainda não tem encomendas aqui.')
  })

  it('goes back to the confirmation, which adds the order to the account at once', async () => {
    serveAuth()
    serveStore(server)
    serveSession(server, null)
    const claims: (string | null)[] = []
    server.use(
      http.post('*/api/v1/store/track/:token/claim', ({ params }) => {
        claims.push(String(params.token))
        return HttpResponse.json({ result: 'claimed' })
      }),
    )
    placedOrderKept(placedOrder())
    writeClaimIntent('altarpm', '/pedido-feito')
    const { wrapper, router } = await openStore('/entrar')
    await settle()
    await enterEmail(wrapper, 'ana@example.com')

    await enterCode(wrapper, '123456')

    expect(router.currentRoute.value.path).toBe('/pedido-feito')
    expect(claims).toEqual(['tok_abc123'])
    expect(wrapper.text()).toContain('Pedido adicionado às suas encomendas.')
  })

  it('goes back to the /p/ page that asked, which adds the order to the account at once', async () => {
    serveAuth()
    serveStore(server)
    serveSession(server, null)
    const claims: string[] = []
    server.use(
      http.get('*/api/v1/store/track/:token', () => HttpResponse.json(storeTracking())),
      http.post('*/api/v1/store/track/:token/claim', ({ params }) => {
        claims.push(String(params.token))
        return HttpResponse.json({ result: 'claimed' })
      }),
    )
    writeClaimIntent('altarpm', '/p/tok_abc123')
    const { wrapper, router } = await openStore('/entrar')
    await settle()
    await enterEmail(wrapper, 'ana@example.com')

    await enterCode(wrapper, '123456')

    await settle()
    expect(router.currentRoute.value.path).toBe('/p/tok_abc123')
    expect(claims).toEqual(['tok_abc123'])
    expect(wrapper.text()).toContain('Pedido adicionado às suas encomendas.')
  })

  it.each([
    ['another domain', 'https://evil.example/'],
    ['a protocol-relative URL', '//evil.example/'],
    ['a backslash', '/\\evil.example'],
    ['javascript:', 'javascript:alert(1)'],
    ['its own absolute URL', 'https://altarpm.encomendo.com.br/pedido-feito'],
  ])('ignores a volta with %s and goes to Minhas encomendas', async (_name, volta) => {
    serveAuth()
    serveStore(server)
    serveSession(server, null)
    const { wrapper, router } = await openStore(`/entrar?volta=${encodeURIComponent(volta)}`)
    await settle()
    await enterEmail(wrapper, 'ana@example.com')

    await enterCode(wrapper, '123456')

    expect(router.currentRoute.value.path).toBe('/minhas-encomendas')
    expect(leave).not.toHaveBeenCalled()
  })

  it('moves a client who is already signed in on, without asking for a code', async () => {
    serveAuth()
    serveStore(server)
    serveSession(server)
    const { router } = await openStore('/entrar')
    await settle()

    expect(router.currentRoute.value.path).toBe('/minhas-encomendas')
  })

  it('sends no Referer while Entrar is open, since its address may hold a tracking link', async () => {
    serveAuth()
    serveStore(server)
    serveSession(server, null)
    await openStore('/entrar?volta=/p/tok_abc123')
    await settle()

    expect(document.head.querySelector('meta[name="referrer"]')?.getAttribute('content')).toBe('no-referrer')
  })
})

describe('Google on a store page', () => {
  it('is a link to the conta host that comes back to this page, and the Google script is never loaded', async () => {
    config.googleClientId = 'test-client'
    serveAuth()
    serveStore(server)
    serveSession(server, null)
    // A claim intent is waiting in this tab, as "Adicionar às minhas encomendas" leaves it.
    writeClaimIntent('altarpm', '/p/tok_abc123')
    const { wrapper } = await openStore('/entrar')
    await settle()

    const raw = link(wrapper, 'Continuar com o Google').attributes('href') ?? ''
    const href = new URL(raw)
    expect(href.hostname).toBe('conta.encomendo.com.br')
    expect(href.pathname).toBe('/entrar')
    // It comes back to this store's Entrar, which reads the intent from this tab: no path, no token, no store name.
    expect(href.searchParams.get('volta')).toBe(`${window.location.origin}/entrar`)
    expect([...href.searchParams.keys()]).toEqual(['volta'])
    expect(decodeURIComponent(raw)).not.toContain('/p/')
    expect(wrapper.html()).not.toContain('tok_abc123')
    expect(wrapper.text()).toContain('ou')
    expect(document.head.querySelector('script')).toBeNull()
  })

  it('goes back to the page that asked after Google, with the intent still waiting', async () => {
    config.googleClientId = 'test-client'
    serveAuth()
    serveStore(server)
    serveSession(server)
    writeClaimIntent('altarpm', '/p/tok_abc123')
    server.use(http.get('*/api/v1/store/track/:token', () => HttpResponse.json(storeTracking())))
    const { router } = await openStore('/entrar')
    await settle()

    expect(router.currentRoute.value.path).toBe('/p/tok_abc123')
  })

  it('ignores an intent older than 15 minutes when it goes back', async () => {
    serveAuth()
    serveStore(server)
    serveSession(server)
    writeClaimIntent('altarpm', '/p/tok_abc123', Date.now() - 16 * 60_000)
    const { router } = await openStore('/entrar')
    await settle()

    expect(router.currentRoute.value.path).toBe('/minhas-encomendas')
  })

  it('is not offered when the app has no Google client', async () => {
    serveAuth()
    serveStore(server)
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar')
    await settle()

    expect(wrapper.text()).not.toContain('Continuar com o Google')
    expect(wrapper.text()).not.toContain('ou')
  })
})

/** googleStub plays Google Identity Services: its button, when pressed, hands the page an ID token. */
function googleStub(): { initialized: { nonce: string }[] } {
  const initialized: { nonce: string }[] = []
  let callback: (response: { credential: string }) => void = () => undefined
  ;(window as unknown as { google: unknown }).google = {
    accounts: {
      id: {
        initialize: (config: { nonce: string; callback: typeof callback }) => {
          initialized.push({ nonce: config.nonce })
          callback = config.callback
        },
        renderButton: (parent: HTMLElement) => {
          const pressed = document.createElement('button')
          pressed.type = 'button'
          pressed.textContent = 'Continuar com o Google'
          pressed.addEventListener('click', () => callback({ credential: 'id-token' }))
          parent.append(pressed)
        },
      },
    },
  }
  return { initialized }
}

/** serveGoogle answers the nonce and the Google sign-in. */
function serveGoogle(login: () => Response = () => HttpResponse.json(clientSessionOf())): { logins: Record<string, unknown>[]; nonces: number } {
  const seen = { logins: [] as Record<string, unknown>[], nonces: 0 }
  server.use(
    http.post('*/auth/client/google/nonce', () => {
      seen.nonces += 1
      return HttpResponse.json({ nonce: `nonce-${seen.nonces}` })
    }),
    http.post('*/auth/client/google', async ({ request }) => {
      seen.logins.push((await request.json()) as Record<string, unknown>)
      return login()
    }),
  )
  return seen
}

describe('Google on the conta host', () => {
  it('renders the Google button with a fresh nonce, signs in with the ID token and returns to the store page', async () => {
    config.googleClientId = 'test-client'
    const stub = googleStub()
    const seen = serveGoogle()
    serveAuth()
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar?volta=https%3A%2F%2Faltarpm.encomendo.com.br%2Fentrar', { kind: 'account' })
    await settle()

    expect(stub.initialized).toEqual([{ nonce: 'nonce-1' }])
    await button(wrapper, 'Continuar com o Google').trigger('click')
    await settle()

    expect(seen.logins).toEqual([{ idToken: 'id-token', nonce: 'nonce-1' }])
    expect(leave).toHaveBeenCalledWith('https://altarpm.encomendo.com.br/entrar')
    expect(wrapper.text()).toContain('Voltando para a loja…')
  })

  it('loads the Google script on this host only, when it is not there yet', async () => {
    config.googleClientId = 'test-client'
    serveGoogle()
    serveAuth()
    serveSession(server, null)
    await openStore('/entrar', { kind: 'account' })
    await settle()

    const script = document.head.querySelector('script')
    expect(script?.getAttribute('src')).toBe('https://accounts.google.com/gsi/client')
  })

  it('stays on conta and opens Minhas encomendas when the volta is not a store page of this base domain', async () => {
    config.googleClientId = 'test-client'
    googleStub()
    serveGoogle()
    serveAuth()
    serveSession(server, null)
    const { wrapper, router } = await openStore('/entrar?volta=https%3A%2F%2Fevil.example%2F', { kind: 'account' })
    await settle()

    await button(wrapper, 'Continuar com o Google').trigger('click')
    await settle()

    expect(leave).not.toHaveBeenCalled()
    expect(router.currentRoute.value.path).toBe('/minhas-encomendas')
  })

  it('shows the code step with the Google link when Google needs the e-mail confirmed, and sends the link with the code', async () => {
    config.googleClientId = 'test-client'
    googleStub()
    serveGoogle(() => problem(409, 'google_needs_email_code', { email: 'ana@example.com', googleLink: 'link-opaque-1' }))
    const { posts } = serveAuth()
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar', { kind: 'account' })
    await settle()

    await button(wrapper, 'Continuar com o Google').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('Enviamos um código de 6 dígitos para ana@example.com. Ele vale por 10 minutos.')
    expect(wrapper.text()).toContain('Para entrar com o Google, confirme este e-mail com o código.')
    await enterCode(wrapper, '654321')
    expect(posts.find((post) => post.url.endsWith('/verify'))?.body).toEqual({ email: 'ana@example.com', code: '654321', googleLink: 'link-opaque-1' })
  })

  it('sends one Google sign-in at a time', async () => {
    config.googleClientId = 'test-client'
    googleStub()
    const seen = serveGoogle()
    serveAuth()
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar', { kind: 'account' })
    await settle()

    const pressed = button(wrapper, 'Continuar com o Google')
    await pressed.trigger('click')
    await pressed.trigger('click')
    await settle()

    expect(seen.logins).toHaveLength(1)
  })

  it('forgets the Google link when the client uses another e-mail', async () => {
    config.googleClientId = 'test-client'
    googleStub()
    serveGoogle(() => problem(409, 'google_needs_email_code', { email: 'ana@example.com', googleLink: 'link-opaque-1' }))
    const { posts } = serveAuth()
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar', { kind: 'account' })
    await settle()
    await button(wrapper, 'Continuar com o Google').trigger('click')
    await settle()

    await button(wrapper, 'Usar outro e-mail').trigger('click')
    await enterEmail(wrapper, 'bia@example.com')
    await enterCode(wrapper, '654321')

    expect(posts.find((post) => post.url.endsWith('/verify'))?.body).toEqual({ email: 'bia@example.com', code: '654321' })
  })

  it.each(['google_invalid', 'google_email_unverified'])('says Google refused (%s) and asks for a new nonce for the next try', async (code) => {
    config.googleClientId = 'test-client'
    const stub = googleStub()
    const seen = serveGoogle(() => problem(400, code))
    serveAuth()
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar', { kind: 'account' })
    await settle()

    await button(wrapper, 'Continuar com o Google').trigger('click')
    await settle()

    expect(wrapper.text()).toContain('Não conseguimos entrar com o Google. Tente de novo ou use o e-mail.')
    expect(seen.nonces).toBe(2)
    expect(stub.initialized.map((item) => item.nonce)).toEqual(['nonce-1', 'nonce-2'])
  })

  it('leaves Google out and keeps the e-mail when no nonce can be had', async () => {
    config.googleClientId = 'test-client'
    googleStub()
    server.use(http.post('*/auth/client/google/nonce', () => problem(503, 'unavailable')))
    serveAuth()
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar', { kind: 'account' })
    await settle()

    expect(wrapper.text()).not.toContain('Continuar com o Google')
    expect(field(wrapper, 'E-mail').element).toBeTruthy()
  })

  it('has no Google button when the app has no Google client', async () => {
    serveAuth()
    serveSession(server, null)
    const { wrapper } = await openStore('/entrar', { kind: 'account' })
    await settle()

    expect(wrapper.text()).not.toContain('Continuar com o Google')
    expect(document.head.querySelector('script')).toBeNull()
  })
})
