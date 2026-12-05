import type { Permission, Today } from '@encomendo/api'
import { enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { closeApps, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { encomendaMontagem, settingsUsing } from '../../testing/orders'
import { emptyToday, todayHandler } from '../../testing/today'
import { waitFor } from '../../testing/waits'
import { camisetaG } from '../estoque/testkit'

// Hoje, "Precisa de você" (ADR 0043, phase 3): "{n} novos interessados esperando
// contato.", after the orders' entries and before "Estoque baixo", for the roles
// that write orders.

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const plain = (text: string) => text.replace(/\s+/g, ' ').trim()

const late: Today = {
  ...emptyToday,
  counts: { active: 1, awaitingDeposit: 0, withAlert: 1, dueIn7Days: 0 },
  needsYou: [
    {
      kind: 'awaiting_deposit',
      days: 3,
      order: { id: '0190f3c4-5e1a-7b2c-8d3e-000000000901', number: 'P-0231', customer: { id: 'c1', name: 'Ana Souza' }, deliveryDate: '2026-12-12', status: { key: 'rascunho', label: 'Rascunho', phase: 'draft' } },
    } as Today['needsYou'][number],
  ],
}

async function openHoje(options: { newCount?: number; permissions?: Permission[]; role?: 'owner' | 'staff' | 'viewer'; today?: Today; leadsRefusal?: Response; stock?: boolean; onLeads?: () => void }) {
  const permissions = options.permissions ?? ['order:read', 'order:write']
  server.use(
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: options.role ?? 'owner', permissions }))),
    todayHandler(options.today),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem, { stockEnabled: options.stock ?? false }))),
    http.get('*/api/v1/admin/inventory/today', () => HttpResponse.json({ low: [camisetaG] })),
    http.get('*/api/v1/admin/leads/today', () => {
      options.onLeads?.()
      return options.leadsRefusal?.clone() ?? HttpResponse.json({ newCount: options.newCount ?? 0 })
    }),
  )
  const app = await openApp('/hoje')
  await waitFor(() => expect(app.wrapper.text()).not.toContain('Carregando'))
  await flushPromises()
  return app
}

const entries = (wrapper: { findAll(selector: string): { text(): string }[] }) => wrapper.findAll('#needs-you-list li').map((row) => plain(row.text()))

describe('"Novos interessados" in Hoje', () => {
  it('says how many are waiting, and "Ver" opens Interessados on "Novos"', async () => {
    const { wrapper } = await openHoje({ newCount: 3 })

    expect(entries(wrapper)).toEqual(['3 novos interessados esperando contato. Ver'])
    const entry = wrapper.get('#needs-you-list a.entry')
    expect(entry.attributes('href')).toBe('/interessados?status=new')
  })

  it('says it in the singular for one', async () => {
    const { wrapper } = await openHoje({ newCount: 1 })

    expect(entries(wrapper)).toEqual(['1 novo interessado esperando contato. Ver'])
  })

  it('is not an entry at all when none is waiting, and then nothing needs the person', async () => {
    const { wrapper } = await openHoje({ newCount: 0 })

    expect(wrapper.text()).toContain('Nada precisa de você agora.')
    expect(wrapper.find('#needs-you-list').exists()).toBe(false)
  })

  it('comes after the orders\' entries and before "Estoque baixo"', async () => {
    const { wrapper } = await openHoje({ newCount: 2, today: late, stock: true, permissions: ['order:read', 'order:write', 'inventory:adjust'] })
    await waitFor(() => expect(entries(wrapper).length).toBe(3))

    const rows = entries(wrapper)
    expect(rows[0]).toContain('P-0231')
    expect(rows[1]).toBe('2 novos interessados esperando contato. Ver')
    expect(rows[2]).toContain('Estoque baixo')
  })

  it('is never asked for by a role that cannot write orders', async () => {
    let asked = 0
    const { wrapper } = await openHoje({ role: 'viewer', permissions: ['order:read'], newCount: 5, onLeads: () => (asked += 1) })

    expect(asked).toBe(0)
    expect(wrapper.text()).not.toContain('novos interessados')
  })

  it('leaves the entry out, and Hoje still opens, when the count cannot be read', async () => {
    const refusal = HttpResponse.json({ type: 'about:blank', title: 'Indisponível', status: 503, code: 'unavailable' }, { status: 503, headers: { 'Content-Type': 'application/problem+json' } })
    const { wrapper } = await openHoje({ leadsRefusal: refusal })

    expect(wrapper.text()).toContain('Nada precisa de você agora.')
    expect(wrapper.text()).not.toContain('novos interessados')
  })
})
