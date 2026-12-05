import type { MyMembership } from '@encomendo/api'
import { enableAutoUnmount } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'

import { closeApps, link, openApp } from '../../testing/app'
import { altaRpm, authSession, gate, problem } from '../../testing/fixtures'
import { encomendaMontagem, settingsUsing } from '../../testing/orders'
import { todayHandler } from '../../testing/today'
import { waitFor } from '../../testing/waits'

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const mine: MyMembership = { storeId: altaRpm.id, storeName: 'Alta RPM', role: 'owner', notifyStoreOrders: true, version: 4 }

beforeEach(() =>
  server.use(
    todayHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ permissions: ['order:read'] }))),
  ),
)

/** serveMembership answers the read, and records the body of every switch change. */
function serveMembership(answer: MyMembership = mine) {
  const saved: unknown[] = []
  server.use(
    http.get('*/api/v1/admin/membership', () => HttpResponse.json(answer)),
    http.put('*/api/v1/admin/membership/notifications', async ({ request }) => {
      const body = (await request.json()) as { storeOrders: boolean; version: number }
      saved.push(body)
      return HttpResponse.json({ ...answer, notifyStoreOrders: body.storeOrders, version: body.version + 1 })
    }),
  )
  return saved
}

async function openAccount() {
  const app = await openApp('/minha-conta')
  await waitFor(() => expect(app.wrapper.text()).toContain('Loja: Alta RPM'))
  return app
}

const toggle = (wrapper: Awaited<ReturnType<typeof openAccount>>['wrapper']) => wrapper.get('input[role=switch]')

describe('the menu', () => {
  it('has "Minha conta" above "Trocar de loja" for every role', async () => {
    server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'viewer', permissions: ['order:read'], memberships: [{ tenant: altaRpm, role: 'viewer', status: 'active' }, { tenant: { ...altaRpm, id: 'other', slug: 'outra', name: 'Outra' }, role: 'staff', status: 'active' }] }))))
    const { wrapper } = await openApp('/hoje')

    const account = wrapper.get('.account')
    const links = account.findAll('a').map((a) => a.text())
    expect(links).toEqual(['Minha conta', 'Trocar de loja'])
    expect(link(wrapper, 'Minha conta').attributes('href')).toBe('/minha-conta')
  })
})

