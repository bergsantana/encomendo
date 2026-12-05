import type { PaymentAttentionList, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { closeApps, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { brl } from '../../testing/orders'
import { todayHandler } from '../../testing/today'
import { waitFor } from '../../testing/waits'

// Hoje's "Precisa de você" entries for online payments (ADR 0039): "A devolver" and "Contestada".

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`

const attention: PaymentAttentionList['items'] = [
  { chargeId: id(1), attemptId: id(11), orderId: id(201), number: 'P-0231', customerName: 'Ana Souza', kind: 'to_refund', amount: brl(5000), since: '2026-12-01T12:00:00Z' },
  { chargeId: id(2), attemptId: id(12), orderId: id(202), number: 'P-0198', customerName: 'Bruno Lima', kind: 'contested', amount: brl(70000), since: '2026-12-02T12:00:00Z' },
]

async function openHoje(role: 'owner' | 'admin' | 'staff' | 'viewer', permissions: Permission[], list: PaymentAttentionList['items'] | null) {
  let asked = 0
  server.use(
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))),
    todayHandler(),
    ...(list === null
      ? []
      : [
          http.get('*/api/v1/admin/payments/attention', () => {
            asked += 1
            return HttpResponse.json({ items: list })
          }),
        ]),
  )
  const app = await openApp('/hoje')
  await waitFor(() => expect(app.wrapper.text()).not.toContain('Carregando'))
  await flushPromises()
  return { ...app, asked: () => asked }
}

const needs = (wrapper: Awaited<ReturnType<typeof openHoje>>['wrapper']) => wrapper.findAll('#needs-you-list li').map((li) => li.text().replace(/\s+/g, ' ').trim())

describe('"Precisa de você" with online payments', () => {
  it('lists "A devolver" and "Contestada" with the order number, each opening its order', async () => {
    const { wrapper } = await openHoje('owner', ['order:read', 'order:write'], attention)

    await waitFor(() => expect(needs(wrapper)).toHaveLength(2))
    expect(needs(wrapper)[0]).toContain('P-0231 Ana Souza Pagamento online acima do que falta: devolva pelo Asaas.')
    expect(needs(wrapper)[1]).toContain('P-0198 Bruno Lima Pagamento contestado no cartão.')
    const links = wrapper.findAll('#needs-you-list a.entry').map((a) => a.attributes('href'))
    expect(links).toEqual([`/pedidos/${id(201)}`, `/pedidos/${id(202)}`])
  })

  it('words a payment that came after the system cancelled an unpaid checkout order, listed only when the automatic refund failed (ADR 0046)', async () => {
    const failed: PaymentAttentionList['items'] = [{ ...(attention[0] as PaymentAttentionList['items'][number]), orderCancelled: true }]
    const { wrapper } = await openHoje('owner', ['order:read', 'order:write'], failed)

    await waitFor(() => expect(needs(wrapper)).toHaveLength(1))
    expect(needs(wrapper)[0]).toContain('P-0231 Ana Souza Pago depois do cancelamento: a devolução automática falhou. Devolva pelo Asaas.')
    expect(needs(wrapper)[0]).not.toContain('acima do que falta')
  })

  it.each(['admin', 'staff'] as const)('shows them to the %s too, who write orders', async (role) => {
    const { wrapper } = await openHoje(role, ['order:read', 'order:write'], attention)

    await waitFor(() => expect(needs(wrapper)).toHaveLength(2))
  })

  it('is never asked for, and shows nothing, for the Visualizador', async () => {
    const { wrapper, asked } = await openHoje('viewer', ['order:read'], attention)

    expect(asked()).toBe(0)
    expect(wrapper.text()).toContain('Nada precisa de você agora.')
  })

  it('shows nothing, and no error, while the server has Asaas off (the answer is 404)', async () => {
    const { wrapper } = await openHoje('owner', ['order:read', 'order:write'], null)

    expect(wrapper.text()).toContain('Nada precisa de você agora.')
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })

  it('leaves them out, with no error, when they cannot be read', async () => {
    server.use(http.get('*/api/v1/admin/payments/attention', () => new HttpResponse(null, { status: 500 })))
    server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'owner', permissions: ['order:read', 'order:write'] }))), todayHandler())
    const { wrapper } = await openApp('/hoje')
    await waitFor(() => expect(wrapper.text()).not.toContain('Carregando'))
    await flushPromises()

    expect(wrapper.text()).toContain('Nada precisa de você agora.')
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })
})
