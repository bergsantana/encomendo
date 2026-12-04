import type { MyMembership, StoreOrderNoticesInput } from '@encomendo/api'
import { enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'

import { closeApps, openApp } from '../../testing/app'
import { altaRpm, authSession, problem } from '../../testing/fixtures'
import { encomendaMontagem, settingsUsing } from '../../testing/orders'
import { todayHandler } from '../../testing/today'
import { waitFor } from '../../testing/waits'

// Minha conta, "Avisos por e-mail" (ADR 0043, phase 3): the second switch,
// "Avisar quando chegar um novo interessado", next to the one for store page orders.

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const mine: MyMembership = { storeId: altaRpm.id, storeName: 'Alta RPM', role: 'owner', notifyStoreOrders: true, notifyNewLeads: false, version: 4 }

beforeEach(() =>
  server.use(
    todayHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ permissions: ['order:read'] }))),
  ),
)

/** serveMembership answers the read and applies each save as the API does: a switch left out keeps its stored value. */
function serveMembership(answer: MyMembership = mine, refuse?: Response) {
  const saved: StoreOrderNoticesInput[] = []
  let current = answer
  server.use(
    http.get('*/api/v1/admin/membership', () => HttpResponse.json(current)),
    http.put('*/api/v1/admin/membership/notifications', async ({ request }) => {
      const body = (await request.json()) as StoreOrderNoticesInput
      saved.push(body)
      if (refuse !== undefined) return refuse.clone()
      current = { ...current, notifyStoreOrders: body.storeOrders, notifyNewLeads: body.newLeads ?? current.notifyNewLeads, version: body.version + 1 }
      return HttpResponse.json(current)
    }),
  )
  return saved
}

async function openAccount() {
  const app = await openApp('/minha-conta')
  await waitFor(() => expect(app.wrapper.text()).toContain('Loja: Alta RPM'))
  await flushPromises()
  return app
}

type Wrapper = Awaited<ReturnType<typeof openAccount>>['wrapper']
const switches = (wrapper: Wrapper) => wrapper.findAll('input[role=switch]')
const leadsSwitch = (wrapper: Wrapper) => wrapper.findAll('label').find((label) => label.text() === 'Avisar quando chegar um novo interessado')?.get('input')

describe('the switch for new Interessados', () => {
  it('sits under the one for store orders, off as the API said, with the same hint', async () => {
    serveMembership()
    const { wrapper } = await openAccount()

    expect(wrapper.findAll('fieldset label').map((label) => label.text())).toEqual(['Avisar quando chegar um pedido pela página da loja', 'Avisar quando chegar um novo interessado'])
    expect((leadsSwitch(wrapper)?.element as HTMLInputElement).checked).toBe(false)
    expect((switches(wrapper)[0]?.element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.text()).toContain('Vale só para esta loja.')
  })

  it('is not there while Meta is off on the server, when the API sends no such field', async () => {
    serveMembership({ storeId: mine.storeId, storeName: mine.storeName, role: mine.role, notifyStoreOrders: true, version: 4 })
    const { wrapper } = await openAccount()

    expect(switches(wrapper)).toHaveLength(1)
    expect(wrapper.text()).not.toContain('novo interessado')
  })

  it('saves at once with the other switch as it is, the membership\'s version, and says "Aviso ligado."', async () => {
    const saved = serveMembership()
    const { wrapper } = await openAccount()

    await leadsSwitch(wrapper)?.setValue(true)
    await flushPromises()

    expect(saved).toEqual([{ storeOrders: true, newLeads: true, version: 4 }])
    expect(wrapper.get('[role=status]').text()).toBe('Aviso ligado.')
    expect((leadsSwitch(wrapper)?.element as HTMLInputElement).checked).toBe(true)
  })

  it('turns it off again with "Aviso desligado."', async () => {
    const saved = serveMembership({ ...mine, notifyNewLeads: true })
    const { wrapper } = await openAccount()

    await leadsSwitch(wrapper)?.setValue(false)
    await flushPromises()

    expect(saved).toEqual([{ storeOrders: true, newLeads: false, version: 4 }])
    expect(wrapper.get('[role=status]').text()).toBe('Aviso desligado.')
  })

  it('the store order switch leaves this one as it is: it sends only its own value', async () => {
    const saved = serveMembership({ ...mine, notifyNewLeads: true })
    const { wrapper } = await openAccount()

    await switches(wrapper)[0]?.setValue(false)
    await flushPromises()

    expect(saved).toEqual([{ storeOrders: false, version: 4 }])
    expect((leadsSwitch(wrapper)?.element as HTMLInputElement).checked).toBe(true)
  })

  it('puts the switch back and offers "Recarregar" when another device saved first', async () => {
    serveMembership(mine, problem(409, 'version_conflict', 'Conflito'))
    const { wrapper } = await openAccount()

    await leadsSwitch(wrapper)?.setValue(true)
    await flushPromises()

    expect(wrapper.get('[role=alert]').text()).toBe('Este aviso foi alterado em outro lugar. Recarregue para ver como está.')
    expect((leadsSwitch(wrapper)?.element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.findAll('button').map((each) => each.text())).toContain('Recarregar')
  })

  it('is open to every role: a Visualizador changes his own notices', async () => {
    server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'viewer', permissions: ['order:read'], memberships: [{ tenant: altaRpm, role: 'viewer', status: 'active' }] }))))
    const saved = serveMembership({ ...mine, role: 'viewer' })
    const { wrapper } = await openAccount()

    await leadsSwitch(wrapper)?.setValue(true)
    await flushPromises()

    expect(saved).toHaveLength(1)
  })
})
