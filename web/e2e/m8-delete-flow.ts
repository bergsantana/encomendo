import { expect, type APIRequestContext, type Page } from '@playwright/test'

import { signInWithCode } from './m7-store-flow'
import { storeOrigin } from './m7-support'
import { payCheckout } from './m10-payments-support'
import { placeStoreOrder, publishStore } from './m8-support'
import { expectNoSideScroll, expectThumbSized, unique } from './support'

// The milestone 8 "Excluir minha conta" flow, shared by
// store-delete-account.spec.ts (desktop) and phone-store-delete-account.spec.ts
// (390 x 844): a client orders on the store page, claims the order, deletes
// the account, is signed out with the product's message, cannot get the list
// back, and the tracking link still opens the order (ADR 0034).

/** DeleteFlow says how the flow checks the size: at phone width it also looks for sideways scroll and 48 px targets. */
export interface DeleteFlow {
  phone: boolean
}

/**
 * runDeleteAccountFlow runs the whole flow on `admin`, an admin page of the
 * stack at the size under test, and a store page opened in the same browser
 * context. The admin page is the owner's, who reads the order's history at the
 * end.
 */
export async function runDeleteAccountFlow(admin: Page, request: APIRequestContext, { phone }: DeleteFlow): Promise<void> {
  const store = await publishStore(admin, request, phone ? 'fonedelete' : 'delete')
  const client = unique('cliente')
  const shop = await admin.context().newPage()
  const sized = async (): Promise<void> => {
    if (phone) await expectNoSideScroll(shop)
  }

  // The order, with the client's email, and the claim through the tracking link.
  const order = await placeStoreOrder(shop, store.owner.slug, { name: 'Rafael Lima', phone: '(92) 99123-4567', email: client.email })
  // The order waits for its payment, which only Asaas takes (ADR 0048); once paid it is in the store's Pedidos.
  await payCheckout(shop, request)
  await shop.goto(order.trackingLink)
  await expect(shop.getByRole('heading', { name: `Pedido ${order.number}` })).toBeVisible()
  await shop.getByRole('button', { name: 'Adicionar às minhas encomendas' }).click()
  await expect(shop.getByRole('heading', { name: 'Entrar' })).toBeVisible()
  await signInWithCode(shop, request, client.email, 1)
  await expect(shop.getByText('Pedido adicionado às suas encomendas.')).toBeVisible()

  // Minhas encomendas holds the order, with "Sair" and "Excluir minha conta" under it.
  await shop.goto(`${storeOrigin(store.owner.slug)}/minhas-encomendas`)
  await expect(shop.getByRole('heading', { name: 'Minhas encomendas' })).toBeVisible()
  const card = shop.getByRole('link').filter({ hasText: order.number })
  await expect(card).toHaveCount(1)
  const remove = shop.getByRole('button', { name: 'Excluir minha conta' })
  await expect(remove).toBeVisible()
  await sized()
  if (phone) await expectThumbSized(48, remove, shop.getByRole('button', { name: 'Sair' }))

  // The dialog asks first; "Cancelar" has the keyboard and changes nothing.
  await remove.click()
  const dialog = shop.getByRole('dialog', { name: 'Excluir sua conta?' })
  await expect(dialog).toContainText('Suas encomendas saem desta lista, mas continuam nas lojas. Os links de acompanhamento que você recebeu continuam funcionando. Isso não pode ser desfeito.')
  await expect(dialog.getByRole('button', { name: 'Cancelar' })).toBeFocused()
  await sized()
  if (phone) await expectThumbSized(48, dialog.getByRole('button', { name: 'Excluir conta' }), dialog.getByRole('button', { name: 'Cancelar' }))
  await dialog.getByRole('button', { name: 'Cancelar' }).click()
  await expect(dialog).toBeHidden()
  await expect(card).toHaveCount(1)

  // "Excluir conta": signed out, on Entrar, with the message.
  await remove.click()
  await shop.getByRole('dialog', { name: 'Excluir sua conta?' }).getByRole('button', { name: 'Excluir conta' }).click()
  await expect(shop).toHaveURL(/\/entrar$/)
  await expect(shop.getByRole('heading', { name: 'Entrar' })).toBeVisible()
  await expect(shop.getByText('Sua conta foi excluída.')).toBeVisible()
  await sized()

  // The list does not come back: the session is gone (placeStoreOrder gave the page its own client address for the code calls), and so is the account's list on the client area of every host.
  await shop.goto(`${storeOrigin(store.owner.slug)}/minhas-encomendas`)
  await expect(shop).toHaveURL(/\/entrar\?volta=\/minhas-encomendas$/)
  await signInWithCode(shop, request, client.email, 2)
  await expect(shop).toHaveURL(/\/minhas-encomendas$/)
  await expect(shop.getByRole('heading', { name: 'Minhas encomendas' })).toBeVisible()
  await expect(shop.getByRole('link').filter({ hasText: order.number }), 'the deleted account\'s orders').toHaveCount(0)
  // The tracking link still opens the order, no longer in an account.
  await shop.goto(order.trackingLink)
  await expect(shop.getByRole('heading', { name: `Pedido ${order.number}` })).toBeVisible()
  await expect(shop.getByRole('button', { name: 'Adicionar às minhas encomendas' })).toBeVisible()
  await sized()

  // The store keeps the order and says what happened in its history.
  await admin.goto('/pedidos')
  await admin.getByRole('link', { name: order.number }).first().click()
  await expect(admin.getByRole('heading', { name: `Pedido ${order.number}` })).toBeVisible()
  // Histórico starts closed on the order screen.
  await admin.getByRole('button', { name: 'Histórico', exact: true }).click()
  await expect(admin.getByText('O cliente excluiu a conta')).toBeVisible()
}