describe('Minha conta', () => {
  it('starts like the other screens: the menu footer\'s hairline (class account) is not on the screen', async () => {
    serveMembership()
    const { wrapper } = await openAccount()

    // The layout's scoped `.account` rule also reaches the root of a child view that uses the same class.
    expect(wrapper.findAll('.account')).toHaveLength(1)
    expect(wrapper.get('h1').element.closest('section')?.classList.contains('account')).toBe(false)
  })

  it('shows the name, the e-mail, the store and the role', async () => {
    serveMembership()
    const { wrapper } = await openAccount()

    expect(wrapper.get('h1').text()).toBe('Minha conta')
    const facts = wrapper.get('dl').text()
    expect(facts).toContain('Nome')
    expect(facts).toContain('Ana Souza')
    expect(facts).toContain('E-mail')
    expect(facts).toContain('ana@altarpm.com.br')
    expect(wrapper.text()).toContain('Papel: Dono')
    expect(wrapper.get('legend').text()).toBe('Avisos por e-mail')
    expect(wrapper.text()).toContain('Avisar quando chegar um pedido pela página da loja')
    expect(wrapper.text()).toContain('Vale só para esta loja.')
  })

  it('keeps who you are, what you are in this store and your notices on separate sheets', async () => {
    serveMembership()
    const { wrapper } = await openAccount()

    expect(wrapper.findAll('section.enc-section--surface h2').map((each) => each.text())).toEqual(['Seus dados', 'Nesta loja'])
    const sheets = wrapper.get('.sheets').element.children
    expect(Array.from(sheets).map((each) => each.querySelector('h2, legend')?.textContent?.trim())).toEqual(['Seus dados', 'Nesta loja', 'Avisos por e-mail'])
    expect(wrapper.get('section.enc-section--surface dl').text()).toContain('ana@altarpm.com.br')
  })

  it('shows the role in the words of the product', async () => {
    serveMembership({ ...mine, role: 'staff', notifyStoreOrders: false })
    const { wrapper } = await openAccount()

    expect(wrapper.text()).toContain('Papel: Funcionário')
    expect((toggle(wrapper).element as HTMLInputElement).checked).toBe(false)
  })

  it('saves the switch at once with the version, and says so', async () => {
    const saved = serveMembership()
    const { wrapper } = await openAccount()
    expect((toggle(wrapper).element as HTMLInputElement).checked).toBe(true)

    await toggle(wrapper).setValue(false)
    await waitFor(() => expect(wrapper.get('[role=status]').text()).toBe('Aviso desligado.'))
    expect(saved).toEqual([{ storeOrders: false, version: 4 }])
    expect((toggle(wrapper).element as HTMLInputElement).checked).toBe(false)

    await toggle(wrapper).setValue(true)
    await waitFor(() => expect(wrapper.get('[role=status]').text()).toBe('Aviso ligado.'))
    // The answer's version goes with the next change, so two changes in a row never conflict with themselves.
    expect(saved).toEqual([
      { storeOrders: false, version: 4 },
      { storeOrders: true, version: 5 },
    ])
  })

  it('flips at once, waits for the answer, ignores a second change meanwhile, and keeps the keyboard on the switch', async () => {
    const answer = gate()
    const saved: unknown[] = []
    server.use(
      http.get('*/api/v1/admin/membership', () => HttpResponse.json(mine)),
      http.put('*/api/v1/admin/membership/notifications', async ({ request }) => {
        saved.push(await request.json())
        await answer.opened
        return HttpResponse.json({ ...mine, notifyStoreOrders: false, version: 5 })
      }),
    )
    const { wrapper } = await openAccount()
    ;(toggle(wrapper).element as HTMLInputElement).focus()

    await toggle(wrapper).setValue(false)

    expect((toggle(wrapper).element as HTMLInputElement).checked).toBe(false)
    // Not `disabled`: a disabled control drops the keyboard's place.
    expect(toggle(wrapper).attributes('disabled')).toBeUndefined()
    expect(toggle(wrapper).attributes('aria-disabled')).toBe('true')
    expect(document.activeElement).toBe(toggle(wrapper).element)

    await toggle(wrapper).setValue(true)
    expect((toggle(wrapper).element as HTMLInputElement).checked).toBe(false)
    answer.open()
    await waitFor(() => expect(toggle(wrapper).attributes('aria-disabled')).toBe('false'))
    expect(saved).toEqual([{ storeOrders: false, version: 4 }])
  })

  it('has its live region in the page from the start, saying "Carregando…" while it reads', async () => {
    const answer = gate()
    server.use(
      http.get('*/api/v1/admin/membership', async () => {
        await answer.opened
        return HttpResponse.json(mine)
      }),
    )
    const { wrapper } = await openApp('/minha-conta')
    expect(wrapper.get('[role=status]').text()).toBe('Carregando…')

    answer.open()
    await waitFor(() => expect(wrapper.text()).toContain('Loja: Alta RPM'))
    expect(wrapper.get('[role=status]').text()).toBe('')
  })

  it('puts the switch back and says so when saving fails', async () => {
    server.use(
      http.get('*/api/v1/admin/membership', () => HttpResponse.json(mine)),
      http.put('*/api/v1/admin/membership/notifications', () => problem(503, 'unavailable', 'Fora do ar')),
    )
    const { wrapper } = await openAccount()

    await toggle(wrapper).setValue(false)

    await waitFor(() => expect(wrapper.get('[role=alert]').text()).toBe('Não foi possível salvar. Tente de novo.'))
    expect((toggle(wrapper).element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.get('[role=status]').text()).toBe('')
  })

  it('tells of a change made elsewhere, puts the switch back, and "Recarregar" reads the current state', async () => {
    let current: MyMembership = mine
    server.use(
      http.get('*/api/v1/admin/membership', () => HttpResponse.json(current)),
      http.put('*/api/v1/admin/membership/notifications', () => {
        current = { ...mine, notifyStoreOrders: false, version: 6 }
        return problem(409, 'version_conflict', 'Conflito')
      }),
    )
    const { wrapper } = await openAccount()

    await toggle(wrapper).setValue(false)
    await waitFor(() => expect(wrapper.get('[role=alert]').text()).toBe('Este aviso foi alterado em outro lugar. Recarregue para ver como está.'))
    expect((toggle(wrapper).element as HTMLInputElement).checked).toBe(true)

    const reload = wrapper.findAll('button').find((b) => b.text() === 'Recarregar')
    expect(reload).toBeDefined()
    await reload?.trigger('click')
    await waitFor(() => expect((toggle(wrapper).element as HTMLInputElement).checked).toBe(false))
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })

  it('offers "Tentar de novo" when the membership cannot be read', async () => {
    let fail = true
    server.use(http.get('*/api/v1/admin/membership', () => (fail ? problem(503, 'unavailable', 'Fora do ar') : HttpResponse.json(mine))))
    const { wrapper } = await openApp('/minha-conta')
    await waitFor(() => expect(wrapper.get('[role=alert]').text()).toBe('O servidor não respondeu. Tente de novo em instantes.'))
    expect(wrapper.find('input[role=switch]').exists()).toBe(false)

    fail = false
    await wrapper.findAll('button').find((b) => b.text() === 'Tentar de novo')?.trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Loja: Alta RPM'))
  })
})
